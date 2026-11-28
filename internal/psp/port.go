package psp

import (
	"context"
	"time"

	"github.com/domaingts/paycore/pkg/money"
)

type TxStatus string

const (
	StatusSucceeded      TxStatus = "SUCCEEDED"
	StatusDeclined       TxStatus = "DECLINED"
	StatusPendingUnknown TxStatus = "PENDING_UNKNOWN"
)

type ChargeInput struct {
	IdempotencyKey string
	PaymentID      string
	CardToken      string
	Amount         money.Money
	CaptureNow     bool
}

type ChannelResult struct {
	ProviderName  string
	ProviderTxnID string
	Status        TxStatus
	DeclineCode   string
	RawMessage    string
}

type RefundInput struct {
	IdempotencyKey      string
	originalProviderTxn string
	Amount              money.Money
}

type SettlementItem struct {
	ProviderTxnID string
	PaymentID     string
	GrossAmount   money.Money
	FeeAmount     money.Money
	SettledAt     time.Time
}

type Gateway interface {
	Charge(ctx context.Context, in ChargeInput) (*ChannelResult, error)
	Capture(ctx context.Context, idempotencyKey, providerTxnID string, amount money.Money) (*ChannelResult, error)
	Refund(ctx context.Context, in RefundInput) (*ChannelResult, error)
	QueryTransaction(ctx context.Context, idempotencyKey string) (*ChannelResult, error)
	FetchSettlements(ctx context.Context, providerName string, data time.Time)
}
