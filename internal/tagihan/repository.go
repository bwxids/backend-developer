package tagihan

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository reads and writes bills in PostgreSQL.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository creates a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// GetByKodeBayar loads one bill. It returns ErrTidakDitemukan when the bill
// does not exist.
func (r *Repository) GetByKodeBayar(ctx context.Context, kodeBayar string) (Tagihan, error) {
	var t Tagihan
	err := r.db.QueryRow(ctx, `
		SELECT kode_bayar, nop, npwpd, nama_wp, tahun_pajak, pokok, jatuh_tempo, status
		FROM tagihan
		WHERE kode_bayar = $1`, kodeBayar,
	).Scan(&t.KodeBayar, &t.NOP, &t.NPWPD, &t.NamaWP, &t.TahunPajak, &t.Pokok, &t.JatuhTempo, &t.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tagihan{}, ErrTidakDitemukan
	}
	if err != nil {
		return Tagihan{}, fmt.Errorf("get tagihan %s: %w", kodeBayar, err)
	}
	return t, nil
}

// TandaiLunas marks the bill paid inside tx. It returns ErrSudahLunas when
// the bill is already paid, e.g. by a concurrent request; the caller must
// roll back tx.
func TandaiLunas(ctx context.Context, tx pgx.Tx, kodeBayar string) error {
	tag, err := tx.Exec(ctx, `
		UPDATE tagihan SET status = 'LUNAS'
		WHERE kode_bayar = $1 AND status = 'BELUM_BAYAR'`, kodeBayar)
	if err != nil {
		return fmt.Errorf("tandai lunas tagihan %s: %w", kodeBayar, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSudahLunas
	}
	return nil
}
