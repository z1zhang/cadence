package importexport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"cadence/internal/dictionary"
	"cadence/internal/payment"
	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/subscription"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
	"cadence/pkg/recurrence"
)

// importMaxBytes bounds import payloads (10 MiB — generous for a
// personal workspace, still small enough to parse eagerly).
const importMaxBytes = 10 << 20

// ---------- typed import payload (mirrors the export format v1) ----------

type importPayload struct {
	FormatVersion *int             `json:"format_version"`
	Workspace     importWorkspace  `json:"workspace"`
	Categories    []importCategory `json:"categories"`
	Subscriptions []importSub      `json:"subscriptions"`
	Payments      []importPayment  `json:"payments"`
}

type importWorkspace struct {
	Name         string `json:"name"`
	BaseCurrency string `json:"base_currency"`
}

type importCategory struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Scope     string  `json:"scope"`
	ParentRef *string `json:"parent_id"`
	Icon      string  `json:"icon"`
	Color     string  `json:"color"`
	SortOrder int     `json:"sort_order"`
}

type importSub struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	LogoURL         *string  `json:"logo_url"`
	LogoProvider    *string  `json:"logo_provider"`
	LogoSlug        *string  `json:"logo_slug"`
	WebsiteURL      *string  `json:"website_url"`
	ManagementURL   *string  `json:"management_url"`
	CategoryRef     *string  `json:"category_id"`
	Amount          string   `json:"amount"`
	Currency        string   `json:"currency"`
	BillingInterval int      `json:"billing_interval"`
	BillingUnit     string   `json:"billing_unit"`
	StartDate       string   `json:"start_date"`
	AnchorDate      string   `json:"anchor_date"`
	TrialEnd        *string  `json:"trial_end"`
	AutoRenew       bool     `json:"auto_renew"`
	CancelAtPeriod  bool     `json:"cancel_at_period_end"`
	Permanent       bool     `json:"permanent"`
	Status          string   `json:"status"`
	Notes           string   `json:"notes"`
	Tags            []string `json:"tags"`
}

type importPayment struct {
	ID                 string  `json:"id"`
	RecordType         string  `json:"record_type"`
	SubscriptionRef    *string `json:"subscription_id"`
	ParentPaymentRef   *string `json:"parent_payment_id"`
	Amount             string  `json:"amount"`
	Currency           string  `json:"currency"`
	PaidAt             string  `json:"paid_at"`
	Status             string  `json:"status"`
	Notes              string  `json:"notes"`
	BaseAmount         *string `json:"base_amount"`
	BaseCurrency       *string `json:"base_currency"`
	ExchangeRate       *string `json:"exchange_rate"`
	BillingKind        *string `json:"billing_kind"`
	BillingPeriodStart *string `json:"billing_period_start"`
	BillingPeriodEnd   *string `json:"billing_period_end"`
	ServicePeriodStart *string `json:"service_period_start"`
	ServicePeriodEnd   *string `json:"service_period_end"`
}

// importCounts reports what an import did (or, in preview, would do).
type importCounts struct {
	CategoriesNew     int `json:"categories_new"`
	CategoriesMatched int `json:"categories_matched"`
	Subscriptions     int `json:"subscriptions"`
	Charges           int `json:"charges"`
	Refunds           int `json:"refunds"`
}

// ---------- parsing + validation (shared by preview and apply) ----------

