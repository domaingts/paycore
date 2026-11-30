package outbox_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/domaingts/paycore/internal/outbox"
	"github.com/domaingts/paycore/pkg/dbmigrate"
	"github.com/jackc/pgx/v5/pgxpool"
)

type failingPoisonHandler struct {
	eventType string
}

func (h *failingPoisonHandler) SupportedEventTypes() []string { return []string{h.eventType} }
func (h *failingPoisonHandler) Handle(_ context.Context, _ outbox.Event) error {
	return errors.New("downstream webhook queue unavailable")
}

func TestOutboxRetryBackoffAndDeadLetter(t *testing.T) {
	dsn := os.Getenv("TEST_CORE_DB_DSN")
	if dsn == "" {
		dsn = "postgres://paypal_core:paypal_core_secret@localhost:5432/gopaypal_core?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	if err := dbmigrate.ApplyDir(ctx, pool, filepath.Join("..", "..", "migrations", "core")); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ob := outbox.NewPostgresOutbox(pool)
	customType := "TEST.POISON." + uuid.New().String()[:8]
	ob.RegisterHandler(&failingPoisonHandler{eventType: customType})

	evtID := uuid.New().String()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if err := ob.AppendTx(ctx, outbox.WrapPgxTx(tx), outbox.Event{
		ID:            evtID,
		AggregateType: "TEST",
		AggregateID:   "agg_1",
		EventType:     customType,
		Payload:       []byte(`{"ok":false}`),
	}); err != nil {
		t.Fatalf("append outbox: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	for attempt := 1; attempt <= 6; attempt++ {
		if _, err := pool.Exec(ctx, `UPDATE outbox_events SET next_retry_at = NOW() - INTERVAL '1 second' WHERE id = $1`, evtID); err != nil {
			t.Fatalf("fast-forward retry time: %v", err)
		}
		if _, err := ob.PollOnce(ctx, 10); err != nil {
			t.Fatalf("poll attempt %d: %v", attempt, err)
		}
	}

	var finalStatus string
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT status, attempts FROM outbox_events WHERE id = $1`, evtID).Scan(&finalStatus, &attempts); err != nil {
		t.Fatalf("query final event: %v", err)
	}
	if finalStatus != string(outbox.StatusDead) || attempts != 6 {
		t.Fatalf("expected status=DEAD attempts=6, got status=%s attempts=%d", finalStatus, attempts)
	}
}
