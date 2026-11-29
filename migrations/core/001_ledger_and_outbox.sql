-- 001_ledger_and_outbox.sql
CREATE TABLE IF NOT EXISTS accounts (
    id              UUID PRIMARY KEY,
    owner_type      VARCHAR(20) NOT NULL CHECK (owner_type IN ('SYSTEM', 'USER', 'MERCHANT')),
    owner_id        VARCHAR(64) NOT NULL,
    account_type    VARCHAR(20) NOT NULL CHECK (account_type IN ('ASSET', 'LIABILITY', 'REVENUE', 'EXPENSE')),
    purpose         VARCHAR(30) NOT NULL,
    currency        CHAR(3)     NOT NULL,
    shard_index     INT         NOT NULL DEFAULT 0 CHECK (shard_index >= 0),
    cached_balance  BIGINT      NOT NULL DEFAULT 0,
    allow_negative  BOOLEAN     NOT NULL DEFAULT FALSE,
    entry_seq       BIGINT      NOT NULL DEFAULT 0,
    last_entry_hash CHAR(64)    NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000',
    status          VARCHAR(16) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'FROZEN')),
    freeze_reason   TEXT        NOT NULL DEFAULT '',
    version         BIGINT      NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_accounts_non_negative CHECK (allow_negative OR cached_balance >= 0),
    CONSTRAINT uq_accounts_natural_key UNIQUE (owner_type, owner_id, purpose, currency, shard_index)
);

CREATE TABLE IF NOT EXISTS journal_transactions (
    id              UUID PRIMARY KEY,
    idempotency_key VARCHAR(128) NOT NULL UNIQUE,
    biz_type        VARCHAR(40)  NOT NULL,
    biz_order_id    VARCHAR(64)  NOT NULL,
    currency        CHAR(3)      NOT NULL,
    description     TEXT         NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_journals_biz_order ON journal_transactions (biz_type, biz_order_id);

CREATE TABLE IF NOT EXISTS ledger_entries (
    id              UUID PRIMARY KEY,
    journal_id      UUID        NOT NULL REFERENCES journal_transactions(id),
    account_id      UUID        NOT NULL REFERENCES accounts(id),
    seq_no          BIGINT      NOT NULL CHECK (seq_no > 0),
    direction       VARCHAR(6)  NOT NULL CHECK (direction IN ('DEBIT', 'CREDIT')),
    amount          BIGINT      NOT NULL CHECK (amount > 0),
    balance_after   BIGINT      NOT NULL,
    prev_entry_hash CHAR(64)    NOT NULL,
    entry_hash      CHAR(64)    NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_ledger_entries_account_seq UNIQUE (account_id, seq_no)
);
