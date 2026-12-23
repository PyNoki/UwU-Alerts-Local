package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"
)

func testLocalApp(t *testing.T, path string) *app {
	t.Helper()
	a, err := openApp(path, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}

func submit(t *testing.T, a *app, path string, body any, want int) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1:17458"
	r := httptest.NewRequest("POST", "http://"+host+"/api/"+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-UwU", "1")
	out := httptest.NewRecorder()
	a.handler(host).ServeHTTP(out, r)
	if out.Code != want {
		t.Fatalf("POST %s: got %d (%s)", path, out.Code, out.Body.String())
	}
}

func TestLegacyProfileAndNotificationSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.sqlite")
	first := testLocalApp(t, path)
	_, err := first.db.Exec(`INSERT INTO records VALUES('prefs',?)`, []byte(`{"settings":{"autoCheck":false,"sendPrice":false,"sendUndercut":true},"retainers":[{"world":73,"name":"Sample"}],"watches":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	first.db.Close()
	a := testLocalApp(t, path)
	n := a.prefs.Notifications
	if n != defaultNotifications() || n.Volume != 55 || n.Price.Tone != "bubbles" || n.Undercut.Tone != "bubbles" || !n.Undercut.Dashboard || !n.Price.Sound || n.Price.Toast {
		t.Fatal(n)
	}
	if a.prefs.Settings.AutoCheck || len(a.prefs.Retainers) != 1 {
		t.Fatal("old values lost")
	}
	n.Price.Sound = false
	n.Price.Tone = "kitten"
	n.Price.Dashboard = false
	n.Undercut.Toast = true
	n.Undercut.Tone = "coin"
	n.Volume = 0
	submit(t, a, "notifications", n, 200)
	bad := n
	bad.Undercut.Tone = "invalid"
	submit(t, a, "notifications", bad, 400)
	bad = n
	bad.Volume = 101
	submit(t, a, "notifications", bad, 400)
	submit(t, a, "settings", map[string]bool{"sendPrice": true, "autoCheck": true, "sendUndercut": false}, 200)
	a.db.Close()
	loaded := testLocalApp(t, path)
	if loaded.prefs.Notifications != n || !loaded.prefs.Settings.AutoCheck || len(loaded.prefs.Retainers) != 1 {
		t.Fatal("reopening lost preferences")
	}
}

func TestDesktopBatchAndPreview(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	var heard, seen []string
	a.desktop.available = true
	a.desktop.play = func(id string, v int) error {
		if v != 45 {
			t.Error("wrong volume")
		}
		heard = append(heard, id)
		return nil
	}
	a.desktop.toast = func(title, body string) error { seen = append(seen, title); return nil }
	n := defaultNotifications()
	n.Volume = 45
	n.Undercut.Toast = true
	n.Price.Sound = false
	n.Price.Toast = false
	submit(t, a, "notifications", n, 200)
	submit(t, a, "retainers", map[string]any{"retainers": accounts}, 200)
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	s := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100123, Listings: []Listing{
		{"Willow", 100, 4, false}, {"Echo", 110, 1, false}, {"Outside", 49, 10, false},
	}}
	a.accept(s)
	a.flushDesktop()
	s.Listings[0], s.Listings[1] = s.Listings[1], s.Listings[0]
	a.accept(s)
	a.flushDesktop()
	if len(a.alerts) != 3 || !slices.Equal(heard, []string{"bubbles"}) || !slices.Equal(seen, []string{"2 new undercuts"}) {
		t.Fatal(heard, seen, a.alerts)
	}
	submit(t, a, "preview", previewRequest{Tone: "coin", Volume: 45, Toast: true}, 200)
	submit(t, a, "preview", previewRequest{Tone: "not-a-tone", Volume: 45, Toast: true}, 400)
	if len(heard) != 2 || len(seen) != 2 || len(a.alerts) != 3 || len(a.deliver) != 0 {
		t.Fatal("preview sent an alert or a webhook")
	}
	a.desktop.toast = func(string, string) error { return errors.New("toast unavailable") }
	submit(t, a, "preview", previewRequest{Toast: true}, 400)
	if a.desktop.issue == "" {
		t.Fatal("missing toast error")
	}
	submit(t, a, "preview", previewRequest{Tone: "coin", Volume: 0}, 200)
	if len(heard) != 2 {
		t.Fatal("muted sound still played")
	}
}

func TestStoredMillisecondFreshness(t *testing.T) {
	file := filepath.Join(t.TempDir(), "alerts.sqlite")
	a := testLocalApp(t, file)
	submit(t, a, "retainers", map[string]any{"retainers": accounts}, 200)
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	s := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100456, Listings: []Listing{{"Willow", 75, 100, false}, {"Outside", 73, 1, false}}}
	a.accept(s)
	a.db.Close()
	restored := testLocalApp(t, file)
	if restored.floors()[oreKey] != 100456 {
		t.Fatal("lost subsecond precision")
	}
	for _, ms := range []int64{100455, 100456} {
		older := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: ms, Listings: []Listing{{"Outside", 74, 10, false}}}
		restored.accept(older)
		if len(restored.markets[oreKey].Own) != 1 || restored.markets[oreKey].Error == "" {
			t.Fatal("conflicting data replaced known undercut")
		}
	}
	restored.accept(s)
	if len(restored.alerts) != 1 || len(restored.desktop.pending) != 0 || restored.markets[oreKey].Error != "" {
		t.Fatal("duplicate alert after recovery")
	}
	s.UploadedMS++
	s.Listings = s.Listings[1:]
	restored.accept(s)
	if len(restored.markets[oreKey].Own) != 0 {
		t.Fatal("ignored genuinely newer data")
	}
}

func TestDesktopToastEncoding(t *testing.T) {
	var msg trayMessage
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(msg) != 976 {
		t.Fatal("incorrect NOTIFYICONDATAW size")
	}
	toastText(msg.Title[:], strings.Repeat("a", 61)+"🐈‍⬛!")
	if got := string(utf16.Decode(msg.Title[:62])); got != strings.Repeat("a", 61)+"…" || msg.Title[62] != 0 {
		t.Fatal("truncated Unicode title")
	}
}

func TestStateStream(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	srv := httptest.NewUnstartedServer(nil)
	srv.Config.Handler = a.handler(srv.Listener.Addr().String())
	srv.Start()
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	expectHint := func() {
		t.Helper()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "data: state\n" {
				return
			}
			if strings.HasPrefix(line, "data:") {
				t.Fatal("state event should not include private data")
			}
		}
	}
	expectHint()
	submit(t, a, "retainers", map[string]any{"retainers": accounts}, 200)
	expectHint()
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	expectHint()
	a.accept(Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{{"Willow", 75, 100, false}, {"Outside", 73, 1, false}}})
	expectHint()
	if len(a.state()["alerts"].([]Alert)) != 1 {
		t.Fatal("stream notification preceded market commit")
	}
}
