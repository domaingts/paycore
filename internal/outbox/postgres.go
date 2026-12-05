package outbox

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultMaxAttempts = 6

var retryBackoffSchedule = []time.Duration{
	2 * time.Second,
	10 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	1 * time.Hour,
}

type pgxAdapter struct {
	tx pgx.Tx
}

func WrapPgxTx(tx pgx.Tx) TxExec {
	return pgxAdapter{tx}
}

func (a pgxAdapter) ExecContext(ctx context.Context, sql string, args ...any) error {
	_, err := a.tx.Exec(ctx, sql, args...)
	return err
}

type PostgresOutbox struct {
	pool     *pgxpool.Pool
	mu       sync.RWMutex
	handlers map[string][]Handler
}

func NewPostgresOutbox(pool *pgxpool.Pool) *PostgresOutbox {
	return &PostgresOutbox{
		pool:     pool,
		handlers: make(map[string][]Handler),
	}
}

func (o *PostgresOutbox) AppendTx(ctx context.Context, tx TxExec, evt Event) error {
	if evt.ID == "" {
		evt.ID = uuid.New().String()
	}
	if len(evt.Payload) == 0 {
		evt.Payload = []byte(`{}`)
	}
	return tx.ExecContext(ctx, `
		INSERT INTO outbox_events (id, aggregate_type, aggregate_id, event_type, payload, status, next_retry_at) 
		VALUES ($1, $2, $3, $4, $5, 'PENDING', NOW())
	`, evt.ID, evt.AggregateType, evt.AggregateID, evt.EventType, evt.Payload)
}

func (o *PostgresOutbox) RegisterHandler(h Handler) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, et := range h.SupportedEventTypes() {
		o.handlers[et] = append(o.handlers[et], h)
	}
}

func (o *PostgresOutbox) PollOnce(ctx context.Context, batchSize int) (int, error) {
	if batchSize <= 0 {
		batchSize = 50
	}

	o.mu.RLock()
	subscribedTypes := make([]string, 0, len(o.handlers))
	for et := range o.handlers {
		subscribedTypes = append(subscribedTypes, et)
	}
	o.mu.RUnlock()

	if len(subscribedTypes) == 0 {
		return 0, nil
	}

	tx, err := o.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, aggregate_type, aggregate_id, event_type, payload, status, attempts, next_retry_at, created_at
		FROM outbox_events
		WHERE status = 'PENDING'
			AND next_retry_at <= NOW()
			AND event_type = ANY($2)
		ORDER BY next_retry_at ASC, created_at ASC
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, batchSize, subscribedTypes)
	if err != nil {
		return 0, fmt.Errorf("outbox: poll query: %w", err)
	}

	var batch []Event
	for rows.Next() {
		var evt Event
		var statusStr string
		if err := rows.Scan(
			&evt.ID, &evt.AggregateType, &evt.AggregateID, &evt.EventType,
			&evt.Payload, &statusStr, &evt.Attempts, &evt.NextRetryAt, &evt.CreatedAt,
		); err != nil {
			rows.Close()
			return 0, err
		}
		evt.Status = EventStatus(statusStr)
		batch = append(batch, evt)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(batch) == 0 {
		return 0, nil
	}

	for _, evt := range batch {
		dispatchErr := o.dispatchEvent(ctx, evt)
		nextAttempt := evt.Attempts + 1

		if dispatchErr == nil {
			if _, err := tx.Exec(ctx, `
				UPDATE outbox_events
				SET status = 'PUBLISHED', attempts = $1, published_at = NOW(), last_error = ''
				WHERE id = $2
			`, nextAttempt, evt.ID); err != nil {
				return 0, err
			}
			continue
		}

		if nextAttempt >= defaultMaxAttempts {
			if _, err := tx.Exec(ctx, `
				UPDATE outbox_events
				SET status = 'DEAD', attempts = $1, last_error = $2
				WHERE id = $3
			`, nextAttempt, dispatchErr.Error(), evt.ID); err != nil {
				return 0, err
			}
			continue
		}

		backoffIdx := min(nextAttempt-1, len(retryBackoffSchedule)-1)
		nextRetry := time.Now().Add(retryBackoffSchedule[backoffIdx])
		if _, err := tx.Exec(ctx, `
			UPDATE outbox_events
			SET attempts = $1, next_retry_at = $2, last_error = $3
			WHERE id = $4
		`, nextAttempt, nextRetry, dispatchErr.Error(), evt.ID); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(batch), nil
}

func (o *PostgresOutbox) dispatchEvent(ctx context.Context, evt Event) error {
	o.mu.RLock()
	hs := slices.Clone(o.handlers[evt.EventType])
	o.mu.RUnlock()

	for _, h := range hs {
		if err := h.Handle(ctx, evt); err != nil {
			return err
		}
	}
	return nil
}
