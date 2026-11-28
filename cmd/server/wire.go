package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/domaingts/paycore/internal/payment"
	"github.com/domaingts/paycore/internal/recon"
)

type Application struct {
	Payment payment.Service
	Recon   recon.Engine
}

func BuildApplication(pg *pgxpool.Pool, rdb *redis.Client, useRemoteLedger bool) *Application {
	return &Application{}
}
