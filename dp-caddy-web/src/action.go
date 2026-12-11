package main

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"syscall"
)

// A zero action uses the existing site upstream or path target.
type RouteAction struct {
	Kind      string `json:"kind,omitempty"`
	Directory string `json:"directory,omitempty"`
	URL       string `json:"url,omitempty"`
	Status    int    `json:"status,omitempty"`
	Body      string `json:"body,omitempty"`
}

var contentDirectory = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._-]*(/[a-zA-Z0-9_-][a-zA-Z0-9._-]*)*$`)

func (a RouteAction) validate(target string) error {
	switch a.Kind {
	case "", "proxy":
		return validateTarget(target)
	case "static":
		if len(a.Directory) > 253 || !contentDirectory.MatchString(a.Directory) {
			return errors.New(".langStaticDirectory")
		}
	case "redirect":
		u, err := url.Parse(a.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || validateTarget(u.Scheme+"://"+u.Host) != nil || u.User != nil || strings.ContainsAny(a.URL, "{}\\ \r\n\t") || !slices.Contains([]int{301, 302, 307, 308}, a.Status) {
			return errors.New(".langRedirectTarget")
		}
	case "respond":
		if a.Status < 200 || a.Status > 599 || len(a.Body) > 65536 || ((a.Status == 204 || a.Status == 205 || a.Status == 304) && a.Body != "") {
			return errors.New(".langResponseBody")
		}
	default:
		return errors.New(".langActionKind")
	}
	return nil
}
func (a RouteAction) handler(o ForwardOption, target, socket string) object {
	switch a.Kind {
	case "static":
		return object{"handler": "reverse_proxy", "upstreams": []object{{"dial": "unix/" + socket}}, "headers": object{"request": object{"set": object{"X-Site-Directory": []string{a.Directory}, "X-Site-URI": []string{"{http.request.orig_uri}"}}}}}
	case "redirect":
		return object{"handler": "static_response", "status_code": a.Status, "headers": object{"Location": []string{a.URL}}}
	case "respond":
		return object{"handler": "static_response", "status_code": a.Status, "body": strings.NewReplacer("{", `\{`, "}", `\}`).Replace(a.Body), "headers": object{"Content-Type": []string{"text/plain; charset=utf-8"}, "X-Content-Type-Options": []string{"nosniff"}}}
	default:
		return o.proxy(target)
	}
}

// Only the private Unix listener accepts this handler. Anchor both directory opens:
// a symlink must not escape the content mount or the selected site's directory.
func staticContent(directory string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(405)
			return
		}
		site := r.Header.Get("X-Site-Directory")
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if name == "" {
			name = "."
		}
		if !contentDirectory.MatchString(site) || !fs.ValidPath(name) {
			http.NotFound(w, r)
			return
		}
		mount, err := os.OpenRoot(directory)
		if err != nil {
			http.Error(w, "静态内容卷不可用", 503)
			return
		}
		defer mount.Close()
		root, err := mount.OpenRoot(site)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err == nil && info.IsDir() {
			// Redirect relative to the public path, not the path after prefix rewriting.
			origin, parseErr := url.ParseRequestURI(r.Header.Get("X-Site-URI"))
			if parseErr != nil {
				http.Error(w, "无效的静态请求路径", 400)
				return
			}
			if !strings.HasSuffix(origin.EscapedPath(), "/") {
				location := "./" + path.Base(origin.EscapedPath()) + "/"
				if origin.RawQuery != "" {
					location += "?" + origin.RawQuery
				}
				w.Header().Set("Location", location)
				w.WriteHeader(308)
				return
			}
			f, err = root.OpenFile(path.Join(name, "index.html"), os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			info, err = f.Stat()
		}
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	}
}
