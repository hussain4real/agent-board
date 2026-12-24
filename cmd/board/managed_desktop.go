package main

import (
	"app/internal/setup"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type launchTicket struct {
	expires time.Time
	file    string
}

type desktop struct {
	host     *localHost
	assets   fs.FS
	server   *http.Server
	addr     string
	mu       sync.Mutex
	tickets  map[string]launchTicket
	sessions map[string]time.Time
}

func newDesktop(host *localHost) *desktop {
	return &desktop{host: host, tickets: map[string]launchTicket{}, sessions: map[string]time.Time{}, assets: desktopFiles(host.exe)}
}
func (d *desktop) listen() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tickets == nil {
		return errors.New("desktop closed")
	}
	if d.server != nil {
		return nil
	}
	if _, err := fs.Stat(d.assets, "index.html"); err != nil {
		return errors.New("desktop assets missing. Use a verified desktop build")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	d.addr = l.Addr().String()
	d.server = &http.Server{Handler: d, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 2 * time.Minute, MaxHeaderBytes: 8192}
	go d.server.Serve(l)
	return nil
}
func (d *desktop) close() {
	d.mu.Lock()
	s, tickets := d.server, d.tickets
	d.tickets = nil
	d.mu.Unlock()
	for _, ticket := range tickets {
		_ = os.Remove(ticket.file)
	}
	if s != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if s.Shutdown(ctx) != nil {
			_ = s.Close()
		}
	}
}
func (d *desktop) consume(ref string) time.Time {
	d.mu.Lock()
	ticket, ok := d.tickets[ref]
	delete(d.tickets, ref)
	d.mu.Unlock()
	if ok && ticket.file != "" {
		_ = os.Remove(ticket.file)
	}
	return ticket.expires
}

func (d *desktop) launch() error {
	if err := d.listen(); err != nil {
		return err
	}
	folder := filepath.Join(d.host.root, "windows")
	if err := os.MkdirAll(folder, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(folder, "launch-*.html")
	if err != nil {
		return err
	}
	ref := setup.Secret()
	_, err = fmt.Fprintf(file, `<!doctype html><meta charset="utf-8"><title>Open Agent Board</title>
<form method="post" action="http://%s/open"><input type="hidden" name="ticket" value="%s">
<button>Open Agent Board</button></form><script>document.forms[0].submit()</script>`, d.addr, ref)
	closeErr := file.Close()
	if err = errors.Join(err, closeErr); err != nil {
		_ = os.Remove(file.Name())
		return err
	}
	d.mu.Lock()
	if d.tickets == nil {
		d.mu.Unlock()
		_ = os.Remove(file.Name())
		return errors.New("desktop closed")
	}
	d.tickets[ref] = launchTicket{expires: time.Now().Add(time.Minute), file: file.Name()}
	d.mu.Unlock()
	path := filepath.ToSlash(file.Name())
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if err = d.host.open((&url.URL{Scheme: "file", Path: path}).String()); err != nil {
		d.consume(ref)
		return err
	}
	time.AfterFunc(time.Minute, func() { d.consume(ref) })
	return nil
}
func (d *desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.Host != d.addr {
		http.Error(w, "Unexpected host", 403)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if r.Method == "POST" && r.URL.Path == "/open" {
		ref := r.PostFormValue("ticket")
		if time.Now().After(d.consume(ref)) {
			http.Error(w, "Open Agent Board again.", 403)
			return
		}
		d.mu.Lock()
		session, nonce := setup.Secret(), setup.Secret()
		for key, until := range d.sessions {
			if time.Now().After(until) {
				delete(d.sessions, key)
			}
		}
		d.sessions[session] = time.Now().Add(12 * time.Hour)
		d.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; script-src 'nonce-"+nonce+"'")
		fmt.Fprintf(w, `<!doctype html><title>Agent Board</title><script nonce="%s">sessionStorage.setItem('board.local','%s');location.replace('/desktop')</script>`, nonce, session)
		return
	}
	if r.Method == "POST" && r.URL.Path == "/local" {
		d.mu.Lock()
		expires := d.sessions[r.Header.Get("X-Board-Session")]
		d.mu.Unlock()
		if r.Header.Get("Origin") != "http://"+d.addr || time.Now().After(expires) || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "Open Agent Board again.", 403)
			return
		}
		var input localRequest
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.Action == "desktop" {
			http.Error(w, "Invalid command", 400)
			return
		}
		input.desktop = true
		result, err := d.host.do(r.Context(), input)
		if err != nil {
			result.Error = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
		return
	}
	if r.Method == "GET" && (r.URL.Path == "/desktop" || r.URL.Path == "/logo.svg" || strings.HasPrefix(r.URL.Path, "/assets/")) {
		if r.URL.Path == "/desktop" {
			r.URL.Path = "/"
		}
		http.FileServerFS(d.assets).ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}
