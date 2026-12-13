package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Config is the persisted schedule of one job.
type Config struct {
	Name     string    `gorm:"column:name;primaryKey"`
	Interval int       `gorm:"column:interval_seconds"`
	DailyAt  *string   `gorm:"column:daily_at"`
	Updated  time.Time `gorm:"column:updated_at;type:timestamptz"`

	// Manual is set for runs triggered by the user (RunNow) rather than the
	// timer loop, so a job can bypass "already done today" filters.
	Manual bool `gorm:"-"`
	// WorkspaceID scopes a manual run to the caller's workspace. The
	// scheduled runs leave it nil (they cover every workspace).
	WorkspaceID *uuid.UUID `gorm:"-"`
}

// TableName pins the singular table name.
func (Config) TableName() string { return "cadence_job_config" }

// Duration is the loop interval.
func (c Config) Duration() time.Duration {
	if c.Interval <= 0 {
		return time.Minute
	}
	return time.Duration(c.Interval) * time.Second
}

// At is the time-of-day gate ("" when the job runs on every tick). The
// driver returns TIME as "HH:MM:SS"; the API contract is "HH:MM".
func (c Config) At() string {
	if c.DailyAt == nil {
		return ""
	}
	v := *c.DailyAt
	if len(v) >= 5 {
		v = v[:5]
	}
	return v
}

// Store reads and writes job schedules.
type Store struct{ db *gorm.DB }

// NewStore builds the store.
func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

// Get returns the stored config, falling back to the registered default
// when the row is missing (e.g. a new job added without a migration).
func (s *Store) Get(ctx context.Context, name string, fallback time.Duration) (Config, error) {
	var cfg Config
	err := s.db.WithContext(ctx).Where("name = ?", name).First(&cfg).Error
	if err == gorm.ErrRecordNotFound {
		return Config{Name: name, Interval: int(fallback.Seconds())}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("load job config %q: %w", name, err)
	}
	return cfg, nil
}

// Save persists a validated schedule.
func (s *Store) Save(ctx context.Context, cfg Config) error {
	cfg.Updated = time.Now().UTC()
	err := s.db.WithContext(ctx).Exec(`
		INSERT INTO cadence_job_config (name, interval_seconds, daily_at, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE
		SET interval_seconds = EXCLUDED.interval_seconds,
		    daily_at = EXCLUDED.daily_at,
		    updated_at = EXCLUDED.updated_at`,
		cfg.Name, cfg.Interval, cfg.DailyAt, cfg.Updated).Error
	if err != nil {
		return fmt.Errorf("save job config %q: %w", cfg.Name, err)
	}
	return nil
}
