package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWAFPolicyBoundary(t *testing.T) {
	if len(wafCatalog) < 300 || wafCatalog[930130].Target != "REQUEST_FILENAME" || wafCatalog[949110].Exclude {
		t.Fatal("incorrect CRS catalogue", len(wafCatalog), wafCatalog[930130])
	}
	rule := WAFRule{ID: 10000, Name: "表单检查", Target: "argument", Key: "comment", Operator: "contains", Value: "review-marker", Action: "block", Enable: true}
	p := WAFPolicy{RuleList: []WAFRule{rule}, ExceptionList: []WAFException{{ID: 10000, Path: "/review", Field: "comment", Enable: true}}}
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	s := p.directives("detect")
	if strings.Index(s, "ctl:ruleRemoveTargetById") > strings.Index(s, "SecRule ARGS:comment") || !strings.HasSuffix(s, "DetectionOnly") {
		t.Fatal(s)
	}
	for _, bad := range []string{"a\"b", "a\nb", "%{ARGS}", "a,b", "a'b"} {
		p.RuleList[0].Value = bad
		if p.validate() == nil {
			t.Fatal("accepted unsafe literal")
		}
	}
	p.RuleList[0] = rule
	p.ExceptionList[0].ID = 949110
	if p.validate() == nil {
		t.Fatal("accepted threshold removal")
	}
}
func TestWAFHitPrivacy(t *testing.T) {
	msg := `[client "127.0.0.1"] Coraza: Warning. test [file "rules.conf"] [line "1"] [id "941100"] [rev ""] [msg "test"] [data "Matched Data: XSS data found within ARGS:password: private-value"] [severity "critical"] [ver "4.25"] [maturity "0"] [accuracy "0"] [hostname "127.0.0.1"] [uri "/form?token=private-value"] [unique_id "transaction"]`
	b, _ := json.Marshal(object{"msg": msg, "level": "error", "logger": "http.handlers.waf"})
	e, ok := parseGatewayLog(b)
	if !ok || e.Path != "/form" || e.SourceIP != "127.0.0.1" || e.MatchList[0].Evidence != "已脱敏" {
		t.Fatalf("bad hit: %+v", e)
	}
	e2 := e
	e2.MatchList = []WAFMatch{{ID: 949110, Name: wafCatalog[949110].Name}}
	j := Journal{dir: t.TempDir()}
	j.add(e)
	j.add(e2)
	j.add(Event{Kind: "access", Domain: "example.test", Rule: "example.test", Mode: "detect", Tx: e.Tx, Detail: "POST", Status: 403})
	out, err := j.query(journalFilter{Kind: "waf", Domain: "example.test"}, 60, 12)
	if err != nil {
		t.Fatal(err)
	}
	list := out["list"].([]Event)
	if len(list) != 1 || list[0].Result != "detect" || list[0].Method != "POST" || len(list[0].MatchList) != 2 || strings.Contains(fmt.Sprint(list), "private-value") {
		t.Fatalf("bad request grouping %+v", list)
	}
	if got := eventPath("/token/private-value"); got != "/token/…" {
		t.Fatal(got)
	}
}

func TestWAFRestoreScope(t *testing.T) {
	dir := t.TempDir()
	legacy := State{Revision: 3}
	for _, host := range []string{"first.test", "second.test"} {
		p := WAFPolicy{RuleList: []WAFRule{{ID: 10000, Name: host, Enable: true, Target: "path", Operator: "equals", Value: "/review", Action: "log"}}, ExceptionList: []WAFException{{ID: 10000, Enable: true, Path: "/review"}}}
		legacy.List = append(legacy.List, Record{Site: Site{Domain: host, TLS: "http", WAF: "detect", Upstream: "http://localhost", WAFPolicy: p}})
	}
	save := func(s State) {
		t.Helper()
		b, e := json.Marshal(s)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "sites.json"), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	save(legacy)
	for i := 0; i < 2; i++ {
		m := Manager{journal: &Journal{dir: dir}}
		if err := m.restore(); err != nil {
			t.Fatal(err)
		}
		p := m.state.WAFPolicy
		for n, site := range m.state.List {
			e := p.forSite(site.Domain)
			if len(site.WAFPolicy.RuleList) != 0 || len(e.RuleList) != 1 || e.RuleList[0].Name != site.Domain || e.RuleList[0].ID != 10000+n || len(e.ExceptionList) != 1 || e.ExceptionList[0].ID != 10000+n {
				t.Fatal(site, e)
			}
		}
		changed := p.changeSite("first.test", "new.test").changeSite("second.test", "")
		if len(changed.forSite("new.test").RuleList) != 1 || len(changed.forSite("first.test").RuleList) != 0 || len(changed.forSite("fresh.test").ExceptionList) != 0 || changed.RuleList[1].Scope != "sites" || len(changed.RuleList[1].SiteList) != 0 || !p.RuleList[0].applies("first.test") {
			t.Fatal(changed)
		}
		save(m.state)
	}
}

func TestWAFOffAssignment(t *testing.T) {
	list := []Record{{Site: Site{Domain: "old.test", WAF: "off"}}, {Site: Site{Domain: "on.test", WAF: "detect"}}}
	scope := WAFScope{Scope: "sites", SiteList: []string{"old.test"}}
	previous := WAFPolicy{RuleList: []WAFRule{{ID: 10000, WAFScope: scope}}, ExceptionList: []WAFException{{ID: 10000, WAFScope: scope, Path: "/review"}}}
	if err := previous.validateAssignment(previous, list); err != nil {
		t.Fatal(err)
	}
	for _, next := range []WAFPolicy{{RuleList: []WAFRule{{ID: 10001, WAFScope: scope}}}, {BuiltinList: []WAFBuiltin{{ID: 930130, WAFScope: scope}}}, {ExceptionList: []WAFException{{ID: 10000, WAFScope: scope, Path: "/new"}}}} {
		if next.validateAssignment(previous, list) == nil {
			t.Fatal("assigned to a site with WAF off", next)
		}
	}
}
