// Package payment implements actual payment records (plan §4.4 + v1.1):
// charges and refunds with guarded financial edits. Subscription, record
// type and currency stay immutable; amount and date corrections are
// validated against refunds and the exchange snapshot is recomputed
// automatically when needed.
package payment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"cadence/internal/platform/webutil"
	"cadence/internal/subscription"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
)

// RecordType distinguishes charges from refunds.
type RecordType string

const (
	TypeCharge RecordType = "charge"
	TypeRefund RecordType = "refund"
)

// Payment is one real-world money movement. GORM tags map it to the
// singular "subscription_bill" table. Updates go through Service.Update,
// which keeps subscription_id and record_type immutable and validates
// financial edits.
type Payment struct {
	ID                 uuid.UUID        `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID        uuid.UUID        `gorm:"column:workspace_id;type:uuid"`
	SubscriptionID     *uuid.UUID       `gorm:"column:subscription_id;type:uuid"`
	RecordType         string           `gorm:"column:record_type"`
	ParentPaymentID    *uuid.UUID       `gorm:"column:parent_payment_id;type:uuid"`
	Amount             decimal.Decimal  `gorm:"column:amount;type:numeric(20,6)"`
	Currency           string           `gorm:"column:currency"`
	PaidAt             time.Time        `gorm:"column:paid_at;type:timestamptz"`
	Status             string           `gorm:"column:status"`
	VoidedAt           *time.Time       `gorm:"column:voided_at;type:timestamptz"`
	TransactionID      *string          `gorm:"column:transaction_id"`
	BillingPeriodStart *time.Time       `gorm:"column:billing_period_start;type:timestamptz"`
	BillingPeriodEnd   *time.Time       `gorm:"column:billing_period_end;type:timestamptz"`
	BaseAmount         *decimal.Decimal `gorm:"column:base_amount;type:numeric"`
	BaseCurrency       *string          `gorm:"column:base_currency"`
	ExchangeRate       *decimal.Decimal `gorm:"column:exchange_rate;type:numeric"`
	Notes              string           `gorm:"column:notes"`
	CreatedAt          time.Time        `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt          time.Time        `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the singular table name (migration 0007).
func (Payment) TableName() string { return "cadence_subscription_bill" }

// ChargeInput creates a charge (an actually-paid amount).
type ChargeInput struct {
	SubscriptionID     *string `json:"subscription_id"`
	Amount             string  `json:"amount"`
	Currency           string  `json:"currency"`
	PaidAt             string  `json:"paid_at"`
	TransactionID      *string `json:"transaction_id"`
	BillingPeriodStart *string `json:"billing_period_start"`
	BillingPeriodEnd   *string `json:"billing_period_end"`
	Notes              *string `json:"notes"`
	// ExchangeRate is the price of one unit of Currency in the
	// workspace base currency. Required when Currency differs from the
	// base currency (manual entry in v1 — plan §4.7); forbidden when
	// they match (the rate is 1 by definition).
	ExchangeRate *string `json:"exchange_rate"`
}

// RefundInput creates a refund against a confirmed charge.
type RefundInput struct {
	ParentPaymentID string  `json:"parent_payment_id"`
	Amount          string  `json:"amount"`
	PaidAt          string  `json:"paid_at"`
	TransactionID   *string `json:"transaction_id"`
	Notes           *string `json:"notes"`
}

// UpdateInput patches an existing payment. The linked subscription and
// record type are not part of this input and stay immutable; amount
// changes are validated against refunds.
type UpdateInput struct {
	Amount             *string `json:"amount"`
	PaidAt             *string `json:"paid_at"`
	Notes              *string `json:"notes"`
	TransactionID      *string `json:"transaction_id"`
	BillingPeriodStart *string `json:"billing_period_start"`
	BillingPeriodEnd   *string `json:"billing_period_end"`
}

// ListQuery filters the list endpoint.
type ListQuery struct {
	SubscriptionID *string
	RecordType     *string
	Page           int
	PageSize       int
}

func (q ListQuery) clamp() (limit, offset int32) {
	size := q.PageSize
	if size < 1 {
		size = 50
	}
	if size > 100 {
		size = 100
	}
	page := max(q.Page, 1)
	return int32(size), int32((page - 1) * size)
}

// ---------- service ----------

// SubscriptionReader is the slice of the subscription domain payment
// needs (defined here, the consumer — the concrete subscription
// service satisfies it implicitly).
type SubscriptionReader interface {
	// Get fetches one subscription within the workspace.
	Get(ctx context.Context, workspaceID, id uuid.UUID) (subscription.Subscription, error)
}

// WorkspaceReader is the slice of the workspace domain payment needs.
type WorkspaceReader interface {
	// GetByID fetches a workspace by ID.
	GetByID(ctx context.Context, id uuid.UUID) (workspace.Workspace, error)
}

// RatesReader is the slice of the currency domain payment needs: the
// rate a snapshot taken at "on" would freeze.
type RatesReader interface {
	LatestRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error)
	// RememberRate records an explicit rate for a date that has none, so a
	// backfilled history becomes reusable (insert-if-absent).
	RememberRate(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time, rate decimal.Decimal) error
}

// HistoricalRateFetcher looks up a rate on or before a payment date when
// the local dated history has no suitable row.
type HistoricalRateFetcher interface {
	EnsureHistoricalRate(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error)
}

// Service implements the payment business rules. Cross-domain readers
// are injected (never constructed here) so it shares the composition
// root's instances and stays testable against fakes.
type Service struct {
	db      *gorm.DB
	subs    SubscriptionReader
	ws      WorkspaceReader
	rates   RatesReader
	history HistoricalRateFetcher
}

// NewService builds the service.
func NewService(
	db *gorm.DB,
	subs SubscriptionReader,
	ws WorkspaceReader,
	rates RatesReader,
	history HistoricalRateFetcher,
) *Service {
	return &Service{db: db, subs: subs, ws: ws, rates: rates, history: history}
}

func field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
}

// chargeDraft is the validated charge in domain terms — it is turned
// into a Payment row in CreateCharge.
type chargeDraft struct {
	subscriptionID *uuid.UUID
	amount         decimal.Decimal
	currency       string
	paidAt         time.Time
	transactionID  *string
	periodStart    *time.Time
	periodEnd      *time.Time
	notes          string
	baseAmount     decimal.Decimal
	baseCurrency   string
	exchangeRate   decimal.Decimal
}

// parseCharge validates the input shared by CreateCharge.
func (s *Service) parseCharge(ctx context.Context, wsID uuid.UUID, in ChargeInput) (chargeDraft, error) {
	m, err := money.FromString(in.Amount, in.Currency)
	if err != nil {
		return chargeDraft{}, field("amount", "must be a decimal amount with an ISO 4217 currency")
	}
	if m.Amount.Sign() <= 0 {
		return chargeDraft{}, field("amount", "must be greater than zero")
	}
	paidAt, err := webutil.ParseDate(in.PaidAt)
	if err != nil {
		return chargeDraft{}, field("paid_at", "must be an ISO 8601 date")
	}

	var subscriptionID *uuid.UUID
	var linkedSubscription *subscription.Subscription
	if in.SubscriptionID != nil && *in.SubscriptionID != "" {
		sid, err := uuid.Parse(*in.SubscriptionID)
		if err != nil {
			return chargeDraft{}, field("subscription_id", "must be a UUID")
		}
		// The subscription must exist in THIS workspace.
		sub, err := s.subs.Get(ctx, wsID, sid)
		if err != nil {
			return chargeDraft{}, field("subscription_id", "references an unknown subscription in this workspace")
		}
		subscriptionID = &sid
		linkedSubscription = &sub
	}
	if linkedSubscription != nil && m.Currency != linkedSubscription.Currency {
		return chargeDraft{}, field("currency", "must match the linked subscription")
	}

	var periodStart, periodEnd *time.Time
	if in.BillingPeriodStart != nil && *in.BillingPeriodStart != "" {
		t, err := webutil.ParseDate(*in.BillingPeriodStart)
		if err != nil {
			return chargeDraft{}, field("billing_period_start", "must be an ISO 8601 date")
		}
		periodStart = &t
	}
	if in.BillingPeriodEnd != nil && *in.BillingPeriodEnd != "" {
		t, err := webutil.ParseDate(*in.BillingPeriodEnd)
		if err != nil {
			return chargeDraft{}, field("billing_period_end", "must be an ISO 8601 date")
		}
		periodEnd = &t
	}
	// A linked recurring subscription supplies its current period when the
	// caller did not choose one explicitly. Permanent subscriptions have no
	// period to inherit.
	if periodStart == nil && periodEnd == nil &&
		linkedSubscription != nil && !linkedSubscription.Permanent &&
		linkedSubscription.CurrentPeriodEnd != nil {
		start := linkedSubscription.CurrentPeriodStart
		end := *linkedSubscription.CurrentPeriodEnd
		periodStart = &start
		periodEnd = &end
	}
	if (periodStart == nil) != (periodEnd == nil) {
		return chargeDraft{}, field("billing_period_end",
			"billing_period_start and billing_period_end must be provided together")
	}
	if periodStart != nil && !periodEnd.After(*periodStart) {
		return chargeDraft{}, field("billing_period_end", "must be after billing_period_start")
	}

	// Exchange snapshot (v1.1): same currency -> rate 1; different
	// currency -> a positive manual rate is required.
	ws, err := s.ws.GetByID(ctx, wsID)
	if err != nil {
		return chargeDraft{}, webutil.MapDBError(err)
	}

	baseAmount := m.Amount
	baseCurrency := ws.BaseCurrency
	exchangeRate := decimal.NewFromInt(1)
	if m.Currency != ws.BaseCurrency {
		rate, err := resolveRate(ctx, s, wsID, ws.BaseCurrency, m.Currency, paidAt, in.ExchangeRate)
		if err != nil {
			return chargeDraft{}, err
		}
		baseAmount = m.Amount.Mul(rate)
		exchangeRate = rate
	}

	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}

	return chargeDraft{
		subscriptionID: subscriptionID,
		amount:         m.Amount,
		currency:       m.Currency,
		paidAt:         paidAt,
		transactionID:  in.TransactionID,
		periodStart:    periodStart,
		periodEnd:      periodEnd,
		notes:          notes,
		baseAmount:     baseAmount,
		baseCurrency:   baseCurrency,
		exchangeRate:   exchangeRate,
	}, nil
}

// resolveRate picks the exchange rate for a cross-currency charge:
// an explicit input rate wins; otherwise the newest recorded rate on or
// before the payment date is frozen as the snapshot (v1.1). With
// neither, the caller must record a rate first — never 0 or 1:1.
func resolveRate(
	ctx context.Context,
	s *Service,
	wsID uuid.UUID,
	base, quote string,
	paidAt time.Time,
	explicit *string,
) (decimal.Decimal, error) {
	if explicit != nil {
		rate, err := decimal.NewFromString(*explicit)
		if err != nil || rate.Sign() <= 0 {
			return decimal.Decimal{}, field("exchange_rate", "must be a positive decimal")
		}
		return rate, nil
	}
	if s.rates != nil {
		if rate, found, err := s.rates.LatestRateOnOrBefore(ctx, wsID, base, quote, paidAt); err != nil {
			return decimal.Decimal{}, fmt.Errorf("looking up exchange rate: %w", err)
		} else if found {
			return rate, nil
		}
	}
	if s.history != nil {
		rate, found, err := s.history.EnsureHistoricalRate(ctx, wsID, base, quote, paidAt)
		if err != nil {
			return decimal.Decimal{}, field("exchange_rate", fmt.Sprintf(
				"no rate recorded on or before %s and automatic history lookup failed: %v; record one manually",
				paidAt.UTC().Format(time.DateOnly), err))
		}
		if found {
			return rate, nil
		}
	}
	return decimal.Decimal{}, field("exchange_rate",
		fmt.Sprintf("required when currency %s differs from the workspace base %s (no rate recorded on or before the payment date — record one first)", quote, base))
}

// CreateCharge records an actually-paid amount.
func (s *Service) CreateCharge(ctx context.Context, wsID uuid.UUID, in ChargeInput) (Payment, error) {
	d, err := s.parseCharge(ctx, wsID, in)
	if err != nil {
		return Payment{}, err
	}
	p := Payment{
		ID:                 uuid.New(),
		WorkspaceID:        wsID,
		SubscriptionID:     d.subscriptionID,
		RecordType:         string(TypeCharge),
		Amount:             d.amount,
		Currency:           d.currency,
		PaidAt:             d.paidAt,
		TransactionID:      d.transactionID,
		BillingPeriodStart: d.periodStart,
		BillingPeriodEnd:   d.periodEnd,
		Status:             "confirmed",
		Notes:              d.notes,
		BaseAmount:         &d.baseAmount,
		BaseCurrency:       &d.baseCurrency,
		ExchangeRate:       &d.exchangeRate,
	}
	if err := s.db.WithContext(ctx).Create(&p).Error; err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	// Backfilling history: when the user typed the rate for a backdated
	// charge, remember it for that date so later lookups (and other charges
	// from the same period) find it. Best effort — the payment is already
	// recorded and its snapshot is authoritative.
	if d.currency != d.baseCurrency && s.rates != nil && in.ExchangeRate != nil {
		if err := s.rates.RememberRate(ctx, wsID, d.baseCurrency, d.currency, d.paidAt, d.exchangeRate); err != nil {
			slog.Warn("could not remember backfilled exchange rate",
				"workspace_id", wsID, "pair", d.baseCurrency+"/"+d.currency, "err", err)
		}
	}
	return p, nil
}

// CreateRefund records money returned for a confirmed charge. The
// refund inherits the charge's exchange snapshot so statistics stay
// consistent (v1.1).
//
// The refundable-balance check and the insert run inside one
// transaction with the parent charge row locked (FOR UPDATE): two
// concurrent refunds serialize on the lock, so the second one sees the
// first's effect and is rejected — the "refunds never exceed the
// charge" invariant cannot be raced past.
func (s *Service) CreateRefund(ctx context.Context, wsID uuid.UUID, in RefundInput) (Payment, error) {
	parentID, err := uuid.Parse(in.ParentPaymentID)
	if err != nil {
		return Payment{}, field("parent_payment_id", "must be a UUID")
	}

	paidAt, err := webutil.ParseDate(in.PaidAt)
	if err != nil {
		return Payment{}, field("paid_at", "must be an ISO 8601 date")
	}

	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}

	var created Payment
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var parent Payment
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND workspace_id = ? AND status <> 'voided'", parentID, wsID).
			First(&parent).Error
		if err != nil {
			// A missing or foreign parent reads as "not found" — no
			// existence leak across workspaces.
			return webutil.MapDBError(err)
		}
		if parent.RecordType != string(TypeCharge) {
			return field("parent_payment_id", "refunds must reference a charge, not another refund")
		}

		m, err := money.FromString(in.Amount, parent.Currency)
		if err != nil {
			return field("amount", "must be a decimal amount")
		}
		if m.Amount.Sign() <= 0 {
			return field("amount", "must be greater than zero")
		}

		// Remaining refundable amount (v1.1: never refund more than was
		// charged, net of confirmed refunds) — evaluated under the lock.
		var sum struct {
			Total decimal.Decimal `gorm:"column:total"`
		}
		err = tx.Table("cadence_subscription_bill").
			Select("COALESCE(SUM(amount), 0)::numeric AS total").
			Where(`parent_payment_id = ? AND workspace_id = ?
				AND status = 'confirmed' AND record_type = 'refund'`, parentID, wsID).
			Scan(&sum).Error
		if err != nil {
			return webutil.MapDBError(err)
		}
		if m.Amount.GreaterThan(parent.Amount.Sub(sum.Total)) {
			return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"amount", "exceeds the refundable remainder of the original charge"))
		}

		// The refund carries the parent's snapshot: same base currency
		// and rate; base_amount scaled by the refund amount. It also
		// inherits the subscription and payment method, so the UI and the
		// category breakdown attribute it to the same service.
		created = Payment{
			ID:                 uuid.New(),
			WorkspaceID:        wsID,
			SubscriptionID:     parent.SubscriptionID,
			RecordType:         string(TypeRefund),
			ParentPaymentID:    &parentID,
			Amount:             m.Amount,
			Currency:           parent.Currency,
			PaidAt:             paidAt,
			Status:             "confirmed",
			TransactionID:      in.TransactionID,
			Notes:              notes,
			BillingPeriodStart: parent.BillingPeriodStart,
			BillingPeriodEnd:   parent.BillingPeriodEnd,
		}
		if parent.BaseAmount != nil {
			rate := decimal.NewFromInt(1)
			if parent.ExchangeRate != nil && !parent.ExchangeRate.IsZero() {
				rate = *parent.ExchangeRate
			}
			base := m.Amount.Mul(rate)
			created.BaseAmount = &base
			created.BaseCurrency = parent.BaseCurrency
			created.ExchangeRate = &rate
		}

		if err := tx.Create(&created).Error; err != nil {
			return webutil.MapDBError(err)
		}
		return nil
	})
	if err != nil {
		return Payment{}, err
	}
	return created, nil
}

// Get fetches one non-voided payment.
func (s *Service) Get(ctx context.Context, wsID, id uuid.UUID) (Payment, error) {
	var p Payment
	err := s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ? AND status <> 'voided'", id, wsID).
		First(&p).Error
	if err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	return p, nil
}

// List returns a page of payments plus the total count.
func (s *Service) List(ctx context.Context, wsID uuid.UUID, q ListQuery) ([]Payment, int64, error) {
	var subscriptionID *uuid.UUID
	if q.SubscriptionID != nil && *q.SubscriptionID != "" {
		sid, err := uuid.Parse(*q.SubscriptionID)
		if err != nil {
			return nil, 0, field("subscription_id", "must be a UUID")
		}
		subscriptionID = &sid
	}
	var recordType *string
	if q.RecordType != nil && *q.RecordType != "" {
		switch *q.RecordType {
		case string(TypeCharge), string(TypeRefund):
			recordType = q.RecordType
		default:
			return nil, 0, field("record_type", "must be charge or refund")
		}
	}

	filter := func() *gorm.DB {
		tx := s.db.WithContext(ctx).
			Model(&Payment{}).
			Where("workspace_id = ? AND status <> 'voided'", wsID)
		if subscriptionID != nil {
			tx = tx.Where("subscription_id = ?", *subscriptionID)
		}
		if recordType != nil {
			tx = tx.Where("record_type = ?", *recordType)
		}
		return tx
	}

	limit, offset := q.clamp()
	var out []Payment
	if err := filter().
		Order("paid_at DESC, created_at DESC").
		Limit(int(limit)).
		Offset(int(offset)).
		Find(&out).Error; err != nil {
		return nil, 0, webutil.MapDBError(err)
	}

	var total int64
	if err := filter().Count(&total).Error; err != nil {
		return nil, 0, webutil.MapDBError(err)
	}
	return out, total, nil
}

// Update patches editable payment fields. The linked subscription and
// record type are immutable. Financial edits are guarded:
//   - a refund keeps the currency/exchange snapshot of its parent charge;
//   - a refund amount cannot exceed the parent's remaining refundable balance;
//   - a charge with confirmed refunds cannot change its amount.
func (s *Service) Update(ctx context.Context, wsID, id uuid.UUID, in UpdateInput) (Payment, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing Payment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND workspace_id = ? AND status = 'confirmed'", id, wsID).
			First(&existing).Error; err != nil {
			return webutil.MapDBError(err)
		}

		notes := existing.Notes
		if in.Notes != nil {
			notes = *in.Notes
		}
		transactionID := existing.TransactionID
		if in.TransactionID != nil {
			transactionID = in.TransactionID
		}
		paidAt := existing.PaidAt
		if in.PaidAt != nil {
			t, err := webutil.ParseDate(*in.PaidAt)
			if err != nil {
				return field("paid_at", "must be an ISO 8601 date")
			}
			paidAt = t
		}
		periodStart, periodEnd := existing.BillingPeriodStart, existing.BillingPeriodEnd
		if in.BillingPeriodStart != nil {
			if strings.TrimSpace(*in.BillingPeriodStart) == "" {
				periodStart = nil
			} else {
				t, err := webutil.ParseDate(*in.BillingPeriodStart)
				if err != nil {
					return field("billing_period_start", "must be an ISO 8601 date")
				}
				periodStart = &t
			}
		}
		if in.BillingPeriodEnd != nil {
			if strings.TrimSpace(*in.BillingPeriodEnd) == "" {
				periodEnd = nil
			} else {
				t, err := webutil.ParseDate(*in.BillingPeriodEnd)
				if err != nil {
					return field("billing_period_end", "must be an ISO 8601 date")
				}
				periodEnd = &t
			}
		}
		if (periodStart == nil) != (periodEnd == nil) {
			return field("billing_period_end",
				"billing_period_start and billing_period_end must be provided together")
		}
		if periodStart != nil && !periodEnd.After(*periodStart) {
			return field("billing_period_end", "must be after billing_period_start")
		}

		amount := existing.Amount
		currency := existing.Currency
		baseAmount := existing.BaseAmount
		baseCurrency := existing.BaseCurrency
		exchangeRate := existing.ExchangeRate

		if existing.RecordType == string(TypeRefund) {
			if in.Amount != nil {
				m, err := money.FromString(*in.Amount, existing.Currency)
				if err != nil {
					return field("amount", "must be a decimal amount with an ISO 4217 currency")
				}
				if m.Amount.Sign() <= 0 {
					return field("amount", "must be greater than zero")
				}
				if !m.Amount.Equal(existing.Amount) {
					if existing.ParentPaymentID == nil {
						return field("amount", "refund has no parent charge")
					}
					var parent Payment
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Where("id = ? AND workspace_id = ?", *existing.ParentPaymentID, wsID).
						First(&parent).Error; err != nil {
						return webutil.MapDBError(err)
					}
					var otherRefunds decimal.Decimal
					if err := tx.Table("cadence_subscription_bill").
						Select("COALESCE(SUM(amount), 0)::numeric").
						Where("workspace_id = ? AND parent_payment_id = ? AND status = 'confirmed' AND id <> ?",
							wsID, *existing.ParentPaymentID, existing.ID).
						Scan(&otherRefunds).Error; err != nil {
						return webutil.MapDBError(err)
					}
					if otherRefunds.Add(m.Amount).GreaterThan(parent.Amount) {
						return field("amount", "exceeds the refundable remainder of the original charge")
					}
					amount = m.Amount
					if existing.ExchangeRate != nil {
						base := m.Amount.Mul(*existing.ExchangeRate)
						baseAmount = &base
					} else if existing.BaseAmount != nil && existing.Amount.Sign() > 0 {
						base := m.Amount.Mul(*existing.BaseAmount).Div(existing.Amount)
						baseAmount = &base
					}
				}
			}
		} else {
			amountStr := existing.Amount.String()
			if in.Amount != nil {
				amountStr = *in.Amount
			}
			m, err := money.FromString(amountStr, existing.Currency)
			if err != nil || !money.Known(m.Currency) {
				return field("amount", "must be a decimal amount with an ISO 4217 currency")
			}
			if m.Amount.Sign() <= 0 {
				return field("amount", "must be greater than zero")
			}

			ws, err := s.ws.GetByID(ctx, wsID)
			if err != nil {
				return webutil.MapDBError(err)
			}
			base := ws.BaseCurrency

			var newRate decimal.Decimal
			rateKnown := false
			if existing.Currency == base {
				newRate = decimal.NewFromInt(1)
				rateKnown = true
			} else if existing.ExchangeRate != nil &&
				existing.BaseCurrency != nil &&
				*existing.BaseCurrency == base {
				newRate = *existing.ExchangeRate
				rateKnown = true
			}

			amountChanged := !m.Amount.Equal(existing.Amount)
			financialChanged := amountChanged
			if financialChanged {
				var refundCount int64
				if err := tx.Table("cadence_subscription_bill").
					Where("workspace_id = ? AND parent_payment_id = ? AND status = 'confirmed'",
						wsID, existing.ID).
					Count(&refundCount).Error; err != nil {
					return webutil.MapDBError(err)
				}
				if refundCount > 0 {
					if amountChanged {
						return field("amount", "cannot change after confirmed refunds exist")
					}
				}
				if !rateKnown {
					rate, err := resolveRate(ctx, s, wsID, base, existing.Currency, paidAt, nil)
					if err != nil {
						return err
					}
					newRate = rate
				}
				value := m.Amount.Mul(newRate)
				baseAmount = &value
				baseCurrency = &base
				rate := newRate
				exchangeRate = &rate
			}

			amount = m.Amount
		}

		if err := tx.Model(&Payment{}).
			Where("id = ? AND workspace_id = ? AND status = 'confirmed'", id, wsID).
			Updates(map[string]any{
				"amount":               amount,
				"currency":             currency,
				"exchange_rate":        exchangeRate,
				"base_amount":          baseAmount,
				"base_currency":        baseCurrency,
				"paid_at":              paidAt,
				"transaction_id":       transactionID,
				"billing_period_start": periodStart,
				"billing_period_end":   periodEnd,
				"notes":                notes,
				"updated_at":           time.Now().UTC(),
			}).Error; err != nil {
			return webutil.MapDBError(err)
		}
		return nil
	})
	if err != nil {
		return Payment{}, err
	}
	return s.Get(ctx, wsID, id)
}

// Void soft-deletes a payment. A charge with confirmed refunds must
// have those refunds voided first (v1.1: no dangling refunds). The
// dependency count and the void run in one transaction with the row
// locked, so a refund racing the void cannot leave a confirmed refund
// pointing at a voided charge.
func (s *Service) Void(ctx context.Context, wsID, id uuid.UUID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing Payment
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND workspace_id = ? AND status <> 'voided'", id, wsID).
			First(&existing).Error
		if err != nil {
			return webutil.MapDBError(err)
		}
		if existing.RecordType == string(TypeCharge) {
			var n int64
			if err := tx.Table("cadence_subscription_bill").
				Where("parent_payment_id = ? AND workspace_id = ? AND status = 'confirmed'", id, wsID).
				Count(&n).Error; err != nil {
				return webutil.MapDBError(err)
			}
			if n > 0 {
				return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
					"status", "void the confirmed refunds of this charge first"))
			}
		}

		now := time.Now().UTC()
		res := tx.Model(&Payment{}).
			Where("id = ? AND workspace_id = ? AND status = 'confirmed'", id, wsID).
			Updates(map[string]any{
				"status":     "voided",
				"voided_at":  now,
				"updated_at": now,
			})
		if res.Error != nil {
			if errors.Is(res.Error, gorm.ErrForeignKeyViolated) {
				return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
					"status", "another record still references this payment"))
			}
			return webutil.MapDBError(res.Error)
		}
		if res.RowsAffected == 0 {
			return pkgerrors.ErrNotFound
		}
		return nil
	})
}
