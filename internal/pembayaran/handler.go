package pembayaran

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"ebayar/internal/insentif"
	"ebayar/internal/platform/clock"
	"ebayar/internal/platform/httpx"
	"ebayar/internal/tagihan"
)

// Handler serves POST /tagihan/{kode_bayar}/bayar.
type Handler struct {
	repo     *Repository
	tagihan  *tagihan.Repository
	insentif *insentif.Repository
	clock    clock.Clock
}

// NewHandler creates a Handler.
func NewHandler(repo *Repository, tagihanRepo *tagihan.Repository, insentifRepo *insentif.Repository, clk clock.Clock) *Handler {
	return &Handler{repo: repo, tagihan: tagihanRepo, insentif: insentifRepo, clock: clk}
}

// Register adds the handler's routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tagihan/{kode_bayar}/bayar", h.bayar)
}

type bayarRequest struct {
	KodeInsentif *string `json:"kode_insentif"`
	JumlahBayar  *int64  `json:"jumlah_bayar"`
}

// bayarResponse is the JSON body of a successful payment.
type bayarResponse struct {
	NTPD         string  `json:"ntpd"`
	KodeBayar    string  `json:"kode_bayar"`
	KodeInsentif *string `json:"kode_insentif"`
	Pokok        int64   `json:"pokok"`
	Potongan     int64   `json:"potongan"`
	Denda        int64   `json:"denda"`
	TotalBayar   int64   `json:"total_bayar"`
	DibayarPada  string  `json:"dibayar_pada"`
}

func (h *Handler) bayar(w http.ResponseWriter, r *http.Request) {
	kodeBayar := r.PathValue("kode_bayar")
	if !tagihan.ValidKodeBayar(kodeBayar) {
		httpx.WriteError(w, tagihan.ErrKodeBayarTidakValid)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !ValidIdempotencyKey(key) {
		httpx.WriteError(w, ErrIdempotencyKeyWajib)
		return
	}
	var req bayarRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.JumlahBayar == nil {
		httpx.WriteError(w, ErrJumlahBayarWajib)
		return
	}
	if req.KodeInsentif != nil && *req.KodeInsentif == "" {
		httpx.WriteError(w, ErrKodeInsentifKosong)
		return
	}

	hash := requestHash(kodeBayar, req)
	if h.replay(r.Context(), w, key, hash) {
		return
	}
	body, err := h.proses(r.Context(), kodeBayar, req, key, hash)
	if err != nil {
		// A concurrent request with the same key may have succeeded meanwhile
		// (e.g. we now see the bill as LUNAS); its response wins.
		if h.replay(r.Context(), w, key, hash) {
			return
		}
		httpx.WriteError(w, err)
		return
	}
	writeCreated(w, body)
}

// replay writes the stored response for key and returns true, or returns
// false when key has no stored response yet.
func (h *Handler) replay(ctx context.Context, w http.ResponseWriter, key, hash string) bool {
	storedHash, body, found, err := h.repo.GetIdempotency(ctx, key)
	switch {
	case err != nil:
		httpx.WriteError(w, err)
	case !found:
		return false
	case storedHash != hash:
		httpx.WriteError(w, ErrIdempotencyKeyDipakai)
	default:
		writeCreated(w, body)
	}
	return true
}

// proses checks every business rule, records the payment and returns the
// response body that was stored with the idempotency key.
func (h *Handler) proses(ctx context.Context, kodeBayar string, req bayarRequest, key, hash string) ([]byte, error) {
	t, err := h.tagihan.GetByKodeBayar(ctx, kodeBayar)
	if err != nil {
		return nil, err
	}
	if t.Status == tagihan.StatusLunas {
		return nil, tagihan.ErrSudahLunas
	}

	now := h.clock.Now()
	hariIni := clock.TanggalWIB(now)
	var potongan int64
	if req.KodeInsentif != nil {
		potongan, err = h.insentif.Periksa(ctx, *req.KodeInsentif, t.NPWPD, t.Pokok, hariIni)
		if err != nil {
			return nil, err
		}
	}
	denda := tagihan.HitungDenda(t.Pokok, t.JatuhTempo, hariIni)
	total := t.Pokok - potongan + denda
	if *req.JumlahBayar != total {
		return nil, ErrJumlahTidakSesuai
	}

	ntpd, err := h.repo.NextNTPD(ctx, hariIni)
	if err != nil {
		return nil, err
	}
	p := Pembayaran{
		NTPD:         ntpd,
		KodeBayar:    kodeBayar,
		KodeInsentif: req.KodeInsentif,
		Pokok:        t.Pokok,
		Potongan:     potongan,
		Denda:        denda,
		TotalBayar:   total,
		DibayarPada:  now,
	}
	body, err := json.Marshal(bayarResponse{
		NTPD:         p.NTPD,
		KodeBayar:    p.KodeBayar,
		KodeInsentif: p.KodeInsentif,
		Pokok:        p.Pokok,
		Potongan:     p.Potongan,
		Denda:        p.Denda,
		TotalBayar:   p.TotalBayar,
		DibayarPada:  now.In(clock.WIB).Format(time.RFC3339),
	})
	if err != nil {
		return nil, fmt.Errorf("encode pembayaran %s: %w", kodeBayar, err)
	}
	body = append(body, '\n') // same trailing newline as httpx.WriteJSON
	if err := h.repo.Simpan(ctx, p, t.NPWPD, key, hash, body); err != nil {
		return nil, err
	}
	return body, nil
}

// requestHash identifies "the same request" for idempotency: same bill and
// same parsed body, regardless of JSON whitespace or field order.
func requestHash(kodeBayar string, req bayarRequest) string {
	b, _ := json.Marshal(struct {
		KodeBayar string
		bayarRequest
	}{kodeBayar, req}) // cannot fail: only strings and ints
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// writeCreated writes body byte-for-byte so a replay is identical to the
// original response.
func writeCreated(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if _, err := w.Write(body); err != nil {
		slog.Error("write pembayaran response", "err", err)
	}
}
