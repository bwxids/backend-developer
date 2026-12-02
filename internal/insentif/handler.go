package insentif

import (
	"net/http"

	"ebayar/internal/platform/clock"
	"ebayar/internal/platform/httpx"
	"ebayar/internal/tagihan"
)

// Handler serves the /insentif endpoints.
type Handler struct {
	repo    *Repository
	tagihan *tagihan.Repository
	clock   clock.Clock
}

// NewHandler creates a Handler.
func NewHandler(repo *Repository, tagihanRepo *tagihan.Repository, clk clock.Clock) *Handler {
	return &Handler{repo: repo, tagihan: tagihanRepo, clock: clk}
}

// Register adds the handler's routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /insentif/validasi", h.validasi)
}

type validasiRequest struct {
	KodeBayar    string `json:"kode_bayar"`
	KodeInsentif string `json:"kode_insentif"`
}

// validasiResponse is the JSON body of POST /insentif/validasi.
type validasiResponse struct {
	KodeBayar    string `json:"kode_bayar"`
	KodeInsentif string `json:"kode_insentif"`
	Pokok        int64  `json:"pokok"`
	Potongan     int64  `json:"potongan"`
	Denda        int64  `json:"denda"`
	TotalBayar   int64  `json:"total_bayar"`
}

func (h *Handler) validasi(w http.ResponseWriter, r *http.Request) {
	var req validasiRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if !tagihan.ValidKodeBayar(req.KodeBayar) {
		httpx.WriteError(w, tagihan.ErrKodeBayarTidakValid)
		return
	}
	if req.KodeInsentif == "" {
		httpx.WriteError(w, ErrKodeWajib)
		return
	}

	t, err := h.tagihan.GetByKodeBayar(r.Context(), req.KodeBayar)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if t.Status == tagihan.StatusLunas {
		httpx.WriteError(w, tagihan.ErrSudahLunas)
		return
	}

	hariIni := clock.TanggalWIB(h.clock.Now())
	potongan, err := h.repo.Periksa(r.Context(), req.KodeInsentif, t.NPWPD, t.Pokok, hariIni)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	denda := tagihan.HitungDenda(t.Pokok, t.JatuhTempo, hariIni)
	httpx.WriteJSON(w, http.StatusOK, validasiResponse{
		KodeBayar:    t.KodeBayar,
		KodeInsentif: req.KodeInsentif,
		Pokok:        t.Pokok,
		Potongan:     potongan,
		Denda:        denda,
		TotalBayar:   t.Pokok - potongan + denda,
	})
}
