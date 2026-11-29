package outbox

import (
	"context"
	"time"
)

type EventStatus string

const (
	StatusPending   EventStatus = "PENDING"
	StatusPublished EventStatus = "PUBLISHED"
	StatusDead      EventStatus = "DEAD"
)

type Event struct {
	ID            string
	AggregateType string
	AggregateID   string
	EventType     string
	Payload       []byte
	Status        EventStatus
	Attempts      int
	NextRetryAt   time.Time
	CreatedAt     time.Time
}

type TxExec interface {
	ExecContext(ctx context.Context, sql string, args ...any) error
}

type Appender interface {
	AppendTx(ctx context.Context, tx TxExec, evt Event) error
}

type Handler interface {
	SupportedEventTypes() []string
	Handle(ctx context.Context, evt Event) error
}

type Relay interface {
	RegisterHandler(h Handler)
	PollOnce(ctx context.Context, batchSize int) (processed int, err error)
}
