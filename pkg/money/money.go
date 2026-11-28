package money

import "errors"

var (
	ErrUnsupportedCurrency = errors.New("money: unsupported ISO-4217 currency")
	ErrCurrencyMismatch    = errors.New("money: currency mismatch in arithmetic")
	ErrNegativeAllocation  = errors.New("money: invalid ratio for allocation")
	ErrDivisionbyZero      = errors.New("money: empty allocation ratios")
	ErrArithmeticOverflow  = errors.New("money: int64 arthmetic overflow")
)

type Currency string

const (
	USD Currency = "USD"
	CNY Currency = "CNY"
	JPY Currency = "JPY"
)

type CurrencySpec struct {
	Code     Currency
	Symbol   string
	Exponent int
}

type Money struct {
	Amount   int64    `json:"amount"`
	Currency Currency `json:"currency"`
}

type Calculator interface {
	Spec(c Currency) (CurrencySpec, error)
	New(amount int64, c Currency) (Money, error)
	Add(a, b Money) (Money, error)
	Sub(a, b Money) (Money, error)
	MultiplyBps(m Money, bps int64) (Money, error)
	Allocate(total Money, ratios []int64) ([]Money, error)
	FormatDisplay(m Money) string
}
