package pembayaran_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"ebayar/internal/platform/clock"
	"ebayar/internal/server"
	"ebayar/internal/testutil"
)

// 10:15 WIB, 20 Aug 2025 (03:15 UTC): PBB10 active, before the due date.
var duaPuluhAgustus = clock.Fixed{T: time.Date(2025, 8, 20, 3, 15, 0, 0, time.UTC)}

func seed(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testutil.NewDB(t)
	testutil.Exec(t, db, `
		INSERT INTO tagihan (kode_bayar, nop, npwpd, nama_wp, tahun_pajak, pokok, jatuh_tempo, status) VALUES
		('3171000000000001', '317101000100100010', 'P0000001', 'Budi Santoso',   2025,  1000000, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000002', '317101000100100020', 'P0000001', 'Budi Santoso',   2025, 12500000, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000003', '317402000200200030', 'P0000002', 'Siti Aminah',    2025,  1234567, '2025-08-31', 'BELUM_BAYAR'),
		('3171000000000006', '317505000300300060', 'P0000005', 'Rahmat Hidayat', 2025,   750000, '2025-08-31', 'LUNAS')`)
	testutil.Exec(t, db, `
		INSERT INTO program_insentif (kode, nama, jenis, nilai, maks_potongan, min_pokok, kuota, berlaku_mulai, berlaku_sampai) VALUES
		('PBB10', 'Diskon 10%', 'PERSEN', 10, NULL, 100000, 50000, '2025-07-01', '2025-08-31'),
		('SATU',  'Kuota satu', 'PERSEN', 10, NULL, 0,      1,     '2025-07-01', '2025-12-31')`)
	return db
}

func bayar(srv http.Handler, kodeBayar, key, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/tagihan/"+kodeBayar+"/bayar", strings.NewReader(body))
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	srv.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body, err)
	}
	if body.Error.Message == "" {
		t.Fatalf("error without message: %s", rec.Body)
	}
	return body.Error.Code
}

