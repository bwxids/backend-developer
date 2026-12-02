package insentif

import (
	"testing"
	"time"
)

func tanggal(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestProgramAktif(t *testing.T) {
	p := Program{
		Kode:          "PBB10",
		BerlakuMulai:  tanggal(2025, 7, 1),
		BerlakuSampai: tanggal(2025, 8, 31),
	}
	cases := []struct {
		name    string
		tanggal time.Time
		want    bool
	}{
		{"before start", tanggal(2025, 6, 30), false},
		{"on start date", tanggal(2025, 7, 1), true},
		{"middle of period", tanggal(2025, 8, 15), true},
		{"after end", tanggal(2025, 9, 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.Aktif(tc.tanggal); got != tc.want {
				t.Fatalf("Aktif(%s) = %v, want %v", tc.tanggal.Format(time.DateOnly), got, tc.want)
			}
		})
	}
}

func TestProgramAktifIncludesLastDay(t *testing.T) {
	p := Program{BerlakuMulai: tanggal(2025, 7, 1), BerlakuSampai: tanggal(2025, 8, 31)}
	if !p.Aktif(tanggal(2025, 8, 31)) {
		t.Fatal("program must be active on berlaku_sampai (sampai dengan)")
	}
}

func TestProgramCek(t *testing.T) {
	p := Program{MinPokok: 100_000, BerlakuMulai: tanggal(2025, 7, 1), BerlakuSampai: tanggal(2025, 8, 31)}
	cases := []struct {
		name    string
		tanggal time.Time
		pokok   int64
		want    error
	}{
		{"ok on first day", tanggal(2025, 7, 1), 100_000, nil},
		{"ok on last day", tanggal(2025, 8, 31), 100_000, nil},
		{"before start", tanggal(2025, 6, 30), 100_000, ErrBelumBerlaku},
		{"after end", tanggal(2025, 9, 1), 100_000, ErrKedaluwarsa},
		{"below minimum", tanggal(2025, 8, 1), 99_999, ErrPokokDiBawahMinimum},
		{"date checked before minimum", tanggal(2025, 9, 1), 1, ErrKedaluwarsa},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.Cek(tc.tanggal, tc.pokok); got != tc.want {
				t.Fatalf("Cek = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHitungPotongan(t *testing.T) {
	rp := func(v int64) *int64 { return &v }
	cases := []struct {
		name  string
		p     Program
		pokok int64
		want  int64
	}{
		{"persen", Program{Jenis: JenisPersen, Nilai: 10}, 1_000_000, 100_000},
		{"persen rounded down", Program{Jenis: JenisPersen, Nilai: 10}, 1_234_567, 123_456},
		{"persen capped at 500rb by law", Program{Jenis: JenisPersen, Nilai: 10}, 12_500_000, 500_000},
		{"program cap smaller than law", Program{Jenis: JenisPersen, Nilai: 5, MaksPotongan: rp(250_000)}, 12_500_000, 250_000},
		{"program cap larger than law", Program{Jenis: JenisPersen, Nilai: 50, MaksPotongan: rp(2_000_000)}, 10_000_000, 500_000},
		{"nominal", Program{Jenis: JenisNominal, Nilai: 80_000}, 1_000_000, 80_000},
		{"nominal capped at 500rb by law", Program{Jenis: JenisNominal, Nilai: 750_000}, 10_000_000, 500_000},
		{"never more than pokok", Program{Jenis: JenisNominal, Nilai: 80_000}, 50_000, 50_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.p.HitungPotongan(tc.pokok); got != tc.want {
				t.Fatalf("HitungPotongan(%d) = %d, want %d", tc.pokok, got, tc.want)
			}
		})
	}
}
