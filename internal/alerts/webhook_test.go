package alerts

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNotifierSendsAndDeduplicates(t *testing.T) {
	var count atomic.Int32
	var received Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := New(srv.URL, time.Minute)
	n.Notify(EventSignedOut, "acct-1", "critical", "session expired", map[string]any{"reason": "empty SNlM0e"})
	// Duplicate within cooldown must be suppressed.
	n.Notify(EventSignedOut, "acct-1", "critical", "session expired again", nil)
	// Different account must still be delivered.
	n.Notify(EventSignedOut, "acct-2", "critical", "session expired", nil)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && count.Load() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := count.Load(); got != 2 {
		t.Fatalf("expected 2 webhook calls (deduplicated), got %d", got)
	}
	if received.Service != "gemini-web2api" || received.Event != EventSignedOut {
		t.Fatalf("unexpected payload: %+v", received)
	}
}

func TestNotifierNoopWhenEmpty(t *testing.T) {
	n := New("", time.Minute)
	n.Notify(EventCaptcha, "acct-1", "warning", "captcha hit", nil)
}
