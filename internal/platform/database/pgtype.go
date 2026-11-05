// Package database manages the PostgreSQL connection pool and hosts
// the shared pgtype conversion helpers every repository uses.
package database

import (
	"errors"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"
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

// UUIDToPgPtr converts an optional UUID; nil stays null.
func UUIDToPgPtr(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return PgUUID(*id)
}

// TimeToPg converts a time into its pgtype representation.
func TimeToPg(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// TimeToPgPtr converts an optional time; nil stays null.
func TimeToPgPtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// NumToPg converts a decimal into its pgtype representation
// (value = Int * 10^Exp — the same convention shopspring uses).
func NumToPg(d decimal.Decimal) pgtype.Numeric {
	return pgtype.Numeric{Int: d.Coefficient(), Exp: d.Exponent(), Valid: true}
}

// PgNumToDec converts a pgtype numeric back into a decimal; null or
// headless values read as zero.
func PgNumToDec(n pgtype.Numeric) decimal.Decimal {
	if !n.Valid || n.Int == nil {
		return decimal.Zero
	}
	return decimal.NewFromBigInt(new(big.Int).Set(n.Int), n.Exp)
}
