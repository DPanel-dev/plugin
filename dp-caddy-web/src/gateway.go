package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var errPortOccupied = errors.New(".langPortOccupied")

type object = map[string]any
type Site struct {
	Name      string        `json:"name,omitempty"`
	Action    RouteAction   `json:"action,omitzero"`
	AliasList []string      `json:"aliasList,omitempty"`
	Domain    string        `json:"domain"`
	Upstream  string        `json:"upstream"`
	TLS       string        `json:"tls"`
	WAFPolicy WAFPolicy     `json:"wafPolicy,omitzero"`
	WAF       string        `json:"waf"`
	Enable    bool          `json:"enable"`
	Forward   ForwardOption `json:"forward,omitzero"`
}
type Record struct {
	Site
	Certificate string `json:"certificate,omitempty"`
	Key         string `json:"key,omitempty"`
}
type State struct {
	WAFPolicy WAFPolicy `json:"wafPolicy,omitzero"`
	Revision  uint64    `json:"revision"`
	List      []Record  `json:"list"`
}

var label = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func hostname(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, v := range strings.Split(s, ".") {
		if !label.MatchString(v) {
			return false
		}
	}
	return true
}
func validateTarget(address string) error {
	u, e := url.Parse(address)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.Host == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(address, "#{}\\\n\r\t ") || (!hostname(strings.ToLower(u.Hostname())) && net.ParseIP(u.Hostname()) == nil) {
		return errors.New(".langUpstreamAddress")
	}
	if strings.HasSuffix(u.Host, ":") {
		return errors.New(".langPortEmpty")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return errors.New(".langPortInvalid")
		}
	}
	return nil
}
func (s Site) hostList() []string { return append([]string{s.Domain}, s.AliasList...) }
func (r Record) validate(checkDate bool) error {
	hostList := r.hostList()
	seen := map[string]bool{}
	for _, host := range hostList {
		if len(host) > 253 || host != "*" && !hostname(strings.TrimPrefix(host, "*.")) && net.ParseIP(host) == nil {
			return errors.New(".langSiteDomain")
		}
		if seen[host] {
			return errors.New(".langDomainExists")
		}
		seen[host] = true
	}
	if err := r.Action.validate(r.Upstream); err != nil {
		return err
	}
	if err := r.Forward.validate(r.TLS, r.Action, r.Upstream); err != nil {
		return err
	}
	if !slices.Contains([]string{"off", "detect", "block"}, r.WAF) {
		return errors.New(".langWafMode")
	}
	if err := r.WAFPolicy.validate(); err != nil {
		return err
	}
	switch r.TLS {
	case "http", "auto":
		for _, host := range hostList {
			if r.TLS == "auto" && (!strings.Contains(host, ".") || strings.HasPrefix(host, "*") || net.ParseIP(host) != nil) {
				return errors.New(".langAutoCertificate")
			}
		}
		if r.Certificate != "" || r.Key != "" {
			return errors.New(".langCertificateUnexpected")
		}
	case "manual":
		if slices.Contains(hostList, "*") {
			return errors.New(".langDefaultHttp")
		}
		p, e := tls.X509KeyPair([]byte(r.Certificate), []byte(r.Key))
		if e != nil {
			return errors.New(".langCertificatePair")
		}
		c, e := x509.ParseCertificate(p.Certificate[0])
		if e != nil {
			return errors.New(".langCertificateDomain")
		}
		for _, host := range hostList {
			if c.VerifyHostname(host) != nil {
				return errors.New(".langCertificateDomain")
			}
		}
		if checkDate && (time.Now().Before(c.NotBefore) || !time.Now().Before(c.NotAfter)) {
			return errors.New(".langCertificateDate")
		}
	default:
		return errors.New(".langCertificateMode")
	}
	return nil
}

type Gateway struct {
	Socket, Storage, Bind, ContentSocket string
	HTTP, HTTPS                          int
	client                               *http.Client
}

