package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type Event struct {
	Cursor    int64      `json:"cursor,omitempty"`
	Rule      string     `json:"rule,omitempty"`
	Time      int64      `json:"time"`
	Kind      string     `json:"kind"`
	Level     string     `json:"level"`
	Domain    string     `json:"domain,omitempty"`
	Detail    string     `json:"detail"`
	Status    int        `json:"status,omitempty"`
	SourceIP  string     `json:"sourceIP,omitempty"`
	Path      string     `json:"path,omitempty"`
	Method    string     `json:"method,omitempty"`
	Mode      string     `json:"mode,omitempty"`
	Result    string     `json:"result,omitempty"`
	MatchList []WAFMatch `json:"matchList,omitempty"`
	Tx        string     `json:"tx,omitempty"`
}
type Journal struct {
	mu      sync.Mutex
	dir     string
	problem error
	cursor  int64
}

// Keep only selected fields: raw access and Coraza messages may contain cookies, query secrets or request bodies.
var logName = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,80}$`)

func parseGatewayLog(b []byte) (Event, bool) {
	var row struct {
		Rule                                string `json:"site_rule"`
		TS                                  float64
		Level, Logger, Msg, Error, Hostname string
		Status                              int
		Tx                                  string `json:"waf_tx"`
		ID                                  string `json:"unique_id"`
		Mode                                string `json:"waf_mode"`
		RequestAction                       string `json:"waf_request_action"`
		URI                                 string
		ClientIP                            string `json:"client_ip"`
		Request                             struct{ Host, Method string }
	}
	if json.Unmarshal(b, &row) != nil {
		return Event{}, false
	}
	if row.Level == "" {
		return Event{}, false
	}
	e := Event{Time: int64(row.TS), Level: row.Level, Kind: "caddy"}
	if e.Time == 0 {
		e.Time = time.Now().Unix()
	}
	name := row.Request.Host
	if name == "" {
		name = row.Hostname
	}
	if h, _, err := net.SplitHostPort(name); err == nil {
		name = h
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	if hostname(strings.ToLower(name)) || net.ParseIP(name) != nil {
		e.Domain = strings.ToLower(name)
	}
	switch {
	case strings.HasPrefix(row.Logger, "http.log.access"):
		e.Kind = "access"
		// Keep unmatched requests distinct from historical records without rule metadata.
		if row.Rule == "unmatched" {
			e.Rule = "[unmatched]"
		} else {
			e.Rule = strings.TrimPrefix(row.Rule, "site:")
		}
		e.Status = row.Status
		e.Detail = "HTTP 请求"
		if slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "DELETE", "PATCH", "OPTIONS", "CONNECT", "TRACE"}, row.Request.Method) {
			e.Detail = row.Request.Method
		}
		e.Tx = row.Tx
		if row.Tx != "" && httpMethod.MatchString(row.Request.Method) {
			e.Method = row.Request.Method
		}
		if row.Mode == "detect" || row.Mode == "block" {
			e.Mode = row.Mode
		}
		if row.RequestAction == "pass" && row.Tx != "" {
			e.Result = "pass"
		}
	case strings.Contains(row.Logger, "waf") && row.Msg == "WAF rule violation detected":
		e.Kind = "waf"
		e.Detail = "请求已拦截"
		e.Tx = row.ID
		e.Result = "block"
		e.Path = eventPath(row.URI)
		if ip := net.ParseIP(row.ClientIP); ip != nil {
			e.SourceIP = ip.String()
		}
	case strings.Contains(row.Logger, "waf") && strings.HasPrefix(row.Msg, "[client "):
		if !parseWAFMatch(row.Msg, &e) {
			return Event{}, false
		}
	default:
		if row.Logger == "admin.api" && row.Msg == "received request" {
			return Event{}, false
		}
		e.Detail = "Caddy"
		if logName.MatchString(row.Logger) {
			e.Detail = row.Logger
		}
		switch row.Msg {
		case "server running", "certificate obtained successfully", "obtaining certificate", "could not get certificate from issuer", "will retry", "shutting down apps, then terminating", "admin endpoint started", "loading new config", "load complete", "request error":
			e.Detail += " · " + row.Msg
		default:
			if len(row.Msg) < 100 && safeRuntimeMsg.MatchString(row.Msg) {
				e.Detail += " · " + row.Msg
			}
		}
		for _, reason := range []string{"connection refused", "address already in use", "context deadline exceeded", "no such host", "certificate has expired", "certificate signed by unknown authority", "i/o timeout", "permission denied"} {
			if strings.Contains(row.Error+row.Msg, reason) {
				e.Detail += " · " + reason
				break
			}
		}
	}
	return e, true
}

var safeRuntimeMsg = regexp.MustCompile(`^[a-z][a-z ,;-]{2,98}$`)

func (j *Journal) add(e Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cursor = max(time.Now().UnixMicro(), j.cursor+1)
	e.Cursor = j.cursor
	if e.Time == 0 {
		e.Time = time.Now().Unix()
	}
	path := filepath.Join(j.dir, "events.jsonl")
	err := func() error {
		info, err := os.Stat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if info != nil && info.Size() >= 2<<20 {
			if err = os.Rename(path, path+".1"); err != nil {
				return err
			}
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(e)
		return errors.Join(err, f.Close())
	}()
	if err != nil {
		fmt.Fprintln(os.Stderr, "写入插件日志失败:", err)
		j.problem = err
	}
}
func (j *Journal) collect(r io.Reader) {
	br := bufio.NewReaderSize(r, 256<<10)
	for {
		line, long, err := br.ReadLine()
		if err != nil {
			return
		}
		if long {
			for long && err == nil {
				_, long, err = br.ReadLine()
			}
			j.add(Event{Kind: "manager", Level: "warn", Detail: "单条 Caddy 日志过大，未计入统计"})
			continue
		}
		if e, ok := parseGatewayLog(line); ok {
			j.add(e)
		}
	}
}

type Bucket struct {
	Time   int64 `json:"time"`
	Total  int   `json:"total"`
	Client int   `json:"client"`
	Server int   `json:"server"`
}

type journalFilter struct{ Kind, Domain, Level, SourceIP string }

func (j *Journal) query(filter journalFilter, minutes, count int) (object, error) {
	var data []byte
	j.mu.Lock()
	err := j.problem
	if err == nil {
		for _, name := range []string{"events.jsonl.1", "events.jsonl"} {
			b, e := os.ReadFile(filepath.Join(j.dir, name))
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				err = e
				break
			}
			data = append(data, b...)
		}
	}
	j.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var events []Event
	domainMap := map[string]Event{}
	wafMap := map[string]Event{}
	scan := bufio.NewScanner(bytes.NewReader(data))
	for scan.Scan() {
		var e Event
		if err = json.Unmarshal(scan.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("日志记录无效: %w", err)
		}
		if e.Kind == "access" && e.Tx != "" {
			domainMap[e.Tx] = e
		}
		if e.Kind == "waf" {
			wafHistory(&e)
			if filter.Kind == "waf" && e.Tx != "" {
				if prev, ok := wafMap[e.Tx]; ok {
					mergeWAFEvent(&prev, e)
					wafMap[e.Tx] = prev
				} else {
					wafMap[e.Tx] = e
				}
			}
		}
		events = append(events, e)
	}
	if err = scan.Err(); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	start := now + 1 - int64(minutes)*60
	bins := make([]Bucket, count)
	step := int64(minutes) * 60 / int64(count)
	var firstEvent, cursor int64
	for i := range bins {
		bins[i].Time = start + int64(i)*step
	}
	list := []Event{}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		cursor = max(cursor, e.Cursor)
		if e.Time > 0 && e.Time <= now && (firstEvent == 0 || e.Time < firstEvent) {
			firstEvent = e.Time
		}
		if e.Kind == "waf" && e.Tx != "" {
			if filter.Kind == "waf" {
				group, ok := wafMap[e.Tx]
				if !ok {
					continue
				}
				delete(wafMap, e.Tx)
				e = group
			}
			if access, ok := domainMap[e.Tx]; ok {
				e.Domain = access.Domain
				e.Rule = access.Rule
				e.Method = access.Method
				if e.Method == "" && httpMethod.MatchString(access.Detail) {
					e.Method = access.Detail
				}
				if e.Result == "" && access.Mode == "detect" {
					e.Result = "detect"
				} else if e.Result == "" && filter.Kind == "waf" && access.Result == "pass" {
					// Reaching the site handler proves the request passed WAF, independently of the upstream HTTP status.
					e.Result = "pass"
				}
			}
		}
		if e.Kind == "waf" && len(e.MatchList) > 0 {
			m := e.MatchList[0]
			e.Detail = fmt.Sprintf("命中规则 %d", m.ID)
			if m.Name != "" {
				e.Detail += " · " + m.Name
			}
		}
		e.Tx = ""
		site := e.Rule
		if site == "" {
			site = e.Domain
		}
		if filter.Domain == "[caddy]" && (e.Kind == "caddy" || e.Kind == "manager") {
			site = filter.Domain
		}
		if e.Time < start || e.Time > now || (filter.Domain != "" && filter.Domain != site) {
			continue
		}
		if e.Kind == "access" {
			p := min(count-1, int((e.Time-start)/step))
			bins[p].Total++
			if e.Status >= 500 {
				bins[p].Server++
			} else if e.Status >= 400 {
				bins[p].Client++
			}
		}
		if len(list) < 200 && (filter.SourceIP == "" || filter.SourceIP == e.SourceIP) && (filter.Kind == "" || e.Kind == filter.Kind) && (filter.Level == "" || e.Level == filter.Level) {
			list = append(list, e)
		}
	}
	return object{"cursor": cursor, "list": list, "trend": bins, "stepSeconds": step, "firstEvent": firstEvent}, nil
}
