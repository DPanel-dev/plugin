package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Two rules can have the same effective timeout today but must react differently
// when tomorrow's root setting changes. Exercise Caddy's adapter, not a mock.
func TestSiteFileInheritance(t *testing.T) {
	caddy, err := exec.LookPath("caddy")
	if err != nil {
		t.Skip("requires caddy on PATH")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sites"), 0700); err != nil {
		t.Fatal(err)
	}
	mainFile := filepath.Join(dir, "Caddyfile")
	if err := os.WriteFile(mainFile, []byte("import sites/*.caddy\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const site = `(example_root_dial) {
 dial_timeout 3s
}
http://example.test {
 @api path /api /api/*
 handle @api {
  reverse_proxy api:80 {
   transport http {
    import example_root_dial
   }
  }
 }
 handle /custom {
  reverse_proxy custom:80 {
   transport http {
    dial_timeout 3s
   }
  }
 }
 handle /cancel {
  reverse_proxy cancel:80
 }
 handle {
  reverse_proxy root:80 {
   transport http {
    import example_root_dial
   }
  }
 }
}
`
	for _, timeout := range []string{"3s", "8s"} {
		if err := os.WriteFile(filepath.Join(dir, "sites/example.caddy"), []byte(strings.Replace(site, "dial_timeout 3s", "dial_timeout "+timeout, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(caddy, "adapt", "--config", mainFile)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+dir, "XDG_CONFIG_HOME="+dir, "XDG_DATA_HOME="+dir)
		raw, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var config any
		if err := json.Unmarshal(raw, &config); err != nil {
			t.Fatal(err)
		}
		actual := map[string]float64{}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case []any:
				for _, e := range x {
					walk(e)
				}
			case map[string]any:
				if x["handler"] == "reverse_proxy" {
					target := x["upstreams"].([]any)[0].(map[string]any)["dial"].(string)
					var n float64
					if tr, ok := x["transport"].(map[string]any); ok {
						n, _ = tr["dial_timeout"].(float64)
					}
					actual[target] = n
				}
				for _, e := range x {
					walk(e)
				}
			}
		}
		walk(config)
		root := float64(3e9)
		if timeout == "8s" {
			root = 8e9
		}
		for host, want := range map[string]float64{"api:80": root, "root:80": root, "custom:80": 3e9, "cancel:80": 0} {
			if got, ok := actual[host]; !ok || got != want {
				t.Errorf("%s %s: want %v, got %v", timeout, host, want, actual)
			}
		}
	}
}
