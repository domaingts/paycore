package ledger

import (
	"context"
	"errors"
	"fmt"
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

func (s *PostgresService) ensureAccountShard(ctx context.Context, cmd CreateAccountCmd, shardIdx int) (*Account, error) {
	if _, err := s.calc.Spec(cmd.Currency); err != nil {
		return nil, err
	}
	newID := uuid.New().String()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO accounts (
			id, owner_type, owner_id, account_type, purpose, currency,
			shard_index, cached_balance, allow_negative, last_entry_hash, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'ACTIVE')
		ON CONFLICT (owner_type, owner_id, purpose, currency, shard_index) DO NOTHING
	`, newID, cmd.OwnerType, cmd.OwnerID, string(cmd.AccountType), string(cmd.Purpose),
		string(cmd.Currency), shardIdx, cmd.AllowNegative, GenesisEntryHash)
	if err != nil {
		return nil, fmt.Errorf("ledger: ensure account: %w", err)
	}
	return s.getAccountShard(ctx, cmd.OwnerType, cmd.OwnerID, cmd.Purpose, cmd.Currency, shardIdx)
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
