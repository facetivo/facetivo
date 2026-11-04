package db

import "strings"

// NullableString writes a transformed value, or NULL when there is nothing to write.
func NullableString(value *string, transform func(string) string) any {
	if value == nil {
		return nil
	}
	return transform(*value)
}

// Deref turns an optional column value into what the driver accepts: a plain string, or NULL.
func Deref(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

// NullableBytes writes bytes as a binary value, or NULL when there are none.
func NullableBytes(value []byte) any {
	if value == nil {
		return nil
	}
	return value
}

// NullableBool is the same for a flag: nil is SQL NULL, which COALESCE treats as "leave it".
func NullableBool(value *bool) any {
	if value == nil {
		return nil
	}
	return *value
}

// UUIDArray writes ids as a PostgreSQL array literal. database/sql's default converter has no case
// for a slice, so binding a []string is a mock's error even where the driver would take it; a
// literal is read the same way everywhere. The values are uuids this server read from its own
// tables, so there is nothing here that a quote could change.
func UUIDArray(ids []string) string {
	return "{" + strings.Join(ids, ",") + "}"
}
