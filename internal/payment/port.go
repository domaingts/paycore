package payment

import (
	"context"

	"github.com/domaingts/paycore/pkg/money"
)

type CreatePaymentInput struct {
	IdempotencyKey string
	MerchantID     string
	PayerID        string
	CardToken      string
	Amount         money.Money
	CaptureMode    string
	ClientIP       string
	DeviceID       string
}

type PaymentDTO struct {
	PaymentID string
	Status    string
	Amount    money.Money
}

type Service interface {
	CreatePament(ctx context.Context, in CreatePaymentInput) (*PaymentDTO, error)
	CapturePayment(ctx context.Context, idempotencyKey, paymentID string, amount money.Money) (*PaymentDTO, error)
	RefundPayment(ctx context.Context, idempotencyKey, paymentID string, amount money.Money, reason string) (*PaymentDTO, error)
	GetPayment(ctx context.Context, paymentID string) (*PaymentDTO, error)

	HandleProviderWebhook(ctx context.Context, providerName string, rawPaylod []byte, signature string) error
}