func parseImport(raw []byte) (importPayload, error) {
	var p importPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return importPayload{}, webutil.Field("body", "not valid JSON")
	}
	if p.FormatVersion == nil || *p.FormatVersion != exportFormatVersion {
		return importPayload{}, webutil.Field("format_version", "unsupported export format")
	}
	if strings.TrimSpace(p.Workspace.BaseCurrency) == "" {
		return importPayload{}, webutil.Field("workspace", "workspace.base_currency is required")
	}
	for i := range p.Categories {
		if name := strings.TrimSpace(p.Categories[i].Name); name == "" || len(name) > 100 {
			return importPayload{}, webutil.Field("categories",
				fmt.Sprintf("categories[%d].name must be 1-100 characters", i))
		}
		if _, ok := importCategoryKind(p.Categories[i].Scope); !ok {
			return importPayload{}, webutil.Field("categories",
				fmt.Sprintf("categories[%d].scope must be subscription or equipment", i))
		}
	}
	for i := range p.Subscriptions {
		s := &p.Subscriptions[i]
		if name := strings.TrimSpace(s.Name); name == "" || len(name) > 200 {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d].name must be 1-200 characters", i))
		}
		m, err := money.FromString(s.Amount, s.Currency)
		if err != nil || !money.Known(m.Currency) || m.Amount.Sign() <= 0 {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d]: invalid amount or currency", i))
		}
		if s.Permanent {
			if s.BillingInterval <= 0 {
				s.BillingInterval = 1
			}
			if s.BillingUnit == "" {
				s.BillingUnit = "month"
			}
		}
		cycle := recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
		if err := cycle.Validate(); err != nil {
			if !s.Permanent {
				return importPayload{}, webutil.Field("subscriptions",
					fmt.Sprintf("subscriptions[%d]: %v", i, err))
			}
			s.BillingInterval, s.BillingUnit = 1, "month"
			cycle = recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
		}
		if _, err := parseExportDate(s.StartDate); err != nil {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d].start_date must be an ISO 8601 date", i))
		}
		if s.AnchorDate == "" {
			s.AnchorDate = s.StartDate
		}
		if _, err := parseExportDate(s.AnchorDate); err != nil {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d].anchor_date must be an ISO 8601 date", i))
		}
		if s.Status == "" {
			s.Status = "active"
		}
		tags, err := dictionary.NormalizeTagNames(s.Tags)
		if err != nil {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d]: invalid tags", i))
		}
		s.Tags = tags
	}
	for i := range p.Payments {
		pm := &p.Payments[i]
		if pm.RecordType != "charge" && pm.RecordType != "refund" {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].record_type must be charge or refund", i))
		}
		m, err := money.FromString(pm.Amount, pm.Currency)
		if err != nil || !money.Known(m.Currency) || m.Amount.Sign() <= 0 {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d]: invalid amount or currency", i))
		}
		if _, err := parseExportDate(pm.PaidAt); err != nil {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].paid_at must be an ISO 8601 date", i))
		}
		if pm.Status == "" {
			pm.Status = "confirmed"
		}
		if (pm.BillingPeriodStart == nil) != (pm.BillingPeriodEnd == nil) {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].billing_period_start and billing_period_end must be provided together", i))
		}
		var billingStart, billingEnd *time.Time
		if pm.BillingPeriodStart != nil && pm.BillingPeriodEnd != nil {
			start, err := parseExportDate(*pm.BillingPeriodStart)
			if err != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].billing_period_start must be an ISO 8601 date", i))
			}
			end, err := parseExportDate(*pm.BillingPeriodEnd)
			if err != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].billing_period_end must be an ISO 8601 date", i))
			}
			if !end.After(start) {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].billing_period_end must be after billing_period_start", i))
			}
			billingStart, billingEnd = &start, &end
		}
		kind := ""
		if pm.BillingKind != nil {
			kind = strings.ToLower(strings.TrimSpace(*pm.BillingKind))
		}
		if kind == "" {
			if billingStart != nil {
				kind = string(payment.BillingKindCycle)
			} else {
				kind = string(payment.BillingKindOneTime)
			}
		}
		switch payment.BillingKind(kind) {
		case payment.BillingKindCycle, payment.BillingKindAdjustment, payment.BillingKindOneTime:
		default:
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].billing_kind must be cycle, adjustment, or one_time", i))
		}
		if (pm.ServicePeriodStart == nil) != (pm.ServicePeriodEnd == nil) {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].service_period_start and service_period_end must be provided together", i))
		}
		var serviceStart, serviceEnd *time.Time
		if pm.ServicePeriodStart != nil && pm.ServicePeriodEnd != nil {
			start, err := parseExportDate(*pm.ServicePeriodStart)
			if err != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].service_period_start must be an ISO 8601 date", i))
			}
			end, err := parseExportDate(*pm.ServicePeriodEnd)
			if err != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].service_period_end must be an ISO 8601 date", i))
			}
			if !end.After(start) {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].service_period_end must be after service_period_start", i))
			}
			serviceStart, serviceEnd = &start, &end
		}
		switch payment.BillingKind(kind) {
		case payment.BillingKindCycle:
			if billingStart == nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].billing_period_start is required for cycle charges", i))
			}
			if serviceStart != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].service periods are only valid for plan-change adjustments", i))
			}
		case payment.BillingKindAdjustment:
			if billingStart == nil || serviceStart == nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].adjustment charges need billing and service periods", i))
			}
			if serviceStart.Before(*billingStart) || serviceEnd.After(*billingEnd) {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].service period must stay within the billing period", i))
			}
		case payment.BillingKindOneTime:
			if billingStart != nil || serviceStart != nil {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].one-time charges cannot have billing or service periods", i))
			}
		}
		pm.BillingKind = &kind
	}
	return p, nil
}

