package admin

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type counterResets struct {
	mu      sync.Mutex
	loaded  bool
	Global  int64            `json:"global"`
	Models  map[string]int64 `json:"models"`
	Entries map[string]int64 `json:"entries"`
}

func (r *counterResets) path(dataDir string) string {
	return filepath.Join(dataDir, "data", "counter-resets.json")
}

func (r *counterResets) ensureLoaded(dataDir string) {
	if r.loaded {
		return
	}
	r.loaded = true
	r.Models = make(map[string]int64)
	r.Entries = make(map[string]int64)
	raw, err := os.ReadFile(r.path(dataDir))
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, r)
	if r.Models == nil {
		r.Models = make(map[string]int64)
	}
	if r.Entries == nil {
		r.Entries = make(map[string]int64)
	}
}

func (r *counterResets) save(dataDir string) {
	p := r.path(dataDir)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, data, 0o600)
}

func (r *counterResets) cutoff(model, account string) int64 {
	c := r.Global
	if m, ok := r.Models[model]; ok && m > c {
		c = m
	}
	if e, ok := r.Entries[model+"\x00"+account]; ok && e > c {
		c = e
	}
	return c
}

func (h *handler) getModelAccountStats(c *gin.Context) {
	rng := strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", "24h")))
	var sinceMs int64
	now := time.Now()
	switch rng {
	case "1d", "24h", "today":
		rng = "24h"
		sinceMs = now.Add(-24 * time.Hour).UnixMilli()
	case "7d":
		sinceMs = now.Add(-7 * 24 * time.Hour).UnixMilli()
	case "30d":
		sinceMs = now.Add(-30 * 24 * time.Hour).UnixMilli()
	case "all":
		sinceMs = 0
	default:
		rng = "24h"
		sinceMs = now.Add(-24 * time.Hour).UnixMilli()
	}

	h.resets.mu.Lock()
	h.resets.ensureLoaded(h.DataDir)
	cutoff := func(model, account string) int64 {
		return h.resets.cutoff(model, account)
	}
	stats, err := h.Store.ModelAccountStats(c.Request.Context(), sinceMs, cutoff)
	h.resets.mu.Unlock()
	if err != nil {
		writeError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"range": rng, "stats": stats})
}

func (h *handler) resetModelAccountStats(c *gin.Context) {
	var body struct {
		Model   string `json:"model"`
		Account string `json:"account"`
	}
	_ = c.ShouldBindJSON(&body)
	model := strings.TrimSpace(body.Model)
	account := strings.TrimSpace(body.Account)
	nowMs := time.Now().UnixMilli()

	h.resets.mu.Lock()
	h.resets.ensureLoaded(h.DataDir)
	switch {
	case model != "" && account != "":
		h.resets.Entries[model+"\x00"+account] = nowMs
	case model != "":
		h.resets.Models[model] = nowMs
	default:
		h.resets.Global = nowMs
	}
	h.resets.save(h.DataDir)
	h.resets.mu.Unlock()

	c.JSON(http.StatusOK, gin.H{"ok": true, "reset_at_ms": nowMs})
}

func (h *handler) clearStorageLogs(c *gin.Context) {
	var body struct {
		Days int `json:"days"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if body.Days < 0 || body.Days > 365 {
		writeError(c, http.StatusBadRequest, "invalid_request", "days must be between 0 and 365 (0 clears all logs)")
		return
	}
	deleted, err := h.Store.PruneLogs(c.Request.Context(), body.Days)
	if err != nil {
		writeError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "deleted_rows": deleted, "kept_days": body.Days})
}
