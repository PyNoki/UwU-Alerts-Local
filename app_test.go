package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var watchOre = Watch{Item: 5111, Name: "Iron Ore", Quality: "any", Undercut: true, Target: 50, Minimum: 10}
var oreKey = MarketKey{World: 40, Item: 5111}
var accounts = []Retainer{{40, "Willow"}, {40, "Echo"}, {54, "Misty"}}

func TestPerRetainerComparison(t *testing.T) {
	s := Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{
		{" willow ", 100, 5, false}, {"ECHO", 120, 10, true}, {"Misty", 100, 4, false},
	}}
	m := evaluate(s, watchOre, accounts, time.Now())
	if len(m.Own) != 2 || m.Own[0].Undercut || !m.Own[1].Undercut || m.Lowest != 100 {
		t.Fatalf("ownership/tie: %+v", m)
	}
	if added := changes(Market{}, m, watchOre); len(added) != 1 || !strings.Contains(added[0].Body, "Echo") {
		t.Fatal(added)
	}
	s.Listings = s.Listings[:2]
	ownOnly := evaluate(s, watchOre, accounts, time.Now())
	if ownOnly.Lowest != 0 || len(changes(m, ownOnly, watchOre)) != 0 {
		t.Fatal("self undercut")
	}
	s.Listings = []Listing{{"Echo", 100, 1, true}, {"Outside", 110, 10, true}}
	next := evaluate(s, watchOre, accounts, time.Now())
	if len(next.Own) != 1 || next.Own[0].Undercut || next.Own[0].Price != 100 {
		t.Fatal("reprice failed")
	}
	s.Listings = s.Listings[1:]
	if len(evaluate(s, watchOre, accounts, time.Now()).Own) != 0 {
		t.Fatal("disappeared listing is still active")
	}
}

func TestPriceQuantitiesAndQuality(t *testing.T) {
	w := watchOre
	s := Snapshot{Key: oreKey, Listings: []Listing{
		{"Willow", 1, 30, true}, {"Outside1", 50, 4, true}, {"Outside2", 50, 6, true}, {"Outside3", 51, 100, true}, {"Fourth", 10, 20, false},
	}}
	w.Quality = "hq"
	if evaluate(s, w, accounts, time.Now()).PriceHit {
		t.Fatal("ignored per-stack minimum or HQ requirement")
	}
	w.Combined = true
	if !evaluate(s, w, accounts, time.Now()).PriceHit {
		t.Fatal("combined stacks should reach the target")
	}
	s.Listings[2].Price = 51
	if evaluate(s, w, accounts, time.Now()).PriceHit {
		t.Fatal("over-budget stack counted")
	}
	w.Quality = "nq"
	if m := evaluate(s, w, accounts, time.Now()); !m.PriceHit || len(m.Own) != 0 {
		t.Fatal(m)
	}
}

