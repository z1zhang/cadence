// Package payment implements actual payment records (plan §4.4 + v1.1):
// charges and refunds with an immutable financial core. amount,
// currency, paid_at and the exchange snapshot are write-once;
// corrections void the record and create a new one.
package payment

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/subscription"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
)

// RecordType distinguishes charges from refunds.
type RecordType string

const (
	TypeCharge RecordType = "charge"
	TypeRefund RecordType = "refund"
)

// Payment is one real-world money movement.
type Payment struct {
	ID                 uuid.UUID
	WorkspaceID        uuid.UUID
	SubscriptionID     *uuid.UUID
	RecordType         string
	ParentPaymentID    *uuid.UUID
	Amount             decimal.Decimal
	Currency           string
	PaidAt             time.Time
	PaymentMethodID    *uuid.UUID
	TransactionID      *string
	BillingPeriodStart *time.Time
	BillingPeriodEnd   *time.Time
	Status             string
	Notes              string
	BaseAmount         *decimal.Decimal
	BaseCurrency       *string
	ExchangeRate       *decimal.Decimal
	VoidedAt           *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ChargeInput creates a charge (an actually-paid amount).
type ChargeInput struct {
	SubscriptionID     *string `json:"subscription_id"`
	Amount             string  `json:"amount"`
	Currency           string  `json:"currency"`
	PaidAt             string  `json:"paid_at"`
	PaymentMethodID    *string `json:"payment_method_id"`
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
	Notes           *string `json:"notes"`
}

// MetadataInput patches ONLY non-financial fields (v1.1: the financial
// core is immutable; fix mistakes by voiding and recreating).
type MetadataInput struct {
	Notes              *string `json:"notes"`
	TransactionID      *string `json:"transaction_id"`
	PaymentMethodID    *string `json:"payment_method_id"`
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
	page := q.Page
	if page < 1 {
		page = 1
	}
	return int32(size), int32((page - 1) * size)
}

// ---------- service ----------

// Service implements the payment business rules.
type Service struct {
	pool *pgxpool.Pool
	subs *subscription.Service
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		pool: pool,
		subs: subscription.NewService(subscription.NewRepository(pool)),
	}
}

func field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
}

func parseDate(raw string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("unparseable date %q", raw)
}

func mapDBError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return pkgerrors.ErrNotFound
	}
	return err
}

func fromGenerated(g generated.PaymentRecord) (Payment, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return Payment{}, err
	}
	wsID, err := database.UUIDFromPg(g.WorkspaceID)
	if err != nil {
		return Payment{}, err
	}
	p := Payment{
		ID:            id,
		WorkspaceID:   wsID,
		RecordType:    g.RecordType,
		Amount:        g.Amount,
		Currency:      g.Currency,
		PaidAt:        g.PaidAt.Time,
		TransactionID: g.TransactionID,
		Status:        g.Status,
		Notes:         g.Notes,
		CreatedAt:     g.CreatedAt.Time,
		UpdatedAt:     g.UpdatedAt.Time,
	}
	if g.SubscriptionID.Valid {
		sid, err := database.UUIDFromPg(g.SubscriptionID)
		if err != nil {
			return Payment{}, err
		}
		p.SubscriptionID = &sid
	}
	if g.ParentPaymentID.Valid {
		pid, err := database.UUIDFromPg(g.ParentPaymentID)
		if err != nil {
			return Payment{}, err
		}
		p.ParentPaymentID = &pid
	}
	if g.PaymentMethodID.Valid {
		mid, err := database.UUIDFromPg(g.PaymentMethodID)
		if err != nil {
			return Payment{}, err
		}
		p.PaymentMethodID = &mid
	}
	if g.BillingPeriodStart.Valid {
		p.BillingPeriodStart = &g.BillingPeriodStart.Time
	}
	if g.BillingPeriodEnd.Valid {
		p.BillingPeriodEnd = &g.BillingPeriodEnd.Time
	}
	if g.BaseAmount.Valid {
		ba := decNum(g.BaseAmount)
		p.BaseAmount = &ba
	}
	if g.BaseCurrency != nil {
		p.BaseCurrency = g.BaseCurrency
	}
	if g.ExchangeRate.Valid {
		r := decNum(g.ExchangeRate)
		p.ExchangeRate = &r
	}
	if g.VoidedAt.Valid {
		p.VoidedAt = &g.VoidedAt.Time
	}
	return p, nil
}

