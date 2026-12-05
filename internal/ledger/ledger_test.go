package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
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

func TestConcurrentBidirectionalStressZeroDeadlock(t *testing.T) {
	pool, svc, ob := setupTestLedger(t)
	ctx := context.Background()
	runPrefix := "stress_" + uuid.New().String()[:8]

	bankAcct, err := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
		OwnerType:   "SYSTEM",
		OwnerID:     runPrefix + "_BANK",
		AccountType: ledger.TypeAsset,
		Purpose:     ledger.PurposeOmnibusBank,
		Currency:    money.USD,
	})
	if err != nil {
		t.Fatalf("create bank account: %v", err)
	}

	const userCount = 5
	const initialBalance int64 = 100_000
	users := make([]*ledger.Account, userCount)

	for i := range userCount {
		u, err := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
			OwnerType:   "USER",
			OwnerID:     fmt.Sprintf("%s_user_%d", runPrefix, i),
			AccountType: ledger.TypeLiability,
			Purpose:     ledger.PurposeAvailable,
			Currency:    money.USD,
		})
		if err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		users[i] = u

		if _, err := svc.PostJournal(ctx, ledger.PostJournalCmd{
			IdempotencyKey: fmt.Sprintf("%s:seed:%d", runPrefix, i),
			BizType:        "TOPUP",
			BizOrderID:     fmt.Sprintf("seed_%d", i),
			Currency:       money.USD,
			Entries: []ledger.EntryLine{
				{AccountID: bankAcct.ID, Direction: ledger.Debit, Amount: initialBalance},
				{AccountID: u.ID, Direction: ledger.Credit, Amount: initialBalance},
			},
		}); err != nil {
			t.Fatalf("seed user %d: %v", i, err)
		}
	}

	const workers = 100
	const txPerWorker = 20

	var successCount atomic.Int64
	var insufficientCount atomic.Int64
	var unexpectedErrCount atomic.Int64
	var firstUnexpectedErr error
	var errOnce sync.Once

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := range workers {
		go func(workerID int) {
			defer wg.Done()
			for step := range txPerWorker {
				fromIdx := rand.IntN(userCount)
				toIdx := (fromIdx + 1 + rand.IntN(userCount-1)) % userCount

				amt := int64(10 + rand.IntN(15_000))

				_, err := svc.PostJournal(ctx, ledger.PostJournalCmd{
					IdempotencyKey: fmt.Sprintf("%s:w%d:s%d", runPrefix, workerID, step),
					BizType:        "P2P",
					BizOrderID:     fmt.Sprintf("p2p_%d_%d", workerID, step),
					Currency:       money.USD,
					Entries: []ledger.EntryLine{
						{AccountID: users[fromIdx].ID, Direction: ledger.Debit, Amount: amt},
						{AccountID: users[toIdx].ID, Direction: ledger.Credit, Amount: amt},
					},
				})
				if err != nil {
					successCount.Add(1)
				} else if errors.Is(err, ledger.ErrInsufficientFunds) {
					insufficientCount.Add(1)
				} else {
					unexpectedErrCount.Add(1)
					errOnce.Do(func() { firstUnexpectedErr = err })
				}
			}
		}(w)
	}
	wg.Wait()

	if unexpectedErrCount.Load() > 0 {
		t.Fatalf("DEADLOCK OR DB ERROR DETECTED: count=%d first=%v", unexpectedErrCount.Load(), firstUnexpectedErr)
	}
	t.Logf("Stress summary: succeeded=%d, insufficient_rollbacks=%d, deadlocks=0",
		successCount.Load(), insufficientCount.Load())

	var totalUserBalance int64
	for _, u := range users {
		bal, err := svc.GetConsolidatedBalance(ctx, u.OwnerType, u.OwnerID, u.Purpose, money.USD)
		if err != nil {
			t.Fatalf("get balance %s: %v", u.ID, err)
		}
		if bal.Amount < 0 {
			t.Fatalf("CRITICAL OVERDRAFT: account %s has negative balance %d", u.ID, bal.Amount)
		}
		totalUserBalance += bal.Amount
	}
	expectedTotal := int64(userCount) * initialBalance
	if totalUserBalance != expectedTotal {
		t.Fatalf("CONSERVATION VIOLATED: sum=%d != expected=%d", totalUserBalance, expectedTotal)
	}

	var netDiff int64
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(CASE WHEN direction = 'DEBIT' THEN amount ELSE -amount END), 0)
		FROM ledger_entries
	`).Scan(&netDiff); err != nil {
		t.Fatalf("trial balance query: %v", err)
	}
	if netDiff != 0 {
		t.Fatalf("TRIAL BALANCE BROKEN: net dibit-credit diff = %d", netDiff)
	}

	allAccounts := append([]*ledger.Account{bankAcct}, users...)
	for _, acct := range allAccounts {
		res, err := svc.VerifyAccountIntegrity(ctx, acct.ID)
		if err != nil {
			t.Fatalf("verify integrity %s: %v", acct.ID, err)
		}
		if !res.IsChainValid {
			t.Fatalf("HASH CHAIN INVALID on account %s at seq %d (computed=%d cached=%d)",
				acct.ID, res.BrokenAtSeqNo, res.ComputedBalance, res.Cachedbalance)
		}
	}

	handler := &countingHandler{seen: make(map[string]int)}
	ob.RegisterHandler(handler)

	var relayWG sync.WaitGroup
	for range 4 {
		relayWG.Go(func() {
			for {
				n, err := ob.PollOnce(ctx, 100)
				if err != nil {
					t.Errorf("outbox poll err: %v", err)
					return
				}
				if n == 0 {
					return
				}
			}
		})
	}
	relayWG.Wait()
}

func TestThunderingHerdSameIdempotencyKey(t *testing.T) {
	_, svc, _ := setupTestLedger(t)
	ctx := context.Background()
	prefix := "idem_" + uuid.New().String()[:8]

	bank, _ := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
		OwnerType: "SYSTEM", OwnerID: prefix + "_BANK", AccountType: ledger.TypeAsset,
		Purpose: ledger.PurposeOmnibusBank, Currency: money.USD,
	})
	alice, _ := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
		OwnerType: "USER", OwnerID: prefix + "_alice", AccountType: ledger.TypeLiability,
		Purpose: ledger.PurposeAvailable, Currency: money.USD,
	})

	const herd = 30
	startBarrier := make(chan struct{})
	journalIDs := make([]string, herd)
	errs := make([]error, herd)

	var wg sync.WaitGroup
	wg.Add(herd)
	for i := range herd {
		go func(idx int) {
			defer wg.Done()
			<-startBarrier
			j, err := svc.PostJournal(ctx, ledger.PostJournalCmd{
				IdempotencyKey: prefix + ":same_topup_key",
				BizType:        "TOPUP",
				BizOrderID:     "ord_dup_1",
				Currency:       money.USD,
				Entries: []ledger.EntryLine{
					{AccountID: bank.ID, Direction: ledger.Debit, Amount: 5000},
					{AccountID: alice.ID, Direction: ledger.Credit, Amount: 5000},
				},
			})
			errs[idx] = err
			if j != nil {
				journalIDs[idx] = j.ID
			}
		}(i)
	}
	close(startBarrier)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d returned error on concurrent idempotent call: %v", i, err)
		}
		if journalIDs[i] != journalIDs[0] {
			t.Fatalf("mismatch journal ID: %s vs %s", journalIDs[i], journalIDs[0])
		}
	}

	bal, _ := svc.GetConsolidatedBalance(ctx, "USER", prefix+"_alice", ledger.PurposeAvailable, money.USD)
	if bal.Amount != 5000 {
		t.Fatalf("CRITICAL DOUBLE CREDIT: expected 5000 cents, got %d", bal.Amount)
	}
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

		bob, _ := svc.EnsureAccount(ctx, ledger.CreateAccountCmd{
			OwnerType: "USER", OwnerID: prefix + "_bob", AccountType: ledger.TypeLiability,
			Purpose: ledger.PurposeAvailable, Currency: money.USD,
		})
		_, _ = svc.PostJournal(ctx, ledger.PostJournalCmd{
			IdempotencyKey: prefix + ":bob_init", BizType: "TOPUP", BizOrderID: "b1", Currency: money.USD,
			Entries: []ledger.EntryLine{
				{AccountID: payer.ID, Direction: ledger.Debit, Amount: 2000},
				{AccountID: bob.ID, Direction: ledger.Credit, Amount: 2000},
			},
		})
		if err := svc.SetAccountStatus(ctx, bob.ID, ledger.AccountFrozen, "recon short discrepancy"); err != nil {
			t.Fatalf("freeze bob: %v", err)
		}

		_, err = svc.PostJournal(ctx, ledger.PostJournalCmd{
			IdempotencyKey: prefix + ":bob_spend", BizType: "P2P", BizOrderID: "b2", Currency: money.USD,
			Entries: []ledger.EntryLine{
				{AccountID: bob.ID, Direction: ledger.Debit, Amount: 500},
				{AccountID: shards[0].ID, Direction: ledger.Credit, Amount: 500},
			},
		})
		if !errors.Is(err, ledger.ErrAccountFrozen) {
			t.Fatalf("expected ErrAccountFrozen on frozen debit, got %v", err)
		}

		if _, err := svc.PostJournal(ctx, ledger.PostJournalCmd{
			IdempotencyKey: prefix + ":bob_refund", BizType: "REFUND", BizOrderID: "b3", Currency: money.USD,
			Entries: []ledger.EntryLine{
				{AccountID: payer.ID, Direction: ledger.Debit, Amount: 300},
				{AccountID: bob.ID, Direction: ledger.Credit, Amount: 300},
			},
		}); err != nil {
			t.Fatalf("expected credit refund to frozen account to succeed, got %v", err)
		}

		if _, err := pool.Exec(ctx, `UPDATE accounts SET cached_balance = cached_balance + 1000000 WHERE id = $1`, bob.ID); err != nil {
			t.Fatalf("simulate dba tamper: %v", err)
		}
		auditRes, err := svc.VerifyAccountIntegrity(ctx, bob.ID)
		if err != nil {
			t.Fatalf("verify tampered account: %v", err)
		}
		if auditRes.IsChainValid {
			t.Fatal("CRITICAL: rogue DBA balance tampering went undetected!")
		}
	}
}
