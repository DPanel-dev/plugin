package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestForwardOption(t *testing.T) {
	const up = "http://api:9000"
	base := ForwardOption{PathList: []PathRule{{Prefix: "/api", Mode: "keep", Target: up}}}
	if err := base.validate("http", RouteAction{}, up); err != nil {
		t.Fatal(err)
	}
	for _, o := range []ForwardOption{{PathList: []PathRule{{Prefix: "/API", Target: up, Mode: "keep", Replacement: ""}, {Prefix: "/api/", Target: up, Mode: "strip", Replacement: ""}}}, {PathList: []PathRule{{Prefix: "/a/../b", Target: up, Mode: "keep", Replacement: ""}}}, {PathList: []PathRule{{Prefix: "/a", Target: up, Mode: "replace", Replacement: "/{bad}"}}}, {HTTPEntry: "redirect"}, {Stream: true, ResponseBufferKiB: 2}, {DialSecond: -1}, {Host: "aa/x"}, {HeaderList: []HeaderRule{{Name: "X-Check", Action: "set", Direction: "request", Value: "a\r\nb"}}}, {HeaderList: []HeaderRule{{Name: "Host", Action: "set", Direction: "request", Value: "x"}}}} {
		if err := o.validate("http", RouteAction{}, up); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	o := ForwardOption{ServerName: "edge.internal", ResponseBufferKiB: 2, Version: "2"}
	b, _ := json.Marshal(o.proxy("https://192.0.2.1:8443"))
	for _, part := range []string{`"server_name":"edge.internal"`, `"response_buffers":2048`, `"versions":["2"]`, `"tls":`} {
		if !strings.Contains(string(b), part) {
			t.Errorf("missing %s", part)
		}
	}
	a := ForwardOption{HeaderList: []HeaderRule{{Name: "X-Key", Value: "private", Direction: "request", Action: "set"}}}
	safe := a.public()
	if a.HeaderList[0].Value != "private" || !safe.HeaderList[0].Keep || safe.HeaderList[0].Value != "" {
		t.Fatal("public value contract")
	}
	safe.HeaderList[0].Direction = "response"
	if keepHeaderValues(safe.HeaderList, a.HeaderList) == nil {
		t.Fatal("retained value across trust boundary")
	}
}

func TestPathActionField(t *testing.T) {
	root := RouteAction{Kind: "respond", Status: 202, Body: "root"}
	p := PathRule{Prefix: "/status", Mode: "keep", InheritAction: true, Action: RouteAction{Kind: "respond", Status: 200, Body: "child"}, ActionFieldList: []string{"body"}}
	o := ForwardOption{PathList: []PathRule{p}}
	if err := o.validate("http", root, ""); err != nil {
		t.Fatal(err)
	}
	action, _ := p.effectiveAction(root, "")
	if action.Status != 202 || action.Body != "child" {
		t.Fatal(action)
	}
	proxy, target := p.effectiveAction(RouteAction{}, "http://api")
	if proxy != (RouteAction{}) || target != "http://api" {
		t.Fatal(proxy, target)
	}
	root.Status = 204
	root.Body = ""
	if err := o.validate("http", root, ""); err == nil {
		t.Fatal("accepted body with inherited 204")
	}
	o.PathList[0].ActionFieldList = []string{"url"}
	if err := o.validate("http", p.Action, ""); err == nil {
		t.Fatal("accepted redirect field on response")
	}
}
