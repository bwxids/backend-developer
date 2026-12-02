package insentif_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"ebayar/internal/platform/clock"
	"ebayar/internal/server"
	"ebayar/internal/testutil"
)

// wib builds a clock at the given WIB wall time.
func wib(y int, m time.Month, d, hh, mm int) clock.Fixed {
	return clock.Fixed{T: time.Date(y, m, d, hh, mm, 0, 0, clock.WIB)}
}

// 10:00 WIB, 20 Aug 2025: PBB10 and UMKM5 active, before the due date.
var duaPuluhAgustus = wib(2025, 8, 20, 10, 0)

func seed(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Exec(t, db, `
		INSERT INTO tagihan (kode_bayar, nop, npwpd, nama_wp, tahun_pajak, pokok, jatuh_tempo, status) VALUES
		('3171000000000001', '317101000100100010', 'P0000001', 'Budi Santoso',   2025,  1000000, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000002', '317101000100100020', 'P0000001', 'Budi Santoso',   2025, 12500000, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000004', '317402000200200040', 'P0000003', 'CV Maju Jaya',   2025,    85000, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000006', '317505000300300060', 'P0000005', 'Rahmat Hidayat', 2025,   750000, '2025-08-31', 'LUNAS')`)
	testutil.Exec(t, db, `
		INSERT INTO program_insentif (kode, nama, jenis, nilai, maks_potongan, min_pokok, kuota, berlaku_mulai, berlaku_sampai) VALUES
		('PBB10',     'Diskon 10%',      'PERSEN',  10,    NULL,   100000, 50000, '2025-07-01', '2025-08-31'),
		('MERDEKA80', 'Potongan 80rb',   'NOMINAL', 80000, NULL,   500000, 1000,  '2025-08-01', '2025-08-17'),
		('UMKM5',     'Insentif 5%',     'PERSEN',  5,     250000, 0,      10,    '2025-07-01', '2025-12-31'),
		('HABIS',     'Kuota habis',     'PERSEN',  10,    NULL,   0,      0,     '2025-07-01', '2025-12-31'),
		('NANTI',     'Belum berlaku',   'PERSEN',  10,    NULL,   0,      10,    '2025-09-01', '2025-12-31')`)
	return db
}

func post(t *testing.T, srv http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/insentif/validasi", strings.NewReader(body))
	srv.ServeHTTP(rec, req)
	return rec
}

type validasiBody struct {
	KodeBayar    string `json:"kode_bayar"`
	KodeInsentif string `json:"kode_insentif"`
	Pokok        int64  `json:"pokok"`
	Potongan     int64  `json:"potongan"`
	Denda        int64  `json:"denda"`
	TotalBayar   int64  `json:"total_bayar"`
}

