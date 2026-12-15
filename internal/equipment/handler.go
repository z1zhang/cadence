package equipment

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
)

// Handler exposes the equipment endpoints.
type Handler struct {
	svc  *Service
	tags TagReader
	log  *slog.Logger
}

// TagReader is the slice of the dictionary domain equipment uses for tags.
type TagReader interface {
	EquipmentTags(ctx context.Context, workspaceID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]string, error)
	SetEquipmentTags(ctx context.Context, workspaceID, equipmentID uuid.UUID, names []string) error
}

// NewHandler builds the handler.
func NewHandler(svc *Service, tags TagReader, log *slog.Logger) *Handler {
	return &Handler{svc: svc, tags: tags, log: log}
}

// Routes mounts the equipment endpoints (auth + workspace scope applied by
// the caller).
func (h *Handler) Routes(r chi.Router) {
	r.Get("/equipment", h.list)
	r.Post("/equipment", h.create)
	r.Get("/equipment/{id}", h.get)
	r.Patch("/equipment/{id}", h.update)
	r.Delete("/equipment/{id}", h.delete)
}

func (h *Handler) scope(r *http.Request) (uuid.UUID, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return uuid.Nil, pkgerrors.ErrForbidden
	}
	return auth.Workspace.ID, nil
}

// ---------- DTOs ----------

// EquipmentDTO is one item plus its derived cost view.
type EquipmentDTO struct {
	ID                     string   `json:"id"`
	WorkspaceID            string   `json:"workspace_id"`
	Name                   string   `json:"name"`
	CategoryID             *string  `json:"category_id"`
	CategoryName           string   `json:"category_name"`
	BundleID               *string  `json:"bundle_id"`
	BundleName             string   `json:"bundle_name"`
	Brand                  string   `json:"brand"`
	Model                  string   `json:"model"`
	ImageURL               *string  `json:"image_url"`
	SerialNumber           string   `json:"serial_number"`
	PurchaseDate           string   `json:"purchase_date"`
	PurchasePrice          string   `json:"purchase_price"`
	Currency               string   `json:"currency"`
	BaseAmount             *string  `json:"base_amount"`
	BaseCurrency           *string  `json:"base_currency"`
	ExpectedLifespanMonths *int     `json:"expected_lifespan_months"`
	WarrantyEnd            *string  `json:"warranty_end"`
	Vendor                 string   `json:"vendor"`
	Notes                  string   `json:"notes"`
	Status                 string   `json:"status"`
	RetiredAt              *string  `json:"retired_at"`
	ResaleAmount           *string  `json:"resale_amount"`
	Tags                   []string `json:"tags"`
	CreatedAt              string   `json:"created_at"`
	UpdatedAt              string   `json:"updated_at"`

	// Derived (never stored): the reason this page exists.
	DaysHeld      int     `json:"days_held"`
	NetCost       string  `json:"net_cost"`
	DailyCost     string  `json:"daily_cost"`
	MonthlyCost   string  `json:"monthly_cost"`
	ResidualValue *string `json:"residual_value"`
}

// SummaryDTO is the aggregate shown above the list.
type SummaryDTO struct {
	Total        int    `json:"total"`
	Active       int    `json:"active"`
	Retired      int    `json:"retired"`
	Sold         int    `json:"sold"`
	Lost         int    `json:"lost"`
	Invested     string `json:"invested"`
	Daily        string `json:"daily"`
	BaseCurrency string `json:"base_currency"`
	Partial      bool   `json:"partial"`
}

