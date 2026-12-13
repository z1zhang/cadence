package database

import (
	"database/sql/driver"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// JSON is a JSON/JSONB column value. It avoids pulling a multi-driver
// datatypes dependency into this PostgreSQL-only project.
type JSON []byte

// GormDataType implements gorm's data-type interface.
func (JSON) GormDataType() string { return "json" }

// GormDBDataType maps the type to JSONB on PostgreSQL.
func (JSON) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	if db.Name() == "postgres" {
		return "jsonb"
	}
	return "json"
}

// Value implements driver.Valuer.
func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	return []byte(j), nil
}

// Scan implements sql.Scanner.
func (j *JSON) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append((*j)[:0], v...)
	case string:
		*j = []byte(v)
	default:
		return fmt.Errorf("cannot scan %T into JSON", src)
	}
	return nil
}