func TestValidasiOK(t *testing.T) {
	db := seed(t)
	cases := []struct {
		name  string
		clock clock.Fixed
		body  string
		want  validasiBody
	}{
		{"persen", duaPuluhAgustus, `{"kode_bayar":"3171000000000001","kode_insentif":"PBB10"}`,
			validasiBody{"3171000000000001", "PBB10", 1_000_000, 100_000, 0, 900_000}},
		{"capped at Rp500.000 per tagihan", duaPuluhAgustus, `{"kode_bayar":"3171000000000002","kode_insentif":"PBB10"}`,
			validasiBody{"3171000000000002", "PBB10", 12_500_000, 500_000, 0, 12_000_000}},
		// 23:30 WIB on 31 Aug is 16:30 UTC: still the last day of PBB10 in WIB.
		{"last day of program, late evening WIB", wib(2025, 8, 31, 23, 30), `{"kode_bayar":"3171000000000001","kode_insentif":"PBB10"}`,
			validasiBody{"3171000000000001", "PBB10", 1_000_000, 100_000, 0, 900_000}},
		{"denda from pokok before potongan", wib(2025, 9, 1, 10, 0), `{"kode_bayar":"3171000000000001","kode_insentif":"UMKM5"}`,
			validasiBody{"3171000000000001", "UMKM5", 1_000_000, 50_000, 10_000, 960_000}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := post(t, server.New(db, tc.clock), tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
			}
			var got validasiBody
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestValidasiErrors(t *testing.T) {
	db := seed(t)
	// P0000001 already used PBB10 on another bill.
	testutil.Exec(t, db, `INSERT INTO pemakaian_insentif (kode_insentif, npwpd, kode_bayar) VALUES ('PBB10', 'P0000001', '3171000000000002')`)

	cases := []struct {
		name   string
		clock  clock.Fixed
		body   string
		status int
		code   string
	}{
		{"invalid json", duaPuluhAgustus, `{`, 400, "VALIDASI_GAGAL"},
		{"wrong type", duaPuluhAgustus, `{"kode_bayar":3171000000000001,"kode_insentif":"PBB10"}`, 400, "VALIDASI_GAGAL"},
		{"bad kode bayar", duaPuluhAgustus, `{"kode_bayar":"123","kode_insentif":"PBB10"}`, 400, "VALIDASI_GAGAL"},
		{"missing kode insentif", duaPuluhAgustus, `{"kode_bayar":"3171000000000001"}`, 400, "VALIDASI_GAGAL"},
		{"tagihan not found", duaPuluhAgustus, `{"kode_bayar":"3171999999999999","kode_insentif":"PBB10"}`, 404, "TAGIHAN_TIDAK_DITEMUKAN"},
		{"lunas checked before insentif", duaPuluhAgustus, `{"kode_bayar":"3171000000000006","kode_insentif":"TIDAKADA"}`, 409, "TAGIHAN_SUDAH_LUNAS"},
		{"insentif not found", duaPuluhAgustus, `{"kode_bayar":"3171000000000004","kode_insentif":"TIDAKADA"}`, 404, "INSENTIF_TIDAK_DITEMUKAN"},
		{"belum berlaku", duaPuluhAgustus, `{"kode_bayar":"3171000000000004","kode_insentif":"NANTI"}`, 422, "INSENTIF_BELUM_BERLAKU"},
		// 00:30 WIB on 1 Sep is still 31 Aug in UTC.
		{"kedaluwarsa just after midnight WIB", wib(2025, 9, 1, 0, 30), `{"kode_bayar":"3171000000000001","kode_insentif":"PBB10"}`, 422, "INSENTIF_KEDALUWARSA"},
		{"date checked before minimum", duaPuluhAgustus, `{"kode_bayar":"3171000000000004","kode_insentif":"MERDEKA80"}`, 422, "INSENTIF_KEDALUWARSA"},
		{"pokok below minimum", duaPuluhAgustus, `{"kode_bayar":"3171000000000004","kode_insentif":"PBB10"}`, 422, "POKOK_DI_BAWAH_MINIMUM"},
		{"WP already used program on another bill", duaPuluhAgustus, `{"kode_bayar":"3171000000000001","kode_insentif":"PBB10"}`, 409, "INSENTIF_SUDAH_DIPAKAI"},
		{"kuota habis", duaPuluhAgustus, `{"kode_bayar":"3171000000000004","kode_insentif":"HABIS"}`, 409, "KUOTA_HABIS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := post(t, server.New(db, tc.clock), tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body)
			}
			var body struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if body.Error.Code != tc.code || body.Error.Message == "" {
				t.Fatalf("error = %+v, want code %s with a message", body.Error, tc.code)
			}
		})
	}
}

func TestValidasiDoesNotChangeData(t *testing.T) {
	db := seed(t)
	rec := post(t, server.New(db, duaPuluhAgustus), `{"kode_bayar":"3171000000000001","kode_insentif":"PBB10"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var terpakai, pemakaian int
	var status string
	err := db.QueryRow(context.Background(), `
		SELECT (SELECT terpakai FROM program_insentif WHERE kode = 'PBB10'),
		       (SELECT count(*) FROM pemakaian_insentif),
		       (SELECT status FROM tagihan WHERE kode_bayar = '3171000000000001')`,
	).Scan(&terpakai, &pemakaian, &status)
	if err != nil {
		t.Fatal(err)
	}
	if terpakai != 0 || pemakaian != 0 || status != "BELUM_BAYAR" {
		t.Fatalf("data changed: terpakai=%d pemakaian=%d status=%s", terpakai, pemakaian, status)
	}
}
