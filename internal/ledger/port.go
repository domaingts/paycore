package ledger

import (
	"context"
	"time"

	"github.com/domaingts/paycore/pkg/money"
)

type Direction string

const (
	DirectionDebit  Direction = "DEBIT"
	DirectionCredit Direction = "CREDIT"
)

type EntryLeg struct {
	AccountID string
	Direction Direction
	Mone      money.Money
}

type PostJournalInput struct {
	IdempotencyKey string
	ReferenceType  string
	ReferenceID    string
	Description    string
	Legs           []EntryLeg
}

type PostJournalOutput struct {
	JournalID string
	Replayed  bool
}

type HoldFundsInput struct {
	IdempotencyKey string
	AccountID      string
	ReferenceID    string
	Money          money.Money
}

type BalanceSnapshot struct {
	AccountID string
	Available money.Money
	Pending   money.Money
}

type PostedLineRecord struct {
	JournalID     string
	ReferenceType string
	ReferenceID   string
	AccountID     string
	Direction     Direction
	Mone          money.Money
	PostedAt      time.Time
}

type Service interface {
	PostJournal(ctx context.Context, in PostJournalInput) (*PostJournalOutput, error)
	HoldFunds(ctx context.Context, in HoldFundsInput) (holdID string, err error)
	CaptureHold(ctx context.Context, idempotencyKey, holdID string, legs []EntryLeg) (*PostJournalOutput, error)
	ReleaseHold(ctx context.Context, idempotencyKey, holdID string) error
	GetBalance(ctx context.Context, accountID string) (*BalanceSnapshot, error)
	ListPostedLinesByWindow(ctx context.Context, accountID string, start, end time.Time) ([]PostedLineRecord, error)
}
