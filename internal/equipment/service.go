package equipment

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"cadence/internal/dictionary"
	"cadence/internal/workspace"
	"cadence/pkg/money"
)

// WorkspaceReader is the slice of the workspace domain equipment needs.
type WorkspaceReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (workspace.Workspace, error)
}

// DictionaryReader is the slice of the dictionary domain equipment needs.
type DictionaryReader interface {
	Get(ctx context.Context, workspaceID, id uuid.UUID) (dictionary.Item, error)
	Resolve(ctx context.Context, workspaceID uuid.UUID, kind, name string) (dictionary.Item, error)
}

// RatesReader is the slice of the currency domain equipment needs.
type RatesReader interface {
	LatestRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error)
}

// Summary is the aggregate shown above the list.
type Summary struct {
	Total   int
	Active  int
	Retired int
	Sold    int
	Lost    int
	// Invested is the base-currency value of everything purchased.
	Invested decimal.Decimal
	// Daily is the current combined cost per day, in base currency.
	Daily        decimal.Decimal
	BaseCurrency string
	// Partial is true when some rows had no usable exchange rate and were
	// left out of the money totals.
	Partial bool
}

// Service implements the equipment rules.
type Service struct {
	repo  Repository
	ws    WorkspaceReader
	rates RatesReader
	dict  DictionaryReader
	// now is injectable so cost math is testable.
	now func() time.Time
}

