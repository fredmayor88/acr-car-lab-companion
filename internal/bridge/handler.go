package bridge

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const Protocol = 1
const AppName = "acr-car-lab-companion"
const SiteOrigin = "https://acr-car-lab.fredmayor.me"

// Ports are the ports the app tries, in order; the page tries the same ones.
var Ports = []int{48620, 48621, 48622}

type Config struct {
	Store       *Store
	Version     string
	Port        int
	Dev         bool
	GameRunning func() (bool, error)
}

// NewHandler serves the /v1/ API. Origin and Host are checked before anything else.
func NewHandler(cfg Config) http.Handler {
	h := &handler{cfg: cfg}
	return http.HandlerFunc(h.serve)
}

type handler struct {
	cfg   Config
	putMu sync.Mutex // makes the game check and the replace one unit
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Vary", "Origin")

	if !h.hostAllowed(r.Host) || !h.originAllowed(r.Header.Get("Origin")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	origin := r.Header.Get("Origin")
	hd.Set("Access-Control-Allow-Origin", origin)
	hd.Set("Access-Control-Expose-Headers", "ETag")

	if r.Method == http.MethodOptions {
		hd.Set("Access-Control-Allow-Methods", "GET, PUT")
		hd.Set("Access-Control-Allow-Headers", "If-Match, Content-Type")
		hd.Set("Access-Control-Allow-Private-Network", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.URL.Path {
	case "/v1/status":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
			return
		}
		h.status(w)
	case "/v1/save":
		switch r.Method {
		case http.MethodGet:
			h.getSave(w)
		case http.MethodPut:
			h.putSave(w, r)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method-not-allowed"})
		}
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not-found"})
	}
}

func (h *handler) hostAllowed(host string) bool {
	port := strconv.Itoa(h.cfg.Port)
	return host == "127.0.0.1:"+port || host == "localhost:"+port
}

func (h *handler) originAllowed(origin string) bool {
	if origin == SiteOrigin {
		return true
	}
	if !h.cfg.Dev || origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" ||
		u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	return u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
}

func (h *handler) gameRunning() (bool, error) {
	if h.cfg.GameRunning == nil {
		return false, nil
	}
	return h.cfg.GameRunning()
}

func (h *handler) status(w http.ResponseWriter) {
	running, err := h.gameRunning()
	if err != nil {
		writeFailed(w, err)
		return
	}
	info, err := h.cfg.Store.Info()
	if err != nil {
		writeFailed(w, err)
		return
	}
	save := map[string]any{"found": false}
	if info.Found {
		save = map[string]any{
			"found":    true,
			"etag":     info.ETag,
			"size":     info.Size,
			"modified": info.Modified.UTC().Format(time.RFC3339),
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":     AppName,
		"version":  h.cfg.Version,
		"protocol": Protocol,
		"game":     map[string]any{"running": running},
		"save":     save,
	})
}

func (h *handler) getSave(w http.ResponseWriter) {
	data, etag, err := h.cfg.Store.Read()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func (h *handler) putSave(w http.ResponseWriter, r *http.Request) {
	ifMatch := r.Header.Get("If-Match")
	if ifMatch == "" {
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{"error": "no-if-match"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxSaveBytes+1))
	if err != nil || CheckSave(body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": ErrNotSave.Error()})
		return
	}
	if h.cfg.GameRunning == nil {
		writeFailed(w, errors.New("no game check is configured"))
		return
	}
	h.putMu.Lock()
	defer h.putMu.Unlock()
	running, err := h.cfg.GameRunning()
	if err != nil {
		writeFailed(w, err)
		return
	}
	if running {
		writeJSON(w, http.StatusLocked, map[string]any{"error": "game-running"})
		return
	}
	etag, backup, err := h.cfg.Store.Replace(body, ifMatch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"etag": etag, "backup": backup})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNoSave):
		writeJSON(w, http.StatusNotFound, map[string]any{"error": ErrNoSave.Error()})
	case errors.Is(err, ErrChanged):
		writeJSON(w, http.StatusConflict, map[string]any{"error": ErrChanged.Error()})
	case errors.Is(err, ErrNotSave):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": ErrNotSave.Error()})
	default:
		writeFailed(w, err)
	}
}

func writeFailed(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed", "reason": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
