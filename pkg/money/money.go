package money

import "fmt"

type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

func New(amount int64, currency string) (Money, error) {
	if len(currency) != 3 {
		return Money{}, fmt.Errorf("invalid ISO 4217 currenc: %s", currency)
	}
	return Money{Amount: amount, Currency: currency}, nil
}

func (m Money) IsPositive() bool { return m.Amount > 0 }
