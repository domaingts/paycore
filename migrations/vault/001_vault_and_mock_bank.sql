-- 001_vault_and_mock_bank.sql
CREATE TABLE IF NOT EXISTS card_tokens (
    token           VARCHAR(64)  PRIMARY KEY,
    holder_name     VARCHAR(120) NOT NULL,
    pan_ciphertext  BYTEA        NOT NULL, -- AES-256-GCM(key, plaintext=PAN, aad=token)
    brand           VARCHAR(24)  NOT NULL,
    last4           CHAR(4)      NOT NULL,
    exp_month       INT          NOT NULL CHECK (exp_month BETWEEN 1 AND 12),
    exp_year        INT          NOT NULL CHECK (exp_year >= 2024),
    fingerprint     CHAR(64)     NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_card_tokens_fingerprint ON card_tokens (fingerprint);

CREATE TABLE IF NOT EXISTS mock_bank_txs (
    bank_tx_id      VARCHAR(64)  PRIMARY KEY,
    attempt_id      VARCHAR(128) NOT NULL UNIQUE,
    orig_attempt_id VARCHAR(128) NOT NULL DEFAULT '',
    tx_type         VARCHAR(16)  NOT NULL CHECK (tx_type IN ('CHARGE', 'REFUND', 'PAYOUT')),
    instrument_ref  VARCHAR(128) NOT NULL,
    currency        CHAR(3)      NOT NULL,
    amount          BIGINT       NOT NULL CHECK (amount > 0),
    status          VARCHAR(16)  NOT NULL CHECK (status IN ('SUCCEEDED', 'DECLINED', 'PROCESSING')),
    decline_code    VARCHAR(40)  NOT NULL DEFAULT '',
    client_illusion VARCHAR(24)  NOT NULL DEFAULT 'NONE',
    omit_from_csv   BOOLEAN      NOT NULL DEFAULT FALSE,
    settled_date    CHAR(10)     NOT NULL, -- YYYY-MM-DD
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_mock_bank_txs_settled_date ON mock_bank_txs (settled_date);
