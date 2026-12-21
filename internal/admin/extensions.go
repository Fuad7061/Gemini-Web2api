package admin

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Mag1cFall/Gemini-Web2API/internal/alerts"
	"github.com/Mag1cFall/Gemini-Web2API/internal/config"
	"github.com/gin-gonic/gin"
)

// ExtensionsConfig exposes the enhanced features (guest pool, model quality guard,
// external media hosting, and n8n alert webhook) to the web dashboard.
type ExtensionsConfig struct {
	GuestPoolSize              int               `json:"guest_pool_size"`
	GuestRoutingMode           string            `json:"guest_routing_mode"`
	ModelGuestRouting          map[string]string `json:"model_guest_routing"`
	AllowModelDowngrade        bool              `json:"allow_model_downgrade"`
	StrictModel                bool   `json:"strict_model"`
	AlertWebhookURL            string `json:"alert_webhook_url"`
	AlertCooldown              string `json:"alert_cooldown"`
	CookieRefreshWebhookURL    string `json:"cookie_refresh_webhook_url"`
	LogRetentionDays           int    `json:"log_retention_days"`
	DefaultImageResponseFormat string `json:"default_image_response_format"`
	MediaHostEnabled           bool   `json:"media_host_enabled"`
	MediaHostOrder             string `json:"media_host_order"`
	ImgBBKeySet                bool   `json:"imgbb_key_set"`
	FreeImageKeySet            bool   `json:"freeimage_key_set"`
	ActiveGuestCount           int    `json:"active_guest_count"`
}

// ExtensionsUpdate is the partial payload accepted by PUT /api/extensions.
type ExtensionsUpdate struct {
	GuestPoolSize              *int              `json:"guest_pool_size"`
	GuestRoutingMode           *string           `json:"guest_routing_mode"`
	ModelGuestRouting          map[string]string `json:"model_guest_routing"`
	AllowModelDowngrade        *bool             `json:"allow_model_downgrade"`
	StrictModel                *bool   `json:"strict_model"`
	AlertWebhookURL            *string `json:"alert_webhook_url"`
	AlertCooldown              *string `json:"alert_cooldown"`
	CookieRefreshWebhookURL    *string `json:"cookie_refresh_webhook_url"`
	LogRetentionDays           *int    `json:"log_retention_days"`
	DefaultImageResponseFormat *string `json:"default_image_response_format"`
	MediaHostEnabled           *bool   `json:"media_host_enabled"`
	MediaHostOrder             *string `json:"media_host_order"`
	ImgBBAPIKey                *string `json:"imgbb_api_key"`
	FreeImageAPIKey            *string `json:"freeimage_api_key"`
}

func (h *handler) getExtensions(c *gin.Context) {
	cfg := h.Settings.Snapshot()
	c.JSON(http.StatusOK, h.extensionsView(cfg))
}

func (h *handler) extensionsView(cfg config.Config) ExtensionsConfig {
	order := strings.Join(cfg.MediaHostOrder, ",")
	if order == "" {
		order = "tmpfiles,imgbb,freeimage"
	}
	cooldown := cfg.AlertCooldown.String()
	if cfg.AlertCooldown <= 0 {
		cooldown = "30m"
	}
	modelRouting := cfg.ModelGuestRouting
	if modelRouting == nil {
		modelRouting = map[string]string{}
	}
	return ExtensionsConfig{
		GuestPoolSize:              cfg.GuestPoolSize,
		GuestRoutingMode:           cfg.GuestRoutingMode,
		ModelGuestRouting:          modelRouting,
		AllowModelDowngrade:        cfg.AllowModelDowngrade,
		StrictModel:                cfg.StrictModel,
		AlertWebhookURL:            cfg.AlertWebhookURL,
		AlertCooldown:              cooldown,
		CookieRefreshWebhookURL:    cfg.CookieRefreshWebhookURL,
		LogRetentionDays:           cfg.LogRetentionDays,
		DefaultImageResponseFormat: cfg.DefaultImageResponseFormat,
		MediaHostEnabled:           cfg.MediaHostEnabled,
		MediaHostOrder:             order,
		ImgBBKeySet:                cfg.ImgBBAPIKey != "",
		FreeImageKeySet:            cfg.FreeImageAPIKey != "",
		ActiveGuestCount:           h.Pool.GuestCount(),
	}
}