func TestPositionLegacyUploadUpgrade(t *testing.T) {
	file := filepath.Join(t.TempDir(), "alerts.sqlite")
	a := testLocalApp(t, file)
	submit(t, a, "retainers", map[string]any{"retainers": accounts}, 200)
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	s := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100456, Listings: []Listing{
		{"Willow", 75, 100, false}, {"Outside", 73, 600, false}, {"Other", 74, 1000, false},
	}}
	a.accept(s)
	// Simulate a saved profile from before position data was introduced.
	legacy := []byte(`{"world":40,"item":5111,"uploaded":100,"uploadedMS":100456,"checked":110,"lowest":73,
		"own":[{"name":"Willow","price":75,"quantity":100,"competitor":73,"undercut":true}]}`)
	if _, err := a.db.Exec("UPDATE records SET value=? WHERE key=?", legacy, marketID(oreKey)); err != nil {
		t.Fatal(err)
	}
	a.db.Close()
	upgrade := testLocalApp(t, file)
	incorrect := s
	incorrect.Listings = s.Listings[1:]
	upgrade.accept(incorrect)
	if m := upgrade.markets[oreKey]; m.Error == "" || len(m.Own) != 1 {
		t.Fatal("same upload cannot overwrite the original listing")
	}
	upgrade.accept(s)
	if m := upgrade.markets[oreKey]; m.Error != "" || len(m.Ahead) != 2 || m.Own[0].AheadUnits != 1600 || len(upgrade.alerts) != 1 || len(upgrade.desktop.pending) != 0 {
		t.Fatal("missing data or duplicate notification during upgrade", m)
	}
	upgrade.db.Close()
	restored := testLocalApp(t, file)
	if m := restored.markets[oreKey]; len(m.Ahead) != 2 || m.Own[0].AheadRetainers != 2 {
		t.Fatal("missing position after restart", m)
	}
	// A different seller with the same price and quantity is still a conflict.
	s.Listings[2].Retainer = "Another"
	restored.accept(s)
	if m := restored.markets[oreKey]; m.Error == "" || m.Ahead[1].Retainer != "Other" {
		t.Fatal("unverified seller replaced the stored listing", m)
	}
	s.UploadedMS++
	restored.accept(s)
	if m := restored.markets[oreKey]; m.Error != "" || m.Ahead[1].Retainer != "Another" || len(restored.alerts) != 1 {
		t.Fatal("new seller on a new upload should update details without a duplicate alert", m)
	}
}

