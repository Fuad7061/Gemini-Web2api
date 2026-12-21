package admin

import (
	"context"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"net/http"

	"github.com/gin-gonic/gin"
)

const (
	browserLoginDisplay = ":99"
	browserLoginVNCPort = "5900"
	browserLoginWebPort = "6080"
	browserLoginTimeout = 5 * time.Minute
)

type browserLoginState struct {
	mu         sync.Mutex
	active     bool
	status     string // idle | starting | waiting | done | error
	accountID  string
	errMsg     string
	proxy      string
	targetID   string
	tempDir    string
	cookieFile string
	cancel     context.CancelFunc
	procs      []*exec.Cmd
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

func findCamoufoxScript() string {
	candidates := []string{
		"/usr/local/share/gemini-web2api/vnc_login.py",
		filepath.Join("scripts", "camoufox_refresher", "vnc_login.py"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// browserLoginAvailable reports whether Xvfb, x11vnc, websockify, python3, and vnc_login.py are present.
func browserLoginAvailable() bool {
	for _, bin := range []string{"Xvfb", "x11vnc", "websockify", "python3"} {
		if _, err := exec.LookPath(bin); err != nil {
			return false
		}
	}
	return findCamoufoxScript() != ""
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
	s.cookieFile = ""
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
		writeError(c, http.StatusNotImplemented, "browser_unavailable", "Embedded Camoufox login tools (Xvfb/x11vnc/websockify/camoufox) are not installed in this environment.")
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
	tempDir, err := os.MkdirTemp("", "gemini-camoufox-login-*")
	if err != nil {
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	cookieFile := filepath.Join(tempDir, "cookies.txt")
	ctx, cancel := context.WithTimeout(context.Background(), browserLoginTimeout)
	h.browserLogin.active = true
	h.browserLogin.status = "starting"
	h.browserLogin.accountID = ""
	h.browserLogin.errMsg = ""
	h.browserLogin.proxy = proxyURL
	h.browserLogin.targetID = targetID
	h.browserLogin.tempDir = tempDir
	h.browserLogin.cookieFile = cookieFile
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

	// 2. Camoufox (stealth-patched Firefox) pointing to Google Sign-in -> Gemini
	pyArgs := []string{findCamoufoxScript(), "--out", cookieFile, "--timeout", "290"}
	if proxyURL != "" {
		pyArgs = append(pyArgs, "--proxy", proxyURL)
	}
	camoufox := exec.CommandContext(ctx, "python3", pyArgs...)
	camoufox.Env = append(os.Environ(), "DISPLAY="+browserLoginDisplay)
	if err := camoufox.Start(); err != nil {
		h.browserLogin.status = "error"
		h.browserLogin.errMsg = "Camoufox failed: " + err.Error()
		h.browserLogin.stopLocked()
		h.browserLogin.mu.Unlock()
		writeError(c, http.StatusInternalServerError, "server_error", "Camoufox failed: "+err.Error())
		return
	}
	h.browserLogin.procs = append(h.browserLogin.procs, camoufox)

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
	time.Sleep(500 * time.Millisecond)
	h.browserLogin.status = "waiting"
	h.browserLogin.mu.Unlock()

	go h.watchBrowserLogin(ctx, targetID, proxyURL, cookieFile)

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

func (h *handler) watchBrowserLogin(ctx context.Context, targetID string, proxyURL string, cookieFile string) {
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
			raw, err := os.ReadFile(cookieFile)
			if err != nil {
				continue
			}
			cookieHeader := strings.TrimSpace(string(raw))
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
