package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

const (
	browserLoginDisplay = ":99"
	browserLoginVNCPort = "5900"
	browserLoginWebPort = "6080"
	browserLoginCDPPort = "19222"
	browserLoginTimeout = 5 * time.Minute
)

type browserLoginState struct {
	mu        sync.Mutex
	active    bool
	status    string // idle | starting | waiting | done | error
	accountID string
	errMsg    string
	proxy     string
	targetID  string
	tempDir   string
	cancel    context.CancelFunc
	procs     []*exec.Cmd
}

var (
	vncTarget, _ = url.Parse("http://127.0.0.1:" + browserLoginWebPort)
	vncProxy     = func() *httputil.ReverseProxy {
		p := httputil.NewSingleHostReverseProxy(vncTarget)
		p.ModifyResponse = func(resp *http.Response) error {
			resp.Header.Set("X-Frame-Options", "SAMEORIGIN")
			resp.Header.Set("Content-Security-Policy", "frame-ancestors 'self'")
			return nil
		}
		return p
	}()
)

// browserLoginAvailable reports whether the container has Xvfb, x11vnc, websockify, and chromium installed.
func browserLoginAvailable() bool {
	for _, bin := range []string{"Xvfb", "x11vnc", "websockify"} {
		if _, err := exec.LookPath(bin); err != nil {
			return false
		}
	}
	return findChromiumBinary() != ""
}

func findChromiumBinary() string {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func (s *browserLoginState) stopLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	for i := len(s.procs) - 1; i >= 0; i-- {
		p := s.procs[i]
		if p != nil && p.Process != nil {
			_ = p.Process.Kill()
			_, _ = p.Process.Wait()
		}
	}
	s.procs = nil
	if s.tempDir != "" {
		_ = os.RemoveAll(s.tempDir)
		s.tempDir = ""
	}
	s.active = false
}

func (h *handler) browserLoginStatus(c *gin.Context) {
	h.browserLogin.mu.Lock()
	defer h.browserLogin.mu.Unlock()
	status := h.browserLogin.status
	if status == "" {
		status = "idle"
	}
	c.JSON(http.StatusOK, gin.H{
		"available":  browserLoginAvailable(),
		"active":     h.browserLogin.active,
		"status":     status,
		"account_id": h.browserLogin.accountID,
		"error":      h.browserLogin.errMsg,
		"novnc_url":  "/api/browser-login/vnc/vnc.html?autoconnect=true&resize=scale&path=api/browser-login/vnc/websockify",
	})
}

func (h *handler) browserLoginStart(c *gin.Context) {
	if !browserLoginAvailable() {
		writeError(c, http.StatusNotImplemented, "browser_unavailable", "Embedded browser tools (Xvfb/x11vnc/websockify/chromium) are not installed in this environment.")
		return
	}
	var body struct {
		Proxy     string `json:"proxy"`
		AccountID string `json:"account_id"`
	}
	_ = c.ShouldBindJSON(&body)
	proxyURL := strings.TrimSpace(body.Proxy)
	targetID := strings.TrimSpace(body.AccountID)

	h.browserLogin.mu.Lock()
	if h.browserLogin.active {
		h.browserLogin.stopLocked()
	}
	tempDir, err := os.MkdirTemp("", "gemini-browser-login-*")
	if err != nil {
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserLoginTimeout)
	h.browserLogin.active = true
	h.browserLogin.status = "starting"
	h.browserLogin.accountID = ""
	h.browserLogin.errMsg = ""
	h.browserLogin.proxy = proxyURL
	h.browserLogin.targetID = targetID
	h.browserLogin.tempDir = tempDir
	h.browserLogin.cancel = cancel
	h.browserLogin.procs = nil

	// 1. Xvfb virtual display
	xvfb := exec.CommandContext(ctx, "Xvfb", browserLoginDisplay, "-screen", "0", "1280x800x24", "-nolisten", "tcp")
	if err := xvfb.Start(); err != nil {
		h.browserLogin.status = "error"
		h.browserLogin.errMsg = "Xvfb failed: " + err.Error()
		h.browserLogin.stopLocked()
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", "Xvfb failed: "+err.Error())
		return
	}
	h.browserLogin.procs = append(h.browserLogin.procs, xvfb)
	time.Sleep(400 * time.Millisecond)

	// 2. Chromium pointing to Google login -> Gemini
	args := []string{
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=1280,800",
		"--window-position=0,0",
		"--user-data-dir=" + tempDir,
		"--remote-debugging-port=" + browserLoginCDPPort,
		"--remote-allow-origins=*",
	}
	if proxyURL != "" {
		args = append(args, "--proxy-server="+proxyURL)
	}
	args = append(args, "https://accounts.google.com/ServiceLogin?continue=https%3A%2F%2Fgemini.google.com%2Fapp")
	chromium := exec.CommandContext(ctx, findChromiumBinary(), args...)
	chromium.Env = append(os.Environ(), "DISPLAY="+browserLoginDisplay)
	if err := chromium.Start(); err != nil {
		h.browserLogin.status = "error"
		h.browserLogin.errMsg = "Chromium failed: " + err.Error()
		h.browserLogin.stopLocked()
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", "Chromium failed: "+err.Error())
		return
	}
	h.browserLogin.procs = append(h.browserLogin.procs, chromium)

	// 3. x11vnc serving the virtual display locally only
	x11vnc := exec.CommandContext(ctx, "x11vnc", "-display", browserLoginDisplay, "-nopw", "-localhost", "-rfbport", browserLoginVNCPort, "-forever", "-shared", "-quiet")
	if err := x11vnc.Start(); err != nil {
		h.browserLogin.status = "error"
		h.browserLogin.errMsg = "x11vnc failed: " + err.Error()
		h.browserLogin.stopLocked()
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", "x11vnc failed: "+err.Error())
		return
	}
	h.browserLogin.procs = append(h.browserLogin.procs, x11vnc)

	// 4. websockify serving noVNC web client locally only
	ws := exec.CommandContext(ctx, "websockify", "--web=/usr/share/novnc", "127.0.0.1:"+browserLoginWebPort, "127.0.0.1:"+browserLoginVNCPort)
	if err := ws.Start(); err != nil {
		h.browserLogin.status = "error"
		h.browserLogin.errMsg = "websockify failed: " + err.Error()
		h.browserLogin.stopLocked()
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", "websockify failed: "+err.Error())
		return
	}
	h.browserLogin.procs = append(h.browserLogin.procs, ws)
	// Give websockify a brief moment to bind port 6080 before the iframe connects.
	time.Sleep(500 * time.Millisecond)
	h.browserLogin.status = "waiting"
	h.browserLogin.mu.Unlock()

	go h.watchBrowserLogin(ctx, targetID, proxyURL)

	c.JSON(http.StatusOK, gin.H{
		"ok":        true,
		"status":    "waiting",
		"novnc_url": "/api/browser-login/vnc/vnc.html?autoconnect=true&resize=scale&path=api/browser-login/vnc/websockify",
	})
}

