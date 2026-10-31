package db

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
