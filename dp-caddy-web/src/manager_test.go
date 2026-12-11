package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestManagementBoundary(t *testing.T) {
	m := Manager{}
	for _, tc := range []struct {
		method, host, origin, header string
		status                       int
	}{
		{"GET", "example.org", "", "1", 403},
		{"GET", "localhost", "", "", 403},
		{"GET", "localhost", "", "1", 404},
		{"POST", "localhost:18081", "http://localhost:18081", "1", 404},
		{"POST", "localhost:18081", "https://localhost:18081", "1", 403},
		{"GET", "localhost:18081", "http://localhost:8000", "1", 403},
		{"OPTIONS", "localhost:18081", "http://localhost:8000", "", 403},
	} {
		r := httptest.NewRequest(tc.method, "/api/unknown", nil)
		r.Host = tc.host
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-DP-Proxy", tc.header)
		w := httptest.NewRecorder()
		m.api(w, r)
		if w.Code != tc.status || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("host/origin %v: %d", tc, w.Code)
		}
	}
}
func TestShortHost(t *testing.T) {
	r := Record{Site: Site{Domain: "fnnas", Upstream: "http://127.0.0.1:5666", TLS: "http", WAF: "off"}}
	if err := r.validate(false); err != nil {
		t.Fatal(err)
	}
	r.TLS = "auto"
	if err := r.validate(false); err == nil {
		t.Fatal("short host accepted for automatic issuance")
	}
	r.TLS = "http"
	for _, host := range []string{"a.*.example.test", "**", "-fnnas", "fnnas:80"} {
		r.Domain = host
		if err := r.validate(false); err == nil {
			t.Errorf("invalid host accepted: %s", host)
		}
	}
}

func TestJournalWindow(t *testing.T) {
	j := Journal{dir: t.TempDir()}
	now := time.Now().Unix()
	for _, e := range []Event{{Kind: "access", Time: now - 1800, Status: 503}, {Kind: "access", Time: now - 60, Status: 404}, {Kind: "waf", Time: now - 55}, {Kind: "access", Time: now - 50, Status: 200}} {
		j.add(e)
	}
	for _, tc := range []struct{ minutes, total, server int }{{15, 2, 0}, {60, 3, 1}} {
		out, err := j.query(journalFilter{Kind: "waf", Domain: ""}, tc.minutes, 30)
		if err != nil {
			t.Fatal(err)
		}
		trend := out["trend"].([]Bucket)
		sum, client, server := 0, 0, 0
		for _, b := range trend {
			sum += b.Total
			client += b.Client
			server += b.Server
		}
		if len(trend) != 30 || out["stepSeconds"] != int64(tc.minutes*2) || trend[1].Time-trend[0].Time != int64(tc.minutes*2) || out["firstEvent"] != now-1800 || len(out["list"].([]Event)) != 1 || sum != tc.total || client != 1 || server != tc.server {
			t.Fatalf("%d-minute window: %#v", tc.minutes, out)
		}
	}
}