func newGateway(socket, bind string, h, s int) *Gateway {
	d := net.Dialer{Timeout: 5 * time.Second}
	return &Gateway{socket, filepath.Join(filepath.Dir(socket), "certs"), bind, "", h, s, &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "unix", socket) }}}}
}
func (g *Gateway) config(state State) []byte {
	list := state.List
	rank := func(d string) int {
		if d == "*" {
			return 2
		}
		if strings.HasPrefix(d, "*.") {
			return 1
		}
		return 0
	}
	type hostRoute struct {
		*Record
		host string
	}
	var hostRouteList []hostRoute
	var pairList []object
	for i := range list {
		s := &list[i]
		if !s.Enable {
			continue
		}
		for _, host := range s.hostList() {
			hostRouteList = append(hostRouteList, hostRoute{s, host})
		}
		if s.TLS == "manual" {
			pairList = append(pairList, object{"certificate": s.Certificate, "key": s.Key})
		}
	}
	slices.SortStableFunc(hostRouteList, func(a, b hostRoute) int { return cmp.Compare(rank(a.host), rank(b.host)) })
	servers := object{}
	apps := object{}
	for _, secure := range []bool{false, true} {
		var routeList []object

		port := g.HTTP
		name := "http"
		if secure {
			port = g.HTTPS
			name = "https"
		}
		for _, s := range hostRouteList {
			if (s.TLS != "http") != secure {
				if !secure {
					response := object{"handler": "static_response", "status_code": 404}
					if s.Forward.HTTPEntry != "reject" {
						host := s.host
						if strings.HasPrefix(host, "*.") {
							host = "{http.request.host}"
						}
						if g.HTTPS != 443 {
							host = net.JoinHostPort(host, strconv.Itoa(g.HTTPS))
						} else if strings.Contains(host, ":") {
							host = "[" + host + "]"
						}
						response = object{"handler": "static_response", "status_code": 308, "headers": object{"Location": []string{"https://" + host + "{http.request.uri}"}}}
					}
					routeList = append(routeList, object{"match": []object{{"host": []string{s.host}}}, "handle": []object{object{"handler": "log_append", "key": "site_rule", "value": "site:" + s.Domain}, response}, "terminal": true})
				}
				continue
			}
			handle := []object{{"handler": "log_append", "key": "site_rule", "value": "site:" + s.Domain}}
			pathList := s.Forward.activePathList()
			if limit := s.Forward.bodyLimit(pathList); limit != nil {
				handle = append(handle, limit)
			}
			if s.WAF != "off" {
				handle = append(handle, object{"handler": "log_append", "key": "waf_mode", "value": s.WAF}, object{"handler": "log_append", "key": "waf_tx", "value": "{http.transaction_id}"}, object{"handler": "waf", "load_owasp_crs": true, "directives": state.WAFPolicy.forSite(s.Domain).directives(s.WAF)}, object{"handler": "log_append", "key": "waf_request_action", "value": "pass"})
			}
			handle = append(handle, s.Forward.routes(pathList, s.Action, s.Upstream, g.ContentSocket))
			route := object{"handle": handle, "terminal": true}
			if s.host != "*" {
				route["match"] = []object{{"host": []string{s.host}}}
			}
			routeList = append(routeList, route)

		}
		if secure && len(routeList) == 0 {
			continue
		}
		routeList = append(routeList, object{"handle": []object{{"handler": "log_append", "key": "site_rule", "value": "unmatched"}, {"handler": "static_response", "status_code": 404}}})
		srv := object{"protocols": []string{"h1", "h2"}, "listen": []string{net.JoinHostPort(g.Bind, strconv.Itoa(port))}, "routes": routeList, "logs": object{}}
		if secure {
			srv["tls_connection_policies"] = []object{{}}
		}
		servers[name] = srv
	}
	apps["http"] = object{"http_port": g.HTTP, "https_port": g.HTTPS, "servers": servers}
	if len(pairList) > 0 {
		apps["tls"] = object{"certificates": object{"load_pem": pairList}}
	}
	cfg := object{"storage": object{"module": "file_system", "root": g.Storage}, "admin": object{"listen": "unix/" + g.Socket, "config": object{"persist": false}}, "apps": apps, "logging": object{"logs": object{"default": object{"encoder": object{"format": "json"}}}}}
	b, _ := json.Marshal(cfg)
	return b
}
func (g *Gateway) applyConfig(state State, force bool) error {
	req, e := http.NewRequest("POST", "http://localhost/load", bytes.NewReader(g.config(state)))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if force {
		req.Header.Set("Cache-Control", "must-revalidate")
	}
	resp, e := g.client.Do(req)
	if e != nil {
		return fmt.Errorf("连接 Caddy 管理接口失败: %w", e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var msg struct{ Error string }
		_ = json.Unmarshal(b, &msg)
		if strings.Contains(msg.Error, "address already in use") {
			return errPortOccupied
		}
		return fmt.Errorf("Caddy 拒绝配置（HTTP %d），请查看运行日志", resp.StatusCode)
	}
	return nil
}
func (r Record) expiry(storage string) (string, string) {
	if r.TLS == "http" {
		return "", ".langCertHttp"
	}
	b := []byte(r.Certificate)
	if r.TLS == "auto" {
		if !r.Enable {
			return "", ".langSiteStopped"
		}
		root := filepath.Join(storage, "certificates")
		issuers, e := os.ReadDir(root)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return "", ".langCertStorage"
		}
		var earliest time.Time
		for _, host := range r.hostList() {
			var latest time.Time
			for _, issuer := range issuers {
				if !issuer.IsDir() {
					continue
				}
				b, e = os.ReadFile(filepath.Join(root, issuer.Name(), host, host+".crt"))
				if errors.Is(e, os.ErrNotExist) {
					continue
				}
				if e != nil {
					return "", ".langCertRead"
				}
				block, _ := pem.Decode(b)
				if block == nil {
					return "", ".langCertFormat"
				}
				c, e := x509.ParseCertificate(block.Bytes)
				if e != nil {
					return "", ".langCertFormat"
				}
				if c.NotAfter.After(latest) {
					latest = c.NotAfter
				}
			}
			if latest.IsZero() {
				return "", ".langCertPending"
			}
			if earliest.IsZero() || latest.Before(earliest) {
				earliest = latest
			}
		}
		return earliest.Format(time.RFC3339), ""
	}
	block, _ := pem.Decode(b)
	if block != nil {
		if c, e := x509.ParseCertificate(block.Bytes); e == nil {
			return c.NotAfter.Format(time.RFC3339), ""
		}
	}
	return "", ".langCertFormat"
}
