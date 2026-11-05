package importexport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/webutil"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
	"subtrack/pkg/recurrence"
)

// importMaxBytes bounds import payloads (10 MiB — generous for a
// personal workspace, still small enough to parse eagerly).
const importMaxBytes = 10 << 20

// ---------- typed import payload (mirrors the export format v1) ----------

type importPayload struct {
	FormatVersion  *int             `json:"format_version"`
	Workspace      importWorkspace  `json:"workspace"`
	Categories     []importCategory `json:"categories"`
	PaymentMethods []importMethod   `json:"payment_methods"`
	Subscriptions  []importSub      `json:"subscriptions"`
	Payments       []importPayment  `json:"payments"`
}

type importWorkspace struct {
	Name         string `json:"name"`
	BaseCurrency string `json:"base_currency"`
}

type importCategory struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Color     string `json:"color"`
	SortOrder int32  `json:"sort_order"`
}

type importMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int32  `json:"sort_order"`
}

type importSub struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	LogoURL          *string `json:"logo_url"`
	WebsiteURL       *string `json:"website_url"`
	ManagementURL    *string `json:"management_url"`
	CategoryRef      *string `json:"category_id"`
	PaymentMethodRef *string `json:"payment_method_id"`
	Amount           string  `json:"amount"`
	Currency         string  `json:"currency"`
	BillingInterval  int32   `json:"billing_interval"`
	BillingUnit      string  `json:"billing_unit"`
	StartDate        string  `json:"start_date"`
	AnchorDate       string  `json:"anchor_date"`
	TrialEnd         *string `json:"trial_end"`
	AutoRenew        bool    `json:"auto_renew"`
	CancelAtPeriod   bool    `json:"cancel_at_period_end"`
	Status           string  `json:"status"`
	Notes            string  `json:"notes"`
}

type importPayment struct {
	ID               string  `json:"id"`
	RecordType       string  `json:"record_type"`
	SubscriptionRef  *string `json:"subscription_id"`
	ParentPaymentRef *string `json:"parent_payment_id"`
	Amount           string  `json:"amount"`
	Currency         string  `json:"currency"`
	PaidAt           string  `json:"paid_at"`
	Status           string  `json:"status"`
	Notes            string  `json:"notes"`
	BaseAmount       *string `json:"base_amount"`
	BaseCurrency     *string `json:"base_currency"`
	ExchangeRate     *string `json:"exchange_rate"`
}

