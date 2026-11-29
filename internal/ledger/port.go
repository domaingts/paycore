package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/domaingts/paycore/pkg/money"
)

var (
	ErrUnbalancedJournal = errors.New("ledger: total debit does not equal total credit")
	ErrInsufficientFunds = errors.New("ledger: insufficient account balance")
	ErrAccountFrozen     = errors.New("ledger: account is frozen and cannot be debited")
	ErrAccountNotFound   = errors.New("ledger: account not found")
	ErrHashChainBroken   = errors.New("ledger: cryptographic entry hash chain tampered")
)

type AccountType string

const (
	TypeAsset     AccountType = "ASSET"
	TypeLiability AccountType = "LIABILITY"
	TypeRevenue   AccountType = "REVENUE"
	TypeExpense   AccountType = "EXPENSE"
)

type AccountPurpose string

const (
	PurposeAvailable     AccountPurpose = "AVAILABLE"
	PurposePending       AccountPurpose = "PENDING"
	PurposeFrozen        AccountPurpose = "FROZEN"
	PurposeAuthHold      AccountPurpose = "AUTH_HOLD"
	PurposeOmnibusBank   AccountPurpose = "OMNIBUS_BANK"
	PurposePlatformFee   AccountPurpose = "PLATFORM_FEE"
	PurposeReconSuspense AccountPurpose = "RECON_SUSPENSE"
)

type AccountStatus string

const (
	AccountActive AccountStatus = "ACTIVE"
	AccountFrozen AccountStatus = "FROZEN"
)

type Direction string

const (
	Debit  Direction = "DEBIT"
	Credit Direction = "CREDIT"
)

type Account struct {
	ID            string
	OwnerType     string
	OwnerID       string
	AccountType   AccountType
	Purpose       AccountPurpose
	Currency      money.Currency
	ShardIndex    int
	CachedBalance money.Money
	AllowNegative bool
	LastEntryHash string
	Status        AccountStatus
	Version       int64
	CreatedAt     time.Time
}

type EntryLine struct {
	AccountID string
	Direction Direction
	Amount    int64
}

type PostJournalCmd struct {
	IdempotencyKey string
	BizType        string
	BizOrderID     string
	Currency       money.Currency
	Description    string
	Entries        []EntryLine
}

type LedgerEntry struct {
	ID           string
	JournalID    string
	AccountID    string
	SeqNo        int64
	Direction    Direction
	Amount       int64
	BalanceAfter int64
	PreEntryHash string
	EntryHash    string
	CreatedAt    time.Time
}

type Journal struct {
	ID             string
	IdempotencyKey string
	BizType        string
	BizOrderID     string
	Currency       money.Currency
	Description    string
	Entries        []LedgerEntry
	CreatedAt      time.Time
}

type CreateAccountCmd struct {
	OwnerType     string
	OwnerID       string
	AccountType   AccountType
	Purpose       AccountPurpose
	Currency      money.Currency
	AllowNegative bool
}

type ChainVerifyResult struct {
	AccountID       string
	CheckedEntries  int64
	ComputedBalance int64
	Cachedbalance   int64
	IsChainValid    bool
	BrokenAtSeqNo   int64
}

type Service interface {
	EnsureAccount(ctx context.Context, cmd CreateAccountCmd) (*Account, error)
	EnsureShardedAccounts(ctx context.Context, cmd CreateAccountCmd, shardCount int) ([]*Account, error)
	PickShardAccount(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency, routingKey string) (*Account, error)
	GetAccount(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency) (*Account, error)
	GetConsolidatedBalance(ctx context.Context, ownerType, ownerID string, purpose AccountPurpose, currency money.Currency) (money.Money, error)
	PostJournal(ctx context.Context, cmd PostJournalCmd) (*Journal, error)
	SetAccountStatus(ctx context.Context, accountID string, status AccountStatus, reason string) error
	VerifyAccountIntegrity(ctx context.Context, accountID string) (*ChainVerifyResult, error)
}
