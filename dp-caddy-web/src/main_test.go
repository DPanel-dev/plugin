package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPluginPage(t *testing.T) {
	handler, err := appHandler()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ path, content string }{{"/", `src="./main.js"`}, {"/main.js", "/api/"}, {"/style.css", "color-scheme"}, {"/logo.png", "\x89PNG\r\n\x1a\n"}, {"/material.js", "md-dialog"}} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.content) {
			t.Fatalf("asset %s: %d %v", tc.path, w.Code, w.Header())
		}
		if strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors") || w.Header().Get("X-Frame-Options") != "" {
			t.Fatalf("asset %s restricts framing: %v", tc.path, w.Header())
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/gateway.go", nil))
	if w.Code != 404 {
		t.Fatalf("served source: %d", w.Code)
	}
}
