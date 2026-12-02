// Package pembayaran records payments of PBB-P2 bills.
package pembayaran

import (
	"fmt"
	"regexp"
	"time"

	"ebayar/internal/platform/apperr"
)

// Pembayaran is one successful payment. Money is in whole Rupiah.
// KodeInsentif is nil when no incentive was used.
type Pembayaran struct {
	NTPD         string
	KodeBayar    string
	KodeInsentif *string
	Pokok        int64
	Potongan     int64
	Denda        int64
	TotalBayar   int64
	DibayarPada  time.Time
}

// Business errors of this package.
var (
	ErrJumlahBayarWajib      = apperr.New(apperr.Invalid, "VALIDASI_GAGAL", "jumlah_bayar wajib diisi")
	ErrKodeInsentifKosong    = apperr.New(apperr.Invalid, "VALIDASI_GAGAL", "kode_insentif tidak boleh kosong; hilangkan field atau isi null jika tidak memakai insentif")
	ErrIdempotencyKeyWajib   = apperr.New(apperr.Invalid, "IDEMPOTENCY_KEY_WAJIB", "Header Idempotency-Key wajib diisi (1-64 karakter: huruf, angka, - atau _)")
	ErrIdempotencyKeyDipakai = apperr.New(apperr.Unprocessable, "IDEMPOTENCY_KEY_DIPAKAI", "Idempotency-Key sudah dipakai untuk request lain")
	ErrJumlahTidakSesuai     = apperr.New(apperr.Unprocessable, "JUMLAH_TIDAK_SESUAI", "Jumlah bayar tidak sesuai dengan total tagihan")
)

var idempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidIdempotencyKey reports whether key has the Idempotency-Key format.
func ValidIdempotencyKey(key string) bool {
	return idempotencyKeyPattern.MatchString(key)
}

// FormatNTPD builds an NTPD from the WIB payment date and a sequence number,
// e.g. NTPD2509010000001.
// shortcut: seq past 9,999,999 makes the NTPD one digit longer; reset the sequence yearly if that matters.
func FormatNTPD(tanggalWIB time.Time, seq int64) string {
	return fmt.Sprintf("NTPD%s%07d", tanggalWIB.Format("060102"), seq)
}