// parseCharge validates the input shared by CreateCharge.
func (s *Service) parseCharge(ctx context.Context, wsID uuid.UUID, in ChargeInput) (generated.CreatePaymentParams, error) {
	m, err := money.FromString(in.Amount, in.Currency)
	if err != nil {
		return generated.CreatePaymentParams{}, field("amount", "must be a decimal amount with an ISO 4217 currency")
	}
	if m.Amount.Sign() <= 0 {
		return generated.CreatePaymentParams{}, field("amount", "must be greater than zero")
	}
	paidAt, err := parseDate(in.PaidAt)
	if err != nil {
		return generated.CreatePaymentParams{}, field("paid_at", "must be an ISO 8601 date")
	}

	var subscriptionID pgtype.UUID
	if in.SubscriptionID != nil && *in.SubscriptionID != "" {
		sid, err := uuid.Parse(*in.SubscriptionID)
		if err != nil {
			return generated.CreatePaymentParams{}, field("subscription_id", "must be a UUID")
		}
		// The subscription must exist in THIS workspace.
		if _, err := s.subs.Get(ctx, wsID, sid); err != nil {
			return generated.CreatePaymentParams{}, field("subscription_id", "references an unknown subscription in this workspace")
		}
		subscriptionID = database.PgUUID(sid)
	}

	var paymentMethodID pgtype.UUID
	if in.PaymentMethodID != nil && *in.PaymentMethodID != "" {
		mid, err := uuid.Parse(*in.PaymentMethodID)
		if err != nil {
			return generated.CreatePaymentParams{}, field("payment_method_id", "must be a UUID")
		}
		row, err := generated.New(s.pool).GetPaymentMethod(ctx, generated.GetPaymentMethodParams{
			ID:          database.PgUUID(mid),
			WorkspaceID: database.PgUUID(wsID),
		})
		if err != nil {
			return generated.CreatePaymentParams{}, field("payment_method_id", "references an unknown payment method in this workspace")
		}
		paymentMethodID = row.ID
	}

	var periodStart, periodEnd pgtype.Timestamptz
	if in.BillingPeriodStart != nil && *in.BillingPeriodStart != "" {
		t, err := parseDate(*in.BillingPeriodStart)
		if err != nil {
			return generated.CreatePaymentParams{}, field("billing_period_start", "must be an ISO 8601 date")
		}
		periodStart = pgtype.Timestamptz{Time: t, Valid: true}
	}
	if in.BillingPeriodEnd != nil && *in.BillingPeriodEnd != "" {
		t, err := parseDate(*in.BillingPeriodEnd)
		if err != nil {
			return generated.CreatePaymentParams{}, field("billing_period_end", "must be an ISO 8601 date")
		}
		periodEnd = pgtype.Timestamptz{Time: t, Valid: true}
	}

	// Exchange snapshot (v1.1): same currency -> rate 1; different
	// currency -> a positive manual rate is required.
	var baseAmount pgtype.Numeric
	var baseCurrency *string
	var exchangeRate pgtype.Numeric

	ws, err := workspace.NewRepository(s.pool).GetByID(ctx, wsID)
	if err != nil {
		return generated.CreatePaymentParams{}, mapDBError(err)
	}

	if m.Currency == ws.BaseCurrency {
		baseAmount = pgNum(m.Amount)
		baseCurrency = &ws.BaseCurrency
		exchangeRate = pgNum(decimal.NewFromInt(1))
	} else {
		if in.ExchangeRate == nil {
			return generated.CreatePaymentParams{}, field("exchange_rate",
				fmt.Sprintf("required when currency %s differs from the workspace base %s (manual rate in v1)", m.Currency, ws.BaseCurrency))
		}
		rate, err := decimal.NewFromString(*in.ExchangeRate)
		if err != nil || rate.Sign() <= 0 {
			return generated.CreatePaymentParams{}, field("exchange_rate", "must be a positive decimal")
		}
		baseAmount = pgNum(m.Amount.Mul(rate))
		baseCurrency = &ws.BaseCurrency
		exchangeRate = pgNum(rate)
	}

	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}

	return generated.CreatePaymentParams{
		WorkspaceID:        database.PgUUID(wsID),
		SubscriptionID:     subscriptionID,
		RecordType:         string(TypeCharge),
		Amount:             m.Amount,
		Currency:           m.Currency,
		PaidAt:             pgtype.Timestamptz{Time: paidAt, Valid: true},
		PaymentMethodID:    paymentMethodID,
		TransactionID:      in.TransactionID,
		BillingPeriodStart: periodStart,
		BillingPeriodEnd:   periodEnd,
		Status:             "confirmed",
		Notes:              notes,
		BaseAmount:         baseAmount,
		BaseCurrency:       baseCurrency,
		ExchangeRate:       exchangeRate,
	}, nil
}

