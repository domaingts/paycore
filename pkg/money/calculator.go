package money

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
)

const bpsDenominator = 10_000

var supportedCurrencies = map[Currency]CurrencySpec{
	USD: {Code: USD, Symbol: "$", Exponent: 2},
	CNY: {Code: CNY, Symbol: "¥", Exponent: 2},
	JPY: {Code: JPY, Symbol: "¥", Exponent: 0},
}

type StandardCalculator struct{}

func NewCalculator() *StandardCalculator {
	return &StandardCalculator{}
}

var Default Calculator = NewCalculator()

func (c *StandardCalculator) Spec(curr Currency) (CurrencySpec, error) {
	spec, ok := supportedCurrencies[curr]
	if !ok {
		return CurrencySpec{}, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, curr)
	}
	return spec, nil
}

func (c *StandardCalculator) New(amount int64, curr Currency) (Money, error) {
	if _, err := c.Spec(curr); err != nil {
		return Money{}, err
	}
	return Money{Currency: curr, Amount: amount}, nil
}

func (c *StandardCalculator) Add(a, b Money) (Money, error) {
	if err := c.ensureSameCurrency(a, b); err != nil {
		return Money{}, err
	}
	if (b.Amount > 0 && a.Amount > math.MaxInt64-b.Amount) ||
		(b.Amount < 0 && a.Amount < math.MinInt64-b.Amount) {
		return Money{}, ErrArithmeticOverflow
	}
	return Money{Amount: a.Amount + b.Amount, Currency: a.Currency}, nil
}

func (c *StandardCalculator) Sub(a, b Money) (Money, error) {
	if err := c.ensureSameCurrency(a, b); err != nil {
		return Money{}, err
	}
	if (b.Amount < 0 && a.Amount > math.MaxInt64+b.Amount) ||
		(b.Amount > 0 && a.Amount < math.MinInt64+b.Amount) {
		return Money{}, ErrArithmeticOverflow
	}
	return Money{Amount: a.Amount - b.Amount, Currency: a.Currency}, nil
}

func (c *StandardCalculator) MultiplyBps(m Money, bps int64) (Money, error) {
	if _, err := c.Spec(m.Currency); err != nil {
		return Money{}, err
	}
	if m.Amount == 0 || bps == 0 {
		return Money{Amount: 0, Currency: m.Currency}, nil
	}

	isNegative := (m.Amount < 0) != (bps < 0)

	absAmount := new(big.Int).Abs(big.NewInt(m.Amount))
	absBps := new(big.Int).Abs(big.NewInt(bps))
	denom := big.NewInt(bpsDenominator)

	numberator := new(big.Int).Mul(absAmount, absBps)
	quotient, remainder := new(big.Int).QuoRem(numberator, denom, new(big.Int))

	twiceRem := new(big.Int).Lsh(remainder, 1)
	cmp := twiceRem.Cmp(denom)
	if cmp > 0 {
		quotient.Add(quotient, big.NewInt(1))
	} else if cmp == 0 {
		if quotient.Bit(0) == 1 {
			quotient.Add(quotient, big.NewInt(1))
		}
	}

	if isNegative {
		quotient.Neg(quotient)
	}
	if !quotient.IsInt64() {
		return Money{}, ErrArithmeticOverflow
	}
	return Money{Amount: quotient.Int64(), Currency: m.Currency}, nil
}

func (c *StandardCalculator) Allocate(total Money, ratios []int64) ([]Money, error) {
	if _, err := c.Spec(total.Currency); err != nil {
		return nil, err
	}
	if len(ratios) == 0 {
		return nil, ErrDivisionbyZero
	}

	sumRatio := new(big.Int)
	for _, r := range ratios {
		if r < 0 {
			return nil, ErrNegativeAllocation
		}
		sumRatio.Add(sumRatio, big.NewInt(r))
	}
	if sumRatio.Sign() == 0 {
		return nil, ErrNegativeAllocation
	}

	isNegative := total.Amount < 0
	absTotal := new(big.Int).Abs(big.NewInt(total.Amount))

	type remainderRank struct {
		index int
		rem   *big.Int
	}

	shares := make([]*big.Int, len(ratios))
	ranks := make([]remainderRank, len(ratios))
	allocatedSum := new(big.Int)

	for i, r := range ratios {
		num := new(big.Int).Mul(absTotal, big.NewInt(r))
		q, rem := new(big.Int).QuoRem(num, sumRatio, new(big.Int))
		shares[i] = q
		ranks[i] = remainderRank{index: i, rem: rem}
		allocatedSum.Add(allocatedSum, q)
	}

	leftover := int(new(big.Int).Sub(absTotal, allocatedSum).Int64())

	slices.SortFunc(ranks, func(a, b remainderRank) int {
		if cmp := b.rem.Cmp(a.rem); cmp != 0 {
			return cmp
		}
		return a.index - b.index
	})

	one := big.NewInt(1)
	for i := range leftover {
		shares[ranks[i].index].Add(shares[ranks[i].index], one)
	}

	result := make([]Money, len(ratios))

	for i, s := range shares {
		if isNegative {
			s.Neg(s)
		}
		result[i] = Money{Amount: s.Int64(), Currency: total.Currency}
	}
	return result, nil
}

func (c *StandardCalculator) FormatDisplay(m Money) string {
	spec, err := c.Spec(m.Currency)
	if err != nil {
		return fmt.Sprintf("%d %s", m.Amount, m.Currency)
	}

	sign := ""
	if m.Amount < 0 {
		sign = "-"
	}

	absDigits := new(big.Int).Abs(big.NewInt(m.Amount)).String()

	if spec.Exponent == 0 {
		return sign + spec.Symbol + absDigits
	}

	if len(absDigits) <= spec.Exponent {
		absDigits = strings.Repeat("0", spec.Exponent-len(absDigits)+1) + absDigits
	}
	splitIdx := len(absDigits) - spec.Exponent
	return sign + spec.Symbol + absDigits[:splitIdx] + "." + absDigits[splitIdx:]
}

func (c *StandardCalculator) ensureSameCurrency(a, b Money) error {
	if _, err := c.Spec(a.Currency); err != nil {
		return err
	}
	if a.Currency != b.Currency {
		return fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, a.Currency, b.Currency)
	}
	return nil
}
