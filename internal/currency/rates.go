package currency

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/webutil"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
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
}

// dateOnly converts a time into the pgtype.Date representation the
// rate history columns use.
func dateOnly(t time.Time) pgtype.Date {
	return pgtype.Date{Time: t.UTC().Truncate(24 * time.Hour), Valid: true}
}

// LatestRates returns the newest rate per quote currency against the
// workspace base. This is what display conversion consumes.
func (s *Service) LatestRates(ctx context.Context, wsID uuid.UUID, base string) ([]Rate, error) {
	rows, err := generated.New(s.pool).ListLatestExchangeRates(ctx, database.PgUUID(wsID))
	if err != nil {
		return nil, fmt.Errorf("listing latest exchange rates: %w", err)
	}
	out := make([]Rate, 0, len(rows))
	for i := range rows {
		out = append(out, Rate{
			BaseCurrency:  rows[i].BaseCurrency,
			QuoteCurrency: rows[i].QuoteCurrency,
			Rate:          rows[i].Rate,
			RateDate:      rows[i].RateDate.Time,
			Source:        rows[i].Source,
		})
	}
	return out, nil
}

// LatestRateOnOrBefore returns the rate a snapshot taken at "on" would
// freeze: the newest row with rate_date <= on. Found=false means the
// caller must ask the user for a manual rate (v1.1: no 0/1:1 fallback).
func (s *Service) LatestRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error) {
	row, err := generated.New(s.pool).LatestExchangeRateOnOrBefore(ctx, generated.LatestExchangeRateOnOrBeforeParams{
		WorkspaceID:   database.PgUUID(wsID),
		BaseCurrency:  base,
		QuoteCurrency: quote,
		RateDate:      dateOnly(on),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return decimal.Zero, false, nil
	}
	if err != nil {
		return decimal.Zero, false, fmt.Errorf("looking up exchange rate: %w", err)
	}
	return row.Rate, true, nil
}

// RecordManualRate inserts a dated manual rate. A row for the same day
// is a conflict the caller can explain (insert-only history, v1.1).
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
	row, err := generated.New(s.pool).CreateExchangeRate(ctx, generated.CreateExchangeRateParams{
		WorkspaceID:   database.PgUUID(ws.ID),
		BaseCurrency:  ws.BaseCurrency,
		QuoteCurrency: quote,
		Rate:          rate,
		RateDate:      dateOnly(rateDate),
	})
	if err != nil {
		if webutil.IsUniqueViolation(err) {
			return Rate{}, pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"rate_date", "a rate for this currency and date is already recorded (rates are append-only)"))
		}
		return Rate{}, fmt.Errorf("recording exchange rate: %w", err)
	}
	return Rate{
		BaseCurrency:  row.BaseCurrency,
		QuoteCurrency: row.QuoteCurrency,
		Rate:          row.Rate,
		RateDate:      row.RateDate.Time,
		Source:        row.Source,
	}, nil
}

// ---------- frankfurter refresh (optional single free source, v1.1) ----------

// FrankfurterURL is the free ECB-reference rate API. One dependency,
// no key, no multi-provider architecture (plan constraint).
const FrankfurterURL = "https://api.frankfurter.app"

// frankfurterClient lets tests stub the endpoint.
type frankfurterClient struct {
	baseURL string
	http    *http.Client
}

