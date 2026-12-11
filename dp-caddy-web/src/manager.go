package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Manager struct {
	caddyCmd   *exec.Cmd
	caddyStart time.Time
	caddyExit  <-chan struct{}
	mu         sync.Mutex
	state      State
	gateway    *Gateway
	journal    *Journal
	// If runtime and disk can no longer be reconciled, restart from the committed state.
	stop func()
}

func (m *Manager) restore() error {
	b, err := os.ReadFile(filepath.Join(m.journal.dir, "sites.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &m.state); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range m.state.List {
		if err = r.validate(false); err != nil {
			return err
		}
		for _, host := range r.hostList() {
			if seen[host] {
				return errors.New("域名重复")
			}
			seen[host] = true
		}
	}
	return m.state.importSitePolicy()
}

func (m *Manager) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	host := (&url.URL{Host: r.Host}).Hostname()
	if net.ParseIP(host) == nil && host != "localhost" {
		http.Error(w, ".langAdminHost", 403)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if origin != scheme+"://"+r.Host {
			http.Error(w, ".langAdminOrigin", http.StatusForbidden)
			return
		}
	}
	if r.Header.Get("X-DP-Proxy") != "1" {
		http.Error(w, ".langAdminMarker", 403)
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/api/state":
		m.mu.Lock()
		defer m.mu.Unlock()
		list := []object{}
		for _, r := range m.state.List {
			end, status := r.expiry(m.gateway.Storage)
			site := r.Site
			site.Forward = site.Forward.public()
			list = append(list, object{"site": site, "expiry": end, "note": status})
		}
		writeJSON(w, object{"process": m.processInfo(), "revision": m.state.Revision, "wafPolicy": m.state.WAFPolicy, "list": list, "http": m.gateway.HTTP, "https": m.gateway.HTTPS})
	case r.Method == "GET" && r.URL.Path == "/api/waf-catalog":
		writeJSON(w, wafCatalog)
	case r.Method == "GET" && r.URL.Path == "/api/journal":
		q := r.URL.Query()
		var minutes, count int
		if q.Has("minutes") {
			minutes, _ = strconv.Atoi(q.Get("minutes"))
			count = 30
			if q.Has("hours") || !slices.Contains([]int{15, 60, 300, 1440, 10080, 43200}, minutes) {
				http.Error(w, ".langOverviewRange", 400)
				return
			}
		} else {
			hours, err := strconv.Atoi(q.Get("hours"))
			if err != nil || hours < 1 || hours > 168 {
				http.Error(w, ".langJournalRange", 400)
				return
			}
			minutes = hours * 60
			count = 12
		}
		filter := journalFilter{Kind: q.Get("kind"), Domain: q.Get("domain"), Level: q.Get("level")}
		if ip := q.Get("sourceIP"); ip != "" {
			parsed := net.ParseIP(ip)
			if parsed == nil {
				http.Error(w, ".langWafSource", 400)
				return
			}
			filter.SourceIP = parsed.String()
		}
		out, err := m.journal.query(filter, minutes, count)
		if err != nil {
			log.Printf("读取日志失败: %v", err)
			http.Error(w, ".langJournalRead", 500)
			return
		}
		m.mu.Lock()
		out["process"] = m.processInfo()
		m.mu.Unlock()
		writeJSON(w, out)
	case r.Method == "POST" && r.URL.Path == "/api/service":
		m.service(w, r)
	case r.Method == "POST" && r.URL.Path == "/api/site":
		m.change(w, r)
	default:
		http.Error(w, ".langApiMissing", 404)
	}
}

