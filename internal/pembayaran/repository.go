package pembayaran

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"ebayar/internal/insentif"
	"ebayar/internal/tagihan"
)

// errKeyBalapan means another request with the same Idempotency-Key committed
// first. The handler replays that request's stored response.
var errKeyBalapan = errors.New("idempotency key inserted by a concurrent request")

// Repository writes payments in PostgreSQL.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository creates a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// NextNTPD reserves a new NTPD for a payment on tanggalWIB.
func (r *Repository) NextNTPD(ctx context.Context, tanggalWIB time.Time) (string, error) {
	var seq int64
	if err := r.db.QueryRow(ctx, `SELECT nextval('ntpd_seq')`).Scan(&seq); err != nil {
		return "", fmt.Errorf("next ntpd: %w", err)
	}
	return FormatNTPD(tanggalWIB, seq), nil
}

// GetIdempotency returns the request hash and response body stored for key.
// found is false when the key has not been used successfully.
func (r *Repository) GetIdempotency(ctx context.Context, key string) (hash string, body []byte, found bool, err error) {
	err = r.db.QueryRow(ctx, `
		SELECT request_hash, response_body FROM idempotency_key WHERE key = $1`, key,
	).Scan(&hash, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, fmt.Errorf("get idempotency key %s: %w", key, err)
	}
	return hash, body, true, nil
}

// Simpan records p for the WP npwpd in one transaction together with the
// idempotency key and its response body. It re-checks every rule that a
// concurrent request could break (lunas, one use per WP, kuota), so nothing
// is written unless all of them hold.
func (r *Repository) Simpan(ctx context.Context, p Pembayaran, npwpd, key, hash string, body []byte) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin pembayaran %s: %w", p.KodeBayar, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	// First, so a concurrent retry with the same key waits here until this
	// transaction ends instead of paying twice.
	_, err = tx.Exec(ctx, `
		INSERT INTO idempotency_key (key, request_hash, response_body) VALUES ($1, $2, $3)`,
		key, hash, body)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return errKeyBalapan
	}
	if err != nil {
		return fmt.Errorf("insert idempotency key %s: %w", key, err)
	}

	if err := tagihan.TandaiLunas(ctx, tx, p.KodeBayar); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO pembayaran (ntpd, kode_bayar, kode_insentif, pokok, potongan, denda, total_bayar, dibayar_pada)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		p.NTPD, p.KodeBayar, p.KodeInsentif, p.Pokok, p.Potongan, p.Denda, p.TotalBayar, p.DibayarPada)
	if err != nil {
		return fmt.Errorf("insert pembayaran %s: %w", p.KodeBayar, err)
	}
	// Last before commit: the program row lock is held until commit, so take it as late as possible.
	// shortcut: one counter row per program caps throughput at ~1/commit latency per program; shard the counter if peak load exceeds that.
	if p.KodeInsentif != nil {
		if err := insentif.Pakai(ctx, tx, *p.KodeInsentif, npwpd, p.KodeBayar); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit pembayaran %s: %w", p.KodeBayar, err)
	}
	return nil
}
