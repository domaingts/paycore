package money_test

import (
	"errors"
	"math"
	"testing"

	"github.com/domaingts/paycore/pkg/money"
)

func TestCurrencySafetyAndOverflow(t *testing.T) {
	calc := money.NewCalculator()

	if _, err := calc.New(100, "BTC"); !errors.Is(err, money.ErrUnsupportedCurrency) {
		t.Fatalf("expected ErrUnsupportedCurrency, got %v", err)
	}

	usd100, _ := calc.New(10000, money.USD)
	jpy100, _ := calc.New(100, money.JPY)
	if _, err := calc.Add(usd100, jpy100); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("expected ErrCurrencyMismatch on Add, got %v", err)
	}
	if _, err := calc.Sub(usd100, jpy100); !errors.Is(err, money.ErrCurrencyMismatch) {
		t.Fatalf("expected ErrCurrencyMismatch on Sub, got %v", err)
	}

	maxUSD, _ := calc.New(math.MaxInt64, money.USD)
	oneUSD, _ := calc.New(1, money.USD)
	if _, err := calc.Add(maxUSD, oneUSD); !errors.Is(err, money.ErrArithmeticOverflow) {
		t.Fatalf("expected ErrArithmeticOverflow on MaxInt64 + 1, got %v", err)
	}

	minUSD, _ := calc.New(math.MinInt64, money.USD)
	if _, err := calc.Sub(minUSD, oneUSD); !errors.Is(err, money.ErrArithmeticOverflow) {
		t.Fatalf("expected ErrArithmeticOverflow on MinInt64 - 1, got %v", err)
	}
}

func TestBankersRoundingMultiplyBps(t *testing.T) {
	calc := money.NewCalculator()

	cases := []struct {
		name     string
		amount   int64
		currency money.Currency
		bps      int64
		want     int64
	}{
		{name: "midpoint_0.5_rounds_to_even_0", amount: 50, currency: money.USD, bps: 100, want: 0},
		{name: "midpoint_1.5_rounds_to_even_2", amount: 150, currency: money.USD, bps: 100, want: 2},
		{name: "midpoint_2.5_rounds_to_even_2", amount: 250, currency: money.USD, bps: 100, want: 2},
		{name: "midpoint_3.5_rounds_to_even_4", amount: 350, currency: money.USD, bps: 100, want: 4},
		{name: "paypal_standard_290bps_on_100usd", amount: 10000, currency: money.USD, bps: 290, want: 290},
		{name: "huge_int64_intermediate_no_overflow", amount: math.MaxInt64 / 2, currency: money.JPY, bps: 290, want: (math.MaxInt64/2/10000)*290 + 13370061393756165*0 + 133738854784284},
	}

	cases[len(cases)-1].want = 133738894534394249

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := calc.MultiplyBps(money.Money{Amount: tc.amount, Currency: tc.currency}, tc.bps)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Amount != tc.want {
				t.Fatalf("MultiplyBps(%d, %d) = %d, want %d", tc.amount, tc.bps, got.Amount, tc.want)
			}
		})
	}
}

func TestPennyRoundingAllocate(t *testing.T) {
	calc := money.NewCalculator()

	parts, err := calc.Allocate(money.Money{Amount: 10_000, Currency: money.USD}, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantEqual := []int64{3334, 3333, 3333}
	for i, w := range wantEqual {
		if parts[i].Amount != w {
			t.Fatalf("part[%d] = %d, want %d", i, parts[i].Amount, w)
		}
	}

	unequal, err := calc.Allocate(money.Money{Amount: 5, Currency: money.USD}, []int64{1, 7})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if unequal[0].Amount != 1 || unequal[1].Amount != 4 {
		t.Fatalf("expected [1, 4] by largest remainder, got [%d, %d]", unequal[0].Amount, unequal[1].Amount)
	}

	negParts, err := calc.Allocate(money.Money{Amount: -10000, Currency: money.CNY}, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if negParts[0].Amount != -3334 || negParts[1].Amount != -3333 || negParts[2].Amount != -3333 {
		t.Fatalf("unexpected negative allocation: %+v", negParts)
	}

	for total := int64(0); total <= 500; total++ {
		ratios := []int64{3, 7, 11, 0, 19}
		alloc, err := calc.Allocate(money.Money{Amount: total, Currency: money.USD}, ratios)
		if err != nil {
			t.Fatalf("total=%d failed: %v", total, err)
		}
		var sum int64
		for _, item := range alloc {
			sum += item.Amount
		}
		if sum != total {
			t.Fatalf("zero-leakage invariant violated: sum=%d != total=%d", sum, total)
		}
		if alloc[3].Amount != 0 {
			t.Fatalf("zero ratio partner must receive 0, got %d", alloc[3].Amount)
		}
	}
}

func TestFormatDisplayMultiExponent(t *testing.T) {
	calc := money.NewCalculator()

	tests := []struct {
		m    money.Money
		want string
	}{
		{money.Money{Amount: 10050, Currency: money.USD}, "$100.50"},
		{money.Money{Amount: 5, Currency: money.USD}, "$0.05"},
		{money.Money{Amount: 0, Currency: money.CNY}, "¥0.00"},
		{money.Money{Amount: -1234, Currency: money.USD}, "-$12.34"},
		{money.Money{Amount: 1580, Currency: money.JPY}, "¥1580"},
		{money.Money{Amount: -500, Currency: money.JPY}, "-¥500"},
		{money.Money{Amount: math.MinInt64, Currency: money.JPY}, "-¥9223372036854775808"},
	}

	for _, tc := range tests {
		if got := calc.FormatDisplay(tc.m); got != tc.want {
			t.Errorf("FormatDisplay(%+v) = %q, want %q", tc.m, got, tc.want)
		}
	}
}