// importCategoryKind maps the v1 export's scope field onto dictionary kinds.
func importCategoryKind(scope string) (string, bool) {
	switch strings.TrimSpace(scope) {
	case "", "subscription":
		return dictionary.KindSubscriptionCategory, true
	case "equipment":
		return dictionary.KindEquipmentCategory, true
	default:
		return "", false
	}
}

func parseExportDate(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", raw)
}

// ---------- apply (single transaction; any failure rolls back) ----------

func applyImport(ctx context.Context, db *gorm.DB, wsID uuid.UUID, p importPayload, now time.Time) (importCounts, error) {
	var counts importCounts
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Reference data matches BY NAME: re-imports and imports into a
		// workspace that already has the (seeded) defaults reuse rows
		// instead of duplicating them.
		// Categories match by (kind, name): the two kinds share default
		// names ("Other"), so a name alone is ambiguous.
		exportCatName := map[string]string{} // export id -> name
		exportCatKind := map[string]string{}
		catKey := func(kind, name string) string { return kind + "\x00" + name }
		catIDByKey := map[string]uuid.UUID{}
		createdKey := map[string]bool{}
		type parentLink struct {
			kind     string
			childKey string
			parentID string
		}
		var parentLinks []parentLink
		for i := range p.Categories {
			c := p.Categories[i]
			name := strings.TrimSpace(c.Name)
			kind, _ := importCategoryKind(c.Scope)
			exportCatName[c.ID] = name
			exportCatKind[c.ID] = kind
			key := catKey(kind, name)

			var existing dictionary.Item
			findErr := tx.Where("workspace_id = ? AND name = ? AND kind = ?", wsID, name, kind).
				First(&existing).Error
			if findErr == nil {
				catIDByKey[key] = existing.ID
				counts.CategoriesMatched++
			} else if findErr != gorm.ErrRecordNotFound {
				return fmt.Errorf("matching category %q: %w", c.Name, findErr)
			} else {
				row := dictionary.Item{
					ID:          uuid.New(),
					WorkspaceID: wsID,
					Name:        name,
					Kind:        kind,
					Icon:        c.Icon,
					Color:       c.Color,
					SortOrder:   c.SortOrder,
				}
				if err := tx.Create(&row).Error; err != nil {
					return fmt.Errorf("creating category %q: %w", c.Name, err)
				}
				catIDByKey[key] = row.ID
				createdKey[key] = true
				counts.CategoriesNew++
			}
			if c.ParentRef != nil && strings.TrimSpace(*c.ParentRef) != "" {
				parentLinks = append(parentLinks, parentLink{
					kind: kind, childKey: key, parentID: strings.TrimSpace(*c.ParentRef),
				})
			}
		}

		// Resolve parent references after all categories exist; a parent must
		// live in the same scope and be top level (one level of nesting).
		for _, link := range parentLinks {
			if !createdKey[link.childKey] {
				continue
			}
			parentKind, ok := exportCatKind[link.parentID]
			if !ok || parentKind != link.kind {
				continue
			}
			parentID, ok := catIDByKey[catKey(parentKind, exportCatName[link.parentID])]
			if !ok {
				continue
			}
			childID := catIDByKey[link.childKey]
			if err := tx.Model(&dictionary.Item{}).
				Where("id = ?", childID).
				Update("parent_id", parentID).Error; err != nil {
				return fmt.Errorf("setting parent for category %q: %w", link.childKey, err)
			}
		}

		// export id -> new ID for FK resolution.
		newCategoryID := func(exportID string) (uuid.UUID, bool) {
			kind, ok := exportCatKind[exportID]
			if !ok {
				return uuid.Nil, false
			}
			id, ok := catIDByKey[catKey(kind, exportCatName[exportID])]
			return id, ok
		}

		// Subscriptions: faithful restore of anchors and flags, periods
		// recomputed from the anchor via pkg/recurrence (with catch-up for
		// overdue auto-renew rows — the same math the worker uses).
		subMap := map[string]string{} // export id -> new id
		for i := range p.Subscriptions {
			s := p.Subscriptions[i]
			m, err := money.FromString(s.Amount, s.Currency)
			if err != nil {
				return fmt.Errorf("subscription %q: %w", s.Name, err)
			}
			start, _ := parseExportDate(s.StartDate)
			anchor, _ := parseExportDate(s.AnchorDate)
			cycle := recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
			autoRenew := s.AutoRenew
			cancelAtPeriod := s.CancelAtPeriod
			trialEnd := parseOptDate(s.TrialEnd)
			status := s.Status
			if s.Permanent {
				autoRenew = false
				cancelAtPeriod = false
				trialEnd = nil
				if status == "trial" || status == "paused" {
					status = "active"
				}
			}

			// Unresolved references import as NULL (FK ON DELETE SET NULL
			// semantics: subscriptions survive without a category).
			var categoryID *uuid.UUID
			if s.CategoryRef != nil {
				if id, ok := newCategoryID(*s.CategoryRef); ok {
					categoryID = &id
				}
			}

			row := subscription.Subscription{
				ID:                uuid.New(),
				WorkspaceID:       wsID,
				Name:              strings.TrimSpace(s.Name),
				LogoURL:           s.LogoURL,
				LogoProvider:      s.LogoProvider,
				LogoSlug:          s.LogoSlug,
				WebsiteURL:        s.WebsiteURL,
				ManagementURL:     s.ManagementURL,
				Description:       s.Description,
				CategoryID:        categoryID,
				Amount:            m.Amount,
				Currency:          m.Currency,
				BillingInterval:   s.BillingInterval,
				BillingUnit:       s.BillingUnit,
				StartDate:         start,
				AnchorDate:        anchor,
				TrialEnd:          trialEnd,
				AutoRenew:         autoRenew,
				CancelAtPeriodEnd: cancelAtPeriod,
				Permanent:         s.Permanent,
				Status:            status,
				Notes:             s.Notes,
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("creating subscription %q: %w", s.Name, err)
			}
			subMap[s.ID] = row.ID.String()
			counts.Subscriptions++

			// Period recomputation; permanent subscriptions have none.
			var periodStart time.Time
			var periodEnd *time.Time
			var nextBilling *time.Time
			if !s.Permanent {
				periodStart = start
				end := recurrence.Next(anchor, cycle, periodStart)
				if autoRenew && !cancelAtPeriod && (s.Status == "active" || s.Status == "trial") {
					for !end.After(now) {
						periodStart = end
						end = recurrence.Next(anchor, cycle, periodStart)
					}
				}
				periodEnd = &end
				if autoRenew && !cancelAtPeriod && (s.Status == "active" || s.Status == "trial") {
					t := end
					nextBilling = &t
				}
			}
			periodStartValue := periodStart
			if s.Permanent {
				periodStartValue = start
			}
			if err := tx.Model(&subscription.Subscription{}).
				Where("id = ?", row.ID).
				Updates(map[string]any{
					"current_period_start": periodStartValue,
					"current_period_end":   periodEnd,
					"next_billing_date":    nextBilling,
					"status":               status,
					"cancel_at_period_end": cancelAtPeriod,
					"updated_at":           now,
				}).Error; err != nil {
				return fmt.Errorf("setting period for subscription %q: %w", s.Name, err)
			}

			for _, tagName := range s.Tags {
				var tag dictionary.Item
				findErr := tx.Where("workspace_id = ? AND kind = ? AND name = ?",
					wsID, dictionary.KindTag, tagName).First(&tag).Error
				if findErr != nil {
					if findErr != gorm.ErrRecordNotFound {
						return fmt.Errorf("resolving tag %q: %w", tagName, findErr)
					}
					row := dictionary.Item{
						ID:          uuid.New(),
						WorkspaceID: wsID,
						Kind:        dictionary.KindTag,
						Name:        tagName,
					}
					if err := tx.Create(&row).Error; err != nil {
						return fmt.Errorf("creating tag %q: %w", tagName, err)
					}
					tag = row
				}
				if err := tx.Exec(
					`INSERT INTO cadence_tag (workspace_id, tag_id, target_type, target_id)
					 VALUES (?, ?, 'subscription', ?) ON CONFLICT DO NOTHING`,
					wsID, tag.ID, row.ID,
				).Error; err != nil {
					return fmt.Errorf("tagging subscription %q: %w", s.Name, err)
				}
			}
		}

		// Payments: amount, currency, paid_at and exchange snapshot are
		// copied VERBATIM from the export. Charges are created first so
		// refunds can resolve their parents regardless of file order.
		payMap := map[string]string{} // export id -> new id
		for pass := 0; pass < 2; pass++ {
			want := "charge"
			if pass == 1 {
				want = "refund"
			}
			for i := range p.Payments {
				pm := p.Payments[i]
				if pm.RecordType != want {
					continue
				}
				m, err := money.FromString(pm.Amount, pm.Currency)
				if err != nil {
					return fmt.Errorf("payment %d: %w", i, err)
				}
				paidAt, _ := parseExportDate(pm.PaidAt)

				var subID *uuid.UUID
				if pm.SubscriptionRef != nil {
					if mapped, ok := subMap[*pm.SubscriptionRef]; ok {
						id, err := uuid.Parse(mapped)
						if err == nil {
							subID = &id
						}
					}
				}
				var parentID *uuid.UUID
				if pm.ParentPaymentRef != nil {
					if mapped, ok := payMap[*pm.ParentPaymentRef]; ok {
						id, err := uuid.Parse(mapped)
						if err == nil {
							parentID = &id
						}
					}
				}

				kind := string(payment.BillingKindOneTime)
				if pm.BillingPeriodStart != nil {
					kind = string(payment.BillingKindCycle)
				}
				if pm.BillingKind != nil {
					kind = *pm.BillingKind
				}
				row := payment.Payment{
					ID:                 uuid.New(),
					WorkspaceID:        wsID,
					SubscriptionID:     subID,
					RecordType:         pm.RecordType,
					ParentPaymentID:    parentID,
					Amount:             m.Amount,
					Currency:           m.Currency,
					PaidAt:             paidAt,
					BillingKind:        kind,
					Status:             pm.Status,
					Notes:              pm.Notes,
					BillingPeriodStart: parseOptDate(pm.BillingPeriodStart),
					BillingPeriodEnd:   parseOptDate(pm.BillingPeriodEnd),
					ServicePeriodStart: parseOptDate(pm.ServicePeriodStart),
					ServicePeriodEnd:   parseOptDate(pm.ServicePeriodEnd),
				}
				if pm.BaseAmount != nil {
					if d, err := decimal.NewFromString(*pm.BaseAmount); err == nil {
						row.BaseAmount = &d
					}
				}
				if pm.BaseCurrency != nil {
					bc := *pm.BaseCurrency
					row.BaseCurrency = &bc
				}
				if pm.ExchangeRate != nil {
					if d, err := decimal.NewFromString(*pm.ExchangeRate); err == nil {
						row.ExchangeRate = &d
					}
				}
				if err := tx.Create(&row).Error; err != nil {
					return fmt.Errorf("creating payment %d: %w", i, err)
				}
				payMap[pm.ID] = row.ID.String()
				if pm.RecordType == "charge" {
					counts.Charges++
				} else {
					counts.Refunds++
				}
			}
		}
		return nil
	})
	if err != nil {
		return counts, err
	}
	return counts, nil
}

