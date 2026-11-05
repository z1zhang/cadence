// Package currency manages the workspace currency configuration (plan
// §4.7, Task 13 v1): the set of currencies subscriptions are recorded
// in, plus manually maintained exchange rates against the workspace
// base currency.
//
// Scope boundary: these rates drive DISPLAY conversion only. Payment
// records carry their own frozen exchange_rate snapshot which is never
// back-filled from this table (v1.1 §4.7). Rates are stored per
// workspace, relative to the CURRENT base currency — changing the base
// currency requires re-entering rates (the settings UI surfaces this).
package currency

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
)

// Currency is one configured workspace currency with its manual rate
// to the workspace base currency.
type Currency struct {
	Code       string
	RateToBase decimal.Decimal
	UpdatedAt  time.Time
}

// CreateInput is the POST payload: code + rate to the base currency.
type CreateInput struct {
	Code       *string `json:"code"`
	RateToBase *string `json:"rate_to_base"`
}

// RateInput is the PATCH payload shape.
type RateInput struct {
	RateToBase *string `json:"rate_to_base"`
}

// parseRate validates a positive decimal rate string.
func parseRate(raw string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || d.Sign() <= 0 {
		return decimal.Decimal{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("rate_to_base", "must be a positive decimal number"))
	}
	return d, nil
}

// normalizeCode upper-cases and validates a currency code against the
// built-in ISO 4217 table (not just syntax: typos must not enter the
// workspace currency list).
func normalizeCode(raw string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if !money.Known(code) {
		return "", pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("code", "must be a known ISO 4217 currency code"))
	}
	return code, nil
}

// Service implements the business rules.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// List returns the workspace's configured currencies, ordered by code.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID) ([]Currency, error) {
	rows, err := generated.New(s.pool).ListWorkspaceCurrencies(ctx, database.PgUUID(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("list workspace currencies: %w", err)
	}
	out := make([]Currency, 0, len(rows))
	for i := range rows {
		out = append(out, Currency{
			Code:       rows[i].Code,
			RateToBase: rows[i].RateToBase,
			UpdatedAt:  rows[i].UpdatedAt.Time,
		})
	}
	return out, nil
}

// Upsert adds or updates a currency with its rate to the workspace base
// currency. The base currency itself is implicit (rate 1) and cannot be
// configured.
func (s *Service) Upsert(ctx context.Context, ws workspace.Workspace, rawCode string, rawRate *string) (Currency, error) {
	code, err := normalizeCode(rawCode)
	if err != nil {
		return Currency{}, err
	}
	if code == ws.BaseCurrency {
		return Currency{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("code", "is the workspace base currency and needs no rate"))
	}
	if rawRate == nil {
		return Currency{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("rate_to_base", "is required"))
	}
	rate, err := parseRate(*rawRate)
	if err != nil {
		return Currency{}, err
	}
	row, err := generated.New(s.pool).UpsertWorkspaceCurrency(ctx, generated.UpsertWorkspaceCurrencyParams{
		WorkspaceID: database.PgUUID(ws.ID),
		Code:        code,
		RateToBase:  rate,
	})
	if err != nil {
		return Currency{}, fmt.Errorf("upsert workspace currency: %w", err)
	}
	return Currency{Code: row.Code, RateToBase: row.RateToBase, UpdatedAt: row.UpdatedAt.Time}, nil
}

// UpdateRate changes the rate of an already-configured currency.
func (s *Service) UpdateRate(ctx context.Context, ws workspace.Workspace, rawCode string, in RateInput) (Currency, error) {
	code, err := normalizeCode(rawCode)
	if err != nil {
		return Currency{}, err
	}
	existing, err := s.List(ctx, ws.ID)
	if err != nil {
		return Currency{}, err
	}
	found := false
	for _, c := range existing {
		if c.Code == code {
			found = true
			break
		}
	}
	if !found {
		return Currency{}, pkgerrors.ErrNotFound
	}
	return s.Upsert(ctx, ws, code, in.RateToBase)
}

// Delete removes a configured currency. Amounts already recorded in the
// currency are untouched — display simply falls back to the original
// currency when no rate is configured.
func (s *Service) Delete(ctx context.Context, workspaceID uuid.UUID, rawCode string) error {
	code, err := normalizeCode(rawCode)
	if err != nil {
		return err
	}
	n, err := generated.New(s.pool).DeleteWorkspaceCurrency(ctx, generated.DeleteWorkspaceCurrencyParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Code:        code,
	})
	if err != nil {
		return fmt.Errorf("delete workspace currency: %w", err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// Handler exposes the REST endpoints.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts /currencies. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/currencies", h.list)
	r.Post("/currencies", h.create)
	r.Patch("/currencies/{code}", h.update)
	r.Delete("/currencies/{code}", h.delete)
}

// CurrencyDTO is the wire representation.
type CurrencyDTO struct {
	Code       string `json:"code"`
	RateToBase string `json:"rate_to_base"`
	UpdatedAt  string `json:"updated_at"`
}

// AvailableDTO is one entry of the built-in ISO 4217 table.
type AvailableDTO struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func toDTO(c Currency) CurrencyDTO {
	return CurrencyDTO{
		Code:       c.Code,
		RateToBase: c.RateToBase.String(),
		UpdatedAt:  c.UpdatedAt.Format(time.RFC3339),
	}
}

type listResponse struct {
	Currencies []CurrencyDTO  `json:"currencies"`
	Available  []AvailableDTO `json:"available"`
}

type oneResponse struct {
	Currency CurrencyDTO `json:"currency"`
}

type statusResponse struct {
	Status string `json:"status"`
}

func (h *Handler) scope(r *http.Request) (workspace.Authorized, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return workspace.Authorized{}, pkgerrors.ErrForbidden
	}
	return auth, nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	cs, err := h.svc.List(r.Context(), auth.Workspace.ID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]CurrencyDTO, len(cs))
	for i := range cs {
		out[i] = toDTO(cs[i])
	}
	codes := money.SortedCodes()
	available := make([]AvailableDTO, len(codes))
	for i, code := range codes {
		name, _ := money.Name(code)
		available[i] = AvailableDTO{Code: code, Name: name}
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{Currencies: out, Available: available})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in CreateInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if in.Code == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("code", "is required")))
		return
	}
	c, err := h.svc.Upsert(r.Context(), auth.Workspace, *in.Code, in.RateToBase)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Currency: toDTO(c)})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	code := chi.URLParam(r, "code")
	var in RateInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	c, err := h.svc.UpdateRate(r.Context(), auth.Workspace, code, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Currency: toDTO(c)})
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Delete(r.Context(), auth.Workspace.ID, chi.URLParam(r, "code")); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "deleted"})
}
