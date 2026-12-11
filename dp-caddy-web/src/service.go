package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// All process controls and configuration changes share the manager lock.
func (m *Manager) caddyRunning() bool {
	if m.caddyCmd == nil {
		return false
	}
	select {
	case <-m.caddyExit:
		return false
	default:
		return true
	}
}
func (m *Manager) startCaddy(ctx context.Context) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command("caddy", "run", "--config", "-")
	cmd.Stdin = bytes.NewReader(m.gateway.config(m.state))
	cmd.Stdout = writer
	cmd.Stderr = writer
	if err = cmd.Start(); err != nil {
		writer.Close()
		reader.Close()
		return err
	}
	writer.Close()
	done := make(chan struct{})
	m.caddyCmd = cmd
	m.caddyStart = time.Now()
	m.caddyExit = done
	go func() {
		defer close(done)
		defer reader.Close()
		m.journal.collect(reader)
		if err := cmd.Wait(); err != nil {
			log.Printf("Caddy 退出: %v", err)
		}
	}()
	ready, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ready.Done():
			m.stopCaddy()
			return ready.Err()
		case <-done:
			return errors.New("Caddy exited before its management socket became ready")
		case <-tick.C:
			req, err := http.NewRequestWithContext(ready, "GET", "http://localhost/config/admin/listen", nil)
			if err != nil {
				return err
			}
			res, err := m.gateway.client.Do(req)
			if err == nil {
				res.Body.Close()
				if res.StatusCode == 200 {
					return nil
				}
			}
		}
	}
}
func (m *Manager) stopCaddy() {
	if m.caddyRunning() {
		_ = m.caddyCmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-m.caddyExit:
		case <-time.After(5 * time.Second):
			_ = m.caddyCmd.Process.Kill()
			<-m.caddyExit
		}
	}
	m.caddyCmd = nil
	m.caddyExit = nil
	m.gateway.client.CloseIdleConnections()
}
func (m *Manager) service(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF {
		http.Error(w, ".langServiceAction", 400)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var err error
	switch in.Action {
	case "start":
		if m.caddyRunning() {
			http.Error(w, ".langServiceRunning", 409)
			return
		}
	case "stop", "reload", "restart":
		if !m.caddyRunning() {
			http.Error(w, ".langServiceStopped", 409)
			return
		}
	default:
		http.Error(w, ".langServiceAction", 400)
		return
	}
	m.journal.add(Event{Kind: "manager", Level: "info", Detail: fmt.Sprintf("Caddy: %s", in.Action)})
	switch in.Action {
	case "restart":
		m.stopCaddy()
		fallthrough
	case "start":
		err = m.startCaddy(r.Context())
	case "stop":
		m.stopCaddy()
	case "reload":
		err = m.gateway.applyConfig(m.state, true)
	}
	if err != nil {
		m.journal.add(Event{Kind: "manager", Level: "error", Detail: ".langServiceFailed"})
		log.Printf("Caddy %s: %v", in.Action, err)
		http.Error(w, ".langServiceFailed", 500)
		return
	}
	writeJSON(w, object{"success": true})
}