// importCounts reports what an import did (or, in preview, would do).
type importCounts struct {
	CategoriesNew     int `json:"categories_new"`
	CategoriesMatched int `json:"categories_matched"`
	MethodsNew        int `json:"methods_new"`
	MethodsMatched    int `json:"methods_matched"`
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
	}
	for i := range p.PaymentMethods {
		if name := strings.TrimSpace(p.PaymentMethods[i].Name); name == "" || len(name) > 100 {
			return importPayload{}, webutil.Field("payment_methods",
				fmt.Sprintf("payment_methods[%d].name must be 1-100 characters", i))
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
		cycle := recurrence.Cycle{Interval: int(s.BillingInterval), Unit: recurrence.Unit(s.BillingUnit)}
		if err := cycle.Validate(); err != nil {
			return importPayload{}, webutil.Field("subscriptions",
				fmt.Sprintf("subscriptions[%d]: %v", i, err))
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
		if s.TrialEnd != nil && *s.TrialEnd != "" {
			if _, err := parseExportDate(*s.TrialEnd); err != nil {
				return importPayload{}, webutil.Field("subscriptions",
					fmt.Sprintf("subscriptions[%d].trial_end must be an ISO 8601 date", i))
			}
		}
	}
	// Payment ids must be unique; refunds must reference a charge in
	// the same file (order-insensitive — the apply pass creates charges
	// first).
	ids := map[string]bool{}
	for i := range p.Payments {
		pm := &p.Payments[i]
		if pm.RecordType != "charge" && pm.RecordType != "refund" {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d].record_type must be charge or refund", i))
		}
		if pm.ID != "" {
			if ids[pm.ID] {
				return importPayload{}, webutil.Field("payments",
					fmt.Sprintf("payments[%d].id is duplicated", i))
			}
			ids[pm.ID] = true
		}
	}
	for i := range p.Payments {
		pm := p.Payments[i]
		if pm.RecordType == "refund" && (pm.ParentPaymentRef == nil || !ids[*pm.ParentPaymentRef]) {
			return importPayload{}, webutil.Field("payments",
				fmt.Sprintf("payments[%d]: refunds must reference a charge in this file", i))
		}
		mv, mverr := money.FromString(pm.Amount, pm.Currency)
		if mverr != nil || !money.Known(mv.Currency) || mv.Amount.Sign() <= 0 {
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
	}
	return p, nil
}

func parseExportDate(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	return time.Parse("2006-01-02", raw)
}

// ---------- apply (single transaction; any failure rolls back) ----------

func applyImport(ctx context.Context, pool *pgxpool.Pool, wsID uuid.UUID, p importPayload, now time.Time) (importCounts, error) {
	var counts importCounts
	tx, err := pool.Begin(ctx)
	if err != nil {
		return counts, fmt.Errorf("begin import tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := generated.New(tx)
	pgWS := database.PgUUID(wsID)

	// Reference data matches BY NAME: re-imports and imports into a
	// workspace that already has the (seeded) defaults reuse rows
	// instead of duplicating them.
	exportCatName := map[string]string{} // export id -> name
	for i := range p.Categories {
		c := p.Categories[i]
		exportCatName[c.ID] = strings.TrimSpace(c.Name)
		if _, err := q.GetCategoryByName(ctx, generated.GetCategoryByNameParams{
			WorkspaceID: pgWS, Name: strings.TrimSpace(c.Name),
		}); err == nil {
			counts.CategoriesMatched++
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return counts, fmt.Errorf("matching category %q: %w", c.Name, err)
		}
		if _, err := q.CreateCategory(ctx, generated.CreateCategoryParams{
			WorkspaceID: pgWS,
			Name:        strings.TrimSpace(c.Name),
			Icon:        c.Icon,
			Color:       c.Color,
			SortOrder:   c.SortOrder,
			IsSystem:    false,
		}); err != nil {
			return counts, fmt.Errorf("creating category %q: %w", c.Name, err)
		}
		counts.CategoriesNew++
	}

	exportMethodName := map[string]string{}
	for i := range p.PaymentMethods {
		m := p.PaymentMethods[i]
		exportMethodName[m.ID] = strings.TrimSpace(m.Name)
		if _, err := q.GetPaymentMethodByName(ctx, generated.GetPaymentMethodByNameParams{
			WorkspaceID: pgWS, Name: strings.TrimSpace(m.Name),
		}); err == nil {
			counts.MethodsMatched++
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return counts, fmt.Errorf("matching payment method %q: %w", m.Name, err)
		}
		if _, err := q.CreatePaymentMethod(ctx, generated.CreatePaymentMethodParams{
			WorkspaceID: pgWS,
			Name:        strings.TrimSpace(m.Name),
			Description: m.Description,
			SortOrder:   m.SortOrder,
			IsSystem:    false,
		}); err != nil {
			return counts, fmt.Errorf("creating payment method %q: %w", m.Name, err)
		}
		counts.MethodsNew++
	}

	// name -> new ID for FK resolution.
	newCategoryID := func(exportID string) (uuid.UUID, bool) {
		name, ok := exportCatName[exportID]
		if !ok {
			return uuid.Nil, false
		}
		row, err := q.GetCategoryByName(ctx, generated.GetCategoryByNameParams{
			WorkspaceID: pgWS, Name: name,
		})
		if err != nil {
			return uuid.Nil, false
		}
		id, err := database.UUIDFromPg(row.ID)
		return id, err == nil
	}
	newMethodID := func(exportID string) (uuid.UUID, bool) {
		name, ok := exportMethodName[exportID]
		if !ok {
			return uuid.Nil, false
		}
		row, err := q.GetPaymentMethodByName(ctx, generated.GetPaymentMethodByNameParams{
			WorkspaceID: pgWS, Name: name,
		})
		if err != nil {
			return uuid.Nil, false
		}
		id, err := database.UUIDFromPg(row.ID)
		return id, err == nil
	}

	// Subscriptions: faithful restore of anchors and flags, periods
	// recomputed from the anchor via pkg/recurrence (with catch-up for
	// overdue auto-renew rows — the same math the worker uses).
	subMap := map[string]string{} // export id -> new id
	for i := range p.Subscriptions {
		s := p.Subscriptions[i]
		m, err := money.FromString(s.Amount, s.Currency)
		if err != nil {
			return counts, fmt.Errorf("subscription %q: %w", s.Name, err)
		}
		start, _ := parseExportDate(s.StartDate)
		anchor, _ := parseExportDate(s.AnchorDate)
		cycle := recurrence.Cycle{Interval: int(s.BillingInterval), Unit: recurrence.Unit(s.BillingUnit)}

		// Unresolved references import as NULL (FK ON DELETE SET NULL
		// semantics: subscriptions survive without category/method).
		var categoryID *uuid.UUID
		if s.CategoryRef != nil {
			if id, ok := newCategoryID(*s.CategoryRef); ok {
				categoryID = &id
			}
		}
		var methodID *uuid.UUID
		if s.PaymentMethodRef != nil {
			if id, ok := newMethodID(*s.PaymentMethodRef); ok {
				methodID = &id
			}
		}

		row, err := q.CreateSubscription(ctx, generated.CreateSubscriptionParams{
			WorkspaceID:     pgWS,
			Name:            strings.TrimSpace(s.Name),
			LogoUrl:         s.LogoURL,
			WebsiteUrl:      s.WebsiteURL,
			ManagementUrl:   s.ManagementURL,
			Description:     s.Description,
			CategoryID:      database.UUIDToPgPtr(categoryID),
			PaymentMethodID: database.UUIDToPgPtr(methodID),
			Amount:          m.Amount,
			Currency:        m.Currency,
			BillingInterval: s.BillingInterval,
			BillingUnit:     s.BillingUnit,
			StartDate:       database.TimeToPg(start),
			AnchorDate:      database.TimeToPg(anchor),
			// Placeholder: recomputed and persisted below.
			CurrentPeriodStart: database.TimeToPg(start),
			Status:             s.Status,
			AutoRenew:          s.AutoRenew,
			CancelAtPeriodEnd:  s.CancelAtPeriod,
			Notes:              s.Notes,
			TrialEnd:           database.TimeToPgPtr(parseOptDate(s.TrialEnd)),
		})
		if err != nil {
			return counts, fmt.Errorf("creating subscription %q: %w", s.Name, err)
		}
		newID, err := database.UUIDFromPg(row.ID)
		if err != nil {
			return counts, err
		}
		subMap[s.ID] = newID.String()
		counts.Subscriptions++

		// Period recomputation.
		periodStart := start
		periodEnd := recurrence.Next(anchor, cycle, periodStart)
		if s.AutoRenew && !s.CancelAtPeriod && (s.Status == "active" || s.Status == "trial") {
			for !periodEnd.After(now) {
				periodStart = periodEnd
				periodEnd = recurrence.Next(anchor, cycle, periodStart)
			}
		}
		var nextBilling *time.Time
		if s.AutoRenew && !s.CancelAtPeriod && (s.Status == "active" || s.Status == "trial") {
			t := periodEnd
			nextBilling = &t
		}
		if err := q.SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
			AnchorDate:        database.TimeToPg(anchor),
			PeriodStart:       database.TimeToPg(periodStart),
			PeriodEnd:         database.TimeToPgPtr(&periodEnd),
			NextBillingDate:   database.TimeToPgPtr(nextBilling),
			Status:            s.Status,
			CancelAtPeriodEnd: s.CancelAtPeriod,
			ID:                database.PgUUID(newID),
			WorkspaceID:       pgWS,
		}); err != nil {
			return counts, fmt.Errorf("setting period for subscription %q: %w", s.Name, err)
		}
	}

	// Payments: the financial core (amount, currency, paid_at, exchange
	// snapshot) is copied VERBATIM — immutable by design (v1.1). Charges
	// are created first so refunds can resolve their parents regardless
	// of file order.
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
				return counts, fmt.Errorf("payment %d: %w", i, err)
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

			params := generated.CreatePaymentParams{
				WorkspaceID:     pgWS,
				SubscriptionID:  database.UUIDToPgPtr(subID),
				RecordType:      pm.RecordType,
				ParentPaymentID: database.UUIDToPgPtr(parentID),
				Amount:          m.Amount,
				Currency:        m.Currency,
				PaidAt:          database.TimeToPg(paidAt),
				Status:          pm.Status,
				Notes:           pm.Notes,
			}
			if pm.BaseAmount != nil {
				if d, err := decimal.NewFromString(*pm.BaseAmount); err == nil {
					params.BaseAmount = database.NumToPg(d)
				}
			}
			if pm.BaseCurrency != nil {
				bc := *pm.BaseCurrency
				params.BaseCurrency = &bc
			}
			if pm.ExchangeRate != nil {
				if d, err := decimal.NewFromString(*pm.ExchangeRate); err == nil {
					params.ExchangeRate = database.NumToPg(d)
				}
			}

			row, err := q.CreatePayment(ctx, params)
			if err != nil {
				return counts, fmt.Errorf("creating payment %d: %w", i, err)
			}
			newID, err := database.UUIDFromPg(row.ID)
			if err != nil {
				return counts, err
			}
			payMap[pm.ID] = newID.String()
			if pm.RecordType == "charge" {
				counts.Charges++
			} else {
				counts.Refunds++
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return counts, fmt.Errorf("commit import tx: %w", err)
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
		counts, err := previewCounts(r.Context(), h.pool, auth.Workspace.ID, payload)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"preview": true, "counts": counts})
		return
	}

	counts, err := applyImport(r.Context(), h.pool, auth.Workspace.ID, payload, time.Now().UTC())
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"preview": false, "counts": counts})
}

// previewCounts reports match counts without writing anything.
func previewCounts(ctx context.Context, pool *pgxpool.Pool, wsID uuid.UUID, p importPayload) (importCounts, error) {
	var counts importCounts
	q := generated.New(pool)
	pgWS := database.PgUUID(wsID)

	for i := range p.Categories {
		if _, err := q.GetCategoryByName(ctx, generated.GetCategoryByNameParams{
			WorkspaceID: pgWS, Name: strings.TrimSpace(p.Categories[i].Name),
		}); err == nil {
			counts.CategoriesMatched++
		} else {
			counts.CategoriesNew++
		}
	}
	for i := range p.PaymentMethods {
		if _, err := q.GetPaymentMethodByName(ctx, generated.GetPaymentMethodByNameParams{
			WorkspaceID: pgWS, Name: strings.TrimSpace(p.PaymentMethods[i].Name),
		}); err == nil {
			counts.MethodsMatched++
		} else {
			counts.MethodsNew++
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
