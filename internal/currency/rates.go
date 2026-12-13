package currency

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/provider"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// ---------- domain ----------

// Rate is one dated exchange-rate row. Rate is the price of one unit
// of QuoteCurrency in BaseCurrency.
type Rate struct {
	BaseCurrency  string
	QuoteCurrency string
	Rate          decimal.Decimal
	RateDate      time.Time
	Source        string
	UpdatedAt     time.Time
}

// exchangeRate is the persistence row for the dated history.
type exchangeRate struct {
	ID            uuid.UUID       `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID   uuid.UUID       `gorm:"column:workspace_id;type:uuid"`
	BaseCurrency  string          `gorm:"column:base_currency"`
	QuoteCurrency string          `gorm:"column:quote_currency"`
	Rate          decimal.Decimal `gorm:"column:rate;type:numeric(20,12)"`
	RateDate      time.Time       `gorm:"column:rate_date;type:date"`
	Source        string          `gorm:"column:source"`
	CreatedAt     time.Time       `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt     time.Time       `gorm:"column:updated_at;type:timestamptz"`
}

func (exchangeRate) TableName() string { return "cadence_exchange_rate" }

// dateOnly truncates a timestamp to its UTC calendar date.
func dateOnly(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}

// LatestRates returns the newest rate per quote currency against the
// workspace base. This is what display conversion consumes.
func (s *Service) LatestRates(ctx context.Context, wsID uuid.UUID, base string) ([]Rate, error) {
	var rows []exchangeRate
	err := s.db.WithContext(ctx).Raw(`
		SELECT DISTINCT ON (quote_currency)
		       workspace_id, base_currency, quote_currency, rate, rate_date, source,
		       created_at, updated_at
		FROM cadence_exchange_rate
		WHERE workspace_id = ? AND base_currency = ?
		ORDER BY quote_currency, rate_date DESC, created_at DESC`, wsID, base).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("listing latest exchange rates: %w", err)
	}
	out := make([]Rate, 0, len(rows))
	for i := range rows {
		out = append(out, Rate{
			BaseCurrency:  rows[i].BaseCurrency,
			QuoteCurrency: rows[i].QuoteCurrency,
			Rate:          rows[i].Rate,
			RateDate:      rows[i].RateDate,
			Source:        rows[i].Source,
			UpdatedAt:     rows[i].UpdatedAt,
		})
	}
	return out, nil
}

// FindRateOnOrBefore returns the newest full rate row with rate_date <= on.
func (s *Service) FindRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (Rate, bool, error) {
	var row exchangeRate
	tx := s.db.WithContext(ctx).Raw(`
		SELECT workspace_id, base_currency, quote_currency, rate, rate_date, source,
		       created_at, updated_at
		FROM cadence_exchange_rate
		WHERE workspace_id = ? AND base_currency = ? AND quote_currency = ? AND rate_date <= ?
		ORDER BY rate_date DESC, created_at DESC
		LIMIT 1`, wsID, base, quote, dateOnly(on)).Scan(&row)
	if tx.Error != nil {
		return Rate{}, false, fmt.Errorf("looking up exchange rate: %w", tx.Error)
	}
	if tx.RowsAffected == 0 {
		return Rate{}, false, nil
	}
	return Rate{
		BaseCurrency:  row.BaseCurrency,
		QuoteCurrency: row.QuoteCurrency,
		Rate:          row.Rate,
		RateDate:      row.RateDate,
		Source:        row.Source,
		UpdatedAt:     row.UpdatedAt,
	}, true, nil
}

// LatestRateOnOrBefore returns the rate a snapshot taken at "on" would
// freeze: the newest row with rate_date <= on. Found=false means the
// caller must ask the user for a manual rate (v1.1: no 0/1:1 fallback).
func (s *Service) LatestRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error) {
	r, found, err := s.FindRateOnOrBefore(ctx, wsID, base, quote, on)
	if err != nil || !found {
		return decimal.Zero, found, err
	}
	return r.Rate, true, nil
}