func TestGatewayIntegration(t *testing.T) {
	if _, err := exec.LookPath("caddy"); err != nil {
		if os.Getenv("DP_TEST_CHROME") != "" {
			t.Fatal("browser acceptance requires Caddy with Coraza on PATH")
		}
		t.Skip("requires Caddy with Coraza on PATH")
	}
	dir, err := os.MkdirTemp("/tmp", "dp-caddy-web-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	for _, key := range []string{"HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(key, dir)
	}
	localPort := func() int {
		t.Helper()
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	h, s, ui := localPort(), localPort(), localPort()
	addr := "127.0.0.1:" + strconv.Itoa(ui)
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><dialog open><iframe sandbox="allow-forms allow-scripts allow-same-origin" referrerpolicy="no-referrer" style="width:85vw;height:70vh;border:0" src="http://%s/"></iframe></dialog>`, addr)
	}))
	defer panel.Close()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	call := func(method, path string, body []byte) (int, string) {
		t.Helper()
		req, e := http.NewRequest(method, "http://"+addr+"/api/"+path, bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("X-DP-Proxy", "1")
		resp, e := client.Do(req)
		if e != nil {
			return 0, e.Error()
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(resp.Body)
		if e != nil {
			t.Fatal(e)
		}
		if method == "POST" && resp.StatusCode == http.StatusOK {
			var result map[string]bool
			if resp.Header.Get("Content-Type") != "application/json" || json.Unmarshal(b, &result) != nil || len(result) != 1 || !result["success"] {
				t.Fatalf("POST %s: expected success JSON, got %s %q", path, resp.Header.Get("Content-Type"), b)
			}
		}
		return resp.StatusCode, string(b)
	}
	start := func() func() {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- run(ctx, dir, filepath.Join(dir, "sites"), addr, h, s) }()
		for i := 0; i < 200; i++ {
			select {
			case e := <-done:
				b, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
				cancel()
				t.Fatalf("manager: %v\n%s", e, b)
			default:
			}
			if code, _ := call("GET", "state", nil); code == 200 {
				return func() {
					cancel()
					if e := <-done; !errors.Is(e, context.Canceled) {
						t.Errorf("shutdown: %v", e)
					}
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
		cancel()
		t.Fatal("manager did not start")
		return nil
	}
	if os.Getenv("DP_TEST_CHROME") != "" {
		// Populate the isolated browser fixture before the gateway takes ownership of its journal.
		j := Journal{dir: dir}
		now := time.Now().Unix()
		for i, path := range []string{"/catalog/report", "/api/files/archive/quarterly/review/documents/attachments/preview/restricted/report.txt"} {
			j.add(Event{Time: now - int64(20-i*10), Kind: "waf", Level: "warn", Domain: "review.example.test", Rule: "review.example.test", Method: "GET", SourceIP: "2001:db8:1234:5678::25", Path: path, Result: []string{"detect", "block"}[i], MatchList: []WAFMatch{{ID: 930130, Name: wafCatalog[930130].Name, Field: "REQUEST_FILENAME", Evidence: "…/…"}, {ID: 949110, Name: wafCatalog[949110].Name}}})
		}
		for i := 0; i < 30; i++ {
			for n := 0; n < 8+((i*7)%13)+(i%8)*3; n++ {
				status := 200
				if n == 0 && i%3 == 0 {
					status = 502
				}
				j.add(Event{Time: now - 890 + int64(i*30), Kind: "access", Level: "info", Domain: "preview.example.test", Status: status, Detail: "GET"})
			}
		}
	}
	stop := start()
	defer func() { stop() }()
	processCode, processRaw := call("GET", "state", nil)
	var processState struct {
		Process struct {
			Status        string
			PID           int
			UptimeSeconds int64
		}
	}
	if processCode != 200 || json.Unmarshal([]byte(processRaw), &processState) != nil || processState.Process.Status != "running" || processState.Process.PID <= 0 || processState.Process.PID == os.Getpid() || processState.Process.UptimeSeconds < 0 {
		t.Fatalf("unexpected gateway process: %s", processRaw)
	}
	for _, tc := range []struct {
		action string
		status int
		state  string
	}{
		{"reload", 200, "running"}, {"stop", 200, "stopped"}, {"reload", 409, "stopped"}, {"start", 200, "running"}, {"restart", 200, "running"},
	} {
		oldPID := processState.Process.PID
		code, body := call("POST", "service", []byte(`{"action":"`+tc.action+`"}`))
		if code != tc.status {
			t.Fatalf("%s: %d %s", tc.action, code, body)
		}
		code, body = call("GET", "state", nil)
		processState.Process.PID = 0
		if code != 200 || json.Unmarshal([]byte(body), &processState) != nil || processState.Process.Status != tc.state {
			t.Fatalf("state after %s: %d %s", tc.action, code, body)
		}
		if (tc.action == "reload" && tc.status == 200 && processState.Process.PID != oldPID) || (tc.action == "restart" && processState.Process.PID == oldPID) {
			t.Fatalf("unexpected PID after %s", tc.action)
		}
	}
	for _, tc := range []struct {
		q          string
		bins, step int
	}{{"minutes=15", 30, 30}, {"minutes=60", 30, 120}, {"minutes=300", 30, 600}, {"minutes=1440", 30, 2880}, {"minutes=10080", 30, 20160}, {"minutes=43200", 30, 86400}, {"hours=1", 12, 300}, {"hours=168", 12, 50400}, {"hours=169", 0, 0}, {"minutes=abc", 0, 0}, {"minutes=15&hours=1", 0, 0}} {
		code, b := call("GET", "journal?"+tc.q, nil)
		if tc.bins == 0 {
			if code != 400 {
				t.Errorf("%s: HTTP %d", tc.q, code)
			}
			continue
		}
		var data struct {
			Trend       []Bucket
			StepSeconds int
		}
		if code != 200 || json.Unmarshal([]byte(b), &data) != nil || len(data.Trend) != tc.bins || data.StepSeconds != tc.step {
			t.Errorf("%s: HTTP %d, %d buckets, step %d", tc.q, code, len(data.Trend), data.StepSeconds)
		}
	}

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "isolated upstream") }))
	defer up.Close()
	record := Record{Site: Site{Domain: "site.example.test", Upstream: up.URL, TLS: "http", WAF: "off", Enable: true}}
	var revision int
	change := func(action, domain string, r Record, status int) {
		t.Helper()
		b, _ := json.Marshal(object{"action": action, "original": domain, "record": r, "revision": revision})
		code, msg := call("POST", "site", b)
		if code != status {
			t.Fatalf("change %s: %d %s", action, code, msg)
		}
		if status == 200 {
			revision++
		}
	}
	dns := record.Domain
	change("basic", "", record, 400)
	record.Name = "测试入口"
	change("basic", "", Record{Site: Site{Name: record.Name, Domain: dns}}, 400)
	change("save", "", record, 200)
	change("save", "", record, 409)
	visit := func(method string, want int) {
		t.Helper()
		req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/", h), nil)
		req.Host = dns
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want || want == 200 && string(b) != "isolated upstream" {
			t.Fatalf("%s: %d %s", method, resp.StatusCode, b)
		}
	}
	visit("GET", 200)
	change("toggle", dns, Record{}, 200)
	visit("GET", 404)
	change("toggle", dns, Record{}, 200)
	stop()
	stop = func() {}
	stop = start()
	visit("GET", 200)
	// An exception must not change where an unrelated path is sent.
	releaseStream := make(chan struct{})
	apiBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: ready\n\n")
			_ = http.NewResponseController(w).Flush()
			select {
			case <-releaseStream:
			case <-r.Context().Done():
			}
			return
		case "/socket":
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(buf, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: s3pPLMBiTxaQ9kYGzzhZRbK+xOo=\r\n\r\n")
			buf.Write([]byte{0x81, 2, 'o', 'k'})
			buf.Flush()
			return
		case "/body":
			_, err := io.Copy(io.Discard, r.Body)
			if err != nil {
				return
			}
			w.WriteHeader(204)
			return
		}
		w.Header().Set("X-Hide", "internal")
		fmt.Fprintf(w, "%s | %s | %s", r.URL.RequestURI(), r.Host, r.Header.Get("X-Route"))
	}))
	defer apiBackend.Close()
	record.Forward = ForwardOption{PathList: []PathRule{{Prefix: "/api/", Target: apiBackend.URL, Mode: "strip", Replacement: ""}, {Prefix: "/api/v2", Target: apiBackend.URL, Mode: "replace", Replacement: "/version2"}}, HeaderList: []HeaderRule{{Direction: "request", Name: "X-Route", Action: "set", Value: "isolated-value"}, {Direction: "response", Name: "X-Result", Action: "add", Value: "ok"}, {Direction: "response", Name: "X-Hide", Action: "delete"}}, Host: "backend.test", ReadSecond: 5, WriteSecond: 5, DialSecond: 2, ResponseSecond: 3, BodyMiB: 2, RequestBufferKiB: 1, Stream: true, Version: "1.1"}
	change("save", dns, record, 200)
	checkPath := func(uri, want string) {
		t.Helper()
		req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d%s", h, uri), nil)
		req.Host = dns
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || string(data) != want || resp.Header.Get("X-Hide") != "" || resp.Header.Get("X-Result") != "ok" {
			t.Fatalf("forward %s: %d %s, headers %v", uri, resp.StatusCode, data, resp.Header)
		}
	}
	checkPath("/apix/users", "isolated upstream")
	checkPath("/api/users?q=hi", "/users?q=hi | backend.test | isolated-value")
	checkPath("/api/v2/users?q=hi", "/version2/users?q=hi | backend.test | isolated-value")
	checkPath("/api", "/ | backend.test | isolated-value")
	checkPath("/api/v2/item%3Fx?a=1", "/version2/item%3Fx?a=1 | backend.test | isolated-value")
	request := func(method, uri string, body io.Reader) *http.Request {
		t.Helper()
		req, e := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", h, uri), body)
		if e != nil {
			t.Fatal(e)
		}
		req.Host = dns
		return req
	}
	// A child inherits from /, never from the matching /api rule. Saving a site
	// or other paths must not overwrite its local request/response policy.
	alias := "alias.example.test"
	record.AliasList = []string{alias}
	change("basic", dns, record, 200)
	change("basic", "", Record{Site: Site{Name: "冲突主机", Domain: alias, Upstream: up.URL}}, 409)
	child := PathRule{Prefix: "/api/child", Mode: "strip", InheritAction: true, RequestMode: "override", ResponseMode: "off", BodyMode: "override", BodyMiB: 1, HeaderList: []HeaderRule{{Direction: "request", Name: "X-Route", Action: "set", Value: "path-secret"}}}
	list := append(slices.Clone(record.Forward.PathList), child)
	setPaths := func(want int) { change("paths", dns, Record{Site: Site{Forward: ForwardOption{PathList: list}}}, want) }
	setPaths(200)
	root := record
	root.Upstream = apiBackend.URL
	change("root", dns, root, 200)
	checkChild := func(host, wantBody, wantHeader string) {
		t.Helper()
		req := request("GET", "/api/child/probe", nil)
		req.Host = host
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != 200 || string(body) != wantBody || resp.Header.Get("X-Result") != wantHeader {
			t.Fatalf("child: %s %q %v", resp.Status, body, resp.Header)
		}
	}
	checkChild(alias, "/probe | backend.test | path-secret", "")
	_, publicState := call("GET", "state", nil)
	if strings.Contains(publicState, "path-secret") {
		t.Fatal("path header disclosed")
	}
	c := &list[len(list)-1]
	c.HeaderList[0].Keep = true
	c.HeaderList[0].Value = ""
	setPaths(200)
	checkChild(alias, "/probe | backend.test | path-secret", "")
	c.Prefix = "/renamed"
	setPaths(400)
	c.Prefix = child.Prefix
	checkBodyLimit := func(n, want int) {
		t.Helper()
		resp, e := client.Do(request("POST", "/api/child/body", bytes.NewReader(make([]byte, n))))
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("child body: %d, want %d", resp.StatusCode, want)
		}
	}
	checkBodyLimit((1<<20)+1, 413)
	c.BodyMode = "off"
	c.BodyMiB = 0
	c.RequestMode = "off"
	c.ResponseMode = "override"
	c.HeaderList = []HeaderRule{{Direction: "response", Name: "X-Result", Action: "set", Value: "child"}}
	setPaths(200)
	checkBodyLimit((2<<20)+1, 204)
	checkChild(dns, "/probe | backend.test | ", "child")
	c.RequestMode = ""
	c.ResponseMode = "merge"
	c.HeaderChoiceList = []HeaderChoice{{Direction: "request", Name: "x-route", Enable: false}}
	setPaths(200)
	checkChild(dns, "/probe | backend.test | ", "child")
	c.HeaderList = nil
	setPaths(200)
	checkChild(dns, "/probe | backend.test | ", "ok")
	c.HeaderChoiceList = nil
	setPaths(200)
	checkChild(dns, "/probe | backend.test | isolated-value", "ok")
	inactive := false
	c.Enable = &inactive
	setPaths(200)
	checkChild(dns, "/child/probe | backend.test | isolated-value", "ok")
	list = record.Forward.PathList
	setPaths(200)
	record.AliasList = nil
	change("basic", dns, record, 200)
	// The first SSE event must arrive before the upstream ends the response.
	stream, err := client.Do(request("GET", "/api/stream", nil))
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	close(releaseStream)
	stream.Body.Close()
	if err != nil || line != "data: ready\n" {
		t.Fatalf("SSE: %q %v", line, err)
	}
	upgrade := request("GET", "/api/socket", nil)
	upgrade.Header.Set("Connection", "Upgrade")
	upgrade.Header.Set("Upgrade", "websocket")
	upgrade.Header.Set("Sec-WebSocket-Version", "13")
	upgrade.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	ws, err := client.Do(upgrade)
	if err != nil {
		t.Fatal(err)
	}
	var frame [4]byte
	_, err = io.ReadFull(ws.Body, frame[:])
	ws.Body.Close()
	if ws.StatusCode != 101 || err != nil || frame != [4]byte{0x81, 2, 'o', 'k'} {
		t.Fatalf("WebSocket: %d %x %v", ws.StatusCode, frame, err)
	}
	for _, tc := range []struct{ n, want int }{{128, 204}, {(2 << 20) + 1, 413}} {
		result, err := client.Do(request("POST", "/api/body", bytes.NewReader(make([]byte, tc.n))))
		if err != nil {
			t.Fatal(err)
		}
		result.Body.Close()
		if result.StatusCode != tc.want {
			t.Fatalf("body size %d: %d", tc.n, result.StatusCode)
		}
	}
	_, pub := call("GET", "state", nil)
	if strings.Contains(pub, "isolated-value") || !strings.Contains(pub, `"keep":true`) {
		t.Fatal("header value not protected in state")
	}
	record.Forward.HeaderList[0].Value = ""
	record.Forward.HeaderList[0].Keep = true
	change("save", dns, record, 200)
	stop()
	stop = func() {}
	stop = start()
	checkPath("/api/persist", "/persist | backend.test | isolated-value")
	record.Forward.PathList[0].Target = "invalid"
	change("save", dns, record, 400)
	checkPath("/api/persist", "/persist | backend.test | isolated-value")
	record.Forward = ForwardOption{}
	record.WAF = "detect"
	change("waf", dns, Record{Site: Site{WAF: "detect"}}, 200)
	checkPath("/api/persist", "/persist | backend.test | isolated-value")
	visit("PROPFIND", 200)
	record.WAF = "block"
	change("waf", dns, Record{Site: Site{WAF: "block"}}, 200)
	visit("PROPFIND", 403)
	visit("GET", 200)
	for _, q := range []string{"kind=access", "kind=waf"} {
		var logs struct {
			List  []Event
			Trend []Bucket
		}
		var b string
		for i := 0; i < 50; i++ {
			_, b = call("GET", "journal?hours=1&domain="+dns+"&"+q, nil)
			if json.Unmarshal([]byte(b), &logs) == nil && len(logs.List) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(logs.List) == 0 {
			t.Fatalf("missing %s events: %s", q, b)
		}
		var total int
		for _, bin := range logs.Trend {
			total += bin.Total
		}
		if total < 3 {
			t.Errorf("missing traffic: %d", total)
		}
		if q == "kind=waf" && !strings.Contains(b, "命中规则") {
			t.Errorf("missing WAF rule ID: %s", b)
		}
	}
	// A benign marker exercises actual rule execution, not just generated configuration.
	scope := WAFScope{Scope: "sites", SiteList: []string{dns}}
	policy := WAFPolicy{RuleList: []WAFRule{{WAFScope: scope, ID: 10001, Name: "表单检查", Enable: true, Target: "argument", Key: "comment", Operator: "equals", Value: "review-marker", Action: "block"}}, ExceptionList: []WAFException{{WAFScope: scope, ID: 10001, Enable: true, Path: "/review", Field: "comment"}}}
	setPolicy := func() {
		b, _ := json.Marshal(object{"revision": revision, "action": "waf-global", "wafPolicy": policy})
		code, msg := call("POST", "site", b)
		if code != 200 {
			t.Fatalf("WAF policy: %d %s", code, msg)
		}
		revision++
	}
	other := Record{Site: Site{Name: "范围", Domain: "scope.example.test", TLS: "http", WAF: "block", Enable: true, Upstream: up.URL}}
	change("save", "", other, 200)
	policy.BuiltinList = []WAFBuiltin{{ID: 911100, WAFScope: WAFScope{Scope: "all"}}}
	setPolicy()
	visit("PROPFIND", 200)
	policy.BuiltinList[0] = WAFBuiltin{ID: 911100, Enable: true, WAFScope: WAFScope{Scope: "sites", SiteList: []string{other.Domain}}}
	setPolicy()
	visit("PROPFIND", 200)
	stop()
	stop = func() {}
	stop = start()
	visit("PROPFIND", 200)
	policy.BuiltinList[0].WAFScope = scope
	setPolicy()
	visit("PROPFIND", 403)
	policy.BuiltinList = nil
	policy.RuleList[0].WAFScope = WAFScope{Scope: "all"}
	setPolicy()
	submit := func(path string, want int) {
		t.Helper()
		req := request("POST", path, strings.NewReader("comment=review-marker"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("custom rule %s: got %d want %d", path, res.StatusCode, want)
		}
	}
	submit("/private-review", 403)
	submit("/review", 200)
	reqOther := request("POST", "/review", strings.NewReader("comment=review-marker"))
	reqOther.Host = other.Domain
	reqOther.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resOther, err := client.Do(reqOther)
	if err != nil {
		t.Fatal(err)
	}
	resOther.Body.Close()
	if resOther.StatusCode != 403 {
		t.Fatalf("site exception affected other site: %d", resOther.StatusCode)
	}
	change("delete", other.Domain, Record{}, 200)

	_, hitRaw := call("GET", "journal?kind=waf&hours=1&domain="+dns, nil)
	var hitResponse struct{ List []Event }
	if err := json.Unmarshal([]byte(hitRaw), &hitResponse); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(hitResponse.List, func(e Event) bool {
		return e.Path == "/private-review" && e.Method == "POST" && e.SourceIP == "127.0.0.1" && e.Result == "block" && slices.ContainsFunc(e.MatchList, func(m WAFMatch) bool { return m.Name == "表单检查" && m.Evidence == "review-marker" })
	}) {
		t.Fatalf("missing correlated custom rule: %s", hitRaw)
	}
	policy.RuleList[0].Action = "log"
	setPolicy()
	submit("/logged-review", 200)
	for i := 0; ; i++ {
		_, hitRaw = call("GET", "journal?kind=waf&hours=1&domain="+dns, nil)
		if err := json.Unmarshal([]byte(hitRaw), &hitResponse); err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(hitResponse.List, func(e Event) bool { return e.Path == "/logged-review" && e.Result == "pass" }) {
			break
		}
		if i >= 50 {
			t.Fatal("no confirmed non-blocking WAF result", hitRaw)
		}
		time.Sleep(20 * time.Millisecond)
	}
	policy.RuleList[0].Action = "block"
	policy.ExceptionList[0].Enable = false
	setPolicy()
	submit("/review", 403)
	change("waf", dns, Record{Site: Site{WAF: "detect"}}, 200)
	submit("/review", 200)
	policy.RuleList = []WAFRule{}
	policy.ExceptionList = nil
	setPolicy()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: dns}, DNSNames: []string{dns, "*.xx.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := x509.MarshalECPrivateKey(key)
	record.Certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	record.Key = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: raw}))
	record.TLS = "manual"
	occupied, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", s))
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	change("tls", dns, record, 500)
	visit("GET", 200)
	occupied.Close()
	change("tls", dns, record, 200)
	badAlias := record
	badAlias.AliasList = []string{"not-covered.example.test"}
	change("basic", dns, badAlias, 400)
	change("waf", dns, Record{Site: Site{WAF: "off"}}, 200)
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(record.Certificate))
	conn, e := tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s), &tls.Config{ServerName: dns, RootCAs: roots})
	if e != nil {
		t.Fatal(e)
	}
	conn.Close()
	_, b := call("GET", "state", nil)
	if strings.Contains(b, "PRIVATE KEY") || !strings.Contains(b, tmpl.NotAfter.UTC().Format(time.RFC3339)) {
		t.Fatalf("unsafe or missing certificate metadata")
	}
	record.Forward.HTTPEntry = "redirect"
	change("tls", dns, Record{Site: Site{TLS: "manual", Forward: ForwardOption{HTTPEntry: "redirect"}}}, 200)
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/dir?q=1", h), nil)
	req.Host = dns
	redirectClient := &http.Client{Transport: client.Transport, Timeout: client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	red, err := redirectClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	red.Body.Close()
	if red.StatusCode != 308 || red.Header.Get("Location") != fmt.Sprintf("https://%s:%d/dir?q=1", dns, s) {
		t.Fatal("invalid HTTPS redirect", red.Status, red.Header.Get("Location"))
	}
	record.Forward.HTTPEntry = "reject"
	change("save", dns, record, 200)
	visit("GET", 404)
	record.Key = "invalid"
	change("save", dns, record, 400)
	change("delete", dns, Record{}, 200)
	visit("GET", 404)
	// Insert the catch-all first; insertion order must never shadow a specific site.
	content := filepath.Join(dir, "sites", "front")
	if err := os.MkdirAll(content, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(content, "index.html"), []byte("static page"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "sites.json"), filepath.Join(content, "private")); err != nil {
		t.Fatal(err)
	}
	makeSite := func(domain string, action RouteAction) Record {
		return Record{Site: Site{Name: domain, Domain: domain, TLS: "http", WAF: "off", Enable: true, Action: action}}
	}
	fallback := makeSite("*", RouteAction{Kind: "respond", Status: 404, Body: `missing {http.request.host}`})
	wild := makeSite("*.xx.com", RouteAction{Kind: "static", Directory: "front"})
	wild.Forward.PathList = []PathRule{{Prefix: "/api/", Target: up.URL, Mode: "strip"}, {Prefix: "/go", Mode: "keep", Action: RouteAction{Kind: "redirect", Status: 307, URL: "https://example.test/new"}}, {Prefix: "/health", Mode: "keep", Action: RouteAction{Kind: "respond", Status: 200, Body: "healthy"}}, {Prefix: "/assets", Mode: "strip", Action: RouteAction{Kind: "static", Directory: "front"}}}
	exact := makeSite("nas.xx.com", RouteAction{})
	exact.Upstream = up.URL
	exact.AliasList = []string{"files.xx.com"}
	for _, rule := range []Record{fallback, wild, exact} {
		change("save", "", rule, 200)
	}
	check := func(host, path string, status int, text, location string) {
		t.Helper()
		req := request("GET", path, nil)
		req.Host = host
		req.Header.Set("X-Site-Directory", "other")
		res, e := redirectClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		body, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != status || text != "" && string(body) != text || res.Header.Get("Location") != location {
			t.Fatalf("%s%s: %v %q %q %v", host, path, res.Status, body, res.Header.Get("Location"), e)
		}
	}
	stop()
	stop = func() {}
	stop = start()
	check(exact.Domain, "/", 200, "isolated upstream", "")
	check("files.xx.com", "/", 200, "isolated upstream", "")
	check("test.xx.com", "/", 200, "static page", "")
	check("test.xx.com", "/private", 404, "", "")
	check("test.xx.com", "/api/users", 200, "isolated upstream", "")
	check("test.xx.com", "/assets?q=1", 308, "", "./assets/?q=1")
	check("test.xx.com", "/assets/", 200, "static page", "")
	check("test.xx.com", "/assets/index.html", 200, "static page", "")
	check("test.xx.com", "/go", 307, "", "https://example.test/new")
	check("test.xx.com", "/health", 200, "healthy", "")
	for _, host := range []string{"xx.com", "two.sub.xx.com", "unknown"} {
		check(host, "/", 404, fallback.Action.Body, "")
	}
	for _, pair := range [][2]string{{wild.Domain, "test.xx.com"}, {exact.Domain, exact.Domain}, {"*", "unknown"}} {
		var events struct{ List []Event }
		for i := 0; i < 50; i++ {
			_, raw := call("GET", "journal?kind=access&hours=24&domain="+pair[0], nil)
			if e := json.Unmarshal([]byte(raw), &events); e != nil {
				t.Fatal(e)
			}
			if len(events.List) > 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(events.List) == 0 {
			t.Fatalf("no logs for %s", pair[0])
		}
		hit := false
		for _, e := range events.List {
			if e.Rule != pair[0] {
				t.Fatalf("wrong rule: %+v", e)
			}
			if e.Domain == pair[1] {
				hit = true
			}
		}
		if !hit {
			t.Fatalf("missing original host %s", pair[1])
		}
	}
	wild.TLS = "auto"
	change("save", wild.Domain, wild, 400)
	wild.TLS = "manual"
	wild.Key = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: raw}))
	wild.Certificate = record.Certificate
	change("save", wild.Domain, wild, 200)
	check("test.xx.com", "/path?q=1", 308, "", fmt.Sprintf("https://test.xx.com:%d/path?q=1", s))
	check(exact.Domain, "/", 200, "isolated upstream", "")
	conn, e = tls.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s), &tls.Config{ServerName: "test.xx.com", RootCAs: roots})
	if e != nil {
		t.Fatal(e)
	}
	conn.Close()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		literal := makeSite(ip, RouteAction{Kind: "respond", Status: 200, Body: "local"})
		change("save", "", literal, 200)
		host := ip
		if ip == "::1" {
			host = "[::1]"
		}
		check(host, "/", 200, "local", "")
		change("delete", ip, Record{}, 200)
	}
	for _, rule := range []Record{exact, wild, fallback} {
		change("delete", rule.Domain, Record{}, 200)
	}
	check("unknown", "/", 404, "", "")
	if chrome := os.Getenv("DP_TEST_CHROME"); chrome != "" {
		args := []string{"testdata/browser.cjs", chrome, filepath.Join(dir, "chrome-0"), "http://" + addr, up.URL, fmt.Sprintf("http://127.0.0.1:%d", h), panel.URL}
		cmd := exec.Command("node", args...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("browser: %v: %s", err, b)
		} else {
			t.Log(string(b))
		}
	}
}

func TestManagementErrorKey(t *testing.T) {
	m := Manager{}
	r := httptest.NewRequest("GET", "http://localhost/api/journal?hours=0", nil)
	r.Header.Set("X-DP-Proxy", "1")
	w := httptest.NewRecorder()
	m.api(w, r)
	if w.Code != 400 || strings.TrimSpace(w.Body.String()) != ".langJournalRange" {
		t.Fatalf("unexpected error contract: %d %s", w.Code, w.Body.String())
	}
	j := Journal{dir: t.TempDir()}
	for _, k := range []string{"caddy", "access", "manager"} {
		j.add(Event{Kind: k, Level: "info", Domain: "a.test"})
	}
	out, err := j.query(journalFilter{Kind: "", Domain: "[caddy]"}, 60, 12)
	if err != nil {
		t.Fatal(err)
	}
	list := out["list"].([]Event)
	if len(list) != 2 || list[0].Kind != "manager" || list[1].Kind != "caddy" || list[0].Cursor <= list[1].Cursor {
		t.Fatalf("invalid service log: %v", list)
	}
	out, err = j.query(journalFilter{Kind: "access", Domain: "a.test"}, 60, 12)
	if err != nil || out["cursor"] != list[0].Cursor {
		t.Fatalf("clear cursor must not depend on filter: %v %v", out, err)
	}
}