// NewService builds the service.
func NewService(repo Repository, ws WorkspaceReader, rates RatesReader, dict DictionaryReader) *Service {
	return &Service{
		repo:  repo,
		ws:    ws,
		rates: rates,
		dict:  dict,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// List returns the filtered items plus the aggregate summary.
func (s *Service) List(ctx context.Context, wsID uuid.UUID, f Filter) ([]Equipment, Summary, error) {
	items, err := s.repo.List(ctx, wsID, f)
	if err != nil {
		return nil, Summary{}, err
	}

	now := s.now()
	base := s.baseCurrency(ctx, wsID)
	sum := Summary{BaseCurrency: base}
	for i := range items {
		e := &items[i]
		sum.Total++
		switch Status(e.Status) {
		case StatusIdle:
			sum.Active++
		case StatusRetired:
			sum.Retired++
		case StatusSold:
			sum.Sold++
		case StatusLost:
			sum.Lost++
		default:
			sum.Active++
		}
		// A gift / bundled accessory at 0 contributes no money and does not
		// need a conversion rate.
		if e.PurchasePrice.Sign() == 0 {
			continue
		}

		// Money totals use the rate snapshot taken at purchase. When the
		// item is already in the base currency the snapshot is rate 1.
		var rate decimal.Decimal
		ok := true
		switch {
		case e.BaseAmount != nil && e.BaseCurrency != nil && *e.BaseCurrency == base:
			sum.Invested = sum.Invested.Add(*e.BaseAmount)
			if e.ExchangeRate != nil && e.ExchangeRate.Sign() > 0 {
				rate = *e.ExchangeRate
			} else if e.PurchasePrice.Sign() > 0 {
				rate = e.PurchasePrice.Div(*e.BaseAmount)
			} else {
				ok = false
			}
		case e.Currency == base:
			sum.Invested = sum.Invested.Add(e.PurchasePrice)
			rate = decimal.NewFromInt(1)
		default:
			ok = false
		}
		if ok {
			cost := Compute(*e, now)
			sum.Daily = sum.Daily.Add(cost.DailyCost.Mul(rate))
		} else {
			sum.Partial = true
		}
	}

	sortItems(items, f.Sort, now)
	// Pagination happens after the in-memory daily-cost sort; the summary
	// above covers every matching item, not just this page.
	offset := f.Offset()
	if offset >= len(items) {
		return []Equipment{}, sum, nil
	}
	end := offset + f.PageSizeClamped()
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end], sum, nil
}

// Get fetches one item.
func (s *Service) Get(ctx context.Context, wsID, id uuid.UUID) (Equipment, error) {
	return s.repo.Get(ctx, wsID, id)
}

// Create validates and inserts one item, snapshotting the exchange rate of
// the purchase date when the price is in another currency.
func (s *Service) Create(ctx context.Context, wsID uuid.UUID, in Input) (Equipment, error) {
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 200 {
		return Equipment{}, field("name", "must be 1-200 characters")
	}
	if in.PurchaseDate == nil {
		return Equipment{}, field("purchase_date", "is required")
	}
	purchaseDate, err := parseDate(*in.PurchaseDate)
	if err != nil {
		return Equipment{}, field("purchase_date", err.Error())
	}
	if in.PurchasePrice == nil || in.Currency == nil {
		return Equipment{}, field("purchase_price", "purchase_price and currency are required")
	}
	m, err := money.FromString(*in.PurchasePrice, *in.Currency)
	if err != nil || !money.Known(m.Currency) || m.Amount.Sign() < 0 {
		return Equipment{}, field("purchase_price", "must be zero or a positive amount with an ISO 4217 currency")
	}

	e := Equipment{
		ID:            uuid.New(),
		WorkspaceID:   wsID,
		Name:          strings.TrimSpace(*in.Name),
		Model:         deref(in.Model),
		ImageURL:      emptyToNil(in.ImageURL),
		SerialNumber:  deref(in.SerialNumber),
		PurchaseDate:  purchaseDate,
		PurchasePrice: m.Amount,
		Currency:      m.Currency,
		Notes:         deref(in.Notes),
		Status:        string(StatusInUse),
	}
	if in.CategoryID != nil && strings.TrimSpace(*in.CategoryID) != "" {
		id, err := s.validateCategory(ctx, wsID, *in.CategoryID)
		if err != nil {
			return Equipment{}, err
		}
		e.CategoryID = id
	}
	if err := s.applyBrand(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}
	if err := s.applyVendor(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}
	if err := applyOptional(&e, in); err != nil {
		return Equipment{}, err
	}
	if err := s.applyBundle(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}
	if Status(e.Status).Terminal() && e.RetiredAt == nil {
		now := s.now()
		e.RetiredAt = &now
	}
	if !Status(e.Status).Terminal() {
		e.RetiredAt = nil
		e.ResaleAmount = nil
	}
	if err := s.snapshotRate(ctx, wsID, &e); err != nil {
		return Equipment{}, err
	}
	if _, err := s.repo.Create(ctx, e); err != nil {
		return Equipment{}, err
	}
	// Re-read so the response carries the prefetched category name.
	return s.repo.Get(ctx, wsID, e.ID)
}

// Update patches one item. Terminal statuses stamp retired_at (default now);
// going back to in_use clears the retirement fields.
func (s *Service) Update(ctx context.Context, wsID, id uuid.UUID, in Input) (Equipment, error) {
	e, err := s.repo.Get(ctx, wsID, id)
	if err != nil {
		return Equipment{}, err
	}
	before := e

	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 200 {
			return Equipment{}, field("name", "must be 1-200 characters")
		}
		e.Name = strings.TrimSpace(*in.Name)
	}
	if in.CategoryID != nil {
		if strings.TrimSpace(*in.CategoryID) == "" {
			e.CategoryID = nil
		} else {
			id, err := s.validateCategory(ctx, wsID, *in.CategoryID)
			if err != nil {
				return Equipment{}, err
			}
			e.CategoryID = id
		}
	}
	if in.Model != nil {
		e.Model = *in.Model
	}
	if in.ImageURL != nil {
		e.ImageURL = emptyToNil(in.ImageURL)
	}
	if in.SerialNumber != nil {
		e.SerialNumber = *in.SerialNumber
	}
	if in.Notes != nil {
		e.Notes = *in.Notes
	}
	if in.PurchaseDate != nil {
		d, err := parseDate(*in.PurchaseDate)
		if err != nil {
			return Equipment{}, field("purchase_date", err.Error())
		}
		e.PurchaseDate = d
	}
	if in.PurchasePrice != nil || in.Currency != nil {
		amount := e.PurchasePrice.String()
		currency := e.Currency
		if in.PurchasePrice != nil {
			amount = *in.PurchasePrice
		}
		if in.Currency != nil {
			currency = *in.Currency
		}
		m, err := money.FromString(amount, currency)
		if err != nil || !money.Known(m.Currency) || m.Amount.Sign() < 0 {
			return Equipment{}, field("purchase_price", "must be zero or a positive amount with an ISO 4217 currency")
		}
		e.PurchasePrice, e.Currency = m.Amount, m.Currency
	}
	if err := s.applyBrand(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}
	if err := s.applyVendor(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}
	if err := applyOptional(&e, in); err != nil {
		return Equipment{}, err
	}
	if err := s.applyBundle(ctx, wsID, &e, in); err != nil {
		return Equipment{}, err
	}

	// Purchase-side changes re-freeze the rate snapshot.
	if !e.PurchaseDate.Equal(before.PurchaseDate) || !e.PurchasePrice.Equal(before.PurchasePrice) || e.Currency != before.Currency {
		e.BaseAmount, e.BaseCurrency, e.ExchangeRate = nil, nil, nil
		if err := s.snapshotRate(ctx, wsID, &e); err != nil {
			return Equipment{}, err
		}
	}

	if Status(e.Status).Terminal() && e.RetiredAt == nil {
		now := s.now()
		e.RetiredAt = &now
	}
	if !Status(e.Status).Terminal() {
		e.RetiredAt = nil
		e.ResaleAmount = nil
	}

	if _, err := s.repo.Update(ctx, e); err != nil {
		return Equipment{}, err
	}
	return s.repo.Get(ctx, wsID, e.ID)
}

