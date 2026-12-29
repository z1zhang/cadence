// Package importexport implements data portability (plan §4.10): v1
// ships full JSON export; import follows in Phase 3.
package importexport

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"cadence/internal/dictionary"
	"cadence/internal/payment"
	"cadence/internal/platform/httpserver"
	"cadence/internal/subscription"
	"cadence/internal/workspace"
)

// Handler exposes /import-export endpoints.
type Handler struct {
	db  *gorm.DB
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(db *gorm.DB, log *slog.Logger) *Handler {
	return &Handler{db: db, log: log}
}

// Routes mounts the endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/import-export/export", h.export)
	h.mountImport(r)
}

// exportData is the full-workspace snapshot. Money and dates keep
// their exact wire formats; nothing is floatified.
type exportData struct {
	FormatVersion int              `json:"format_version"`
	Workspace     map[string]any   `json:"workspace"`
	Categories    []map[string]any `json:"categories"`
	Subscriptions []map[string]any `json:"subscriptions"`
	Payments      []map[string]any `json:"payments"`
}

const exportFormatVersion = 1

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, workspace.ErrNoScope)
		return
	}
	wsID := auth.Workspace.ID
	ctx := r.Context()

	var ws workspace.Workspace
	if err := h.db.WithContext(ctx).Where("id = ?", wsID).First(&ws).Error; err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	var categories []dictionary.Item
	if err := h.db.WithContext(ctx).
		Where("workspace_id = ? AND kind IN ?", wsID, []string{
			dictionary.KindSubscriptionCategory, dictionary.KindEquipmentCategory,
		}).
		Order("kind, sort_order, name").
		Find(&categories).Error; err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	var subs []subscription.Subscription
	if err := h.db.WithContext(ctx).
		Where("workspace_id = ?", wsID).
		Order("created_at").
		Find(&subs).Error; err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	var subTags []struct {
		SubscriptionID string `gorm:"column:subscription_id"`
		Name           string `gorm:"column:name"`
	}
	if err := h.db.WithContext(ctx).Raw(`
		SELECT ct.target_id::text AS subscription_id, di.name
		FROM cadence_tag ct
		JOIN cadence_dictionary_item di
		  ON di.id = ct.tag_id AND di.workspace_id = ct.workspace_id AND di.kind = 'tag'
		WHERE ct.workspace_id = ? AND ct.target_type = 'subscription'
		ORDER BY di.sort_order, di.name`, wsID).Scan(&subTags).Error; err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tagsBySub := map[string][]string{}
	for _, row := range subTags {
		tagsBySub[row.SubscriptionID] = append(tagsBySub[row.SubscriptionID], row.Name)
	}

	var payments []payment.Payment
	if err := h.db.WithContext(ctx).
		Where("workspace_id = ? AND status <> 'voided'", wsID).
		Order("paid_at DESC, created_at DESC").
		Find(&payments).Error; err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	data := exportData{
		FormatVersion: exportFormatVersion,
		Workspace: map[string]any{
			"id":            ws.ID.String(),
			"name":          ws.Name,
			"type":          ws.Type,
			"base_currency": ws.BaseCurrency,
			"timezone":      ws.Timezone,
		},
	}
	for i := range categories {
		c := categories[i]
		row := map[string]any{
			"id": c.ID.String(), "name": c.Name, "scope": categoryScope(c.Kind), "icon": c.Icon,
			"color": c.Color, "sort_order": c.SortOrder, "is_system": c.IsSystem,
		}
		if c.ParentID != nil {
			row["parent_id"] = c.ParentID.String()
		}
		data.Categories = append(data.Categories, row)
	}
	for i := range subs {
		s := subs[i]
		row := map[string]any{
			"id": s.ID.String(), "name": s.Name, "description": s.Description,
			"amount": s.Amount.String(), "currency": s.Currency,
			"billing_interval": s.BillingInterval, "billing_unit": s.BillingUnit,
			"permanent":   s.Permanent,
			"start_date":  s.StartDate.UTC().Format(time.RFC3339),
			"anchor_date": s.AnchorDate.UTC().Format(time.RFC3339),
			"auto_renew":  s.AutoRenew, "cancel_at_period_end": s.CancelAtPeriodEnd,
			"status": s.Status, "notes": s.Notes,
		}
		if s.LogoURL != nil {
			row["logo_url"] = *s.LogoURL
		}
		if s.LogoProvider != nil {
			row["logo_provider"] = *s.LogoProvider
		}
		if s.LogoSlug != nil {
			row["logo_slug"] = *s.LogoSlug
		}
		if s.WebsiteURL != nil {
			row["website_url"] = *s.WebsiteURL
		}
		if s.ManagementURL != nil {
			row["management_url"] = *s.ManagementURL
		}
		if s.CategoryID != nil {
			row["category_id"] = s.CategoryID.String()
		}
		if tags := tagsBySub[s.ID.String()]; len(tags) > 0 {
			row["tags"] = tags
		}
		if s.CurrentPeriodEnd != nil {
			row["current_period_end"] = s.CurrentPeriodEnd.UTC().Format(time.RFC3339)
		}
		if s.NextBillingDate != nil {
			row["next_billing_date"] = s.NextBillingDate.UTC().Format(time.RFC3339)
		}
		if s.TrialEnd != nil {
			row["trial_end"] = s.TrialEnd.UTC().Format(time.RFC3339)
		}
		data.Subscriptions = append(data.Subscriptions, row)
	}
	for i := range payments {
		p := payments[i]
		row := map[string]any{
			"id": p.ID.String(), "record_type": p.RecordType,
			"amount": p.Amount.String(), "currency": p.Currency,
			"paid_at": p.PaidAt.UTC().Format(time.RFC3339),
			"status":  p.Status, "notes": p.Notes,
		}
		if p.SubscriptionID != nil {
			row["subscription_id"] = p.SubscriptionID.String()
		}
		if p.ParentPaymentID != nil {
			row["parent_payment_id"] = p.ParentPaymentID.String()
		}
		if p.BaseAmount != nil {
			row["base_amount"] = p.BaseAmount.String()
		}
		if p.BaseCurrency != nil {
			row["base_currency"] = *p.BaseCurrency
		}
		if p.ExchangeRate != nil {
			row["exchange_rate"] = p.ExchangeRate.String()
		}
		kind := p.BillingKind
		if kind == "" {
			if p.BillingPeriodStart != nil && p.BillingPeriodEnd != nil {
				kind = string(payment.BillingKindCycle)
			} else {
				kind = string(payment.BillingKindOneTime)
			}
		}
		row["billing_kind"] = kind
		if p.BillingPeriodStart != nil {
			row["billing_period_start"] = p.BillingPeriodStart.UTC().Format(time.RFC3339)
		}
		if p.BillingPeriodEnd != nil {
			row["billing_period_end"] = p.BillingPeriodEnd.UTC().Format(time.RFC3339)
		}
		if p.ServicePeriodStart != nil {
			row["service_period_start"] = p.ServicePeriodStart.UTC().Format(time.RFC3339)
		}
		if p.ServicePeriodEnd != nil {
			row["service_period_end"] = p.ServicePeriodEnd.UTC().Format(time.RFC3339)
		}
		data.Payments = append(data.Payments, row)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="cadence-export.json"`)
	httpserver.WriteJSON(w, http.StatusOK, data)
}

func categoryScope(kind string) string {
	if kind == dictionary.KindEquipmentCategory {
		return "equipment"
	}
	return "subscription"
}
