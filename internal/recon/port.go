package recon

import (
	"context"
	"time"
)

type ReconSumary struct {
	BatchID          string
	MatchedCount     int
	DiscrepancyCount int
	AutoAdjusted     int
}

type Engine interface {
	RunDailyReconciliation(ctx context.Context, providerName string, settlementDate time.Time) (*ReconSumary, error)
}
