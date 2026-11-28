package idempotency

import (
	"context"
	"errors"
	"time"
)

var (
	ErrKeyInPorgress = errors.New("idempotency: request with this key is currently in flight")
	ErrPayloadMismatch = errors.New("idempotency: key reused with different request payload")
)

type Status string

const (
	StatusInProgress Status = "IN_PROGRESS"
	StatusCompleted  Status = "COMPLETED"
)

type Record struct {
	Scope        string
	Key          string
	RequestHash  string
	Status       Status
	HTTPStatus   int
	ResponseBody []byte
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

type AcquireResult struct {
	AlreadyCompleted bool
	CachedRecord     *Record
}

type Store interface {
	TryAcquire(ctx context.Context, scope, key, requestHash string, lockTTL time.Duration) (*AcquireResult, error)
	SaveResult(ctx context.Context, scope, key string, httpStatus int, responseBody []byte, retention time.Duration) error
	Release(ctx context.Context, scope, key string) error
}
