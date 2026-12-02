package insentif

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository reads incentive programs from PostgreSQL.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository creates a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// GetByKode loads one program. It returns ErrTidakDitemukan when the program
// does not exist.
func (r *Repository) GetByKode(ctx context.Context, kode string) (Program, error) {
	var p Program
	err := r.db.QueryRow(ctx, `
		SELECT kode, nama, jenis, nilai, maks_potongan, min_pokok, kuota, terpakai, berlaku_mulai, berlaku_sampai
		FROM program_insentif
		WHERE kode = $1`, kode,
	).Scan(&p.Kode, &p.Nama, &p.Jenis, &p.Nilai, &p.MaksPotongan, &p.MinPokok, &p.Kuota, &p.Terpakai, &p.BerlakuMulai, &p.BerlakuSampai)
	if errors.Is(err, pgx.ErrNoRows) {
		return Program{}, ErrTidakDitemukan
	}
	if err != nil {
		return Program{}, fmt.Errorf("get program insentif %s: %w", kode, err)
	}
	return p, nil
}

// Periksa checks whether program kode can be used by npwpd on a bill with
// pokok on tanggal (a WIB calendar date) and returns the potongan. Checks run
// in the order of docs/requirements.md §7. It reads without locking; Pakai
// enforces the same rules again inside the payment transaction.
func (r *Repository) Periksa(ctx context.Context, kode, npwpd string, pokok int64, tanggal time.Time) (int64, error) {
	p, err := r.GetByKode(ctx, kode)
	if err != nil {
		return 0, err
	}
	if err := p.Cek(tanggal, pokok); err != nil {
		return 0, err
	}
	var dipakai bool
	err = r.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM pemakaian_insentif WHERE kode_insentif = $1 AND npwpd = $2)`,
		kode, npwpd,
	).Scan(&dipakai)
	if err != nil {
		return 0, fmt.Errorf("cek pemakaian insentif %s %s: %w", kode, npwpd, err)
	}
	if dipakai {
		return 0, ErrSudahDipakai
	}
	if p.Terpakai >= p.Kuota {
		return 0, ErrKuotaHabis
	}
	return p.HitungPotongan(pokok), nil
}

// Pakai records inside tx that npwpd used program kode for kodeBayar and
// takes one unit of quota. It returns ErrSudahDipakai or ErrKuotaHabis when a
// concurrent payment got there first; the caller must roll back tx.
func Pakai(ctx context.Context, tx pgx.Tx, kode, npwpd, kodeBayar string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO pemakaian_insentif (kode_insentif, npwpd, kode_bayar) VALUES ($1, $2, $3)`,
		kode, npwpd, kodeBayar)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return ErrSudahDipakai
	}
	if err != nil {
		return fmt.Errorf("insert pemakaian insentif %s %s: %w", kode, npwpd, err)
	}

	// The conditional update is atomic: the row lock serialises concurrent
	// payments, so terpakai can never pass kuota.
	tag, err := tx.Exec(ctx, `
		UPDATE program_insentif SET terpakai = terpakai + 1
		WHERE kode = $1 AND terpakai < kuota`, kode)
	if err != nil {
		return fmt.Errorf("ambil kuota insentif %s: %w", kode, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrKuotaHabis
	}
	return nil
}