func parseOptDate(raw *string) *time.Time {
	if raw == nil || *raw == "" {
		return nil
	}
	t, err := parseExportDate(*raw)
	if err != nil {
		return nil
	}
	return &t
}

// ---------- handler ----------

// mountImport adds the import endpoint to the handler's router.
func (h *Handler) mountImport(r chi.Router) {
	r.Post("/import-export/import", h.importData)
}

func (h *Handler) importData(w http.ResponseWriter, r *http.Request) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, workspace.ErrNoScope)
		return
	}
	preview := r.URL.Query().Get("preview") == "true"

	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, importMaxBytes))
	if err != nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("body", "import file exceeds 10 MiB or is unreadable")))
		return
	}

	payload, err := parseImport(raw)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	if preview {
		// Validation passed; report what an apply would do. Reference
		// rows are matched by name, so count against the live set.
		counts, err := previewCounts(r.Context(), h.db, auth.Workspace.ID, payload)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"preview": true, "counts": counts})
		return
	}

	counts, err := applyImport(r.Context(), h.db, auth.Workspace.ID, payload, time.Now().UTC())
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"preview": false, "counts": counts})
}

// previewCounts reports match counts without writing anything.
func previewCounts(ctx context.Context, db *gorm.DB, wsID uuid.UUID, p importPayload) (importCounts, error) {
	var counts importCounts

	for i := range p.Categories {
		kind, _ := importCategoryKind(p.Categories[i].Scope)
		var n int64
		if err := db.WithContext(ctx).Model(&dictionary.Item{}).
			Where("workspace_id = ? AND name = ? AND kind = ?", wsID, strings.TrimSpace(p.Categories[i].Name), kind).
			Count(&n).Error; err != nil {
			return counts, err
		}
		if n > 0 {
			counts.CategoriesMatched++
		} else {
			counts.CategoriesNew++
		}
	}
	counts.Subscriptions = len(p.Subscriptions)
	for i := range p.Payments {
		if p.Payments[i].RecordType == "charge" {
			counts.Charges++
		} else {
			counts.Refunds++
		}
	}
	return counts, nil
}
