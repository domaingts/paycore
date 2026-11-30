package ledger_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"uuid"

	"github.com/domaingts/paycore/internal/ledger"
	"github.com/domaingts/paycore/internal/outbox"
	"github.com/domaingts/paycore/pkg/dbmigrate"
	"github.com/domaingts/paycore/pkg/money"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupTestLedger(t *testing.T) (*pgxpool.Pool, *ledger.PostgresService, *outbox.PostgresOutbox) {
	t.Helper()
	dsn := os.Getenv("TEST_CORE_DB_DSN")
	if dsn == "" {
		dsn = "postgres://paypal_core:paypal_core_secret@localhost:5432/gopaypal_core?sslmode=disable"
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.MaxConns = 30

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	t.Cleanup(pool.Close)

	migDir := filepath.Join("..", "..", "migrations", "core")
	if err := dbmigrate.ApplyDir(ctx, pool, migDir); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	ob := outbox.NewPostgresOutbox(pool)
	svc := ledger.NewPostgresService(pool, ob)
	return pool, svc, ob
}

type countingHandler struct {
	mu   sync.Mutex
	seen map[string]int
}

func (h *countingHandler) SupportedEventTypes() []string {
	return []string{"LEDGER.POSTED"}
}

func (h *countingHandler) Handle(_ context.Context, evt outbox.Event) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen[evt.ID]++
	return nil
}

func TestHotAccountShardingAndTamperDetection(t *testing.T) {
	pool, svc, _ := setupTestLedger(t)
	ctx := context.Background()
	prefix := "sec_" + uuid.New().String()[:8]

	shards, err := svc.EnsureShardedAccounts(ctx, ledger.CreateAccountCmd{
		OwnerType:   "SYSTEM",
		OwnerID:     prefix + "_PLATFORM",
		AccountType: ledger.TypeRevenue,
		Purpose:     ledger.PurposePlatformFee,
		Currency:    money.USD,
	}, 8)
	if err != nil || len(shards) != 8 {
		t.Fatalf("init 8 shards failed: len=%d err=%v", len(shards), err)
	}

	payer, _ := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
		OwnerType:   "SYSTEM",
		OwnerID:     prefix + "_CLEARING",
		AccountType: ledger.TypeAsset,
		Purpose:     ledger.PurposeOmnibusBank,
		Currency:    money.USD,
	})

	hitShards := make(map[int]int)
	for i := range 80 {
		orderID := fmt.Sprintf("ord_%s_%d", prefix, i)
		picked, err := svc.PickShardAccount(ctx, "SYSTEM", prefix+"_PLATFORM", ledger.PurposePlatformFee, money.USD, orderID)
		if err != nil {
			t.Fatalf("pick shard: %v", err)
		}
		hitShards[picked.ShardIndex]++

		if _, err := svc.PostJournal(ctx, ledger.PostJournalCmd{
			IdempotencyKey: prefix + ":fee:" + orderID,
			BizType:        "FEE",
			BizOrderID:     orderID,
			Currency:       money.USD,
			Entries: []ledger.EntryLine{
				{AccountID: payer.ID, Direction: ledger.Debit, Amount: 100},
				{AccountID: picked.ID, Direction: ledger.Credit, Amount: 100},
			},
		}); err != nil {
			t.Fatalf("post fee %d: %v", i, err)
		}
		if len(hitShards) < 6 {
			t.Fatalf("expected fee writes spread across multiple shards, only hit %d shards", len(hitShards))
		}
		totalFee, err := svc.GetConsolidatedBalance(ctx, "SYSTEM", prefix+"_PLATFORM", ledger.PurposePlatformFee, money.USD)
		if err != nil || totalFee.Amount != 8000 {
			t.Fatalf("consolidated fee = %+v, err=%v, want 8000", totalFee, err)
		}

		if _, err := pool.Exec(ctx, `UPDATE ledger_entries SET amount = 999999 WHERE account_id = $1`, payer.ID); err == nil {
			t.Fatal("CRITICAL: ledger_entries UPDATE succeeded, append-only trigger missing!")
		}
		if _, err := pool.Exec(ctx, `DELETE FROM ledger_entries WHERE account_id = $1`, payer.ID); err == nil {
			t.Fatal("CRITICAL: ledger_entries DELETE succeeded, append-only trigger missing!")
		}

		
	}
}
