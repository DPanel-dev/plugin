package main

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

type HeaderChoice struct {
	Direction string `json:"direction"`
	Name      string `json:"name"`
	Enable    bool   `json:"enable"`
}

type PathRule struct {
	ActionFieldList  []string       `json:"actionFieldList,omitempty"`
	HeaderChoiceList []HeaderChoice `json:"headerChoiceList,omitempty"`
	BodyMode         string         `json:"bodyMode,omitempty"`
	BodyMiB          int            `json:"bodyMiB,omitempty"`
	Enable           *bool          `json:"enable,omitempty"`
	InheritAction    bool           `json:"inheritAction,omitempty"`
	RequestMode      string         `json:"requestMode,omitempty"`
	ResponseMode     string         `json:"responseMode,omitempty"`
	HeaderList       []HeaderRule   `json:"headerList,omitempty"`
	Action           RouteAction    `json:"action,omitzero"`
	Prefix           string         `json:"prefix"`
	Target           string         `json:"target"`
	Mode             string         `json:"mode"`
	Replacement      string         `json:"replacement,omitempty"`
}
type HeaderRule struct {
	Direction string `json:"direction"`
	Action    string `json:"action"`
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	Keep      bool   `json:"keep,omitempty"`
}
type ForwardOption struct {
	PathList          []PathRule   `json:"pathList,omitempty"`
	HeaderList        []HeaderRule `json:"headerList,omitempty"`
	HTTPEntry         string       `json:"httpEntry,omitempty"`
	Host              string       `json:"host,omitempty"`
	ServerName        string       `json:"serverName,omitempty"`
	Version           string       `json:"version,omitempty"`
	DialSecond        int          `json:"dialSecond,omitempty"`
	ResponseSecond    int          `json:"responseSecond,omitempty"`
	ReadSecond        int          `json:"readSecond,omitempty"`
	WriteSecond       int          `json:"writeSecond,omitempty"`
	BodyMiB           int          `json:"bodyMiB,omitempty"`
	RequestBufferKiB  int          `json:"requestBufferKiB,omitempty"`
	ResponseBufferKiB int          `json:"responseBufferKiB,omitempty"`
	Stream            bool         `json:"stream,omitempty"`
}

var headerName = regexp.MustCompile("^[!#$%&'+.^_`|~A-Za-z0-9-]+$")

func literalPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.Contains(p, "//") && (p == "/" || path.Clean(p) == strings.TrimSuffix(p, "/")) && !strings.ContainsAny(p, "\x00\r\n\t ?#%*{}\\") && strings.IndexFunc(p, func(r rune) bool { return r < 32 || r == 127 }) < 0
}
func (o ForwardOption) validate(tlsMode string, root RouteAction, upstream string) error {
	if !slices.Contains([]string{"", "redirect", "reject"}, o.HTTPEntry) || (tlsMode == "http" && o.HTTPEntry != "") {
		return errors.New(".langHttpEntry")
	}
	if o.Host != "" {
		if err := validateTarget("http://" + o.Host); err != nil || strings.Contains(o.Host, "/") {
			return errors.New(".langUpstreamHost")
		}
	}
	if o.ServerName != "" && !hostname(strings.ToLower(o.ServerName)) && net.ParseIP(o.ServerName) == nil {
		return errors.New(".langTlsName")
	}
	if !slices.Contains([]string{"", "1.1", "2"}, o.Version) {
		return errors.New(".langHttpVersion")
	}
	for _, n := range []int{o.DialSecond, o.ResponseSecond, o.ReadSecond, o.WriteSecond} {
		if n < 0 || n > 86400 {
			return errors.New(".langTimeoutRange")
		}
	}
	if o.BodyMiB < 0 || o.BodyMiB > 1048576 || o.RequestBufferKiB < 0 || o.RequestBufferKiB > 16384 || o.ResponseBufferKiB < 0 || o.ResponseBufferKiB > 16384 {
		return errors.New(".langBufferRange")
	}
	if o.Stream && o.ResponseBufferKiB != 0 {
		return errors.New(".langStreamBuffer")
	}
	seen := map[string]bool{}
	for _, p := range o.PathList {
		k := strings.ToLower(strings.TrimSuffix(p.Prefix, "/"))
		if k == "" || !literalPath(p.Prefix) || seen[k] {
			return errors.New(".langPathPrefix")
		}
		seen[k] = true
		if !slices.Contains([]string{"", "override", "off"}, p.BodyMode) || p.BodyMiB < 0 || p.BodyMiB > 1048576 || p.BodyMode == "" && p.BodyMiB != 0 || p.BodyMode == "override" && p.BodyMiB == 0 {
			return errors.New(".langBufferRange")
		}
		for _, mode := range []string{p.RequestMode, p.ResponseMode} {
			if !slices.Contains([]string{"", "merge", "override", "off"}, mode) {
				return errors.New(".langPathMode")
			}
		}
		for _, h := range p.HeaderList {
			mode := p.RequestMode
			if h.Direction == "response" {
				mode = p.ResponseMode
			}
			if mode != "merge" && mode != "override" {
				return errors.New(".langPathMode")
			}
		}
		choiceMap := map[string]bool{}
		for _, h := range p.HeaderChoiceList {
			key := h.Direction + ":" + strings.ToLower(h.Name)
			if !headerName.MatchString(h.Name) || !slices.Contains([]string{"request", "response"}, h.Direction) || choiceMap[key] {
				return errors.New(".langHeaderRule")
			}
			choiceMap[key] = true
		}
		if e := validateHeaderList(p.HeaderList); e != nil {
			return e
		}
		if len(p.ActionFieldList) > 0 {
			if !p.InheritAction {
				return errors.New(".langPathMode")
			}
			var allowed []string
			switch p.Action.Kind {
			case "", "proxy":
				allowed = []string{"target"}
			case "static":
				allowed = []string{"directory"}
			case "redirect":
				allowed = []string{"url", "status"}
			case "respond":
				allowed = []string{"status", "body"}
			}
			for _, field := range p.ActionFieldList {
				if !slices.Contains(allowed, field) {
					return errors.New(".langPathMode")
				}
			}
			if err := p.Action.validate(p.Target); err != nil {
				return err
			}
		} else if p.InheritAction && (p.Action != (RouteAction{}) || p.Target != "") {
			return errors.New(".langPathMode")
		}
		action, target := p.effectiveAction(root, upstream)
		if err := action.validate(target); err != nil {
			return err
		}
		if !slices.Contains([]string{"keep", "strip", "replace"}, p.Mode) || (p.Mode == "replace" && !literalPath(p.Replacement)) || (p.Mode != "replace" && p.Replacement != "") {
			return errors.New(".langPathRewrite")
		}
	}
	return validateHeaderList(o.HeaderList)
}
func validateHeaderList(list []HeaderRule) error {
	seen := map[string]bool{}
	for _, h := range list {
		name := http.CanonicalHeaderKey(h.Name)
		k := h.Direction + ":" + name
		if !headerName.MatchString(h.Name) || !slices.Contains([]string{"request", "response"}, h.Direction) || !slices.Contains([]string{"add", "set", "delete"}, h.Action) || seen[k] {
			return errors.New(".langHeaderRule")
		}
		seen[k] = true
		if name == "X-Dp-Proxy" {
			return errors.New(".langHeaderReserved")
		}
		if slices.Contains([]string{"Connection", "Proxy-Connection", "Keep-Alive", "Upgrade", "Transfer-Encoding", "Content-Length", "Trailer", "Te", "Host"}, name) {
			return errors.New(".langHeaderTransport")
		}
		if h.Keep || (h.Action == "delete" && h.Value != "") || strings.ContainsAny(h.Value, "{}") || strings.IndexFunc(h.Value, func(r rune) bool { return r < 32 && r != '\t' || r == 127 }) >= 0 {
			return errors.New(".langHeaderValue")
		}
	}
	return nil
}

