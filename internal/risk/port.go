package risk

import (
	"context"

	"github.com/domaingts/paycore/pkg/money"
)

type Decision string

const (
	DecisionAllow        Decision = "ALLOW"
	DecisionChallenge3DS Decision = "CHALLENGE_3DS"
	DecisionReject       Decision = "REJECT"
)

type EvaluateInput struct {
	PaymentID     string
	PayerID       string
	MerchantID    string
	Amount        money.Money
	PaymentMethod string
	ClientIP      string
	DeviceID      string
}

type EvaluateOutput struct {
	Decision  Decision
	RiskScore int
	HitRules  []string
}

type Evaluator interface {
	EvaluatePayment(ctx context.Context, in EvaluateInput) (*EvaluateOutput, error)
}