// CreateCharge records an actually-paid amount.
func (s *Service) CreateCharge(ctx context.Context, wsID uuid.UUID, in ChargeInput) (Payment, error) {
	params, err := s.parseCharge(ctx, wsID, in)
	if err != nil {
		return Payment{}, err
	}
	row, err := generated.New(s.pool).CreatePayment(ctx, params)
	if err != nil {
		return Payment{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// CreateRefund records money returned for a confirmed charge. The
// refund inherits the charge's exchange snapshot so statistics stay
// consistent (v1.1).
func (s *Service) CreateRefund(ctx context.Context, wsID uuid.UUID, in RefundInput) (Payment, error) {
	parentID, err := uuid.Parse(in.ParentPaymentID)
	if err != nil {
		return Payment{}, field("parent_payment_id", "must be a UUID")
	}
	parent, err := generated.New(s.pool).GetPayment(ctx, generated.GetPaymentParams{
		ID:          database.PgUUID(parentID),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		// A missing or foreign parent reads as "not found" — no
		// existence leak across workspaces.
		return Payment{}, mapDBError(err)
	}
	if parent.RecordType != string(TypeCharge) {
		return Payment{}, field("parent_payment_id", "refunds must reference a charge, not another refund")
	}

	m, err := money.FromString(in.Amount, parent.Currency)
	if err != nil {
		return Payment{}, field("amount", "must be a decimal amount")
	}
	if m.Amount.Sign() <= 0 {
		return Payment{}, field("amount", "must be greater than zero")
	}

	// Remaining refundable amount (v1.1: never refund more than was
	// charged, net of confirmed refunds).
	refunded, err := generated.New(s.pool).SumConfirmedRefundsForParent(ctx, generated.SumConfirmedRefundsForParentParams{
		ParentPaymentID: database.PgUUID(parentID),
		WorkspaceID:     database.PgUUID(wsID),
	})
	if err != nil {
		return Payment{}, mapDBError(err)
	}
	if m.Amount.GreaterThan(parent.Amount.Sub(refunded)) {
		return Payment{}, pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
			"amount", "exceeds the refundable remainder of the original charge"))
	}

	paidAt, err := parseDate(in.PaidAt)
	if err != nil {
		return Payment{}, field("paid_at", "must be an ISO 8601 date")
	}

	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}

	// The refund carries the parent's snapshot: same base currency and
	// rate; base_amount scaled by the refund amount.
	params := generated.CreatePaymentParams{
		WorkspaceID:     database.PgUUID(wsID),
		RecordType:      string(TypeRefund),
		ParentPaymentID: database.PgUUID(parentID),
		Amount:          m.Amount,
		Currency:        parent.Currency,
		PaidAt:          pgtype.Timestamptz{Time: paidAt, Valid: true},
		Status:          "confirmed",
		Notes:           notes,
	}
	if parent.BaseAmount.Valid {
		rate := decimal.NewFromInt(1)
		if parent.ExchangeRate.Valid && !decNum(parent.ExchangeRate).IsZero() {
			rate = decNum(parent.ExchangeRate)
		}
		params.BaseAmount = pgNum(m.Amount.Mul(rate))
		params.BaseCurrency = parent.BaseCurrency
		params.ExchangeRate = pgNum(rate)
	}

	row, err := generated.New(s.pool).CreatePayment(ctx, params)
	if err != nil {
		return Payment{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// Get fetches one non-voided payment.
func (s *Service) Get(ctx context.Context, wsID, id uuid.UUID) (Payment, error) {
	row, err := generated.New(s.pool).GetPayment(ctx, generated.GetPaymentParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		return Payment{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// List returns a page of payments plus the total count.
func (s *Service) List(ctx context.Context, wsID uuid.UUID, q ListQuery) ([]Payment, int64, error) {
	var subscriptionID pgtype.UUID
	if q.SubscriptionID != nil && *q.SubscriptionID != "" {
		sid, err := uuid.Parse(*q.SubscriptionID)
		if err != nil {
			return nil, 0, field("subscription_id", "must be a UUID")
		}
		subscriptionID = database.PgUUID(sid)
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

	limit, offset := q.clamp()
	rows, err := generated.New(s.pool).ListPayments(ctx, generated.ListPaymentsParams{
		WorkspaceID:    database.PgUUID(wsID),
		SubscriptionID: subscriptionID,
		RecordType:     recordType,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, 0, mapDBError(err)
	}
	out := make([]Payment, 0, len(rows))
	for i := range rows {
		p, err := fromGenerated(rows[i])
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	total, err := generated.New(s.pool).CountPayments(ctx, generated.CountPaymentsParams{
		WorkspaceID:    database.PgUUID(wsID),
		SubscriptionID: subscriptionID,
		RecordType:     recordType,
	})
	if err != nil {
		return nil, 0, mapDBError(err)
	}
	return out, total, nil
}

// UpdateMetadata patches only non-financial fields.
func (s *Service) UpdateMetadata(ctx context.Context, wsID, id uuid.UUID, in MetadataInput) (Payment, error) {
	existing, err := s.Get(ctx, wsID, id)
	if err != nil {
		return Payment{}, err
	}

	notes := existing.Notes
	if in.Notes != nil {
		notes = *in.Notes
	}
	transactionID := existing.TransactionID
	if in.TransactionID != nil {
		transactionID = in.TransactionID
	}
	paymentMethodID := existing.PaymentMethodID
	if in.PaymentMethodID != nil {
		if *in.PaymentMethodID == "" {
			paymentMethodID = nil
		} else {
			mid, err := uuid.Parse(*in.PaymentMethodID)
			if err != nil {
				return Payment{}, field("payment_method_id", "must be a UUID or empty")
			}
			if _, err := generated.New(s.pool).GetPaymentMethod(ctx, generated.GetPaymentMethodParams{
				ID:          database.PgUUID(mid),
				WorkspaceID: database.PgUUID(wsID),
			}); err != nil {
				return Payment{}, field("payment_method_id", "references an unknown payment method in this workspace")
			}
			paymentMethodID = &mid
		}
	}
	periodStart, periodEnd := existing.BillingPeriodStart, existing.BillingPeriodEnd
	if in.BillingPeriodStart != nil && *in.BillingPeriodStart != "" {
		t, err := parseDate(*in.BillingPeriodStart)
		if err != nil {
			return Payment{}, field("billing_period_start", "must be an ISO 8601 date")
		}
		periodStart = &t
	}
	if in.BillingPeriodEnd != nil && *in.BillingPeriodEnd != "" {
		t, err := parseDate(*in.BillingPeriodEnd)
		if err != nil {
			return Payment{}, field("billing_period_end", "must be an ISO 8601 date")
		}
		periodEnd = &t
	}

	if err := generated.New(s.pool).UpdatePaymentMetadata(ctx, generated.UpdatePaymentMetadataParams{
		Notes:              notes,
		TransactionID:      transactionID,
		PaymentMethodID:    uuidToPg(paymentMethodID),
		BillingPeriodStart: timeToPg(periodStart),
		BillingPeriodEnd:   timeToPg(periodEnd),
		ID:                 database.PgUUID(id),
		WorkspaceID:        database.PgUUID(wsID),
	}); err != nil {
		return Payment{}, mapDBError(err)
	}
	return s.Get(ctx, wsID, id)
}

// Void soft-deletes a payment. A charge with confirmed refunds must
// have those refunds voided first (v1.1: no dangling refunds).
func (s *Service) Void(ctx context.Context, wsID, id uuid.UUID) error {
	existing, err := s.Get(ctx, wsID, id)
	if err != nil {
		return err
	}
	if existing.RecordType == string(TypeCharge) {
		n, err := generated.New(s.pool).CountConfirmedRefundsForParent(ctx, generated.CountConfirmedRefundsForParentParams{
			ParentPaymentID: database.PgUUID(id),
			WorkspaceID:     database.PgUUID(wsID),
		})
		if err != nil {
			return mapDBError(err)
		}
		if n > 0 {
			return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"status", "void the confirmed refunds of this charge first"))
		}
	}
	rows, err := generated.New(s.pool).VoidPayment(ctx, generated.VoidPaymentParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"status", "another record still references this payment"))
		}
		return mapDBError(err)
	}
	if rows == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// ---------- pgtype helpers ----------

// pgNum converts a decimal into its pgtype representation
// (value = Int * 10^Exp — the same convention shopspring uses).
func pgNum(d decimal.Decimal) pgtype.Numeric {
	return pgtype.Numeric{Int: d.Coefficient(), Exp: d.Exponent(), Valid: true}
}

// DecNum converts a pgtype numeric back into a decimal (exported for
// adjacent domains that read NUMERIC columns).
func DecNum(n pgtype.Numeric) decimal.Decimal {
	return decNum(n)
}

// decNum converts a pgtype numeric back into a decimal.
func decNum(n pgtype.Numeric) decimal.Decimal {
	if !n.Valid || n.Int == nil {
		return decimal.Zero
	}
	return decimal.NewFromBigInt(new(big.Int).Set(n.Int), n.Exp)
}

func uuidToPg(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return database.PgUUID(*id)
}

func timeToPg(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