// Header values may contain credentials. Keep them write-only, scoped by direction and name.
func (o ForwardOption) public() ForwardOption {
	o.HeaderList = publicHeaderList(o.HeaderList)
	o.PathList = slices.Clone(o.PathList)
	for i, p := range o.PathList {
		o.PathList[i].HeaderList = publicHeaderList(p.HeaderList)
	}
	return o
}
func publicHeaderList(list []HeaderRule) []HeaderRule {
	list = slices.Clone(list)
	for i, h := range list {
		if h.Action != "delete" {
			list[i].Value = ""
			list[i].Keep = true
		}
	}
	return list
}
func keepPathValues(list, old []PathRule) error {
	byPrefix := map[string][]HeaderRule{}
	for _, p := range old {
		byPrefix[p.Prefix] = p.HeaderList
	}
	for _, p := range list {
		if err := keepHeaderValues(p.HeaderList, byPrefix[p.Prefix]); err != nil {
			return err
		}
	}
	return nil
}
func keepHeaderValues(list, old []HeaderRule) error {
	for i, h := range list {
		if !h.Keep {
			continue
		}
		p := slices.IndexFunc(old, func(x HeaderRule) bool {
			return x.Direction == h.Direction && strings.EqualFold(x.Name, h.Name) && x.Action != "delete"
		})
		if p < 0 || h.Value != "" || h.Action == "delete" {
			return errors.New(".langHeaderKeep")
		}
		list[i].Value = old[p].Value
		list[i].Keep = false
	}
	return nil
}
func (o ForwardOption) proxy(address string) object {
	u, _ := url.Parse(address)
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	p := object{"handler": "reverse_proxy", "upstreams": []object{{"dial": net.JoinHostPort(u.Hostname(), port)}}}
	tr := object{"protocol": "http"}
	host := o.Host
	if u.Scheme == "https" {
		tls := object{}
		if o.ServerName != "" {
			tls["server_name"] = o.ServerName
		}
		tr["tls"] = tls
		if host == "" {
			host = u.Host
		}
	}
	if o.Version != "" {
		v := o.Version
		if v == "2" && u.Scheme == "http" {
			v = "h2c"
		}
		tr["versions"] = []string{v}
	}
	for key, n := range map[string]int{"dial_timeout": o.DialSecond, "response_header_timeout": o.ResponseSecond, "read_timeout": o.ReadSecond, "write_timeout": o.WriteSecond} {
		if n > 0 {
			tr[key] = fmt.Sprintf("%ds", n)
		}
	}
	if len(tr) > 1 {
		p["transport"] = tr
	}
	if o.RequestBufferKiB > 0 {
		p["request_buffers"] = o.RequestBufferKiB << 10
	}
	if o.ResponseBufferKiB > 0 {
		p["response_buffers"] = o.ResponseBufferKiB << 10
	}
	if o.Stream {
		p["flush_interval"] = -1
	}
	headers := object{}
	for _, direction := range []string{"request", "response"} {
		ops := object{}
		set := map[string][]string{}
		add := map[string][]string{}
		var del []string
		if direction == "request" && host != "" {
			set["Host"] = []string{host}
		}
		for _, h := range o.HeaderList {
			if h.Direction != direction {
				continue
			}
			name := http.CanonicalHeaderKey(h.Name)
			switch h.Action {
			case "set":
				set[name] = []string{h.Value}
			case "add":
				add[name] = []string{h.Value}
			case "delete":
				del = append(del, name)
			}
		}
		if len(set) > 0 {
			ops["set"] = set
		}
		if len(add) > 0 {
			ops["add"] = add
		}
		if len(del) > 0 {
			ops["delete"] = del
		}
		if len(ops) > 0 {
			headers[direction] = ops
		}
	}
	if len(headers) > 0 {
		p["headers"] = headers
	}
	return p
}
func (o ForwardOption) activePathList() []PathRule {
	paths := slices.DeleteFunc(slices.Clone(o.PathList), func(p PathRule) bool { return p.Enable != nil && !*p.Enable })
	slices.SortStableFunc(paths, func(a, b PathRule) int {
		return cmp.Compare(len(strings.TrimSuffix(b.Prefix, "/")), len(strings.TrimSuffix(a.Prefix, "/")))
	})
	return paths
}
func (p PathRule) matcher() []object {
	prefix := strings.TrimSuffix(p.Prefix, "/")
	return []object{{"path": []string{prefix, prefix + "/*"}}}
}

