// Package workspace resolves and authorizes the workspace scope of a
// request (development plan §3.2):
//
//	Request -> Authenticate User -> Resolve Requested Workspace
//	        -> Verify Workspace Membership -> Authorized Context
//
// In the Personal Edition users never see workspaces: the middleware
// resolves their personal workspace automatically. A client MAY pin a
// specific workspace via the X-Workspace-ID header — membership is
// always verified server-side, never trusted.
package workspace

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Workspace is the business-data isolation boundary. GORM tags map it
// to the singular "workspace" table.
type Workspace struct {
	ID           uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Name         string    `gorm:"column:name"`
	Type         string    `gorm:"column:type"`
	BaseCurrency string    `gorm:"column:base_currency"`
	Timezone     string    `gorm:"column:timezone"`
	// DisplayConverted is the global display-conversion toggle: when
	// true the frontend renders amounts in the base currency using the
	// configured workspace currency rates (plan §4.7).
	DisplayConverted bool      `gorm:"column:display_converted"`
	CreatedAt        time.Time `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt        time.Time `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the singular table name (migration 0007).
func (Workspace) TableName() string { return "cadence_workspace" }

// Authorized is the resolved request scope handed to services.
type Authorized struct {
	Workspace Workspace
	// Role is the caller's role in this workspace.
	Role string
}

type ctxKey int

const authKey ctxKey = 2

// WithContext stores the authorized workspace scope in ctx.
func WithContext(ctx context.Context, auth Authorized) context.Context {
	return context.WithValue(ctx, authKey, auth)
}

// FromContext returns the authorized workspace scope. Business handlers
// must only run behind RequireWorkspace, so a missing value is a
// programmer error surfaced as a plain error.
func FromContext(ctx context.Context) (Authorized, bool) {
	auth, ok := ctx.Value(authKey).(Authorized)
	return auth, ok
}

// ErrNoScope reports a missing workspace scope — a wiring error, not a
// client error.
var ErrNoScope = errors.New("no workspace scope in request context")

// Roles (plan §3.1; only owner exists in the Personal Edition).
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)