// RecordManualRate inserts a dated manual rate. A row for the same day is
// a conflict the caller can explain (history is dated, not rewritten).
func (s *Service) RecordManualRate(ctx context.Context, ws workspace.Workspace, rawQuote string, rate decimal.Decimal, rateDate time.Time) (Rate, error) {
	quote, err := normalizeCode(rawQuote)
	if err != nil {
		return Rate{}, err
	}
	if rate.Sign() <= 0 {
		return Rate{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("rate", "must be a positive decimal"))
	}
	if rateDate.IsZero() {
		rateDate = time.Now().UTC()
	}
	row := exchangeRate{
		ID:            uuid.New(),
		WorkspaceID:   ws.ID,
		BaseCurrency:  ws.BaseCurrency,
		QuoteCurrency: quote,
		Rate:          rate,
		RateDate:      dateOnly(rateDate),
		Source:        "manual",
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		if webutil.IsUniqueViolation(err) {
			return Rate{}, pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"rate_date", "a rate for this currency and date is already recorded (append a new date instead)"))
		}
		return Rate{}, fmt.Errorf("recording exchange rate: %w", err)
	}
	return Rate{
		BaseCurrency:  row.BaseCurrency,
		QuoteCurrency: row.QuoteCurrency,
		Rate:          row.Rate,
		RateDate:      row.RateDate,
		Source:        row.Source,
		UpdatedAt:     row.UpdatedAt,
	}, nil
}

// RememberRate records a rate the user supplied for a date that has none
// (backfilled historical payments). Insert-if-absent: a synced rate for
// the same day wins, so importing history never rewrites provider data.
func (s *Service) RememberRate(
	ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time, rate decimal.Decimal,
) error {
	if rate.Sign() <= 0 {
		return nil
	}
	code, err := normalizeCode(quote)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Exec(`
		INSERT INTO cadence_exchange_rate
		    (id, workspace_id, base_currency, quote_currency, rate, rate_date, source,
		     created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'manual', now(), now())
		ON CONFLICT (workspace_id, base_currency, quote_currency, rate_date) DO NOTHING`,
		uuid.New(), wsID, base, code, rate, dateOnly(on)).Error
}

// UpsertSyncedRates writes one provider snapshot in a single transaction.
// Same-day rows are updated in place (one row per currency per day); older
// dates remain untouched as history. A failure rolls the whole snapshot
// back.
func (s *Service) UpsertSyncedRates(
	ctx context.Context,
	wsID uuid.UUID,
	base, source string,
	rateDate time.Time,
	rates []provider.Rate,
) (int, error) {
	if len(rates) == 0 {
		return 0, nil
	}
	date := dateOnly(rateDate)
	written := 0
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, r := range rates {
			if r.Quote == "" || r.Quote == base || !r.Rate.IsPositive() {
				continue
			}
			// Providers quote "1 base = rate quote" (that is what
			// open.er-api and frankfurter return). Stored rates mean the
			// opposite — "1 quote = rate base", the convention the settings
			// UI documents ("1 单位 = ? 基础货币") and that payment
			// snapshots and display conversion multiply by. Invert at this
			// boundary so both sides agree.
			stored := decimal.NewFromInt(1).Div(r.Rate)
			if err := tx.Exec(`
				INSERT INTO cadence_exchange_rate
				    (id, workspace_id, base_currency, quote_currency, rate, rate_date, source,
				     created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, now(), now())
				ON CONFLICT (workspace_id, base_currency, quote_currency, rate_date)
				DO UPDATE SET rate = EXCLUDED.rate, source = EXCLUDED.source, updated_at = now()`,
				uuid.New(), wsID, base, r.Quote, stored, date, source).Error; err != nil {
				return fmt.Errorf("upsert rate %s/%s: %w", base, r.Quote, err)
			}
			written++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return written, nil
}

// QuoteCurrencies returns the workspace's configured currency codes.
func (s *Service) QuoteCurrencies(ctx context.Context, wsID uuid.UUID) ([]string, error) {
	list, err := s.List(ctx, wsID)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i].Code
	}
	return out, nil
}

