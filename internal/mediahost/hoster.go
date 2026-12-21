// Package mediahost uploads generated images and videos to external hosts
// (tmpfiles.org first, then ImgBB, then FreeImage) so API callers can receive
// durable direct URLs instead of large inline base64 payloads.
package mediahost

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const uploadTimeout = 60 * time.Second

// Config controls external media hosting behavior.
type Config struct {
	Enabled         bool
	Order           []string
	ImgBBAPIKey     string
	FreeImageAPIKey string
}

var (
	cfgMu sync.RWMutex
	cfg   = Config{
		Enabled: true,
		Order:   []string{"tmpfiles", "imgbb", "freeimage"},
	}
	httpClient = &http.Client{Timeout: uploadTimeout}
)

// Configure updates the global media hoster settings safely at runtime.
func Configure(next Config) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if len(next.Order) == 0 {
		next.Order = []string{"tmpfiles", "imgbb", "freeimage"}
	}
	cfg = next
}

// Current returns the active media hoster configuration.
func Current() Config {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	cp := cfg
	cp.Order = append([]string(nil), cfg.Order...)
	return cp
}

// Upload uploads raw media bytes using the configured fallback chain and returns
// the direct public URL along with the provider name that succeeded.
func Upload(ctx context.Context, data []byte, filename string, mimeType string) (string, string, error) {
	current := Current()
	if !current.Enabled {
		return "", "", fmt.Errorf("external media hosting is disabled")
	}
	if len(data) == 0 {
		return "", "", fmt.Errorf("media data is empty")
	}
	if filename == "" {
		filename = defaultFilename(mimeType)
	}
	isVideo := strings.HasPrefix(strings.ToLower(mimeType), "video/")
	var errs []string
	for _, raw := range current.Order {
		provider := strings.ToLower(strings.TrimSpace(raw))
		var (
			hosted string
			err    error
		)
		switch provider {
		case "tmpfiles", "tmpfiles.org":
			hosted, err = uploadTmpfiles(ctx, httpClient, "https://tmpfiles.org/api/v1/upload", data, filename)
		case "imgbb":
			if isVideo {
				continue // ImgBB accepts images only
			}
			if current.ImgBBAPIKey == "" {
				continue
			}
			hosted, err = uploadImgBB(ctx, httpClient, current.ImgBBAPIKey, data)
		case "freeimage", "freeimage.host":
			if isVideo {
				continue // FreeImage accepts images only
			}
			if current.FreeImageAPIKey == "" {
				continue
			}
			hosted, err = uploadFreeImage(ctx, httpClient, current.FreeImageAPIKey, data)
		default:
			continue
		}
		if err == nil && hosted != "" {
			return hosted, provider, nil
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", provider, err))
		}
	}
	if len(errs) == 0 {
		return "", "", fmt.Errorf("no external media host configured or applicable for %s", mimeType)
	}
	return "", "", fmt.Errorf("all media hosts failed (%s)", strings.Join(errs, "; "))
}

func defaultFilename(mimeType string) string {
	ts := time.Now().Unix()
	lower := strings.ToLower(mimeType)
	switch {
	case strings.Contains(lower, "png"):
		return fmt.Sprintf("media_%d.png", ts)
	case strings.Contains(lower, "webp"):
		return fmt.Sprintf("media_%d.webp", ts)
	case strings.Contains(lower, "gif"):
		return fmt.Sprintf("media_%d.gif", ts)
	case strings.Contains(lower, "mp4"):
		return fmt.Sprintf("video_%d.mp4", ts)
	case strings.Contains(lower, "webm"):
		return fmt.Sprintf("video_%d.webm", ts)
	default:
		return fmt.Sprintf("media_%d.jpg", ts)
	}
}

func uploadTmpfiles(ctx context.Context, client *http.Client, endpoint string, data []byte, filename string) (string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Status string `json:"status"`
		Data   struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.Data.URL == "" {
		return "", fmt.Errorf("empty url in response")
	}
	return toTmpfilesDirectURL(parsed.Data.URL), nil
}

// toTmpfilesDirectURL converts https://tmpfiles.org/<id>/<name> to https://tmpfiles.org/dl/<id>/<name>.
func toTmpfilesDirectURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if strings.HasPrefix(u.Path, "/dl/") {
		return raw
	}
	u.Path = "/dl" + u.Path
	return u.String()
}

func uploadImgBB(ctx context.Context, client *http.Client, apiKey string, data []byte) (string, error) {
	form := url.Values{}
	form.Set("image", base64.StdEncoding.EncodeToString(data))
	endpoint := "https://api.imgbb.com/1/upload?key=" + url.QueryEscape(apiKey) + "&expiration=15552000"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.Data.URL == "" {
		return "", fmt.Errorf("empty url in response")
	}
	return parsed.Data.URL, nil
}

func uploadFreeImage(ctx context.Context, client *http.Client, apiKey string, data []byte) (string, error) {
	form := url.Values{}
	form.Set("key", apiKey)
	form.Set("source", base64.StdEncoding.EncodeToString(data))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://freeimage.host/api/1/upload", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Image struct {
			URL string `json:"url"`
		} `json:"image"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if parsed.Image.URL == "" {
		return "", fmt.Errorf("empty url in response")
	}
	return parsed.Image.URL, nil
}
