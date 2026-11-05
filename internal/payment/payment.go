// Package payment implements actual payment records (plan §4.4 + v1.1):
// charges and refunds with an immutable financial core. amount,
// currency, paid_at and the exchange snapshot are write-once;
// corrections void the record and create a new one.
package payment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/webutil"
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
}

// Service implements the payment business rules. Cross-domain readers
// are injected (never constructed here) so it shares the composition
// root's instances and stays testable against fakes.
type Service struct {
	pool  *pgxpool.Pool
	subs  SubscriptionReader
	ws    WorkspaceReader
	rates RatesReader
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool, subs SubscriptionReader, ws WorkspaceReader, rates RatesReader) *Service {
	return &Service{pool: pool, subs: subs, ws: ws, rates: rates}
}

func field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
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
		ba := database.PgNumToDec(g.BaseAmount)
		p.BaseAmount = &ba
	}
	if g.BaseCurrency != nil {
		p.BaseCurrency = g.BaseCurrency
	}
	if g.ExchangeRate.Valid {
		r := database.PgNumToDec(g.ExchangeRate)
		p.ExchangeRate = &r
	}
	if g.VoidedAt.Valid {
		p.VoidedAt = &g.VoidedAt.Time
	}
	return p, nil
}

// chargeDraft is the validated charge in domain terms — the repository
// translation into sqlc params happens in CreateCharge.
type chargeDraft struct {
	subscriptionID  *uuid.UUID
	paymentMethodID *uuid.UUID
	amount          decimal.Decimal
	currency        string
	paidAt          time.Time
	transactionID   *string
	periodStart     *time.Time
	periodEnd       *time.Time
	notes           string
	baseAmount      decimal.Decimal
	baseCurrency    string
	exchangeRate    decimal.Decimal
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
	if in.SubscriptionID != nil && *in.SubscriptionID != "" {
		sid, err := uuid.Parse(*in.SubscriptionID)
		if err != nil {
			return chargeDraft{}, field("subscription_id", "must be a UUID")
		}
		// The subscription must exist in THIS workspace.
		if _, err := s.subs.Get(ctx, wsID, sid); err != nil {
			return chargeDraft{}, field("subscription_id", "references an unknown subscription in this workspace")
		}
		subscriptionID = &sid
	}

	var paymentMethodID *uuid.UUID
	if in.PaymentMethodID != nil && *in.PaymentMethodID != "" {
		mid, err := uuid.Parse(*in.PaymentMethodID)
		if err != nil {
			return chargeDraft{}, field("payment_method_id", "must be a UUID")
		}
		if _, err := generated.New(s.pool).GetPaymentMethod(ctx, generated.GetPaymentMethodParams{
			ID:          database.PgUUID(mid),
			WorkspaceID: database.PgUUID(wsID),
		}); err != nil {
			return chargeDraft{}, field("payment_method_id", "references an unknown payment method in this workspace")
		}
		paymentMethodID = &mid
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
		subscriptionID:  subscriptionID,
		paymentMethodID: paymentMethodID,
		amount:          m.Amount,
		currency:        m.Currency,
		paidAt:          paidAt,
		transactionID:   in.TransactionID,
		periodStart:     periodStart,
		periodEnd:       periodEnd,
		notes:           notes,
		baseAmount:      baseAmount,
		baseCurrency:    baseCurrency,
		exchangeRate:    exchangeRate,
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
	return decimal.Decimal{}, field("exchange_rate",
		fmt.Sprintf("required when currency %s differs from the workspace base %s (no rate recorded on or before the payment date — record one first)", quote, base))
}

// CreateCharge records an actually-paid amount.
func (s *Service) CreateCharge(ctx context.Context, wsID uuid.UUID, in ChargeInput) (Payment, error) {
	d, err := s.parseCharge(ctx, wsID, in)
	if err != nil {
		return Payment{}, err
	}
	row, err := generated.New(s.pool).CreatePayment(ctx, generated.CreatePaymentParams{
		WorkspaceID:        database.PgUUID(wsID),
		SubscriptionID:     database.UUIDToPgPtr(d.subscriptionID),
		RecordType:         string(TypeCharge),
		Amount:             d.amount,
		Currency:           d.currency,
		PaidAt:             pgtype.Timestamptz{Time: d.paidAt, Valid: true},
		PaymentMethodID:    database.UUIDToPgPtr(d.paymentMethodID),
		TransactionID:      d.transactionID,
		BillingPeriodStart: database.TimeToPgPtr(d.periodStart),
		BillingPeriodEnd:   database.TimeToPgPtr(d.periodEnd),
		Status:             "confirmed",
		Notes:              d.notes,
		BaseAmount:         database.NumToPg(d.baseAmount),
		BaseCurrency:       &d.baseCurrency,
		ExchangeRate:       database.NumToPg(d.exchangeRate),
	})
	if err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	return fromGenerated(row)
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

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Payment{}, fmt.Errorf("begin refund tx: %w", err)
	}
	defer rollback(ctx, tx)
	q := generated.New(tx)

	parent, err := q.GetPaymentForUpdate(ctx, generated.GetPaymentForUpdateParams{
		ID:          database.PgUUID(parentID),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		// A missing or foreign parent reads as "not found" — no
		// existence leak across workspaces.
		return Payment{}, webutil.MapDBError(err)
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
	// charged, net of confirmed refunds) — evaluated under the lock.
	refunded, err := q.SumConfirmedRefundsForParent(ctx, generated.SumConfirmedRefundsForParentParams{
		ParentPaymentID: database.PgUUID(parentID),
		WorkspaceID:     database.PgUUID(wsID),
	})
	if err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	if m.Amount.GreaterThan(parent.Amount.Sub(refunded)) {
		return Payment{}, pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
			"amount", "exceeds the refundable remainder of the original charge"))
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
		if parent.ExchangeRate.Valid && !database.PgNumToDec(parent.ExchangeRate).IsZero() {
			rate = database.PgNumToDec(parent.ExchangeRate)
		}
		params.BaseAmount = database.NumToPg(m.Amount.Mul(rate))
		params.BaseCurrency = parent.BaseCurrency
		params.ExchangeRate = database.NumToPg(rate)
	}

	row, err := q.CreatePayment(ctx, params)
	if err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, fmt.Errorf("commit refund tx: %w", err)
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
		return Payment{}, webutil.MapDBError(err)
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
		return nil, 0, webutil.MapDBError(err)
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
		return nil, 0, webutil.MapDBError(err)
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
		t, err := webutil.ParseDate(*in.BillingPeriodStart)
		if err != nil {
			return Payment{}, field("billing_period_start", "must be an ISO 8601 date")
		}
		periodStart = &t
	}
	if in.BillingPeriodEnd != nil && *in.BillingPeriodEnd != "" {
		t, err := webutil.ParseDate(*in.BillingPeriodEnd)
		if err != nil {
			return Payment{}, field("billing_period_end", "must be an ISO 8601 date")
		}
		periodEnd = &t
	}

	if err := generated.New(s.pool).UpdatePaymentMetadata(ctx, generated.UpdatePaymentMetadataParams{
		Notes:              notes,
		TransactionID:      transactionID,
		PaymentMethodID:    database.UUIDToPgPtr(paymentMethodID),
		BillingPeriodStart: database.TimeToPgPtr(periodStart),
		BillingPeriodEnd:   database.TimeToPgPtr(periodEnd),
		ID:                 database.PgUUID(id),
		WorkspaceID:        database.PgUUID(wsID),
	}); err != nil {
		return Payment{}, webutil.MapDBError(err)
	}
	return s.Get(ctx, wsID, id)
}