// LastUpdated returns the newest updated_at across the workspace's rates.
func (s *Service) LastUpdated(ctx context.Context, wsID uuid.UUID) (*time.Time, error) {
	var row struct {
		At *time.Time `gorm:"column:at"`
	}
	if err := s.db.WithContext(ctx).Raw(
		`SELECT MAX(updated_at) AS at FROM cadence_exchange_rate WHERE workspace_id = ?`, wsID).
		Scan(&row).Error; err != nil {
		return nil, fmt.Errorf("querying last rate update: %w", err)
	}
	return row.At, nil
}

// ---------- handler ----------

// RateDTO is the wire representation.
type RateDTO struct {
	BaseCurrency  string `json:"base_currency"`
	QuoteCurrency string `json:"quote_currency"`
	Rate          string `json:"rate"`
	RateDate      string `json:"rate_date"`
	Source        string `json:"source"`
	UpdatedAt     string `json:"updated_at"`
}

func rateToDTO(r Rate) RateDTO {
	return RateDTO{
		BaseCurrency:  r.BaseCurrency,
		QuoteCurrency: r.QuoteCurrency,
		Rate:          r.Rate.String(),
		RateDate:      r.RateDate.Format(time.DateOnly),
		Source:        r.Source,
		UpdatedAt:     r.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (h *Handler) listRates(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	rates, err := h.svc.LatestRates(r.Context(), auth.Workspace.ID, auth.Workspace.BaseCurrency)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	last, err := h.svc.LastUpdated(r.Context(), auth.Workspace.ID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]RateDTO, len(rates))
	for i := range rates {
		out[i] = rateToDTO(rates[i])
	}
	resp := map[string]any{
		"rates":         out,
		"base_currency": auth.Workspace.BaseCurrency,
	}
	if last != nil {
		resp["updated_at"] = last.UTC().Format(time.RFC3339)
	}
	httpserver.WriteJSON(w, http.StatusOK, resp)
}

// getRate returns the rate for one pair as of a date (default: today).
func (h *Handler) getRate(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	quote := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("quote")))
	if len(quote) != 3 {
		httpserver.RespondError(w, r, h.log, webutil.Field("quote", "must be a 3-letter currency code"))
		return
	}
	on := time.Now().UTC()
	if raw := r.URL.Query().Get("on"); raw != "" {
		t, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			httpserver.RespondError(w, r, h.log, webutil.Field("on", "must be an ISO date"))
			return
		}
		on = t
	}
	rate, found, err := h.svc.FindRateOnOrBefore(r.Context(), auth.Workspace.ID, auth.Workspace.BaseCurrency, quote, on)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if !found {
		httpserver.RespondError(w, r, h.log, pkgerrors.New(
			http.StatusNotFound, "rate_not_found", "no rate recorded for this currency on or before the requested date"))
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"rate": rateToDTO(rate)})
}

func (h *Handler) createRate(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in struct {
		QuoteCurrency *string `json:"quote_currency"`
		Rate          *string `json:"rate"`
		RateDate      *string `json:"rate_date"`
	}
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if in.QuoteCurrency == nil || in.Rate == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("quote_currency", "quote_currency and rate are required")))
		return
	}
	rate, err := decimal.NewFromString(*in.Rate)
	if err != nil || rate.Sign() <= 0 {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("rate", "must be a positive decimal")))
		return
	}
	var rateDate time.Time
	if in.RateDate != nil && *in.RateDate != "" {
		rateDate, err = time.Parse(time.DateOnly, *in.RateDate)
		if err != nil {
			httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
				pkgerrors.Field("rate_date", "must be an ISO date")))
			return
		}
	}
	created, err := h.svc.RecordManualRate(r.Context(), auth.Workspace, *in.QuoteCurrency, rate, rateDate)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"rate": rateToDTO(created)})
}