func (h *handler) browserLoginCancel(c *gin.Context) {
	h.browserLogin.mu.Lock()
	h.browserLogin.status = "idle"
	h.browserLogin.errMsg = ""
	h.browserLogin.stopLocked()
	h.browserLogin.mu.Unlock()
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handler) browserLoginVNC(c *gin.Context) {
	h.browserLogin.mu.Lock()
	active := h.browserLogin.active
	h.browserLogin.mu.Unlock()
	if !active {
		c.String(http.StatusServiceUnavailable, "Browser login session is not active.")
		return
	}
	c.Header("X-Frame-Options", "SAMEORIGIN")
	c.Header("Content-Security-Policy", "frame-ancestors 'self'")
	c.Request.URL.Path = c.Param("filepath")
	vncProxy.ServeHTTP(c.Writer, c.Request)
}

func (h *handler) watchBrowserLogin(ctx context.Context, targetID string, proxyURL string) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			h.browserLogin.mu.Lock()
			if h.browserLogin.status == "waiting" || h.browserLogin.status == "starting" {
				h.browserLogin.status = "error"
				h.browserLogin.errMsg = "Login timed out after 5 minutes. Please try again."
			}
			h.browserLogin.stopLocked()
			h.browserLogin.mu.Unlock()
			return
		case <-ticker.C:
			cookieHeader, err := readCDPCookies(ctx)
			if err != nil || cookieHeader == "" {
				continue
			}
			if !strings.Contains(cookieHeader, "__Secure-1PSID=") || !strings.Contains(cookieHeader, "SAPISID=") {
				continue
			}
			accountID, importErr := h.Accounts.ImportCookie(ctx, cookieHeader, targetID, proxyURL, 0)
			h.browserLogin.mu.Lock()
			if importErr != nil {
				h.browserLogin.status = "error"
				h.browserLogin.errMsg = "Sign-in detected, but account import failed: " + importErr.Error()
			} else {
				h.browserLogin.status = "done"
				h.browserLogin.accountID = accountID
				h.browserLogin.errMsg = ""
			}
			h.browserLogin.stopLocked()
			h.browserLogin.mu.Unlock()
			return
		}
	}
}

func readCDPCookies(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+browserLoginCDPPort+"/json/version", nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var ver struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ver); err != nil || ver.WebSocketDebuggerURL == "" {
		return "", fmt.Errorf("missing debugger url")
	}
	wsCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(wsCtx, ver.WebSocketDebuggerURL, nil)
	if err != nil {
		return "", err
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	cmd := []byte(`{"id":1,"method":"Storage.getCookies"}`)
	if err := conn.Write(wsCtx, websocket.MessageText, cmd); err != nil {
		return "", err
	}
	_, raw, err := conn.Read(wsCtx)
	if err != nil {
		return "", err
	}
	var out struct {
		Result struct {
			Cookies []struct {
				Name   string `json:"name"`
				Value  string `json:"value"`
				Domain string `json:"domain"`
			} `json:"cookies"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	var pairs []string
	for _, ck := range out.Result.Cookies {
		if strings.Contains(ck.Domain, "google.com") && ck.Name != "" && ck.Value != "" {
			pairs = append(pairs, ck.Name+"="+ck.Value)
		}
	}
	return strings.Join(pairs, "; "), nil
}
