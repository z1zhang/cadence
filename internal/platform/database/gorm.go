package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// NewGORM builds a GORM handle that shares the application's existing
// pgx pool. GORM's postgres driver is given a *sql.DB derived from the
// pool, so there is exactly one connection pool per process.
//
// Schema management stays with golang-migrate; AutoMigrate is never
// used. GORM is only the data-access layer.
func NewGORM(pool *pgxpool.Pool) (*gorm.DB, error) {
	sqlDB := stdlib.OpenDBFromPool(pool)

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		// Domain tables are singular (migration 0007).
		NamingStrategy: schema.NamingStrategy{SingularTable: true},
		// Transactions are opened explicitly only where the domain needs
		// them (repository methods); GORM must not wrap every write.
		SkipDefaultTransaction: true,
		// Map pg errors to gorm.ErrDuplicatedKey / ErrForeignKeyViolated
		// so webutil.MapDBError can stay driver-agnostic.
		TranslateError: true,
		NowFunc:        func() time.Time { return time.Now().UTC() },
		Logger:         gormLogger{slog.Default()},
	})
	if err != nil {
		return nil, fmt.Errorf("open gorm: %w", err)
	}
	return db, nil
}

// gormLogger routes GORM's diagnostics through slog. Expected misses
// (ErrRecordNotFound) are handled by the repositories and never logged
// here; only failures and slow queries are surfaced.
type gormLogger struct {
	log *slog.Logger
}

func (l gormLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return l }

// ParamsFilter keeps the statement shape but drops the bound values, so
// GORM's Explain step leaves the placeholders in place. Without this the
// slow-query/error log would contain bcrypt hashes, session token hashes,
// encrypted provider secrets and payment notes verbatim.
func (l gormLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}

func (l gormLogger) Info(ctx context.Context, msg string, args ...any) {
	l.log.InfoContext(ctx, fmt.Sprintf(msg, args...))
}

func (l gormLogger) Warn(ctx context.Context, msg string, args ...any) {
	l.log.WarnContext(ctx, fmt.Sprintf(msg, args...))
}

func (l gormLogger) Error(ctx context.Context, msg string, args ...any) {
	l.log.ErrorContext(ctx, fmt.Sprintf(msg, args...))
}

func (l gormLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	elapsed := time.Since(begin)
	sql, rows := fc()

	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		l.log.ErrorContext(ctx, "gorm query failed",
			"err", err, "sql", sql, "rows", rows, "elapsed", elapsed)
		return
	}
	if elapsed > 200*time.Millisecond {
		l.log.WarnContext(ctx, "gorm slow query",
			"sql", sql, "rows", rows, "elapsed", elapsed)
	}
}
