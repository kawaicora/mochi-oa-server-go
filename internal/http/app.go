package http

import (
	"fmt"
	"net/http"

	"mochi-oa-server-go/internal/config"
	"mochi-oa-server-go/internal/db"
	"mochi-oa-server-go/internal/socketapi"
)

type appHandler struct {
	store db.Store
	cfg   *config.ServerConfig
	srv   socketapi.Server
}

func RegisterIndexHandler(mux *http.ServeMux, store db.Store, cfg *config.ServerConfig, srv socketapi.Server) {
	h := &appHandler{store: store, cfg: cfg, srv: srv}
	mux.HandleFunc("/", h.index)
}

func (h *appHandler) index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}
