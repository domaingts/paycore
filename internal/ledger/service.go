package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/big"
	"slices"
	"strings"
	"uuid"

	"github.com/domaingts/paycore/internal/outbox"
	"github.com/domaingts/paycore/pkg/money"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const GenesisEntryHash = "0000000000000000000000000000000000000000000000000000000000000000"

type PostgresService struct {
	pool   *pgxpool.Pool
	outbox outbox.Appender
	calc   money.Calculator
}

func NewPostgresService(pool *pgxpool.Pool, ob outbox.Appender) *PostgresService {
	return &PostgresService{
		pool:   pool,
		outbox: ob,
		calc:   money.Default,
	}
}

func (s *PostgresService) EnsureAccount(ctx context.Context, cmd CreateAccountCmd) (*Account, error) {
	return s.ensureAccountShard(ctx, cmd, 0)
}

func (s *PostgresService) EnsureShardedAccounts(ctx context.Context, cmd CreateAccountCmd, shardCount int) ([]*Account, error) {
	if shardCount <= 0 {
		return nil, errors.New("ledger: shardCount must be >= 1")
	}
	accts := make([]*Account, 0, shardCount)
	for idx := range shardCount {
		acct, err := s.ensureAccountShard(ctx, cmd, idx)
		if err != nil {
			return nil, err
		}
		accts = append(accts, acct)
	}
	return accts, nil
}

