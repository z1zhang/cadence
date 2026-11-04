// Package database helpers for pgtype conversions shared by repositories.
package database

import (
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// PgUUID converts a domain UUID into its pgtype representation.
func PgUUID(u uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: u, Valid: true}
}

// UUIDFromPg converts a pgtype UUID into the domain type. Null values
// are an error: nullable columns must be checked by the caller.
func UUIDFromPg(v pgtype.UUID) (uuid.UUID, error) {
	if !v.Valid {
		return uuid.Nil, errors.New("null uuid from database")
	}
	return v.Bytes, nil
}
