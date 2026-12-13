// Package currency manages the workspace currency configuration (plan
// §4.7, Task 13): the set of currencies subscriptions are recorded in,
// plus the dated, insert-only exchange-rate history.
//
// ONE rate concept: display conversion reads the latest rate <= today;
// payment snapshots read the latest rate <= paid_at (see rates.go).
// Rates are never updated — corrections are new dated rows. Payment
// records carry their own frozen snapshot which is never back-filled.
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
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cadence/internal/platform/httpserver"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
)

// Currency is one configured workspace currency.
type Currency struct {
	Code      string    `gorm:"column:code"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// workspaceCurrency is the persistence row for the configured set.
type workspaceCurrency struct {
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid;primaryKey"`
	Code        string    `gorm:"column:code;primaryKey"`
	CreatedAt   time.Time `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt   time.Time `gorm:"column:updated_at;type:timestamptz"`
}

func (workspaceCurrency) TableName() string { return "cadence_workspace_currency" }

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
	db *gorm.DB
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// List returns the workspace's configured currencies, ordered by code.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID) ([]Currency, error) {
	var rows []workspaceCurrency
	if err := s.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID).
		Order("code").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("list workspace currencies: %w", err)
	}
	out := make([]Currency, len(rows))
	for i := range rows {
		out[i] = Currency{Code: rows[i].Code, UpdatedAt: rows[i].UpdatedAt}
	}
	return out, nil
}

// Add puts a currency into the configured set. The base currency is
// implicit (rate 1) and is rejected — configure other currencies.
// Returns false when the currency was already configured.
func (s *Service) Add(ctx context.Context, ws workspace.Workspace, rawCode string) (bool, error) {
	code, err := normalizeCode(rawCode)
	if err != nil {
		return false, err
	}
	if code == ws.BaseCurrency {
		return false, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("code", "is the workspace base currency and needs no configuration"))
	}
	res := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&workspaceCurrency{WorkspaceID: ws.ID, Code: code})
	if res.Error != nil {
		return false, fmt.Errorf("add workspace currency: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// Delete removes a configured currency. Amounts already recorded in the
// currency are untouched — display simply falls back to the original
// currency when no rate exists.
func (s *Service) Delete(ctx context.Context, workspaceID uuid.UUID, rawCode string) error {
	code, err := normalizeCode(rawCode)
	if err != nil {
		return err
	}
	res := s.db.WithContext(ctx).
		Where("workspace_id = ? AND code = ?", workspaceID, code).
		Delete(&workspaceCurrency{})
	if res.Error != nil {
		return fmt.Errorf("delete workspace currency: %w", res.Error)
	}
	if res.RowsAffected == 0 {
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
	r.Delete("/currencies/{code}", h.delete)
	r.Get("/exchange-rates", h.listRates)
	r.Get("/exchange-rates/rate", h.getRate)
	r.Post("/exchange-rates", h.createRate)
}

// CurrencyDTO is the wire representation.
type CurrencyDTO struct {
	Code      string `json:"code"`
	UpdatedAt string `json:"updated_at"`
}

// AvailableDTO is one entry of the built-in ISO 4217 table.
type AvailableDTO struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func toDTO(c Currency) CurrencyDTO {
	return CurrencyDTO{Code: c.Code, UpdatedAt: c.UpdatedAt.UTC().Format(time.RFC3339)}
}

type listResponse struct {
	Currencies []CurrencyDTO  `json:"currencies"`
	Available  []AvailableDTO `json:"available"`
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
	var in struct {
		Code *string `json:"code"`
	}
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if in.Code == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("code", "is required")))
		return
	}
	added, err := h.svc.Add(r.Context(), auth.Workspace, *in.Code)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	status := http.StatusCreated
	if !added {
		// Idempotent re-add: fine, report the existing state.
		status = http.StatusOK
	}
	httpserver.WriteJSON(w, status, map[string]string{"status": "configured"})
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
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
