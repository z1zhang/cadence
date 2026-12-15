// Package datasource manages configurable third-party data sources
// (exchange rates and icons). Each workspace owns its own sources; at
// most one source per kind may be enabled.
package datasource

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"cadence/internal/provider"
	pkgerrors "cadence/pkg/errors"
)

// Kind aliases the provider kind so callers outside this package do not
// need to import provider just to filter a list.
type Kind = provider.Kind

const (
	KindExchangeRate = provider.KindExchangeRate
	KindIcon         = provider.KindIcon
)

// ErrNotConfigured is returned when no source of the requested kind is
// enabled in the workspace.
var ErrNotConfigured = pkgerrors.New(
	http.StatusConflict, "data_source_not_configured",
	"no enabled data source is configured for this workspace")

// Source is one configured data source.
type Source struct {
	ID                uuid.UUID      `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID       uuid.UUID      `gorm:"column:workspace_id;type:uuid"`
	Kind              string         `gorm:"column:kind"`
	Driver            string         `gorm:"column:driver"`
	Name              string         `gorm:"column:name"`
	Enabled           bool           `gorm:"column:enabled"`
	Config            datatypes.JSON `gorm:"column:config;type:jsonb"`
	EncryptedSecret   *string        `gorm:"column:encrypted_secret"`
	LastSyncStartedAt *time.Time     `gorm:"column:last_sync_started_at;type:timestamptz"`
	LastSyncAt        *time.Time     `gorm:"column:last_sync_at;type:timestamptz"`
	LastSuccessAt     *time.Time     `gorm:"column:last_success_at;type:timestamptz"`
	LastSyncStatus    *string        `gorm:"column:last_sync_status"`
	LastSyncError     *string        `gorm:"column:last_sync_error"`
	SyncFailures      int            `gorm:"column:sync_failures"`
	CreatedAt         time.Time      `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt         time.Time      `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the singular table name.
func (Source) TableName() string { return "cadence_data_source" }

// Input is the create payload.
type Input struct {
	Kind   string         `json:"kind"`
	Driver string         `json:"driver"`
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
	// Secret is a write-only credential; it is never returned.
	Secret *string `json:"secret"`
}

// UpdateInput is the patch payload. Nil fields are unchanged. Config,
// when present, replaces the stored config wholesale.
type UpdateInput struct {
	Driver      *string        `json:"driver"`
	Name        *string        `json:"name"`
	Config      map[string]any `json:"config"`
	Secret      *string        `json:"secret"`
	ClearSecret bool           `json:"clear_secret"`
}

// TestResult reports a connection probe.
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Message   string `json:"message"`
}

// TestInput optionally overrides the saved configuration for one probe, so
// "test connection" checks what is on screen instead of what was saved.
// Nil means "use the stored value".
type TestInput struct {
	Config map[string]any `json:"config"`
	Secret *string        `json:"secret"`
}

// SyncResult reports one manual or scheduled sync.
type SyncResult struct {
	Rates int       `json:"rates"`
	At    time.Time `json:"at"`
}

// SourceDTO is the wire representation. Config never contains the
// secret; HasSecret is the only credential signal.
type SourceDTO struct {
	ID                string         `json:"id"`
	WorkspaceID       string         `json:"workspace_id"`
	Kind              string         `json:"kind"`
	Driver            string         `json:"driver"`
	Name              string         `json:"name"`
	Enabled           bool           `json:"enabled"`
	Config            map[string]any `json:"config"`
	HasSecret         bool           `json:"has_secret"`
	LastSyncStartedAt *string        `json:"last_sync_started_at"`
	LastSyncAt        *string        `json:"last_sync_at"`
	LastSuccessAt     *string        `json:"last_success_at"`
	LastSyncStatus    *string        `json:"last_sync_status"`
	LastSyncError     *string        `json:"last_sync_error"`
	SyncFailures      int            `json:"sync_failures"`
	CreatedAt         string         `json:"created_at"`
	UpdatedAt         string         `json:"updated_at"`
}

func (s Source) toDTO(config map[string]any) SourceDTO {
	return SourceDTO{
		ID:                s.ID.String(),
		WorkspaceID:       s.WorkspaceID.String(),
		Kind:              s.Kind,
		Driver:            s.Driver,
		Name:              s.Name,
		Enabled:           s.Enabled,
		Config:            config,
		HasSecret:         s.EncryptedSecret != nil && *s.EncryptedSecret != "",
		LastSyncAt:        utcPtr(s.LastSyncAt),
		LastSuccessAt:     utcPtr(s.LastSuccessAt),
		LastSyncStatus:    s.LastSyncStatus,
		LastSyncError:     s.LastSyncError,
		LastSyncStartedAt: utcPtr(s.LastSyncStartedAt),
		SyncFailures:      s.SyncFailures,
		CreatedAt:         s.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:         s.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func utcPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// ValidKind reports whether kind is supported.
func ValidKind(kind string) bool {
	return kind == string(KindExchangeRate) || kind == string(KindIcon)
}