// FetchFrankfurterRates returns base->quote rates for today. Quotes
// unknown to the source are simply absent from the result.
func (fc frankfurterClient) Fetch(ctx context.Context, base string, quotes []string) (map[string]decimal.Decimal, time.Time, error) {
	u := fmt.Sprintf("%s/latest?from=%s", fc.baseURL, url.QueryEscape(base))
	if len(quotes) > 0 {
		u += "&to=" + url.QueryEscape(joinComma(quotes))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("building frankfurter request: %w", err)
	}
	resp, err := fc.http.Do(req)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("fetching frankfurter rates: %w", err)
	}
	defer func() {
		// Read-side close: nothing actionable to do with the error.
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, time.Time{}, fmt.Errorf("frankfurter returned %s", resp.Status)
	}
	var body struct {
		Base  string             `json:"base"`
		Date  string             `json:"date"`
		Rates map[string]float64 `json:"rates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, time.Time{}, fmt.Errorf("decoding frankfurter response: %w", err)
	}
	date, err := time.Parse("2006-01-02", body.Date)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("frankfurter date %q: %w", body.Date, err)
	}
	out := make(map[string]decimal.Decimal, len(body.Rates))
	for quote, f := range body.Rates {
		out[quote] = decimal.NewFromFloat(f)
	}
	return out, date, nil
}

func joinComma(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

// RefreshFrankfurterRates fetches today's rates for every workspace's
// configured currencies and inserts them (idempotent per day). A failed
// fetch for one base is logged and skipped, never fatal: reruns are
// free and manual entry always remains available.
func (s *Service) RefreshFrankfurterRates(ctx context.Context, log *slog.Logger) error {
	rows, err := generated.New(s.pool).ListWorkspaceCurrenciesWithBase(ctx)
	if err != nil {
		return fmt.Errorf("listing workspaces with currencies: %w", err)
	}

	quotesByBase := map[string][]string{}
	for i := range rows {
		base := rows[i].BaseCurrency
		quote := derefStr(rows[i].QuoteCurrency)
		if quote != "" && quote != base {
			quotesByBase[base] = append(quotesByBase[base], quote)
		}
	}

	client := frankfurterClient{baseURL: FrankfurterURL, http: &http.Client{Timeout: 10 * time.Second}}
	type fetchedBase struct {
		rates map[string]decimal.Decimal
		date  time.Time
	}
	fetched := map[string]fetchedBase{}
	for base, quotes := range quotesByBase {
		rates, date, err := client.Fetch(ctx, base, quotes)
		if err != nil {
			log.Warn("frankfurter refresh failed for base", "base", base, "err", err)
			continue
		}
		fetched[base] = fetchedBase{rates: rates, date: date}
	}

	inserted := 0
	for i := range rows {
		base := rows[i].BaseCurrency
		quote := derefStr(rows[i].QuoteCurrency)
		if quote == "" || quote == base {
			continue
		}
		fb, ok := fetched[base]
		if !ok {
			continue
		}
		rate, ok := fb.rates[quote]
		if !ok {
			continue // source does not list this currency
		}
		if err := generated.New(s.pool).InsertExchangeRateIgnoreConflict(ctx, generated.InsertExchangeRateIgnoreConflictParams{
			WorkspaceID:   rows[i].WorkspaceID,
			BaseCurrency:  base,
			QuoteCurrency: quote,
			Rate:          rate,
			RateDate:      dateOnly(fb.date),
			Source:        "frankfurter",
		}); err != nil {
			return fmt.Errorf("inserting frankfurter rate: %w", err)
		}
		inserted++
	}
	if inserted > 0 {
		log.Info("frankfurter rates refreshed", "inserted", inserted)
	}
	return nil
}

// ---------- handler ----------

// RateDTO is the wire representation.
type RateDTO struct {
	BaseCurrency  string `json:"base_currency"`
	QuoteCurrency string `json:"quote_currency"`
	Rate          string `json:"rate"`
	RateDate      string `json:"rate_date"`
	Source        string `json:"source"`
}

func rateToDTO(r Rate) RateDTO {
	return RateDTO{
		BaseCurrency:  r.BaseCurrency,
		QuoteCurrency: r.QuoteCurrency,
		Rate:          r.Rate.String(),
		RateDate:      r.RateDate.Format("2006-01-02"),
		Source:        r.Source,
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
	out := make([]RateDTO, len(rates))
	for i := range rates {
		out[i] = rateToDTO(rates[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"rates": out, "base_currency": auth.Workspace.BaseCurrency})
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
		rateDate, err = time.Parse("2006-01-02", *in.RateDate)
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

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
