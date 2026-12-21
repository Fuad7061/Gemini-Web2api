// Package alerts sends deduplicated, bounded webhook notifications (e.g. to n8n)
// without spawning unbounded goroutines.
package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultCooldown = 30 * time.Minute
	postTimeout     = 10 * time.Second
	maxInFlight     = 2
)

// Event names sent in the webhook JSON payload.
const (
	EventSignedOut       = "signed_out"
	EventRenewalFailed   = "renewal_failed"
	EventCaptcha         = "captcha"
	EventModelDowngrade  = "model_downgrade"
	EventGuestPoolDown   = "guest_pool_down"
	EventAccountRecovery = "account_recovered"
)

// Payload is the JSON body delivered to the configured webhook (such as n8n).
type Payload struct {
	Service   string         `json:"service"`
	Event     string         `json:"event"`
	AccountID string         `json:"account_id,omitempty"`
	Severity  string         `json:"severity"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	Timestamp string         `json:"timestamp"`
}

// Notifier dispatches webhook alerts with per-(event, account) cooldown deduplication
// and a fixed concurrency cap so slow endpoints can never accumulate zombie tasks.
type Notifier struct {
	mu       sync.Mutex
	url      string
	cooldown time.Duration
	lastSent map[string]time.Time
	client   *http.Client
	slots    chan struct{}
}

var (
	defaultNotifier = New("", defaultCooldown)
	refreshNotifier = New("", 15*time.Minute)
)

// Configure updates the process-wide alert webhook settings.
func Configure(webhookURL string, cooldown time.Duration) {
	defaultNotifier.Configure(webhookURL, cooldown)
}

// ConfigureRefresh updates the optional auto-refresh webhook (e.g. local Camoufox refresher)
// triggered automatically when an account becomes signed_out, independent of n8n.
func ConfigureRefresh(refreshURL string, cooldown time.Duration) {
	refreshNotifier.Configure(refreshURL, cooldown)
}

// Notify sends an alert via the process-wide notifier.
func Notify(event, accountID, severity, message string, details map[string]any) {
	defaultNotifier.Notify(event, accountID, severity, message, details)
	if event == EventSignedOut {
		refreshNotifier.Notify(event, accountID, severity, message, details)
	}
}

// New creates a Notifier with the given webhook URL and deduplication cooldown.
func New(webhookURL string, cooldown time.Duration) *Notifier {
	if cooldown <= 0 {
		cooldown = defaultCooldown
	}
	return &Notifier{
		url:      strings.TrimSpace(webhookURL),
		cooldown: cooldown,
		lastSent: make(map[string]time.Time),
		client:   &http.Client{Timeout: postTimeout},
		slots:    make(chan struct{}, maxInFlight),
	}
}

// Configure updates the webhook URL and cooldown safely at runtime.
func (n *Notifier) Configure(webhookURL string, cooldown time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.url = strings.TrimSpace(webhookURL)
	if cooldown > 0 {
		n.cooldown = cooldown
	}
}

// Notify dispatches a webhook asynchronously if configured and outside its cooldown window.
// If the bounded concurrency slot is full, the alert is dropped instead of queuing indefinitely.
func (n *Notifier) Notify(event, accountID, severity, message string, details map[string]any) {
	n.mu.Lock()
	target := n.url
	if target == "" {
		n.mu.Unlock()
		return
	}
	now := time.Now()
	// Opportunistically prune expired cooldown entries to keep memory bounded.
	if len(n.lastSent) > 256 {
		cutoff := now.Add(-n.cooldown)
		for k, t := range n.lastSent {
			if t.Before(cutoff) {
				delete(n.lastSent, k)
			}
		}
	}
	key := event + "\x00" + accountID
	if prev, ok := n.lastSent[key]; ok && now.Sub(prev) < n.cooldown {
		n.mu.Unlock()
		return
	}
	n.lastSent[key] = now
	n.mu.Unlock()

	payload := Payload{
		Service:   "gemini-web2api",
		Event:     event,
		AccountID: accountID,
		Severity:  severity,
		Message:   message,
		Details:   details,
		Timestamp: now.UTC().Format(time.RFC3339),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}

	select {
	case n.slots <- struct{}{}:
	default:
		// Bound concurrency strictly; never spawn unbounded goroutines.
		return
	}

	go func() {
		defer func() { <-n.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), postTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Gemini-Web2API/alerts")
		resp, err := n.client.Do(req)
		if err != nil {
			return
		}
		_ = resp.Body.Close()
	}()
}