func count(t *testing.T, db *pgxpool.Pool, sql string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestBayarWithInsentif(t *testing.T) {
	db := seed(t)
	srv := server.New(db, duaPuluhAgustus)

	rec := bayar(srv, "3171000000000001", "key-1", `{"kode_insentif":"PBB10","jumlah_bayar":900000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if !strings.HasSuffix(rec.Body.String(), "}\n") {
		t.Errorf("body must end with a newline like other endpoints: %q", rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^NTPD250820\d{7}$`).MatchString(got["ntpd"].(string)) {
		t.Fatalf("ntpd = %v", got["ntpd"])
	}
	want := map[string]any{
		"kode_bayar": "3171000000000001", "kode_insentif": "PBB10",
		"pokok": 1e6, "potongan": 1e5, "denda": 0.0, "total_bayar": 9e5,
		"dibayar_pada": "2025-08-20T10:15:00+07:00",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}

	if n := count(t, db, `SELECT count(*) FROM tagihan WHERE kode_bayar = '3171000000000001' AND status = 'LUNAS'`); n != 1 {
		t.Error("tagihan not LUNAS")
	}
	if n := count(t, db, `SELECT terpakai FROM program_insentif WHERE kode = 'PBB10'`); n != 1 {
		t.Errorf("terpakai = %d, want 1", n)
	}
	if n := count(t, db, `SELECT count(*) FROM pembayaran WHERE kode_bayar = '3171000000000001' AND total_bayar = 900000`); n != 1 {
		t.Error("pembayaran row missing")
	}
}

func TestBayarWithoutInsentifHasNullKode(t *testing.T) {
	db := seed(t)
	// 1 Sep 2025 10:00 WIB: one day late, denda 1%.
	srv := server.New(db, clock.Fixed{T: time.Date(2025, 9, 1, 3, 0, 0, 0, time.UTC)})

	rec := bayar(srv, "3171000000000003", "key-1", `{"jumlah_bayar":1246912}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if v, ok := got["kode_insentif"]; !ok || v != nil {
		t.Fatalf("kode_insentif = %v (present %v), want null", v, ok)
	}
	if got["denda"] != 12345.0 || got["potongan"] != 0.0 {
		t.Fatalf("denda = %v potongan = %v", got["denda"], got["potongan"])
	}
}

func TestBayarErrors(t *testing.T) {
	db := seed(t)
	srv := server.New(db, duaPuluhAgustus)
	cases := []struct {
		name, kodeBayar, key, body string
		status                     int
		code                       string
	}{
		{"bad kode bayar", "ABC", "k", `{"jumlah_bayar":1}`, 400, "VALIDASI_GAGAL"},
		{"missing key", "3171000000000001", "", `{"jumlah_bayar":1000000}`, 400, "IDEMPOTENCY_KEY_WAJIB"},
		{"bad key chars", "3171000000000001", "key with space", `{"jumlah_bayar":1000000}`, 400, "IDEMPOTENCY_KEY_WAJIB"},
		{"key too long", "3171000000000001", strings.Repeat("a", 65), `{"jumlah_bayar":1000000}`, 400, "IDEMPOTENCY_KEY_WAJIB"},
		{"invalid json", "3171000000000001", "k", `{`, 400, "VALIDASI_GAGAL"},
		{"missing jumlah", "3171000000000001", "k", `{"kode_insentif":"PBB10"}`, 400, "VALIDASI_GAGAL"},
		{"jumlah not integer", "3171000000000001", "k", `{"jumlah_bayar":900000.5}`, 400, "VALIDASI_GAGAL"},
		{"empty kode insentif", "3171000000000001", "k", `{"kode_insentif":"","jumlah_bayar":1000000}`, 400, "VALIDASI_GAGAL"},
		{"not found", "3171999999999999", "k", `{"jumlah_bayar":1}`, 404, "TAGIHAN_TIDAK_DITEMUKAN"},
		{"lunas", "3171000000000006", "k", `{"jumlah_bayar":750000}`, 409, "TAGIHAN_SUDAH_LUNAS"},
		{"insentif not found", "3171000000000001", "k", `{"kode_insentif":"X","jumlah_bayar":1}`, 404, "INSENTIF_TIDAK_DITEMUKAN"},
		{"jumlah ignores insentif", "3171000000000001", "k", `{"kode_insentif":"PBB10","jumlah_bayar":1000000}`, 422, "JUMLAH_TIDAK_SESUAI"},
		{"jumlah without insentif", "3171000000000001", "k", `{"jumlah_bayar":900000}`, 422, "JUMLAH_TIDAK_SESUAI"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := bayar(srv, tc.kodeBayar, tc.key, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.status, rec.Body)
			}
			if code := errorCode(t, rec); code != tc.code {
				t.Fatalf("code = %s, want %s", code, tc.code)
			}
		})
	}
	if n := count(t, db, `SELECT count(*) FROM pembayaran`); n != 0 {
		t.Fatalf("failed requests recorded %d payments", n)
	}
}

func TestBayarIdempotency(t *testing.T) {
	db := seed(t)
	srv := server.New(db, duaPuluhAgustus)
	body := `{"kode_insentif":"PBB10","jumlah_bayar":900000}`

	first := bayar(srv, "3171000000000001", "retry-1", body)
	if first.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", first.Code, first.Body)
	}

	t.Run("same key same body replays exactly", func(t *testing.T) {
		again := bayar(srv, "3171000000000001", "retry-1", `{ "jumlah_bayar": 900000, "kode_insentif": "PBB10" }`)
		if again.Code != http.StatusCreated || again.Body.String() != first.Body.String() {
			t.Fatalf("replay = %d %s, want %d %s", again.Code, again.Body, first.Code, first.Body)
		}
		if n := count(t, db, `SELECT count(*) FROM pembayaran`); n != 1 {
			t.Fatalf("payments = %d, want 1", n)
		}
	})
	t.Run("same key different body", func(t *testing.T) {
		rec := bayar(srv, "3171000000000001", "retry-1", `{"jumlah_bayar":1000000}`)
		if rec.Code != 422 || errorCode(t, rec) != "IDEMPOTENCY_KEY_DIPAKAI" {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
	})
	t.Run("same key different tagihan", func(t *testing.T) {
		rec := bayar(srv, "3171000000000003", "retry-1", body)
		if rec.Code != 422 || errorCode(t, rec) != "IDEMPOTENCY_KEY_DIPAKAI" {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
	})
	t.Run("failed request can be retried with same key", func(t *testing.T) {
		wrong := bayar(srv, "3171000000000003", "retry-2", `{"jumlah_bayar":1}`)
		if wrong.Code != 422 {
			t.Fatalf("got %d %s", wrong.Code, wrong.Body)
		}
		ok := bayar(srv, "3171000000000003", "retry-2", `{"jumlah_bayar":1234567}`)
		if ok.Code != http.StatusCreated {
			t.Fatalf("retry = %d %s", ok.Code, ok.Body)
		}
	})
	t.Run("new key on paid tagihan", func(t *testing.T) {
		rec := bayar(srv, "3171000000000001", "retry-3", body)
		if rec.Code != 409 || errorCode(t, rec) != "TAGIHAN_SUDAH_LUNAS" {
			t.Fatalf("got %d %s", rec.Code, rec.Body)
		}
	})
}

// parallel sends n requests at once; req(i) returns kode bayar, key and body.
func parallel(srv http.Handler, n int, req func(i int) (string, string, string)) []*httptest.ResponseRecorder {
	recs := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			kode, key, body := req(i)
			<-start
			recs[i] = bayar(srv, kode, key, body)
		}()
	}
	close(start)
	wg.Wait()
	return recs
}

func statuses(recs []*httptest.ResponseRecorder) map[int]int {
	m := map[int]int{}
	for _, r := range recs {
		m[r.Code]++
	}
	return m
}

func TestBayarConcurrentKuotaNeverExceeded(t *testing.T) {
	db := testutil.NewDB(t)
	const n = 15
	for i := range n {
		testutil.Exec(t, db, `
			INSERT INTO tagihan (kode_bayar, nop, npwpd, nama_wp, tahun_pajak, pokok, jatuh_tempo)
			VALUES ($1, $2, $3, 'WP', 2025, 1000000, '2025-08-31')`,
			fmt.Sprintf("31710000000001%02d", i), fmt.Sprintf("NOP%02d", i), fmt.Sprintf("P%07d", i))
	}
	testutil.Exec(t, db, `
		INSERT INTO program_insentif (kode, nama, jenis, nilai, kuota, berlaku_mulai, berlaku_sampai)
		VALUES ('SATU', 'Kuota satu', 'PERSEN', 10, 1, '2025-07-01', '2025-12-31')`)
	srv := server.New(db, duaPuluhAgustus)

	recs := parallel(srv, n, func(i int) (string, string, string) {
		return fmt.Sprintf("31710000000001%02d", i), fmt.Sprintf("k%d", i), `{"kode_insentif":"SATU","jumlah_bayar":900000}`
	})

	if s := statuses(recs); s[http.StatusCreated] != 1 || s[http.StatusConflict] != n-1 {
		t.Fatalf("statuses = %v, want 1x201 and %dx409", s, n-1)
	}
	for _, r := range recs {
		if r.Code == http.StatusConflict && errorCode(t, r) != "KUOTA_HABIS" {
			t.Fatalf("conflict = %s", r.Body)
		}
	}
	if got := count(t, db, `SELECT terpakai FROM program_insentif WHERE kode = 'SATU'`); got != 1 {
		t.Fatalf("terpakai = %d", got)
	}
	if got := count(t, db, `SELECT count(*) FROM tagihan WHERE status = 'LUNAS'`); got != 1 {
		t.Fatalf("lunas = %d, failed payments must not mark tagihan paid", got)
	}
}

func TestBayarConcurrentSameWPUsesInsentifOnce(t *testing.T) {
	db := seed(t)
	srv := server.New(db, duaPuluhAgustus)
	// P0000001 pays two different bills with PBB10 at the same moment.
	recs := parallel(srv, 2, func(i int) (string, string, string) {
		if i == 0 {
			return "3171000000000001", "a", `{"kode_insentif":"PBB10","jumlah_bayar":900000}`
		}
		return "3171000000000002", "b", `{"kode_insentif":"PBB10","jumlah_bayar":12000000}`
	})
	if s := statuses(recs); s[http.StatusCreated] != 1 || s[http.StatusConflict] != 1 {
		t.Fatalf("statuses = %v", s)
	}
	if got := count(t, db, `SELECT count(*) FROM pemakaian_insentif WHERE npwpd = 'P0000001'`); got != 1 {
		t.Fatalf("pemakaian = %d", got)
	}
}

func TestBayarConcurrentRetriesSameKey(t *testing.T) {
	db := seed(t)
	srv := server.New(db, duaPuluhAgustus)
	const n = 10
	recs := parallel(srv, n, func(int) (string, string, string) {
		return "3171000000000001", "gateway-retry", `{"kode_insentif":"PBB10","jumlah_bayar":900000}`
	})
	for _, r := range recs {
		if r.Code != http.StatusCreated || r.Body.String() != recs[0].Body.String() {
			t.Fatalf("got %d %s, want every retry to replay %s", r.Code, r.Body, recs[0].Body)
		}
	}
	if got := count(t, db, `SELECT count(*) FROM pembayaran`); got != 1 {
		t.Fatalf("payments = %d", got)
	}
}