// Delete removes one item.
func (s *Service) Delete(ctx context.Context, wsID, id uuid.UUID) error {
	return s.repo.Delete(ctx, wsID, id)
}

// ---------- helpers ----------

// applyBrand resolves the optional brand name on create/update. An empty
// string clears the reference; nil leaves it unchanged.
func (s *Service) applyBrand(ctx context.Context, wsID uuid.UUID, e *Equipment, in Input) error {
	if in.Brand == nil {
		return nil
	}
	name := strings.TrimSpace(*in.Brand)
	if name == "" {
		e.BrandID = nil
		return nil
	}
	if len(name) > 120 {
		return field("brand", "must be at most 120 characters")
	}
	if s.dict == nil {
		return field("brand", "brands are unavailable")
	}
	item, err := s.dict.Resolve(ctx, wsID, dictionary.KindBrand, name)
	if err != nil {
		return err
	}
	e.BrandID = &item.ID
	return nil
}

// applyVendor resolves the optional purchase-channel name.
func (s *Service) applyVendor(ctx context.Context, wsID uuid.UUID, e *Equipment, in Input) error {
	if in.Vendor == nil {
		return nil
	}
	name := strings.TrimSpace(*in.Vendor)
	if name == "" {
		e.PurchaseChannelID = nil
		return nil
	}
	if len(name) > 160 {
		return field("vendor", "must be at most 160 characters")
	}
	if s.dict == nil {
		return field("vendor", "purchase channels are unavailable")
	}
	item, err := s.dict.Resolve(ctx, wsID, dictionary.KindPurchaseChannel, name)
	if err != nil {
		return err
	}
	e.PurchaseChannelID = &item.ID
	return nil
}

// applyBundle resolves the optional bundle name on create/update. An empty
// string clears membership; nil leaves it unchanged (PATCH semantics).
func (s *Service) applyBundle(ctx context.Context, wsID uuid.UUID, e *Equipment, in Input) error {
	if in.BundleName == nil {
		return nil
	}
	name := strings.TrimSpace(*in.BundleName)
	if name == "" {
		e.BundleID = nil
		return nil
	}
	if len(name) > 120 {
		return field("bundle_name", "must be at most 120 characters")
	}
	if s.dict == nil {
		return field("bundle_name", "bundles are unavailable")
	}
	bundle, err := s.dict.Resolve(ctx, wsID, dictionary.KindEquipmentBundle, name)
	if err != nil {
		return err
	}
	e.BundleID = &bundle.ID
	return nil
}

