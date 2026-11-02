package db

import "github.com/google/uuid"

// NewID is the identity a new row gets. It is made here rather than by the database so a write
// and the value it will be read back as are decided in one place.
func NewID() string { return uuid.NewString() }
