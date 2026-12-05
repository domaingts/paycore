package vaultserver

import (
	"context"
	"log/slog"
	"time"

	"github.com/domaingts/paycore/pkg/money"
)

type TokenizeCardReq struct {
	HolderName string `json:"holder_name"`
	PAN        string `json:"pan"`
	ExpMonth   int    `json:"exp_month"`
	ExpYear    int    `json:"exp_year"`
	CVV        string `json:"cvv"`
}

func (r TokenizeCardReq) LogValue() slog.Value {
	last4 := "****"
	if len(r.PAN) >= 4 {
		last4 = r.PAN[len(r.PAN)-4:]
	}
	return slog.GroupValue(
		slog.String("holder_name", r.HolderName),
		slog.String("pan_masked", "****-****-****-"+last4),
		slog.String("cvv", "***"),
	)
}

type CardToken struct {
	Token       string    `json:"token"`
	Brand       string    `json:"brand"`
	Last4       string    `json:"last4"`
	ExpMonth    int       `json:"exp_month"`
	ExpYear     int       `json:"exp_year"`
	Fingerprint string    `json:"fingerprint"`
	CreatedAt   time.Time `json:"created_at"`
}

type BankTxStatus string

const (
	BanTxSucceeded   BankTxStatus = "SUCCEEDED"
	BandTxDeclined   BankTxStatus = "DECLINED"
	BandTxProcessing BankTxStatus = "PROCESSING"
)

type ChargeReq struct {
	AttemptID string      `json:"attempt_id"`
	CardToken string      `json:"card_token"`
	Amount    money.Money `json:"amount"`
}

type PayoutReq struct {
	AttemptID       string      `json:"attempt_id"`
	BankAccountMask string      `json:"bank_account_mask"`
	Amount          money.Money `json:"amount"`
}

type BankTxRecord struct {
	BankTxID    string       `json:"band_tx_id"`
	AttemptID   string       `json:"attempt_id"`
	TxType      string       `json:"tx_type"`
	Amount      money.Money  `json:"amount"`
	Status      BankTxStatus `json:"status"`
	DeclineCode string       `json:"decline_code,omitempty"`
	OmitFromCSV bool         `json:"-"`
	SettledDate string       `json:"settled_date"`
	CreatedAt   time.Time    `json:"created_at"`
}

type VaultService interface {
	Tokenize(ctx context.Context, req TokenizeCardReq) (*CardToken, error)
	GetMetadata(ctx context.Context, token string) (*CardToken, error)
}

type MockBankSerivce interface {
	Charge(ctx context.Context, req ChargeReq) (*BankTxRecord, error)
	Refund(ctx context.Context, attemptID, origAttemptID string, amount money.Money) (*BankTxRecord, error)
	Payout(ctx context.Context, req PayoutReq) (*BankTxRecord, error)

	QueryAttempt(ctx context.Context, attemptID string) (*BankTxRecord, error)
	ExportSettlementCSV(ctx context.Context, settledDate string) ([]byte, error)
}
