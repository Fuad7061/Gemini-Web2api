package mediahost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestToTmpfilesDirectURL(t *testing.T) {
	got := toTmpfilesDirectURL("https://tmpfiles.org/12345/image.png")
	want := "https://tmpfiles.org/dl/12345/image.png"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if already := toTmpfilesDirectURL(want); already != want {
		t.Fatalf("expected idempotent result, got %q", already)
	}
}

func TestUploadTmpfiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		if _, _, err := r.FormFile("file"); err != nil {
			t.Errorf("missing file field: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data":   map[string]string{"url": "https://tmpfiles.org/99/out.png"},
		})
	}))
	defer srv.Close()

	got, err := uploadTmpfiles(context.Background(), srv.Client(), srv.URL, []byte("pngbytes"), "out.png")
	if err != nil {
		t.Fatalf("uploadTmpfiles: %v", err)
	}
	if got != "https://tmpfiles.org/dl/99/out.png" {
		t.Fatalf("unexpected url: %q", got)
	}
}
