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

	"cadence/pkg/recurrence"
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

// Subscription is the domain entity. GORM tags map it to the singular
// "subscription" table; business rules stay in this package.
type Subscription struct {
	ID                 uuid.UUID       `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID        uuid.UUID       `gorm:"column:workspace_id;type:uuid"`
	Name               string          `gorm:"column:name"`
	CategoryID         *uuid.UUID      `gorm:"column:category_id;type:uuid"`
	LogoURL            *string         `gorm:"column:logo_url"`
	LogoProvider       *string         `gorm:"column:logo_provider"`
	LogoSlug           *string         `gorm:"column:logo_slug"`
	WebsiteURL         *string         `gorm:"column:website_url"`
	ManagementURL      *string         `gorm:"column:management_url"`
	Description        string          `gorm:"column:description"`
	Amount             decimal.Decimal `gorm:"column:amount;type:numeric(20,6)"`
	Currency           string          `gorm:"column:currency"`
	BillingInterval    int             `gorm:"column:billing_interval"`
	BillingUnit        string          `gorm:"column:billing_unit"`
	StartDate          time.Time       `gorm:"column:start_date;type:timestamptz"`
	AnchorDate         time.Time       `gorm:"column:anchor_date;type:timestamptz"`
	CurrentPeriodStart time.Time       `gorm:"column:current_period_start;type:timestamptz"`
	CurrentPeriodEnd   *time.Time      `gorm:"column:current_period_end;type:timestamptz"`
	NextBillingDate    *time.Time      `gorm:"column:next_billing_date;type:timestamptz"`
	TrialEnd           *time.Time      `gorm:"column:trial_end;type:timestamptz"`
	AutoRenew          bool            `gorm:"column:auto_renew"`
	CancelAtPeriodEnd  bool            `gorm:"column:cancel_at_period_end"`
	Status             string          `gorm:"column:status"`
	Notes              string          `gorm:"column:notes"`
	Permanent          bool            `gorm:"column:permanent"`
	PendingRenewals    int             `gorm:"column:pending_renewals"`
	// RenewalPeriodStart/End identify the period affected by the latest
	// Renew call. They are response-only, not persisted columns.
	RenewalPeriodStart *time.Time `gorm:"-"`
	RenewalPeriodEnd   *time.Time `gorm:"-"`
	CreatedAt          time.Time  `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt          time.Time  `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the singular table name (migration 0007).
func (Subscription) TableName() string { return "cadence_subscription" }

// Cycle returns the billing cycle of this subscription.
func (s Subscription) Cycle() recurrence.Cycle {
	return recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
}

// PaidThroughDate returns the end of all coverage the subscription already
// has, including cycles queued by early renewals. current_period_end and
// progress stay on the running period; this date is the one users should
// see as their effective next renewal/charge date.
func (s Subscription) PaidThroughDate() *time.Time {
	if s.Permanent || s.CurrentPeriodEnd == nil {
		return nil
	}
	end := *s.CurrentPeriodEnd
	cycle := s.Cycle()
	if s.PendingRenewals <= 0 || cycle.Validate() != nil {
		return &end
	}
	for i := 0; i < s.PendingRenewals; i++ {
		end = recurrence.PeriodEnd(s.AnchorDate, cycle, end)
	}
	return &end
}

// Input is the create/patch payload. PATCH semantics: nil fields are
// unchanged. Create requires the fields marked required in the OpenAPI
// schema.
type Input struct {
	Name            *string `json:"name"`
	LogoURL         *string `json:"logo_url"`
	LogoProvider    *string `json:"logo_provider"`
	LogoSlug        *string `json:"logo_slug"`
	WebsiteURL      *string `json:"website_url"`
	ManagementURL   *string `json:"management_url"`
	Description     *string `json:"description"`
	CategoryID      *string `json:"category_id"`
	Amount          *string `json:"amount"`
	Currency        *string `json:"currency"`
	BillingInterval *int    `json:"billing_interval"`
	BillingUnit     *string `json:"billing_unit"`
	StartDate       *string `json:"start_date"`
	TrialEnd        *string `json:"trial_end"`
	AutoRenew       *bool   `json:"auto_renew"`
	Notes           *string `json:"notes"`
	// Permanent means no cycle and no future renewal: current_period_end and
	// next_billing_date stay NULL, and the subscription is excluded from
	// recurring forecasts.
	Permanent *bool `json:"permanent"`
	// NextBillingDate is the manual adjustment path (plan §4.3 v1.1):
	// setting it resets the cycle anchor to the chosen day.
	NextBillingDate *string `json:"next_billing_date"`
	// Tags are tag names; unknown names create tag dictionary entries.
	Tags *[]string `json:"tags"`
}

// ListQuery filters and orders the list endpoint.
type ListQuery struct {
	Status *string
	// CategoryIDs filters to any of the given categories. Repeated query
	// parameter (?category_id=a&category_id=b) supports the multi-select
	// table filter.
	CategoryIDs []string
	// ExactCategory disables the default "include sub-categories" behaviour
	// of CategoryIDs.
	ExactCategory bool
	// Search is a case-insensitive substring match on the name. Server
	// side so it covers every page, not just the one in hand.
	Search *string
	// Archived selects business-archived rows (status cancelled/expired)
	// instead of live ones.
	Archived bool
	// IncludeArchived lists live and business-archived rows together.
	// Ignored when Archived is set.
	IncludeArchived bool
	SortBy          string
	Page            int // 1-based
	PageSize        int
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
	page := max(q.Page, 1)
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

// validateLogoURL additionally accepts a same-origin absolute path, which
// is what uploaded icons use (/api/v1/assets/<id>). Protocol-relative
// "//host" stays rejected.
func validateLogoURL(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		if len(raw) > 2048 {
			return errors.New("url too long")
		}
		return nil
	}
	return validateURL(raw)
}