// Select the body limit before WAF or proxy handlers can start reading the request.
func (o ForwardOption) bodyLimit(paths []PathRule) object {
	limit := func(size int) object { return object{"handler": "request_body", "max_size": int64(size) << 20} }
	if !slices.ContainsFunc(paths, func(p PathRule) bool { return p.BodyMode != "" }) {
		if o.BodyMiB == 0 {
			return nil
		}
		return limit(o.BodyMiB)
	}
	var list []object
	for _, p := range paths {
		size := o.BodyMiB
		if p.BodyMode != "" {
			size = p.BodyMiB
		}
		route := object{"group": "site_body_limit", "match": p.matcher()}
		if size > 0 {
			route["handle"] = []object{limit(size)}
		}
		list = append(list, route)
	}
	if o.BodyMiB > 0 {
		list = append(list, object{"group": "site_body_limit", "handle": []object{limit(o.BodyMiB)}})
	}
	return object{"handler": "subroute", "routes": list}
}

// Old override/off groups exclude future root entries too. A per-field choice
// overrides that default; a local value shadows only the same direction and name.
func (p PathRule) effectiveHeaderList(root []HeaderRule) []HeaderRule {
	if p.RequestMode == "" && p.ResponseMode == "" && len(p.HeaderChoiceList) == 0 && len(p.HeaderList) == 0 {
		return root
	}
	choiceMap := map[string]bool{}
	for _, h := range p.HeaderChoiceList {
		choiceMap[h.Direction+":"+strings.ToLower(h.Name)] = h.Enable
	}
	for _, h := range p.HeaderList {
		choiceMap[h.Direction+":"+strings.ToLower(h.Name)] = false
	}
	var list []HeaderRule
	for _, h := range root {
		enable, ok := choiceMap[h.Direction+":"+strings.ToLower(h.Name)]
		if !ok {
			mode := p.RequestMode
			if h.Direction == "response" {
				mode = p.ResponseMode
			}
			enable = mode == "" || mode == "merge"
		}
		if enable {
			list = append(list, h)
		}
	}
	return append(list, p.HeaderList...)
}

// Only fields of the active action kind participate in inheritance. For example,
// a custom response body must never turn a root redirect back into a response.
func (p PathRule) effectiveAction(root RouteAction, target string) (RouteAction, string) {
	if !p.InheritAction {
		return p.Action, p.Target
	}
	kind := func(k string) string {
		if k == "" {
			return "proxy"
		}
		return k
	}
	if kind(root.Kind) == kind(p.Action.Kind) {
		for _, field := range p.ActionFieldList {
			switch field {
			case "target":
				target = p.Target
			case "directory":
				root.Directory = p.Action.Directory
			case "url":
				root.URL = p.Action.URL
			case "body":
				root.Body = p.Action.Body
			case "status":
				root.Status = p.Action.Status
			}
		}
	}
	return root, target
}
func (o ForwardOption) routes(paths []PathRule, action RouteAction, target, socket string) object {
	if len(paths) == 0 {
		return action.handler(o, target, socket)
	}
	var routes []object
	for _, r := range paths {
		prefix := strings.TrimSuffix(r.Prefix, "/")
		var handle []object
		if r.Mode != "keep" {
			handle = append(handle, object{"handler": "rewrite", "strip_path_prefix": prefix})
			if r.Mode == "replace" && r.Replacement != "/" {
				handle = append(handle, object{"handler": "rewrite", "uri": strings.TrimSuffix(r.Replacement, "/") + "{http.request.uri.path}"})
			}
		}
		effective := o
		effective.HeaderList = r.effectiveHeaderList(o.HeaderList)
		r.Action, r.Target = r.effectiveAction(action, target)
		handle = append(handle, r.Action.handler(effective, r.Target, socket))
		routes = append(routes, object{"match": r.matcher(), "handle": handle, "terminal": true})
	}
	routes = append(routes, object{"handle": []object{action.handler(o, target, socket)}})
	return object{"handler": "subroute", "routes": routes}
}
