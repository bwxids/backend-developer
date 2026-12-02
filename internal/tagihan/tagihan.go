// Package tagihan handles PBB-P2 tax bills (tagihan) and their late penalty.
package tagihan

import (
	"regexp"
	"time"

	"ebayar/internal/platform/apperr"
)

// Status is the payment status of a bill.
type Status string

// Bill statuses, as stored in tagihan.status.
const (
	StatusBelumBayar Status = "BELUM_BAYAR"
	StatusLunas      Status = "LUNAS"
)

// Tagihan is one PBB-P2 bill for one tax object (NOP) and one tax year.
// Pokok is in whole Rupiah. JatuhTempo is a WIB calendar date.
type Tagihan struct {
	KodeBayar  string
	NOP        string
	NPWPD      string
	NamaWP     string
	TahunPajak int
	Pokok      int64
	JatuhTempo time.Time
	Status     Status
}

// Business errors of this package.
var (
	ErrKodeBayarTidakValid = apperr.New(apperr.Invalid, "VALIDASI_GAGAL", "Kode bayar harus 16 digit angka")
	ErrTidakDitemukan      = apperr.New(apperr.NotFound, "TAGIHAN_TIDAK_DITEMUKAN", "Tagihan tidak ditemukan")
	ErrSudahLunas          = apperr.New(apperr.Conflict, "TAGIHAN_SUDAH_LUNAS", "Tagihan sudah lunas")
)

var kodeBayarPattern = regexp.MustCompile(`^[0-9]{16}$`)

// ValidKodeBayar reports whether kode has the kode bayar format (16 digits).
func ValidKodeBayar(kode string) bool {
	return kodeBayarPattern.MatchString(kode)
}
