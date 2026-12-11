package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed app/index.html app/style.css app/main.js app/waf.js app/lang.js app/material.js app/logo.png
var appFiles embed.FS

func appHandler() (http.Handler, error) {
	root, err := fs.Sub(appFiles, "app")
	if err != nil {
		return nil, err
	}
	assets := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		assets.ServeHTTP(w, r)
	}), nil
}

func run(ctx context.Context, dir, content, addr string, h, s int) error {
	assets, err := appHandler()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	bind, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	g := newGateway(filepath.Join(dir, "admin.sock"), bind, h, s)
	defer g.client.CloseIdleConnections()
	sockDir, err := os.MkdirTemp(dir, "web-")
	if err != nil {
		return err
	}
	defer os.Remove(sockDir)
	g.ContentSocket = filepath.Join(sockDir, "s")
	listener, err := net.Listen("unix", g.ContentSocket)
	if err != nil {
		return err
	}
	defer listener.Close()
	files := &http.Server{Handler: staticContent(content), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	defer files.Close()
	filesDone := make(chan error, 1)
	go func() { filesDone <- files.Serve(listener) }()

	m := &Manager{gateway: g, journal: &Journal{dir: dir}, stop: cancel}
	if err = m.restore(); err != nil {
		return fmt.Errorf("读取站点失败: %w", err)
	}
	if err := m.startCaddy(ctx); err != nil {
		log.Printf("Caddy 初次启动失败: %v", err)
	}
	defer func() { m.mu.Lock(); defer m.mu.Unlock(); m.stopCaddy() }()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", m.api)
	mux.Handle("/", assets)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	serverDone := make(chan error, 1)
	go func() { serverDone <- srv.ListenAndServe() }()
	m.journal.add(Event{Kind: "manager", Level: "info", Detail: "管理服务启动"})
	defer func() {
		drain, release := context.WithTimeout(context.Background(), 10*time.Second)
		defer release()
		if err := srv.Shutdown(drain); err != nil {
			_ = srv.Close()
		}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err = <-filesDone:
		return fmt.Errorf("静态服务退出: %w", err)
	case err = <-serverDone:
		return err
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dir := os.Getenv("PROXY_DATA")
	if dir == "" {
		dir = "/data/dp-proxy"
	}
	dir, err := filepath.Abs(dir)
	if err == nil {
		err = run(ctx, dir, "/srv/sites", ":8080", 80, 443)
	}
	if err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