// applyOptional merges the optional fields shared by create and update.
func applyOptional(e *Equipment, in Input) error {
	if in.ExpectedLifespanMonths != nil {
		if *in.ExpectedLifespanMonths < 0 {
			return field("expected_lifespan_months", "must be zero or more months")
		}
		if *in.ExpectedLifespanMonths == 0 {
			e.ExpectedLifespanMonths = nil
		} else {
			v := *in.ExpectedLifespanMonths
			e.ExpectedLifespanMonths = &v
		}
	}
	if in.WarrantyEnd != nil {
		if strings.TrimSpace(*in.WarrantyEnd) == "" {
			e.WarrantyEnd = nil
		} else {
			d, err := parseDate(*in.WarrantyEnd)
			if err != nil {
				return field("warranty_end", err.Error())
			}
			e.WarrantyEnd = &d
		}
	}
	if in.ResaleAmount != nil {
		if strings.TrimSpace(*in.ResaleAmount) == "" {
			e.ResaleAmount = nil
		} else {
			d, err := decimal.NewFromString(*in.ResaleAmount)
			if err != nil || d.Sign() < 0 {
				return field("resale_amount", "must be zero or more")
			}
			e.ResaleAmount = &d
		}
	}
	if in.Status != nil {
		st := Status(*in.Status)
		if !st.Valid() {
			return field("status", "is not a known status")
		}
		e.Status = string(st)
	}
	if in.RetiredAt != nil {
		if strings.TrimSpace(*in.RetiredAt) == "" {
			e.RetiredAt = nil
		} else {
			d, err := parseDate(*in.RetiredAt)
			if err != nil {
				return field("retired_at", err.Error())
			}
			e.RetiredAt = &d
		}
	}
	return nil
}

// snapshotRate freezes the purchase-date rate when the price is not already
// in the workspace base currency. Missing rates leave the snapshot empty
// instead of blocking the purchase (the UI shows "—" for totals).
func (s *Service) snapshotRate(ctx context.Context, wsID uuid.UUID, e *Equipment) error {
	base := s.baseCurrency(ctx, wsID)
	if base == "" {
		return nil
	}
	if e.Currency == base {
		one := decimal.NewFromInt(1)
		e.BaseAmount = &e.PurchasePrice
		e.BaseCurrency = &base
		e.ExchangeRate = &one
		return nil
	}
	if s.rates == nil {
		return nil
	}
	rate, found, err := s.rates.LatestRateOnOrBefore(ctx, wsID, base, e.Currency, e.PurchaseDate)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	amount := e.PurchasePrice.Mul(rate)
	e.BaseAmount = &amount
	e.BaseCurrency = &base
	e.ExchangeRate = &rate
	return nil
}

// validateCategory resolves a category reference, requiring the equipment
// scope so a subscription category cannot be attached to an item.
func (s *Service) validateCategory(ctx context.Context, wsID uuid.UUID, raw string) (*uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, field("category_id", "must be a UUID")
	}
	if s.dict == nil {
		return nil, field("category_id", "categories are unavailable")
	}
	c, err := s.dict.Get(ctx, wsID, id)
	if err != nil {
		return nil, field("category_id", "references an unknown category in this workspace")
	}
	if c.Kind != dictionary.KindEquipmentCategory {
		return nil, field("category_id", "must be an equipment category")
	}
	return &id, nil
}

func (s *Service) baseCurrency(ctx context.Context, wsID uuid.UUID) string {
	if s.ws == nil {
		return ""
	}
	w, err := s.ws.GetByID(ctx, wsID)
	if err != nil {
		return ""
	}
	return w.BaseCurrency
}

func sortItems(items []Equipment, mode string, now time.Time) {
	switch mode {
	case "daily_asc", "daily_desc":
		sort.SliceStable(items, func(i, j int) bool {
			a := Compute(items[i], now).DailyCost
			b := Compute(items[j], now).DailyCost
			if mode == "daily_asc" {
				return a.LessThan(b)
			}
			return a.GreaterThan(b)
		})
	case "price_desc":
		sort.SliceStable(items, func(i, j int) bool {
			return items[i].PurchasePrice.GreaterThan(items[j].PurchasePrice)
		})
	case "name":
		sort.SliceStable(items, func(i, j int) bool {
			return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
		})
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func emptyToNil(p *string) *string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return nil
	}
	v := strings.TrimSpace(*p)
	return &v
}
