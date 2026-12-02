// Package server wires repositories and handlers into one http.Handler.
package server

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"ebayar/internal/insentif"
	"ebayar/internal/pembayaran"
	"ebayar/internal/platform/clock"
	"ebayar/internal/platform/httpx"
	"ebayar/internal/tagihan"
)

// New returns the HTTP handler for the whole API.
//
// Do not change this signature: the contract tests build the server with it.
func New(db *pgxpool.Pool, clk clock.Clock) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	tagihanRepo := tagihan.NewRepository(db)
	insentifRepo := insentif.NewRepository(db)
	tagihan.NewHandler(tagihanRepo, clk).Register(mux)
	insentif.NewHandler(insentifRepo, tagihanRepo, clk).Register(mux)
	pembayaran.NewHandler(pembayaran.NewRepository(db), tagihanRepo, insentifRepo, clk).Register(mux)

	return mux
}
