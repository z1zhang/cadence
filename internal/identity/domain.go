// Package identity implements user accounts, session authentication and
// the personal workspace bootstrap (development plan §3.1, §5.5).
package identity

import (
	"time"

	"github.com/google/uuid"
)

// User is an application account.
type User struct {
	ID           uuid.UUID
	Email        string
	DisplayName  string
	PasswordHash string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Session is a server-side login session. The raw token exists only in
// the user's cookie; the repository stores its SHA-256 hash.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash string
	ExpiresAt time.Time
}

// Login identifies the authenticated principal inside a request context.
type Login struct {
	User      User
	SessionID uuid.UUID
}

// Password policy.
const (
	PasswordMinLen = 8
	PasswordMaxLen = 72 // bcrypt input limit
)

// DefaultCategory seeds every new workspace (plan §4.5).
type DefaultCategory struct {
	Name string
	Icon string
}

var defaultCategories = []DefaultCategory{
	{Name: "Software", Icon: "code"},
	{Name: "Cloud", Icon: "cloud"},
	{Name: "Hosting", Icon: "server"},
	{Name: "Domain", Icon: "globe"},
	{Name: "AI", Icon: "sparkles"},
	{Name: "Entertainment", Icon: "film"},
	{Name: "Productivity", Icon: "briefcase"},
	{Name: "Storage", Icon: "database"},
	{Name: "Other", Icon: "circle"},
}

// DefaultReminderOffsets seeds every new workspace (plan §4.8: lead
// days before a renewal).
var DefaultReminderOffsets = []int{30, 7, 1, 0}

// DefaultPaymentMethod seeds every new workspace (plan §4.6).
type DefaultPaymentMethod struct {
	Name        string
	Description string
}

var defaultPaymentMethods = []DefaultPaymentMethod{
	{Name: "Credit Card", Description: ""},
	{Name: "Debit Card", Description: ""},
	{Name: "PayPal", Description: ""},
	{Name: "Alipay", Description: ""},
	{Name: "WeChat Pay", Description: ""},
	{Name: "Bank Transfer", Description: ""},
	{Name: "Other", Description: ""},
}