// Void soft-deletes a payment. A charge with confirmed refunds must
// have those refunds voided first (v1.1: no dangling refunds). The
// dependency count and the void run in one transaction with the row
// locked, so a refund racing the void cannot leave a confirmed refund
// pointing at a voided charge.
func (s *Service) Void(ctx context.Context, wsID, id uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin void tx: %w", err)
	}
	defer rollback(ctx, tx)
	q := generated.New(tx)

	existing, err := q.GetPaymentForUpdate(ctx, generated.GetPaymentForUpdateParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		return webutil.MapDBError(err)
	}
	if existing.RecordType == string(TypeCharge) {
		n, err := q.CountConfirmedRefundsForParent(ctx, generated.CountConfirmedRefundsForParentParams{
			ParentPaymentID: database.PgUUID(id),
			WorkspaceID:     database.PgUUID(wsID),
		})
		if err != nil {
			return webutil.MapDBError(err)
		}
		if n > 0 {
			return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"status", "void the confirmed refunds of this charge first"))
		}
	}
	rows, err := q.VoidPayment(ctx, generated.VoidPaymentParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return pkgerrors.ErrConflict.WithDetails(pkgerrors.Field(
				"status", "another record still references this payment"))
		}
		return webutil.MapDBError(err)
	}
	if rows == 0 {
		return pkgerrors.ErrNotFound
	}
	return tx.Commit(ctx)
}

// rollback aborts a transaction; after a successful commit it is a
// no-op and errors are not actionable.
func rollback(ctx context.Context, tx pgx.Tx) {
	_ = tx.Rollback(ctx)
}
