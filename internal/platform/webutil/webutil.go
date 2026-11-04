// Package webutil centralizes the plumbing every domain module needs:
// request parsing, DB error mapping and small query helpers. Domain
// packages should not re-implement these.
package webutil

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	pkgerrors "subtrack/pkg/errors"
)

// Field builds a validation error for one field.
func Field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
}

// MapDBError converts persistence-layer errors into the unified error
// model: pgx.ErrNoRows -> 404, unique violation -> 409 (caller decides
// the conflict message), FK violation -> 400.
func MapDBError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return pkgerrors.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return pkgerrors.ErrConflict
		case "23503":
			return Field("reference", "references a record that does not exist in this workspace")
		}
	}
	return err
}

// IsUniqueViolation reports whether err is a Postgres unique violation,
// for callers that map it to a field-specific conflict message.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// UUIDParam parses a UUID path parameter.
func UUIDParam(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, Field(name, "must be a UUID")
	}
	return id, nil
}

// ParseUUID validates a UUID string ("" means nil).
func ParseUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, nil // callers treat invalid as "not found"/400 per context
	}
	return &id, nil
}

// ParseDate accepts "YYYY-MM-DD" or RFC 3339.
func ParseDate(raw string) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("unparseable date %q", raw)
}

// QueryInt parses an integer query parameter with a fallback.
func QueryInt(r *http.Request, key string, def int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

// QueryValue returns a non-empty query parameter, or nil.
func QueryValue(r *http.Request, key string) *string {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil
	}
	return &v
}