// The caller holds the manager lock while taking the process snapshot.
func (m *Manager) processInfo() object {
	process := object{"status": "stopped"}
	if m.caddyRunning() {
		process = object{"status": "running", "pid": m.caddyCmd.Process.Pid, "uptimeSeconds": int64(time.Since(m.caddyStart) / time.Second)}
	} else if m.caddyCmd != nil {
		process["status"] = "exited"
	}
	return process
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func (m *Manager) change(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision     *uint64    `json:"revision"`
		Original     string     `json:"original"`
		Action       string     `json:"action"`
		GlobalPolicy *WAFPolicy `json:"wafPolicy"`
		Record       struct {
			Record
			Forward   *ForwardOption `json:"forward"`
			WAFPolicy *WAFPolicy     `json:"wafPolicy"`
		} `json:"record"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF || in.Revision == nil {
		http.Error(w, ".langSiteRequest", 400)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.caddyRunning() {
		http.Error(w, ".langServiceStopped", 409)
		return
	}
	if *in.Revision != m.state.Revision {
		http.Error(w, ".langRevisionConflict", 409)
		return
	}
	next := State{Revision: m.state.Revision + 1, List: slices.Clone(m.state.List), WAFPolicy: m.state.WAFPolicy}
	idx := slices.IndexFunc(next.List, func(s Record) bool { return s.Domain == in.Original })
	if in.Original != "" && idx < 0 {
		http.Error(w, ".langSiteMissing", 404)
		return
	}
	entry := in.Record.Record
	switch in.Action {
	case "root":
		if idx < 0 || in.Record.Forward == nil {
			http.Error(w, ".langSiteRequest", 400)
			return
		}
		site := &next.List[idx]
		headers := in.Record.Forward.HeaderList
		if err := keepHeaderValues(headers, site.Forward.HeaderList); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		site.Action, site.Upstream = entry.Action, entry.Upstream
		site.Forward.HeaderList = headers
		if err := site.Action.validate(site.Upstream); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := site.Forward.validate(site.TLS, site.Action, site.Upstream); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	case "paths":
		if idx < 0 || in.Record.Forward == nil || in.Record.Forward.PathList == nil {
			http.Error(w, ".langSiteRequest", 400)
			return
		}
		forward := &next.List[idx].Forward
		list := in.Record.Forward.PathList
		if err := keepPathValues(list, forward.PathList); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		forward.PathList = list
		if err := forward.validate(next.List[idx].TLS, next.List[idx].Action, next.List[idx].Upstream); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	case "basic", "save":
		for i, h := range entry.AliasList {
			if ip := net.ParseIP(h); ip != nil {
				entry.AliasList[i] = ip.String()
			}
		}
		if ip := net.ParseIP(entry.Domain); ip != nil {
			entry.Domain = ip.String()
		}
		var old Record
		if idx >= 0 {
			old = next.List[idx]
		}
		entry.Name = strings.TrimSpace(entry.Name)
		if entry.Name == "" {
			if in.Action == "basic" || idx < 0 {
				http.Error(w, ".langSiteName", 400)
				return
			}
			entry.Name = old.Name
		}
		entry.WAFPolicy = old.WAFPolicy
		entry.Forward = old.Forward
		if in.Record.Forward != nil {
			entry.Forward = *in.Record.Forward
		} else if entry.TLS == "http" {
			entry.Forward.HTTPEntry = ""
		}
		if in.Action == "basic" {
			entry.Forward.PathList = old.Forward.PathList
			entry.Forward.HTTPEntry = old.Forward.HTTPEntry
			entry.TLS, entry.WAF, entry.Enable = "http", "off", true
			if idx >= 0 {
				entry.TLS, entry.WAF, entry.Enable = old.TLS, old.WAF, old.Enable
			}
			entry.Certificate, entry.Key = old.Certificate, old.Key
		} else if in.Record.Forward != nil {
			if err := keepPathValues(entry.Forward.PathList, old.Forward.PathList); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		if err := keepHeaderValues(entry.Forward.HeaderList, old.Forward.HeaderList); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if idx >= 0 && entry.TLS == "manual" && entry.Certificate == "" && entry.Key == "" {
			entry.Certificate, entry.Key = old.Certificate, old.Key
		}
		if err := entry.validate(true); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		hostList := entry.hostList()
		for i, s := range next.List {
			if i == idx {
				continue
			}
			for _, host := range s.hostList() {
				if slices.Contains(hostList, host) {
					http.Error(w, ".langDomainExists", 409)
					return
				}
			}
		}
		if idx < 0 {
			next.List = append(next.List, entry)
		} else {
			if old.Domain != entry.Domain {
				next.WAFPolicy = next.WAFPolicy.changeSite(old.Domain, entry.Domain)
			}
			next.List[idx] = entry
		}
	case "waf-policy":
		http.Error(w, ".langWafReload", 409)
		return
	case "waf-global":
		if in.GlobalPolicy == nil || in.Original != "" {
			http.Error(w, ".langSiteRequest", 400)
			return
		}
		if err := in.GlobalPolicy.validateGlobal(next.List); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := in.GlobalPolicy.validateAssignment(next.WAFPolicy, next.List); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		next.WAFPolicy = *in.GlobalPolicy
	case "tls", "waf":
		if idx < 0 {
			http.Error(w, ".langSelectSite", 400)
			return
		}
		site := &next.List[idx]
		if in.Action == "waf" {
			if !slices.Contains([]string{"off", "detect", "block"}, entry.WAF) {
				http.Error(w, ".langWafMode", 400)
				return
			}
			site.WAF = entry.WAF
		} else {
			site.TLS = entry.TLS
			if site.TLS != "manual" || entry.Certificate != "" || entry.Key != "" {
				site.Certificate, site.Key = entry.Certificate, entry.Key
			}
			if in.Record.Forward != nil {
				site.Forward.HTTPEntry = in.Record.Forward.HTTPEntry
			} else if site.TLS == "http" {
				site.Forward.HTTPEntry = ""
			}
			if err := site.validate(true); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
	case "delete", "toggle":
		if idx < 0 {
			http.Error(w, ".langSelectSite", 400)
			return
		}
		if in.Action == "delete" {
			next.WAFPolicy = next.WAFPolicy.changeSite(in.Original, "")
			next.List = slices.Delete(next.List, idx, idx+1)
		} else {
			next.List[idx].Enable = !next.List[idx].Enable
			if next.List[idx].Enable {
				if err := next.List[idx].validate(true); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
			}
		}
	default:
		http.Error(w, ".langActionUnsupported", 400)
		return
	}
	domain := in.Original
	if in.Action == "save" || in.Action == "basic" {
		domain = entry.Domain
	}
	m.journal.add(Event{Kind: "manager", Level: "info", Domain: domain, Detail: "应用规则 · " + in.Action})
	if err := m.commit(next); err != nil {
		m.journal.add(Event{Kind: "manager", Level: "error", Domain: domain, Detail: "应用规则失败"})
		log.Printf("应用规则失败: %v", err)
		if errors.Is(err, errPortOccupied) {
			http.Error(w, errPortOccupied.Error(), 500)
		} else {
			http.Error(w, ".langConfigSave", 500)
		}
		return
	}
	writeJSON(w, object{"success": true})
}
func (m *Manager) commit(next State) error {
	f, err := os.CreateTemp(m.journal.dir, ".sites-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(next)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	err = m.gateway.applyConfig(next, false)
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(m.journal.dir, "sites.json"))
	}
	if err != nil {
		if e := m.gateway.applyConfig(m.state, false); e != nil {
			m.stop()
			return fmt.Errorf("恢复运行配置失败，将重启: %w", errors.Join(err, e))
		}
		return err
	}
	m.state = next
	return nil
}
