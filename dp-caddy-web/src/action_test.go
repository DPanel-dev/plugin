package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActionValidation(t *testing.T) {
	for _, a := range []RouteAction{{Kind: "static", Directory: "../private"}, {Kind: "static", Directory: "/data"}, {Kind: "static", Directory: "front/{env}"}, {Kind: "redirect", Status: 302, URL: "//other"}, {Kind: "redirect", Status: 308, URL: "https://other/{env.SECRET}"}, {Kind: "redirect", Status: 308, URL: "https://host:90000"}, {Kind: "respond", Status: 204, Body: "text"}, {Kind: "respond", Status: 100}, {Kind: "respond", Status: 200, Body: strings.Repeat("x", 65537)}} {
		if a.validate("") == nil {
			t.Errorf("accepted invalid %s action", a.Kind)
		}
	}
}

func TestStaticContentBoundary(t *testing.T) {
	mount := t.TempDir()
	for _, dir := range []string{"front/empty", "private"} {
		if err := os.MkdirAll(filepath.Join(mount, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mount, "private", "secret"), []byte("private data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../private", filepath.Join(mount, "front", "link")); err != nil {
		t.Fatal(err)
	}
	files := staticContent(mount)
	for _, tc := range []struct {
		method, path, site string
		status             int
	}{{"GET", "/link/secret", "front", 404}, {"GET", "/%2e%2e/private/secret", "front", 404}, {"GET", "/secret", "../private", 404}, {"GET", "/empty/", "front", 404}, {"POST", "/", "front", 405}} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("X-Site-Directory", tc.site)
		req.Header.Set("X-Site-URI", tc.path)
		w := httptest.NewRecorder()
		files(w, req)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private data") {
			t.Errorf("%s %s: %v", tc.method, tc.path, w.Code)
		}
	}
}