func toDTO(e Equipment, tags []string) EquipmentDTO {
	if tags == nil {
		tags = []string{}
	}
	cost := Compute(e, time.Now().UTC())
	dto := EquipmentDTO{
		ID:                     e.ID.String(),
		WorkspaceID:            e.WorkspaceID.String(),
		Name:                   e.Name,
		CategoryID:             uuidPtrString(e.CategoryID),
		BundleID:               uuidPtrString(e.BundleID),
		Model:                  e.Model,
		ImageURL:               e.ImageURL,
		SerialNumber:           e.SerialNumber,
		PurchaseDate:           e.PurchaseDate.UTC().Format(time.RFC3339),
		PurchasePrice:          moneyString(e.PurchasePrice, e.Currency),
		Currency:               e.Currency,
		ExpectedLifespanMonths: e.ExpectedLifespanMonths,
		Notes:                  e.Notes,
		Status:                 e.Status,
		CreatedAt:              e.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:              e.UpdatedAt.UTC().Format(time.RFC3339),
		DaysHeld:               cost.DaysHeld,
		NetCost:                moneyString(cost.NetCost, e.Currency),
		DailyCost:              moneyString(cost.DailyCost, e.Currency),
		MonthlyCost:            moneyString(cost.MonthlyCost, e.Currency),
		Tags:                   tags,
	}
	if e.Category != nil {
		dto.CategoryName = e.Category.Name
	}
	if e.Brand != nil {
		dto.Brand = e.Brand.Name
	}
	if e.PurchaseChannel != nil {
		dto.Vendor = e.PurchaseChannel.Name
	}
	if e.Bundle != nil {
		dto.BundleName = e.Bundle.Name
	}
	if e.BaseAmount != nil {
		dto.BaseAmount = new(moneyString(*e.BaseAmount, derefStr(e.BaseCurrency)))
	}
	if e.BaseCurrency != nil {
		dto.BaseCurrency = e.BaseCurrency
	}
	if e.WarrantyEnd != nil {
		dto.WarrantyEnd = new(e.WarrantyEnd.UTC().Format(time.RFC3339))
	}
	if e.RetiredAt != nil {
		dto.RetiredAt = new(e.RetiredAt.UTC().Format(time.RFC3339))
	}
	if e.ResaleAmount != nil {
		dto.ResaleAmount = new(moneyString(*e.ResaleAmount, e.Currency))
	}
	if cost.ResidualValue != nil {
		dto.ResidualValue = new(moneyString(*cost.ResidualValue, e.Currency))
	}
	return dto
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	q := r.URL.Query()
	var archived *bool
	if raw := q.Get("archived"); raw != "" {
		v := raw == "true"
		archived = &v
	}
	filter := Filter{
		Status:        q.Get("status"),
		CategoryIDs:   q["category_id"],
		ExactCategory: q.Get("exact") == "true",
		Q:             q.Get("q"),
		BundleID:      q.Get("bundle_id"),
		Archived:      archived,
		Sort:          q.Get("sort"),
		Page:          webutil.QueryInt(r, "page", 1),
		PageSize:      webutil.QueryInt(r, "page_size", 50),
	}
	items, sum, err := h.svc.List(r.Context(), wsID, filter)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tagMap := map[uuid.UUID][]string{}
	if h.tags != nil {
		ids := make([]uuid.UUID, 0, len(items))
		for i := range items {
			ids = append(ids, items[i].ID)
		}
		tagMap, err = h.tags.EquipmentTags(r.Context(), wsID, ids)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
	}
	out := make([]EquipmentDTO, 0, len(items))
	for i := range items {
		out = append(out, toDTO(items[i], tagMap[items[i].ID]))
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		"equipment": out,
		"summary": SummaryDTO{
			Total:        sum.Total,
			Active:       sum.Active,
			Retired:      sum.Retired,
			Sold:         sum.Sold,
			Lost:         sum.Lost,
			Invested:     moneyString(sum.Invested, sum.BaseCurrency),
			Daily:        moneyString(sum.Daily, sum.BaseCurrency),
			BaseCurrency: sum.BaseCurrency,
			Partial:      sum.Partial,
		},
		// Echo the values actually used, matching the subscriptions list.
		"total":     sum.Total,
		"page":      max(filter.Page, 1),
		"page_size": filter.PageSizeClamped(),
	})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in Input
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	e, err := h.svc.Create(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tags, err := h.saveAndLoadTags(r.Context(), wsID, e.ID, in.Tags)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"equipment": toDTO(e, tags)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	e, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tags, err := h.loadTags(r.Context(), wsID, e.ID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"equipment": toDTO(e, tags)})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in Input
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	e, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tags, err := h.saveAndLoadTags(r.Context(), wsID, e.ID, in.Tags)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"equipment": toDTO(e, tags)})
}

func (h *Handler) loadTags(ctx context.Context, workspaceID, id uuid.UUID) ([]string, error) {
	if h.tags == nil {
		return nil, nil
	}
	tags, err := h.tags.EquipmentTags(ctx, workspaceID, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	return tags[id], nil
}

func (h *Handler) saveAndLoadTags(ctx context.Context, workspaceID, id uuid.UUID, tags *[]string) ([]string, error) {
	if tags != nil && h.tags != nil {
		if err := h.tags.SetEquipmentTags(ctx, workspaceID, id, *tags); err != nil {
			return nil, err
		}
	}
	return h.loadTags(ctx, workspaceID, id)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Delete(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// moneyString rounds to the currency's display precision.
func moneyString(d decimal.Decimal, currency string) string {
	exp := money.Exponent(currency)
	return d.Round(exp).StringFixed(exp)
}

func uuidPtrString(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	return new(id.String())
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
