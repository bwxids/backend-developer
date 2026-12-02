// Package insentif handles PBB-P2 incentive programs (pengurangan pokok).
package insentif

import (
	"time"

	"ebayar/internal/platform/apperr"
)

// Jenis is the kind of reduction a program gives.
type Jenis string

// Program kinds, as stored in program_insentif.jenis.
const (
	JenisPersen  Jenis = "PERSEN"  // Nilai is a whole percentage, e.g. 10 = 10%
	JenisNominal Jenis = "NOMINAL" // Nilai is a fixed amount in Rupiah
)

// maksPotonganPerTagihan is the legal cap on potongan per bill, whatever the
// program says (docs/requirements.md §4 rule 2).
const maksPotonganPerTagihan int64 = 500_000

// Program is one incentive program. BerlakuMulai and BerlakuSampai are WIB
// calendar dates. MaksPotongan is nil when the row has no cap stored.
// Terpakai counts successful payments that used the program.
type Program struct {
	Kode          string
	Nama          string
	Jenis         Jenis
	Nilai         int64
	MaksPotongan  *int64
	MinPokok      int64
	Kuota         int
	Terpakai      int
	BerlakuMulai  time.Time
	BerlakuSampai time.Time
}

// Business errors of this package.
var (
	ErrTidakDitemukan      = apperr.New(apperr.NotFound, "INSENTIF_TIDAK_DITEMUKAN", "Kode insentif tidak ditemukan")
	ErrKodeWajib           = apperr.New(apperr.Invalid, "VALIDASI_GAGAL", "Kode insentif wajib diisi")
	ErrBelumBerlaku        = apperr.New(apperr.Unprocessable, "INSENTIF_BELUM_BERLAKU", "Program insentif belum berlaku")
	ErrKedaluwarsa         = apperr.New(apperr.Unprocessable, "INSENTIF_KEDALUWARSA", "Masa berlaku program insentif sudah berakhir")
	ErrPokokDiBawahMinimum = apperr.New(apperr.Unprocessable, "POKOK_DI_BAWAH_MINIMUM", "Pokok tagihan di bawah minimum program insentif")
	ErrSudahDipakai        = apperr.New(apperr.Conflict, "INSENTIF_SUDAH_DIPAKAI", "Wajib pajak sudah pernah memakai program insentif ini")
	ErrKuotaHabis          = apperr.New(apperr.Conflict, "KUOTA_HABIS", "Kuota program insentif sudah habis")
)

// Aktif reports whether the program can be used on tanggal, a WIB calendar
// date (see clock.TanggalWIB). Both BerlakuMulai and BerlakuSampai are
// inclusive ("sampai dengan").
func (p Program) Aktif(tanggal time.Time) bool {
	return !tanggal.Before(p.BerlakuMulai) && !tanggal.After(p.BerlakuSampai)
}

// Cek checks the rules that need no database: masa berlaku, then min_pokok,
// in the order of docs/requirements.md §7. tanggal is a WIB calendar date.
func (p Program) Cek(tanggal time.Time, pokok int64) error {
	switch {
	case tanggal.Before(p.BerlakuMulai):
		return ErrBelumBerlaku
	case tanggal.After(p.BerlakuSampai):
		return ErrKedaluwarsa
	case pokok < p.MinPokok:
		return ErrPokokDiBawahMinimum
	}
	return nil
}

// HitungPotongan returns the reduction for a bill with the given pokok:
// the program value, capped by MaksPotongan, by Rp500.000 and by pokok.
// PERSEN is rounded down to whole Rupiah.
func (p Program) HitungPotongan(pokok int64) int64 {
	potongan := p.Nilai
	if p.Jenis == JenisPersen {
		potongan = pokok * p.Nilai / 100
	}
	batas := maksPotonganPerTagihan
	if p.MaksPotongan != nil {
		batas = min(batas, *p.MaksPotongan)
	}
	return min(potongan, batas, pokok)
}
