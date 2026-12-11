package main

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type WAFMatch struct {
	ID       int    `json:"id"`
	Name     string `json:"name,omitempty"`
	Field    string `json:"field,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

const logQuote = `"(?:[^"\\]|\\.)*"`

// Parse the fixed metadata trailer, not bracket-like text inside user-controlled messages.
var wafTrailer = regexp.MustCompile(` \[file ` + logQuote + `\] \[line "\d+"\] \[id "(\d+)"\] \[rev ` + logQuote + `\] \[msg (` + logQuote + `)\] \[data (` + logQuote + `)\] \[severity ` + logQuote + `\] \[ver ` + logQuote + `\] \[maturity ` + logQuote + `\] \[accuracy ` + logQuote + `\]((?: \[tag ` + logQuote + `\])*) \[hostname ` + logQuote + `\] \[uri (` + logQuote + `)\] \[unique_id "([A-Za-z0-9_-]{1,64})"\](?:\[msg_match_\d+ ` + logQuote + `\] \[data_match_\d+ ` + logQuote + `\])*\z`)
var wafClient = regexp.MustCompile(`^\[client "([0-9A-Fa-f.:]+)"\] Coraza: (Access denied \(phase [1-5]\)\.|Warning\.)`)
var wafVariable = regexp.MustCompile(`^(?:ARGS(?:_GET|_POST|_NAMES)?|REQUEST_[A-Z_]+|FILES[A-Z_]*|XML|TX)(?::[A-Za-z0-9_.-]{1,64})?$`)
var wafData = regexp.MustCompile(`^Matched Data: (.*?) found within ([A-Z_]+(?::[A-Za-z0-9_.-]{1,64})?): `)
var secretField = regexp.MustCompile(`(?i)pass(word|wd)?|secret|token|cookie|authorization|credential|api.?key|session|signature|bearer`)
var sensitivePathPart = regexp.MustCompile(`(?i)^(?:invite|reset|auth|login|recover|callback|key|ticket|code)$`)
var pathPart = regexp.MustCompile(`^[a-zA-Z0-9._~-]{1,32}$`)
var opaquePart = regexp.MustCompile(`(?i)[0-9a-f]{12,}|[a-z0-9_-]{24,}|[0-9]{7,}`)
var safeToken = regexp.MustCompile(`[\pL\pN_]+|[^\pL\pN_]+`)
var signatureWord = regexp.MustCompile(`(?i)^(?:select|from|where|union|script|iframe|onerror|alert|javascript|etc|passwd|html|svg|src|img|and|or)$`)

func eventPath(raw string) string {
	u, err := url.ParseRequestURI(raw)
	if err != nil || !strings.HasPrefix(u.Path, "/") {
		return ""
	}
	parts := strings.Split(u.EscapedPath(), "/")
	prevSecret := false
	for i, s := range parts {
		if s != "" && (prevSecret || !pathPart.MatchString(s) || opaquePart.MatchString(s)) {
			parts[i] = "…"
		}
		prevSecret = secretField.MatchString(s) || sensitivePathPart.MatchString(s)
	}
	if len(parts) > 18 {
		parts = append(parts[:18], "…")
	}
	return strings.Join(parts, "/")
}
func matchExcerpt(value string) string {
	var b strings.Builder
	for _, s := range safeToken.FindAllString(value, -1) {
		if signatureWord.MatchString(s) {
			b.WriteString(s)
		} else if strings.Trim(s, " <>./=\"'();:-_[]{}!&|*+") == "" {
			b.WriteString(s)
		} else {
			b.WriteString("…")
		}
		if b.Len() > 80 {
			break
		}
	}
	v := []rune(b.String())
	if len(v) > 80 {
		return string(v[:80]) + "…"
	}
	return string(v)
}
func parseWAFMatch(msg string, e *Event) bool {
	m := wafTrailer.FindStringSubmatch(msg)
	if m == nil {
		return false
	}
	id, _ := strconv.Atoi(m[1])
	name, _ := strconv.Unquote(m[2])
	data, _ := strconv.Unquote(m[3])
	uri, _ := strconv.Unquote(m[5])
	e.Kind = "waf"
	e.Tx = m[6]
	e.Path = eventPath(uri)
	hit := WAFMatch{ID: id, Name: wafCatalog[id].Name}
	if c := wafClient.FindStringSubmatch(msg); c != nil {
		if ip := net.ParseIP(c[1]); ip != nil {
			e.SourceIP = ip.String()
		}
		if strings.HasPrefix(c[2], "Access denied") {
			e.Result = "block"
		}
	}
	if id >= 10000 && id <= 19999 && wafName.MatchString(name) {
		hit.Name = name
		field := strings.TrimPrefix(data, "DP ")
		if wafVariable.MatchString(field) {
			hit.Field = field
		}
		if t := regexpWafLiteral.FindStringSubmatch(m[4]); t != nil && wafLiteral.MatchString(t[1]) && hit.Field != "" && !secretField.MatchString(hit.Field) {
			hit.Evidence = t[1]
		}
	}
	if d := wafData.FindStringSubmatch(data); d != nil && wafVariable.MatchString(d[2]) {
		hit.Field = d[2]
		if !secretField.MatchString(hit.Field) {
			if d[1] == "XSS data" || d[1] == "" {
				hit.Evidence = matchExcerpt(strings.TrimPrefix(data, d[0]))
			} else {
				hit.Evidence = matchExcerpt(d[1])
			}
		}
	}
	if hit.Field == "" && wafVariable.MatchString(wafCatalog[id].Target) {
		hit.Field = wafCatalog[id].Target
	}
	if hit.Field == "REQUEST_FILENAME" && e.Path != "" {
		hit.Evidence = e.Path
	}
	if hit.Field == "REQUEST_METHOD" && httpMethod.MatchString(data) {
		hit.Evidence = data
	}
	if hit.Field != "" && secretField.MatchString(hit.Field) {
		hit.Evidence = "已脱敏"
	}
	e.MatchList = []WAFMatch{hit}
	e.Detail = fmt.Sprintf("命中规则 %d", id)
	if hit.Name != "" {
		e.Detail += " · " + hit.Name
	}
	return true
}

var regexpWafLiteral = regexp.MustCompile(`\[tag "dp-literal/([^"\\]+)"\]`)
var httpMethod = regexp.MustCompile(`^[A-Z]{1,24}$`)
var legacyWAFID = regexp.MustCompile(`^命中规则 (\d+)( · 拒绝)?$`)

func wafHistory(e *Event) {
	if len(e.MatchList) == 0 {
		if m := legacyWAFID.FindStringSubmatch(e.Detail); m != nil {
			id, _ := strconv.Atoi(m[1])
			e.MatchList = []WAFMatch{{ID: id, Name: wafCatalog[id].Name}}
		}
	}
	if e.Detail == "请求已拦截" || strings.HasSuffix(e.Detail, " · 拒绝") {
		e.Result = "block"
	}
}
func mergeWAFEvent(e *Event, other Event) {
	if other.SourceIP != "" {
		e.SourceIP = other.SourceIP
	}
	if other.Path != "" {
		e.Path = other.Path
	}
	if other.Domain != "" {
		e.Domain = other.Domain
	}
	if other.Result == "block" {
		e.Result = "block"
	}
	for _, m := range other.MatchList {
		if !slices.Contains(e.MatchList, m) {
			e.MatchList = append(e.MatchList, m)
		}
	}
	e.Cursor = max(e.Cursor, other.Cursor)
}
