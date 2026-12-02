-- 002_pembayaran.sql — incentive usage, payments and idempotency keys.

-- Successful payments that used the program. The CHECK makes the quota a hard
-- limit at the database level (docs/requirements.md §4 rule 6).
ALTER TABLE program_insentif
    ADD COLUMN terpakai INTEGER NOT NULL DEFAULT 0
    CHECK (terpakai >= 0 AND terpakai <= kuota);

-- One row per (program, WP): the primary key enforces "one use per npwpd".
CREATE TABLE pemakaian_insentif (
    kode_insentif TEXT NOT NULL REFERENCES program_insentif (kode),
    npwpd         TEXT NOT NULL,
    kode_bayar    TEXT NOT NULL UNIQUE REFERENCES tagihan (kode_bayar),
    PRIMARY KEY (kode_insentif, npwpd)
);

CREATE SEQUENCE ntpd_seq;

CREATE TABLE pembayaran (
    ntpd          TEXT        PRIMARY KEY,
    kode_bayar    TEXT        NOT NULL UNIQUE REFERENCES tagihan (kode_bayar),
    kode_insentif TEXT        NULL REFERENCES program_insentif (kode),
    pokok         BIGINT      NOT NULL,
    potongan      BIGINT      NOT NULL,
    denda         BIGINT      NOT NULL,
    total_bayar   BIGINT      NOT NULL,
    dibayar_pada  TIMESTAMPTZ NOT NULL
);

-- Only successful responses are stored, so a failed request can be retried
-- with the same key.
CREATE TABLE idempotency_key (
    key           TEXT        PRIMARY KEY,
    request_hash  TEXT        NOT NULL,
    response_body BYTEA       NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