func (s *PostgresService) ensureAccountShard(ctx context.Context, cmd CreateAccountCmd, shardIdx int) (*Account, error) {
	if _, err := s.calc.Spec(cmd.Currency); err != nil {
		return nil, err
	}
	newID := uuid.New().String()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO accounts (
			id, owner_type, owner_id, account_type, purpose, currency,
			shard_index, cached_balance, allow_negative, last_entry_hash, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 0, $8, $9, 'ACTIVE')
		ON CONFLICT (owner_type, owner_id, purpose, currency, shard_index) DO NOTHING
	`, newID, cmd.OwnerType, cmd.OwnerID, string(cmd.AccountType), string(cmd.Purpose),
		string(cmd.Currency), shardIdx, cmd.AllowNegative, GenesisEntryHash)
	if err != nil {
		return nil, fmt.Errorf("ledger: ensure account: %w", err)
	}
	return s.getAccountShard(ctx, cmd.OwnerType, cmd.OwnerID, cmd.Purpose, cmd.Currency, shardIdx)
}

func (s *PostgresService) GetAccount(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency) (*Account, error) {
	return s.getAccountShard(ctx, ownerType, ownerID, purpose, currency, 0)
}

func (s *PostgresService) getAccountShard(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency, shardIdx int) (*Account, error) {
	var a Account
	var acctType, purp, curr, status string
	var bal int64
	err := s.pool.QueryRow(ctx, `
		SELECT id, owner_type, owner_id, account_type, purpose, TRIM(currency),
			shard_index, cached_balance, allow_negative, last_entry_hash, status, version, created_at
		FROM accounts
		WHERE owner_type = $1 AND owner_id = $2 AND purpose = $3 AND currency = $4 AND shard_index = $5
	`, ownerType, ownerID, string(purpose), string(currency), shardIdx).Scan(
		&a.ID, &a.OwnerType, &a.OwnerID, &acctType, &purp, &curr,
		&a.ShardIndex, &bal, &a.AllowNegative, &a.LastEntryHash, &status, &a.Version, &a.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	a.AccountType = AccountType(acctType)
	a.Purpose = AccountPurpose(purp)
	a.Currency = money.Currency(curr)
	a.CachedBalance = money.Money{Amount: bal, Currency: a.Currency}
	a.Status = AccountStatus(status)
	return &a, nil
}

func (s *PostgresService) PickShardAccount(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency, routingKey string) (*Account, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, owner_type, owner_id, account_type, purpose, TRIM(currency),
			shard_index, cached_balance, allow_negative, last_entry_hash, status, version, created_at
		FROM accounts
		WHERE owner_type = $1 AND owner_id = $2 AND purpose = $3 AND currency = $4
		ORDER BY shard_index ASC
	`, ownerType, ownerID, string(purpose), string(currency))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var shards []*Account
	for rows.Next() {
		var a Account
		var acctType, purp, curr, status string
		var bal int64
		if err := rows.Scan(
			&a.ID, &a.OwnerType, &a.OwnerID, &acctType, &purp, &curr,
			&a.ShardIndex, &bal, &a.AllowNegative, &a.LastEntryHash, &status, &a.Version, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		a.AccountType = AccountType(acctType)
		a.Purpose = AccountPurpose(purp)
		a.Currency = money.Currency(curr)
		a.CachedBalance = money.Money{Amount: bal, Currency: a.Currency}
		a.Status = AccountStatus(status)
		shards = append(shards, &a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(shards) == 0 {
		return nil, ErrAccountNotFound
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(routingKey))
	chosen := int(h.Sum32()) % len(shards)
	return shards[chosen], nil
}

func (s *PostgresService) GetConsolidatedBalance(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency) (money.Money, error) {
	if _, err := s.calc.Spec(currency); err != nil {
		return money.Money{}, err
	}
	var sum int64
	var count int
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*), COALESCE(SUM(cached_balance), 0)	
		FROM accounts
		WHERE owner_type = $1 AND owner_id = $2 AND purpose = $3 AND currency = $4
	`, ownerType, ownerID, string(purpose), string(currency)).Scan(&count, &sum); err != nil {
		return money.Money{}, nil
	}
	if count == 0 {
		return money.Money{}, ErrAccountNotFound
	}
	return money.Money{Amount: sum, Currency: currency}, nil
}

func (s *PostgresService) PostJournal(ctx context.Context, cmd PostJournalCmd) (*Journal, error) {
	if strings.TrimSpace(cmd.IdempotencyKey) == "" {
		return nil, errors.New("ledger: idempotency_key is required")
	}
	if _, err := s.calc.Spec(cmd.Currency); err != nil {
		return nil, err
	}
	if len(cmd.Entries) < 2 {
		return nil, errors.New("ledger: journal requires at least 2 entry lines")
	}

	totalDebit := new(big.Int)
	totalCredit := new(big.Int)
	uniqueAccounts := make(map[string]struct{}, len(cmd.Entries))

	for _, line := range cmd.Entries {
		if line.AccountID == "" {
			return nil, errors.New("ledger: empty account_id in entry")
		}
		if line.Amount <= 0 {
			return nil, errors.New("ledger: entry amount must be strictly postive")
		}
		switch line.Direction {
		case Debit:
			totalDebit.Add(totalDebit, big.NewInt(line.Amount))
		case Credit:
			totalCredit.Add(totalCredit, big.NewInt(line.Amount))

		default:
			return nil, fmt.Errorf("ledger: invalid direction %q", line.Direction)
		}
		uniqueAccounts[line.AccountID] = struct{}{}
	}
	if totalCredit.Cmp(totalDebit) != 0 {
		return nil, fmt.Errorf("%w: debit=%s credit=%s", ErrUnbalancedJournal, totalDebit.String(), totalCredit.String())
	}

	if existing, err := s.getJournalByIdempotencyKey(ctx, cmd.IdempotencyKey); err == nil {
		return existing, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	sortedIDs := make([]string, 0, len(uniqueAccounts))
	for id := range uniqueAccounts {
		sortedIDs = append(sortedIDs, id)
	}
	slices.Sort(sortedIDs)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	type lockedAcctState struct {
		acctType      AccountType
		currency      money.Currency
		balance       int64
		allowNegative bool
		entrySeq      int64
		lastHash      string
		status        AccountStatus
		dirty         bool
	}
	locked := make(map[string]*lockedAcctState, len(sortedIDs))
	for _, id := range sortedIDs {
		var st lockedAcctState
		var acctTypeStr, currStr, statusStr string
		err := tx.QueryRow(ctx, `
			SELECT account_type, TRIM(currency), cached_balance, allow_negative, entry_seq, last_entry_hash, status
			FROM accounts
			WHERE id = $1
			FOR UPDATE
		`, id).Scan(&acctTypeStr, &currStr, &st.balance, &st.allowNegative, &st.entrySeq, &st.lastHash, &statusStr)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrAccountNotFound, id)
		}
		if err != nil {
			return nil, err
		}
		st.acctType = AccountType(acctTypeStr)
		st.currency = money.Currency(currStr)
		st.status = AccountStatus(statusStr)
		if st.currency != cmd.Currency {
			return nil, fmt.Errorf("%w: account %s is %s, journal is %s", ErrCurrencyMismatchLedger(st.currency, cmd.Currency), id, st.currency, cmd.Currency)
		}
		locked[id] = &st
	}

	journal := &Journal{
		ID:             uuid.New().String(),
		IdempotencyKey: cmd.IdempotencyKey,
		BizType:        cmd.BizType,
		BizOrderID:     cmd.BizOrderID,
		Currency:       cmd.Currency,
		Description:    cmd.Description,
		Entries:        make([]LedgerEntry, 0, len(cmd.Entries)),
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO journal_transactions (id, idempotency_key, biz_type, biz_order_id, currency, description)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (idempotency_key) DO NOTHING
		RETURNING created_at
	`, journal.ID, journal.IdempotencyKey, journal.BizType, journal.BizOrderID, string(journal.Currency), journal.Description).Scan(&journal.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		return s.getJournalByIdempotencyKey(ctx, cmd.IdempotencyKey)
	}
	if err != nil {
		return nil, err
	}

	for _, line := range cmd.Entries {
		st := locked[line.AccountID]
		delta := computeSignedDelta(st.acctType, line.Direction, line.Amount)

		if st.status == AccountFrozen && delta < 0 {
			return nil, fmt.Errorf("%w: account %s", ErrAccountFrozen, line.AccountID)
		}
		if (delta > 0 && st.balance > math.MaxInt64-delta) || (delta < 0 && st.balance < math.MinInt64-delta) {
			return nil, money.ErrArithmeticOverflow
		}

		newBal := st.balance + delta
		if !st.allowNegative && newBal < 0 {
			return nil, fmt.Errorf("%w: account %s current=%d delta=%d", ErrInsufficientFunds, line.AccountID, st.balance, delta)
		}

		prevHash := st.lastHash
		seqNo := st.entrySeq + 1
		entryHash := computeEntryHash(prevHash, journal.ID, line.AccountID, seqNo, line.Direction, line.Amount, newBal)

		entry := LedgerEntry{
			ID:           uuid.New().String(),
			JournalID:    journal.ID,
			AccountID:    line.AccountID,
			SeqNo:        seqNo,
			Direction:    line.Direction,
			Amount:       line.Amount,
			BalanceAfter: newBal,
			PreEntryHash: prevHash,
			EntryHash:    entryHash,
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO ledger_entries (
				id, journal_id, account_id, seq_no, direction, amount, balance_after, prev_entry_hash, entry_hash
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING created_at
		`, entry.ID, entry.JournalID, entry.AccountID, entry.SeqNo, string(entry.Direction),
			entry.Amount, entry.BalanceAfter, entry.PreEntryHash, entry.EntryHash).Scan(&entry.CreatedAt); err != nil {
			return nil, err
		}

		st.balance = newBal
		st.entrySeq = seqNo
		st.lastHash = entryHash
		st.dirty = true
		journal.Entries = append(journal.Entries, entry)
	}

	for _, id := range sortedIDs {
		st := locked[id]
		if !st.dirty {
			continue
		}
		if _, err := tx.Exec(ctx, `
			UPDATE accounts
			SET cached_balance = $1, entry_seq = $2, last_entry_hash = $3, version = version + 1, updated_at = NOW()
			WHERE id = $4
		`, st.balance, st.entrySeq, st.lastHash, id); err != nil {
			return nil, err
		}
	}

	if s.outbox != nil {
		payload, err := json.Marshal(map[string]any{
			"journal_id":   journal.ID,
			"biz_type":     journal.BizType,
			"biz_order_id": journal.BizOrderID,
			"currency":     journal.Currency,
		})
		if err != nil {
			return nil, err
		}
		if err := s.outbox.AppendTx(ctx, outbox.WrapPgxTx(tx), outbox.Event{
			AggregateType: "JOURNAL",
			AggregateID:   journal.ID,
			EventType:     "LEDGER.POSTED",
			Payload:       payload,
		}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return journal, nil
}

func (s *PostgresService) SetAccountStatus(ctx context.Context, accountID string, status AccountStatus, reason string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE accounts
		SET status = $1, freeze_reason = $2, version = version + 1, updated_at = NOW()
		WHERE id = $3
	`, string(status), reason, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAccountNotFound
	}
	return nil
}

func (s *PostgresService) VerifyAccountIntegrity(ctx context.Context, accountID string) (*ChainVerifyResult, error) {
	var acctTypeStr, headHash string
	var cachedBal, expectedTotalSeq int64
	err := s.pool.QueryRow(ctx, `
		SELECT account_type, cached_balance, entry_seq, last_entry_hash
		FROM accounts WHERE id = $1
	`, accountID).Scan(&acctTypeStr, &cachedBal, &expectedTotalSeq, &headHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAccountNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT journal_id, seq_no, direction, amount, balance_after, prev_entry_hash, entry_hash
		FROM ledger_entries
		WHERE account_id = $1
		ORDER BY seq_no ASC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	acctType := AccountType(acctTypeStr)
	var runningBal int64
	var expectedSeq int64 = 1
	prevHash := GenesisEntryHash
	var count int64

	for rows.Next() {
		var journalID, dirStr, rowPrevHash, rowEntryHash string
		var seqNo, amt, balAfter int64
		if err := rows.Scan(&journalID, &seqNo, &dirStr, &amt, &balAfter, &rowPrevHash, &rowEntryHash); err != nil {
			return nil, err
		}
		count++
		dir := Direction(dirStr)
		runningBal += computeSignedDelta(acctType, dir, amt)
		recomputedHash := computeEntryHash(prevHash, journalID, accountID, seqNo, dir, amt, runningBal)

		if seqNo != expectedSeq || rowPrevHash != prevHash || balAfter != runningBal || rowEntryHash != recomputedHash {
			return &ChainVerifyResult{
				AccountID:       accountID,
				CheckedEntries:  count,
				ComputedBalance: runningBal,
				Cachedbalance:   cachedBal,
				IsChainValid:    false,
				BrokenAtSeqNo:   expectedSeq,
			}, nil
		}
		prevHash = recomputedHash
		expectedSeq++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if count != expectedTotalSeq || prevHash != headHash || runningBal != cachedBal {
		return &ChainVerifyResult{
			AccountID:       accountID,
			CheckedEntries:  count,
			ComputedBalance: runningBal,
			Cachedbalance:   cachedBal,
			IsChainValid:    false,
			BrokenAtSeqNo:   count + 1,
		}, nil
	}

	return &ChainVerifyResult{
		AccountID:       accountID,
		CheckedEntries:  count,
		ComputedBalance: runningBal,
		Cachedbalance:   cachedBal,
		IsChainValid:    true,
	}, nil
}

func (s *PostgresService) getJournalByIdempotencyKey(ctx context.Context, idemKey string) (*Journal, error) {
	var j Journal
	var currStr string
	err := s.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, biz_type, biz_order_id, TRIM(currency), description, created_at
		FROM journal_transactions
		WHERE idempotency_key = $1
	`, idemKey).Scan(&j.ID, &j.IdempotencyKey, &j.BizType, &j.BizOrderID, &currStr, &j.Description, &j.CreatedAt)
	if err != nil {
		return nil, err
	}
	j.Currency = money.Currency(currStr)

	rows, err := s.pool.Query(ctx, `
		SELECT id, journal_id, account_id, seq_no, direction, amount, balance_after, prev_entry_hash, entry_hash, created_at
		FROM ledger_entries
		WHERE journal_id = $1
		ORDER BY seq_no ASC, id ASC
	`, j.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var e LedgerEntry
		var dirStr string
		if err := rows.Scan(
			&e.ID, &e.JournalID, &e.AccountID, &e.SeqNo, &dirStr,
			&e.Amount, &e.BalanceAfter, &e.PreEntryHash, &e.EntryHash, &e.CreatedAt,
		); err != nil {
			return nil, err
		}
		e.Direction = Direction(dirStr)
		j.Entries = append(j.Entries, e)
	}
	return &j, rows.Err()
}

func computeSignedDelta(acctType AccountType, dir Direction, amount int64) int64 {
	isDebitPositive := acctType == TypeAsset || acctType == TypeExpense
	if (isDebitPositive && dir == Debit) || (!isDebitPositive && dir == Credit) {
		return amount
	}
	return -amount
}

func computeEntryHash(prevHash, journalID, accountID string, seqNo int64, dir Direction, amount, balanceAfter int64) string {
	raw := fmt.Sprintf("%s|%s|%s|%d|%s|%d|%d", prevHash, journalID, accountID, seqNo, dir, amount, balanceAfter)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func ErrCurrencyMismatchLedger(a, b money.Currency) error {
	return fmt.Errorf("%w: %s vs %s", money.ErrCurrencyMismatch, a, b)
}