func (h *handler) updateExtensions(c *gin.Context) {
	var body ExtensionsUpdate
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	envUpdates := make(map[string]string)

	h.Settings.mu.Lock()
	next := h.Settings.current
	if body.GuestPoolSize != nil {
		val := *body.GuestPoolSize
		if val < 0 || val > 10 {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusBadRequest, "invalid_request", "guest_pool_size must be between 0 and 10")
			return
		}
		next.GuestPoolSize = val
		envUpdates["GUEST_POOL_SIZE"] = strconv.Itoa(val)
	}
	if body.GuestRoutingMode != nil {
		mode, err := config.Validate("GUEST_ROUTING_MODE", *body.GuestRoutingMode)
		if err != nil {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		next.GuestRoutingMode = mode
		envUpdates["GUEST_ROUTING_MODE"] = mode
	}
	if body.ModelGuestRouting != nil {
		cleaned := make(map[string]string, len(body.ModelGuestRouting))
		for k, v := range body.ModelGuestRouting {
			modelID := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(k), "models/"), "google/"))
			mode := strings.ToLower(strings.TrimSpace(v))
			if modelID == "" || mode == "" || mode == "default" || mode == "inherit" {
				continue
			}
			if mode != "fallback" && mode != "offload-cheap" && mode != "strict-signed-in" {
				h.Settings.mu.Unlock()
				writeError(c, http.StatusBadRequest, "invalid_request", "per-model routing mode must be fallback, offload-cheap, or strict-signed-in")
				return
			}
			cleaned[modelID] = mode
		}
		next.ModelGuestRouting = cleaned
		envUpdates["MODEL_GUEST_ROUTING"] = config.FormatModelGuestRouting(cleaned)
	}
	if body.AllowModelDowngrade != nil {
		next.AllowModelDowngrade = *body.AllowModelDowngrade
		envUpdates["ALLOW_MODEL_DOWNGRADE"] = strconv.FormatBool(*body.AllowModelDowngrade)
	}
	if body.StrictModel != nil {
		next.StrictModel = *body.StrictModel
		envUpdates["STRICT_MODEL"] = strconv.FormatBool(*body.StrictModel)
	}
	if body.AlertWebhookURL != nil {
		url := strings.TrimSpace(*body.AlertWebhookURL)
		next.AlertWebhookURL = url
		envUpdates["ALERT_WEBHOOK_URL"] = url
	}
	if body.CookieRefreshWebhookURL != nil {
		url := strings.TrimSpace(*body.CookieRefreshWebhookURL)
		next.CookieRefreshWebhookURL = url
		envUpdates["COOKIE_REFRESH_WEBHOOK_URL"] = url
	}
	if body.AlertCooldown != nil {
		raw := strings.TrimSpace(*body.AlertCooldown)
		dur, err := time.ParseDuration(raw)
		if err != nil || dur <= 0 {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusBadRequest, "invalid_request", "alert_cooldown must be a positive duration such as 15m or 30m")
			return
		}
		next.AlertCooldown = dur
		envUpdates["ALERT_COOLDOWN"] = raw
	}
	if body.LogRetentionDays != nil {
		val := *body.LogRetentionDays
		if val < 1 || val > 365 {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusBadRequest, "invalid_request", "log_retention_days must be between 1 and 365")
			return
		}
		next.LogRetentionDays = val
		envUpdates["LOG_RETENTION_DAYS"] = strconv.Itoa(val)
	}
	if body.DefaultImageResponseFormat != nil {
		fmtVal, err := config.Validate("DEFAULT_IMAGE_RESPONSE_FORMAT", *body.DefaultImageResponseFormat)
		if err != nil {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		next.DefaultImageResponseFormat = fmtVal
		envUpdates["DEFAULT_IMAGE_RESPONSE_FORMAT"] = fmtVal
	}
	if body.MediaHostEnabled != nil {
		next.MediaHostEnabled = *body.MediaHostEnabled
		envUpdates["MEDIA_HOST_ENABLED"] = strconv.FormatBool(*body.MediaHostEnabled)
	}
	if body.MediaHostOrder != nil {
		raw := strings.TrimSpace(*body.MediaHostOrder)
		next.MediaHostOrder = config.SplitList(raw)
		envUpdates["MEDIA_HOST_ORDER"] = raw
	}
	if body.ImgBBAPIKey != nil {
		key := strings.TrimSpace(*body.ImgBBAPIKey)
		next.ImgBBAPIKey = key
		envUpdates["IMGBB_API_KEY"] = key
	}
	if body.FreeImageAPIKey != nil {
		key := strings.TrimSpace(*body.FreeImageAPIKey)
		next.FreeImageAPIKey = key
		envUpdates["FREEIMAGE_API_KEY"] = key
	}
	if len(envUpdates) > 0 {
		if err := config.WriteEnv(h.Settings.envPath, envUpdates); err != nil {
			h.Settings.mu.Unlock()
			writeError(c, http.StatusInternalServerError, "server_error", "failed to save .env: "+err.Error())
			return
		}
	}
	prevGuestSize := h.Settings.current.GuestPoolSize
	h.Settings.current = next
	h.Settings.active = next
	applyFn := h.Settings.apply
	h.Settings.mu.Unlock()

	if applyFn != nil {
		applyFn(next)
	}
	if body.GuestPoolSize != nil && next.GuestPoolSize != prevGuestSize && h.Accounts != nil {
		go h.Accounts.ReconcileGuests(next.GuestPoolSize)
	}
	c.JSON(http.StatusOK, h.extensionsView(next))
}

func (h *handler) testAlertWebhook(c *gin.Context) {
	cfg := h.Settings.Snapshot()
	if strings.TrimSpace(cfg.AlertWebhookURL) == "" {
		writeError(c, http.StatusBadRequest, "invalid_request", "Save an n8n webhook URL first before testing.")
		return
	}
	n := alerts.New(cfg.AlertWebhookURL, time.Millisecond)
	n.Notify("test_alert", "system", "info", "Test alert from Gemini-Web2API dashboard", map[string]any{
		"source": "dashboard_test",
	})
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": "Test alert dispatched to webhook"})
}
