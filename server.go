package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"
)

//go:embed web/*
var web embed.FS

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func reject(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func (a *app) handler(host string) http.Handler {
	// A few Windows machines associate JavaScript with a non-web MIME type.
	for ext, kind := range map[string]string{".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml"} {
		_ = mime.AddExtensionType(ext, kind)
	}
	files, _ := fs.Sub(web, "web")
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'self'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		// Only the browser UI served by this exact loopback listener may change data.
		if r.Host != host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host) {
			reject(w, 403, "Open the dashboard from the UwU Alerts tray icon.")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			static.ServeHTTP(w, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			reject(w, 403, "Cross-site requests are disabled.")
			return
		}
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/api/events":
				a.events(w, r)
			case "/api/state":
				respond(w, 200, a.state())
			case "/api/runner":
				respond(w, 200, a.runnerEntries())
			case "/api/search":
				matches, err := searchItems(r.Context(), r.URL.Query().Get("q"))
				if err != nil {
					reject(w, 400, err.Error())
					return
				}
				respond(w, 200, matches)
			default:
				reject(w, 404, "Unknown action.")
			}
			return
		}
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Method != "POST" || r.Header.Get("X-UwU") != "1" || kind != "application/json" {
			reject(w, 403, "Invalid dashboard request.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		if err := a.action(r); err != nil {
			reject(w, 400, err.Error())
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
		if r.URL.Path == "/api/quit" {
			a.stop()
		}
	})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("Invalid dashboard data. Refresh the page and try again.")
	}
	return nil
}

func (a *app) action(r *http.Request) error {
	switch r.URL.Path {
	case "/api/notifications":
		var n NotificationSettings
		if err := decode(r, &n); err != nil {
			return err
		}
		if err := n.validate(); err != nil {
			return err
		}
		return a.update(func(p *Preferences) error { p.Notifications = n; return nil }, false)
	case "/api/preview":
		var sample previewRequest
		if err := decode(r, &sample); err != nil {
			return err
		}
		return a.outputDesktop(sample, "Test notification", "Your Windows market alerts are ready.", true)
	case "/api/retainers":
		var body struct {
			Retainers []Retainer `json:"retainers"`
		}
		if decode(r, &body) != nil || body.Retainers == nil {
			return errors.New("Provide your list of retainers.")
		}
		return a.update(func(p *Preferences) error { p.Retainers = body.Retainers; return nil }, true)
	case "/api/watches":
		var body struct {
			Watches []Watch `json:"watches"`
		}
		if decode(r, &body) != nil || body.Watches == nil {
			return errors.New("Provide your watchlist.")
		}
		return a.update(func(p *Preferences) error { p.Watches = body.Watches; return nil }, true)
	case "/api/snipes":
		var body struct {
			Snipes []Snipe `json:"snipes"`
		}
		if decode(r, &body) != nil || body.Snipes == nil {
			return errors.New("Provide your list of price snipes.")
		}
		return a.update(func(p *Preferences) error { p.Snipes = body.Snipes; return nil }, true)
	case "/api/settings":
		var body struct {
			AutoCheck    *bool `json:"autoCheck"`
			PerWatch     *bool `json:"perWatch"`
			SendPrice    bool  `json:"sendPrice"` // Ignored legacy fields
			SendUndercut bool  `json:"sendUndercut"`
		}
		if decode(r, &body) != nil || (body.AutoCheck == nil && body.PerWatch == nil) {
			return errors.New("Choose an update or Discord delivery preference.")
		}
		return a.update(func(p *Preferences) error {
			if body.AutoCheck != nil {
				p.Settings.AutoCheck = *body.AutoCheck
			}
			if body.PerWatch != nil {
				p.Settings.PerWatch = *body.PerWatch
			}
			return nil
		}, false)
	case "/api/webhooks":
		var body struct {
			ID           *int64 `json:"id"`
			Name         string `json:"name"`
			SendPrice    *bool  `json:"sendPrice"`
			SendUndercut *bool  `json:"sendUndercut"`
			WebhookURL   string `json:"webhookURL"`
		}
		if decode(r, &body) != nil || body.ID == nil || body.SendPrice == nil || body.SendUndercut == nil {
			return errors.New("Provide the Discord destination and alert types.")
		}
		return a.update(func(p *Preferences) error {
			return p.saveWebhook(*body.ID, body.Name, *body.SendPrice, *body.SendUndercut, body.WebhookURL)
		}, false)
	case "/api/remove-webhook", "/api/test-webhook":
		var body struct {
			ID int64 `json:"id"`
		}
		if decode(r, &body) != nil || body.ID <= 0 {
			return errWebhookMissing
		}
		if r.URL.Path == "/api/test-webhook" {
			return a.testWebhook(r.Context(), body.ID)
		}
		return a.update(func(p *Preferences) error { return p.removeWebhook(body.ID) }, false)
	case "/api/refresh":
		a.mu.Lock()
		defer a.mu.Unlock()
		if time.Since(a.lastRefresh) < 3*time.Second {
			return errors.New("Please wait a moment before refreshing again.")
		}
		a.lastRefresh = time.Now()
		a.signal()
	case "/api/check-updates":
		a.check(r.Context())
	case "/api/read":
		return a.readAlerts()
	case "/api/quit":
		return nil
	default:
		return errors.New("Unknown action.")
	}
	return nil
}