func TestSQLiteRestartAndDedupe(t *testing.T) {
	file := filepath.Join(t.TempDir(), "alerts.sqlite")
	a, err := openApp(file, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if !a.prefs.Settings.AutoCheck {
		t.Fatal("update checks should be enabled by default")
	}
	err = a.update(func(p *Preferences) error {
		p.Retainers = append([]Retainer{}, accounts...)
		p.Watches = []Watch{watchOre}
		p.Settings.AutoCheck = false
		return nil
	}, true)
	if err != nil || len(a.keys()) != 2 {
		t.Fatal("deduplicate same world", err)
	}
	s := Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{
		{"Willow", 100, 4, false}, {"Willow", 130, 1, false}, {"Echo", 110, 1, false}, {"Outside", 49, 10, false},
	}}
	a.accept(s)
	a.accept(s)
	if len(a.alerts) != 3 {
		t.Fatalf("should be 2 undercuts and 1 price hit: %+v", a.alerts)
	}
	a.problem([]MarketKey{oreKey}, "failed")
	if !a.markets[oreKey].PriceHit {
		t.Fatal("failed scan cleared price hit")
	}
	if err = a.readAlerts(); err != nil {
		t.Fatal(err)
	}
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = openApp(file, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	a.accept(s)
	if !a.alerts[0].Read || len(a.alerts) != 3 || a.prefs.Settings.AutoCheck {
		t.Fatal("restart changed state")
	}
	s.Uploaded = 90
	s.Listings[3].Price = 20
	a.accept(s)
	if len(a.alerts) != 3 || a.markets[oreKey].Lowest != 49 {
		t.Fatal("older snapshot accepted")
	}
	s.Uploaded = 110
	a.accept(s)
	if len(a.alerts) != 5 || a.alerts[0].Read {
		t.Fatal("price drop should notify each undercut retainer once")
	}
	err = a.update(func(p *Preferences) error { p.Watches[0].Paused = true; return nil }, true)
	if err != nil {
		t.Fatal(err)
	}
	a.accept(s)
	if len(a.markets) != 0 || len(a.keys()) != 0 {
		t.Fatal("paused watch was scanned")
	}
}

func TestDashboardAccessAndValidation(t *testing.T) {
	a, err := openApp(":memory:", func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	const host = "127.0.0.1:17458"
	handler := a.handler(host)
	for _, tc := range []struct {
		method, endpoint, hostname, origin, x, body string
		status                                      int
	}{
		{"GET", "/", host, "", "", "", 200},
		{"GET", "/api/state", "outside.example", "", "", "", 403},
		{"GET", "/api/state", host, "https://other.example", "", "", 403},
		{"GET", "/api/state", host, "", "", "", 200},
		{"GET", "/api/quit", host, "", "", "", 404},
		{"POST", "/api/quit", host, "", "", "{}", 403},
		{"POST", "/api/retainers", host, "", "1", `{"retainers":[{"name":"Willow","world":40}]}`, 200},
		{"POST", "/api/retainers", host, "", "1", `{"retainers":[{"name":"Willow","world":40},{"name":" willow ","world":40}]}`, 400},
		{"POST", "/api/watches", host, "", "1", `{"watches":[{"item":5111,"name":"Iron Ore","quality":"any","minimum":1,"target":10}]}`, 200},
		{"POST", "/api/watches", host, "", "1", `{"watches":[{"item":1,"name":"Invalid","quality":"unknown"}]}`, 400},
		{"POST", "/api/settings", host, "", "1", `{"webhookURL":"https://example.org/"}`, 400},
		{"POST", "/api/settings", host, "", "1", `{"webhookURL":"https://discord.com.evil.example/api/webhooks/123467890123/not-real"}`, 400},
	} {
		r := httptest.NewRequest(tc.method, "http://"+tc.hostname+tc.endpoint, strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-UwU", tc.x)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s expected %d got %d", tc.method, tc.endpoint, tc.status, w.Code)
		}
	}
	if len(a.keys()) != 1 || a.prefs.Watches[0].Item != 5111 {
		t.Fatal("invalid data replaced valid watches")
	}
}

type fakeDiscord func(*http.Request) (*http.Response, error)

func (mock fakeDiscord) RoundTrip(r *http.Request) (*http.Response, error) { return mock(r) }

func TestProtectedWebhookAndSafePayload(t *testing.T) {
	offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	url := "https://discord.com/api/webhooks/" + strings.Repeat("1", 18) + "/" + strings.Repeat("Z", 64)
	saveHook(t, a, 0, "Local test", url, true, true)
	secret := a.prefs.Webhooks[0].ProtectedHook
	plain, err := protect(secret, false)
	if err != nil || string(plain) != url || bytes.Equal(secret, plain) {
		t.Fatal("Windows DPAPI did not protect the webhook")
	}
	clear(plain)
	data, _ := json.Marshal(a.state())
	var dbData []byte
	if err = a.db.QueryRow("SELECT value FROM records WHERE key='prefs'").Scan(&dbData); err != nil {
		t.Fatal(err)
	}
	for _, buf := range [][]byte{data, dbData} {
		if bytes.Contains(buf, []byte(url)) || bytes.Contains(buf, []byte("ZZZZZZZZZZZZZZZZ")) {
			t.Fatal("exposed webhook URL")
		}
	}
	client := &http.Client{Transport: fakeDiscord(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.String() != url+"?wait=true" || !bytes.Contains(b, []byte(`"parse":[]`)) {
			t.Fatal("invalid message")
		}
		return nil, errors.New("unreachable " + url)
	})}
	_, err = sendDiscord(context.Background(), client, secret, Alert{Title: "Hello"})
	if err == nil || strings.Contains(err.Error(), url) {
		t.Fatal("unsanitized failure")
	}
}

func TestSingleInstance(t *testing.T) {
	dir := t.TempDir()
	lock, err := reserve(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if next, err := reserve(dir); err == nil {
		next.Close()
		t.Fatal("second instance allowed")
	}
}

func TestSearchAndNewsLive(t *testing.T) {
	if os.Getenv("UWU_TEST_LIVE") != "1" {
		t.Skip("live tests disabled")
	}
	matches, err := searchItems(t.Context(), "Iron Ore")
	if err != nil || len(matches) == 0 || matches[0].ID != 5111 {
		t.Fatalf("unexpected item results %v %v", matches, err)
	}
	if n := checkNews(t.Context(), News{}); n.Error != "" || n.Checked == 0 {
		t.Fatalf("check failed: %s", n.Error)
	}
}
