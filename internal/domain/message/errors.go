package message

import "errors"

var (
	ErrNotFound            = errors.New("message not found")
	ErrIdempotencyConflict = errors.New("idempotency key conflicts with an existing request")
)
