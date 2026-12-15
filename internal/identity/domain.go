// Package identity implements user accounts, session authentication and
// the personal workspace bootstrap (development plan §3.1, §5.5).
package identity

import (
	"time"

	"github.com/google/uuid"
)

// User is an application account. GORM tags map it to the quoted
// "user" table (migration 0007 renamed the plural tables).
type User struct {
	ID           uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Email        string    `gorm:"column:email"`
	DisplayName  string    `gorm:"column:display_name"`
	PasswordHash string    `gorm:"column:password_hash"`
	CreatedAt    time.Time `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the singular table name.
func (User) TableName() string { return "cadence_user" }

// Session is a server-side login session. The raw token exists only in
// the user's cookie; the repository stores its SHA-256 hash.
type Session struct {
	ID        uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	UserID    uuid.UUID `gorm:"column:user_id;type:uuid"`
	TokenHash string    `gorm:"column:token_hash"`
	ExpiresAt time.Time `gorm:"column:expires_at;type:timestamptz"`
}

// TableName pins the singular table name.
func (Session) TableName() string { return "cadence_session" }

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

// DefaultEquipmentCategory seeds the equipment side of the same table
// (scope = "equipment").
type DefaultEquipmentCategory struct {
	Name string
	Icon string
}

var defaultEquipmentCategories = []DefaultEquipmentCategory{
	{Name: "Phone", Icon: "smartphone"},
	{Name: "Laptop", Icon: "laptop"},
	{Name: "Tablet", Icon: "tablet"},
	{Name: "Watch", Icon: "watch"},
	{Name: "Camera", Icon: "camera"},
	{Name: "Audio", Icon: "headphones"},
	{Name: "Drone", Icon: "drone"},
	{Name: "Appliance", Icon: "plug"},
	{Name: "Other", Icon: "package"},
}

// DefaultPurchaseChannels seeds the dictionary's purchase-channel list for
// every new workspace. Users can rename, remove or add entries afterwards.
var DefaultPurchaseChannels = []string{"京东", "淘宝", "拼多多", "抖音", "闲鱼", "官网"}

// DefaultReminderOffsets seeds every new workspace (plan §4.8: lead
// days before a renewal).
var DefaultReminderOffsets = []int{30, 7, 1, 0}
