// Package subscription implements the subscription domain (plan §4.2,
// §4.3): CRUD, status transitions and billing-period computation. All
// period math goes through pkg/recurrence — nothing here adds months.
//
// Layering (plan §7): domain (this file) holds entities and rules;
// repository.go persists; service.go owns business flows; handler.go
// maps HTTP to typed DTOs.
package subscription

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"subtrack/pkg/recurrence"
)

// Status is the subscription lifecycle state (plan §4.2).
type Status string

const (
	StatusTrial     Status = "trial"
	StatusActive    Status = "active"
	StatusPaused    Status = "paused"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
)

// ValidStatus reports whether s is a known status.
func ValidStatus(s string) bool {
	switch Status(s) {
	case StatusTrial, StatusActive, StatusPaused, StatusCancelled, StatusExpired:
		return true
	}
	return false
}

// Subscription is the domain entity.
type Subscription struct {
	ID                 uuid.UUID
	WorkspaceID        uuid.UUID
	Name               string
	LogoURL            *string
	WebsiteURL         *string
	ManagementURL      *string
	Description        string
	CategoryID         *uuid.UUID
	PaymentMethodID    *uuid.UUID
	Amount             decimal.Decimal
	Currency           string
	BillingInterval    int
	BillingUnit        string
	StartDate          time.Time
	AnchorDate         time.Time
	CurrentPeriodStart time.Time
	CurrentPeriodEnd   *time.Time
	NextBillingDate    *time.Time
	TrialEnd           *time.Time
	AutoRenew          bool
	CancelAtPeriodEnd  bool
	Status             string
	Notes              string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Cycle returns the billing cycle of this subscription.
func (s Subscription) Cycle() recurrence.Cycle {
	return recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
}

// Input is the create/patch payload. PATCH semantics: nil fields are
// unchanged. Create requires the fields marked required in the OpenAPI
// schema.
type Input struct {
	Name            *string `json:"name"`
	LogoURL         *string `json:"logo_url"`
	WebsiteURL      *string `json:"website_url"`
	ManagementURL   *string `json:"management_url"`
	Description     *string `json:"description"`
	CategoryID      *string `json:"category_id"`
	PaymentMethodID *string `json:"payment_method_id"`
	Amount          *string `json:"amount"`
	Currency        *string `json:"currency"`
	BillingInterval *int    `json:"billing_interval"`
	BillingUnit     *string `json:"billing_unit"`
	StartDate       *string `json:"start_date"`
	TrialEnd        *string `json:"trial_end"`
	AutoRenew       *bool   `json:"auto_renew"`
	Notes           *string `json:"notes"`
	// NextBillingDate is the manual adjustment path (plan §4.3 v1.1):
	// setting it resets the cycle anchor to the chosen day.
	NextBillingDate *string `json:"next_billing_date"`
}

// ListQuery filters and orders the list endpoint.
type ListQuery struct {
	Status     *string
	CategoryID *string
	SortBy     string
	Page       int // 1-based
	PageSize   int
}

// PageSize clamps the page size to the allowed range.
func (q ListQuery) PageSizeClamped() int {
	if q.PageSize < 1 {
		return 50
	}
	if q.PageSize > 100 {
		return 100
	}
	return q.PageSize
}

// Offset is the row offset for the page.
func (q ListQuery) Offset() int {
	page := q.Page
	if page < 1 {
		page = 1
	}
	return (page - 1) * q.PageSizeClamped()
}

// ValidSortBy reports whether the sort key is allowed.
func ValidSortBy(s string) bool {
	switch s {
	case "", "name", "name_desc", "amount", "amount_desc",
		"created_at", "created_at_desc", "next_billing_date":
		return true
	}
	return false
}

// validateURL accepts http(s) URLs (up to 2048 chars) — the anti-SSRF
// rule is that the server never fetches these, it only echoes them.
func validateURL(raw string) error {
	if raw == "" {
		return nil
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return errors.New("url must start with http:// or https://")
	}
	if len(raw) > 2048 {
		return errors.New("url too long")
	}
	return nil
}
