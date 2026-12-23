package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Generated placeholders only. No real Discord account or webhook is used.
func fixtureHookURL(index int) string {
	n := strconv.Itoa(index)
	return "https://discord.com/api/webhooks/" + strconv.FormatInt(100000000000000000+int64(index), 10) + "/" + strings.Repeat("MockSecretOnly_"+n, 4)
}

type discordCapture struct {
	calls []string
	fail  int
}

func checkHookPrivacy(t *testing.T, data []byte) {
	t.Helper()
	if bytes.Contains(data, []byte("MockSecretOnly_")) || bytes.Contains(data, []byte("discord.com/api/")) {
		t.Fatal("a private webhook appeared in a response, record or log")
	}
}

// Install a mock before touching any delivery or test endpoint. Even a call
// through the default HTTP client must stay inside this process.
func offlineDiscord(t *testing.T) *discordCapture {
	t.Helper()
	rec := &discordCapture{}
	var logs bytes.Buffer
	oldLog, oldClient, oldTransport := log.Writer(), hookClient, http.DefaultTransport
	transport := fakeDiscord(func(r *http.Request) (*http.Response, error) {
		for n := 1; n <= 9; n++ {
			if r.URL.String() != fixtureHookURL(n)+"?wait=true" {
				continue
			}
			var data struct{ Embeds []struct{ Title string } }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&data) != nil || len(data.Embeds) != 1 {
				t.Fatal("invalid outgoing Discord payload")
			}
			kind := "test"
			switch {
			case strings.HasPrefix(data.Embeds[0].Title, "Price"):
				kind = "price"
			case strings.HasPrefix(data.Embeds[0].Title, "Undercut"):
				kind = "undercut"
			}
			rec.calls = append(rec.calls, strconv.Itoa(n)+"/"+kind)
			if rec.fail == n {
				return nil, errors.New("mock transport rejected " + r.URL.String())
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		t.Fatal("unexpected destination intercepted by mock")
		return nil, errors.New("unexpected request")
	})
	log.SetOutput(&logs)
	hookClient = &http.Client{Transport: transport}
	http.DefaultTransport = transport
	t.Cleanup(func() {
		log.SetOutput(oldLog)
		hookClient, http.DefaultTransport = oldClient, oldTransport
		checkHookPrivacy(t, logs.Bytes())
	})
	return rec
}

type dashboardHook struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	SendPrice    bool   `json:"sendPrice"`
	SendUndercut bool   `json:"sendUndercut"`
	Error        string `json:"error"`
}

func dashboardHooks(t *testing.T, a *app) []dashboardHook {
	t.Helper()
	const host = "127.0.0.1:17458"
	r := httptest.NewRequest("GET", "http://"+host+"/api/state", nil)
	out := httptest.NewRecorder()
	a.handler(host).ServeHTTP(out, r)
	checkHookPrivacy(t, out.Body.Bytes())
	if bytes.Contains(out.Body.Bytes(), []byte(`"protectedHook"`)) || bytes.Contains(out.Body.Bytes(), []byte(`"webhookURL"`)) {
		t.Fatal("dashboard must not include stored webhook secrets")
	}
	var state struct {
		Webhooks json.RawMessage `json:"webhooks"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &state) != nil {
		t.Fatal("could not read webhook state")
	}
	var list []dashboardHook
	dec := json.NewDecoder(bytes.NewReader(state.Webhooks))
	dec.DisallowUnknownFields()
	if dec.Decode(&list) != nil || list == nil {
		t.Fatal("expected a list containing only public webhook fields")
	}
	seen := map[int64]bool{}
	for _, h := range list {
		if h.ID <= 0 || h.ID >= 1<<53 || seen[h.ID] || h.Name == "" {
			t.Fatal("invalid webhook ID or name")
		}
		seen[h.ID] = true
	}
	return list
}

func saveHook(t *testing.T, a *app, id int64, name, url string, price, undercut bool) int64 {
	t.Helper()
	submit(t, a, "webhooks", map[string]any{"id": id, "name": name, "webhookURL": url, "sendPrice": price, "sendUndercut": undercut}, 200)
	for _, h := range dashboardHooks(t, a) {
		if h.Name == name && (id == 0 || id == h.ID) && h.SendPrice == price && h.SendUndercut == undercut {
			return h.ID
		}
	}
	t.Fatalf("hook %q missing or changed unexpectedly", name)
	return 0
}

func rejectHookRequest(t *testing.T, a *app, path string, data any) {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1:17458"
	r := httptest.NewRequest("POST", "http://"+host+"/api/"+path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-UwU", "1")
	out := httptest.NewRecorder()
	a.handler(host).ServeHTTP(out, r)
	checkHookPrivacy(t, out.Body.Bytes())
	if out.Code != 400 {
		t.Fatalf("expected 400 for %s, got %d", path, out.Code)
	}
}

func TestNamedWebhookMigration(t *testing.T) {
	rec := offlineDiscord(t)
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	old := testLocalApp(t, path)
	secret, err := protect([]byte(fixtureHookURL(1)), true)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal(map[string]any{
		"settings":      map[string]bool{"autoCheck": false, "webhook": true, "sendPrice": false, "sendUndercut": true},
		"protectedHook": secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.db.Exec("INSERT INTO records VALUES('prefs',?)", legacy); err != nil {
		t.Fatal(err)
	}
	if err = old.db.Close(); err != nil {
		t.Fatal(err)
	}
	a := testLocalApp(t, path)
	list := dashboardHooks(t, a)
	if len(list) != 1 || list[0].Name != "My Discord" || list[0].SendPrice || !list[0].SendUndercut || a.prefs.Settings.AutoCheck {
		t.Fatal("lost legacy destination or notification preferences")
	}
	var raw []byte
	if err = a.db.QueryRow("SELECT value FROM records WHERE key='prefs'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	checkHookPrivacy(t, raw)
	var saved Preferences
	if json.Unmarshal(raw, &saved) != nil || len(saved.ProtectedHook) != 0 || len(saved.Webhooks) != 1 || len(saved.Webhooks[0].ProtectedHook) == 0 {
		t.Fatal("migration did not replace the legacy secret with a single encrypted destination")
	}
	id := list[0].ID
	submit(t, a, "test-webhook", map[string]int64{"id": id}, 200)
	if !slices.Equal(rec.calls, []string{"1/test"}) {
		t.Fatal("migrated destination mismatch")
	}
	submit(t, a, "remove-webhook", map[string]int64{"id": id}, 200)
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	if len(dashboardHooks(t, testLocalApp(t, path))) != 0 {
		t.Fatal("removed legacy webhook returned on restart")
	}
}

func TestNamedWebhookSettingsAndTargetedTest(t *testing.T) {
	rec := offlineDiscord(t)
	path := filepath.Join(t.TempDir(), "hooks.sqlite")
	a := testLocalApp(t, path)
	first := saveHook(t, a, 0, "Price alerts", fixtureHookURL(1), true, false)
	second := saveHook(t, a, 0, "Undercuts", fixtureHookURL(2), false, true)
	saveHook(t, a, first, "Materials", "", true, true)
	submit(t, a, "webhooks", map[string]any{"id": second, "name": "Selling", "sendPrice": false, "sendUndercut": true}, 200)
	submit(t, a, "settings", map[string]bool{"autoCheck": false}, 200)
	before := dashboardHooks(t, a)
	if len(before) != 2 || first == second || len(rec.calls) > 0 ||
		!slices.Contains(before, dashboardHook{ID: second, Name: "Selling", SendUndercut: true}) ||
		!slices.Contains(before, dashboardHook{ID: first, Name: "Materials", SendPrice: true, SendUndercut: true}) {
		t.Fatal("saving should only change local settings")
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a = testLocalApp(t, path)
	if !slices.Equal(before, dashboardHooks(t, a)) || a.prefs.Settings.AutoCheck {
		t.Fatal("changes did not survive restart")
	}
	for _, action := range []string{"test-webhook", "remove-webhook"} {
		submit(t, a, action, map[string]any{}, 400)
		submit(t, a, action, map[string]int64{"id": 0}, 400)
		submit(t, a, action, map[string]int64{"id": 1 << 53}, 400)
	}
	rec.fail = 2
	rejectHookRequest(t, a, "test-webhook", map[string]int64{"id": second})
	for _, h := range dashboardHooks(t, a) {
		if (h.ID == second) != (h.Error != "") {
			t.Fatal("delivery error was not scoped to the chosen webhook")
		}
	}
	rec.fail = 0
	for _, id := range []int64{first, second} {
		submit(t, a, "test-webhook", map[string]int64{"id": id}, 200)
	}
	if !slices.Equal(rec.calls, []string{"2/test", "1/test", "2/test"}) || !slices.Equal(before, dashboardHooks(t, a)) {
		t.Fatal("targeted tests changed another destination or failed to clear its own error")
	}
}

func TestNamedWebhookValidation(t *testing.T) {
	rec := offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	saveHook(t, a, 0, "Materials", fixtureHookURL(1), true, false)
	second := saveHook(t, a, 0, "Other", fixtureHookURL(2), false, true)
	before := dashboardHooks(t, a)
	base := fixtureHookURL(1)
	for _, bad := range []struct {
		id        int64
		name, url string
	}{
		{0, "  ", fixtureHookURL(3)},
		{0, strings.Repeat("x", 61), fixtureHookURL(3)},
		{0, "line\nbreak", fixtureHookURL(3)},
		{0, "https://example.invalid", fixtureHookURL(3)},
		{0, " mATerialS ", fixtureHookURL(3)},
		{0, "Missing URL", ""},
		{0, "Duplicate", base},
		{0, "Versioned duplicate", strings.Replace(base, "/api/", "/api/v10/", 1)},
		{0, "Padded duplicate", strings.Replace(base, "/webhooks/", "/webhooks/0", 1)},
		{0, "Different token", strings.ReplaceAll(base, "MockSecretOnly_1", "MockSecretOnly_2")},
		{0, "Lookalike", strings.Replace(fixtureHookURL(3), "discord.com", "discord.com.invalid", 1)},
		{0, "Insecure", strings.Replace(fixtureHookURL(3), "https:", "http:", 1)},
		{0, "With query", fixtureHookURL(3) + "?wait=true"},
		{second, "Materials", ""},
		{second, "Other", base},
		{-1, "Invalid ID", fixtureHookURL(3)},
		{1 << 53, "Invalid ID", fixtureHookURL(3)},
	} {
		rejectHookRequest(t, a, "webhooks", map[string]any{"id": bad.id, "name": bad.name, "webhookURL": bad.url, "sendPrice": true, "sendUndercut": false})
	}
	if !slices.Equal(before, dashboardHooks(t, a)) || len(rec.calls) > 0 {
		t.Fatal("invalid changes affected the saved destinations")
	}
	for i := 3; i <= 20; i++ {
		saveHook(t, a, 0, "Room "+strconv.Itoa(i), fixtureHookURL(i), true, false)
	}
	rejectHookRequest(t, a, "webhooks", map[string]any{"id": 0, "name": "Extra", "webhookURL": fixtureHookURL(21), "sendPrice": true, "sendUndercut": false})
	if len(dashboardHooks(t, a)) != 20 {
		t.Fatal("invalid webhook limit")
	}
}

func drainHookQueue(t *testing.T, a *app) {
	t.Helper()
	// Run each queued delivery once, synchronously, with the in-process mock.
	for len(a.deliver) > 0 {
		if _, err := a.deliverOne(t.Context(), <-a.deliver); err != nil {
			t.Fatal("unexpected failure delivering to the mock")
		}
	}
}

func TestNamedWebhookFanout(t *testing.T) {
	rec := offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	saveHook(t, a, 0, "Everything", fixtureHookURL(1), true, true)
	saveHook(t, a, 0, "Buying", fixtureHookURL(2), true, false)
	saveHook(t, a, 0, "Selling", fixtureHookURL(3), false, true)
	muted := saveHook(t, a, 0, "Muted", fixtureHookURL(4), false, false)
	submit(t, a, "retainers", map[string]any{"retainers": []Retainer{{40, "Willow"}}}, 200)
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	snap := Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{{"Willow", 75, 1, false}, {"Rook", 49, 10, false}}}
	a.accept(snap)
	a.accept(snap)
	drainHookQueue(t, a)
	slices.Sort(rec.calls)
	if !slices.Equal(rec.calls, []string{"1/price", "1/undercut", "2/price", "3/undercut"}) || len(a.alerts) != 2 {
		t.Fatalf("wrong destinations or duplicate alert history: %v", rec.calls)
	}
	submit(t, a, "test-webhook", map[string]int64{"id": muted}, 200)
	if len(rec.calls) != 5 || rec.calls[4] != "4/test" {
		t.Fatal("explicit test did not target the muted destination")
	}
}

func TestNamedWebhookQueueRechecksDestination(t *testing.T) {
	rec := offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	off := saveHook(t, a, 0, "Toggle", fixtureHookURL(1), true, false)
	remove := saveHook(t, a, 0, "Remove", fixtureHookURL(2), true, false)
	replace := saveHook(t, a, 0, "Replace", fixtureHookURL(3), true, false)
	saveHook(t, a, 0, "Unchanged", fixtureHookURL(4), true, false)
	reenable := saveHook(t, a, 0, "Re-enable", fixtureHookURL(6), true, false)
	saveSnipes(t, a, oreSnipe(1, "world", "Jenova"))
	snap := Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{{"Rook", 49, 10, false}}}
	a.accept(snap)
	if len(a.deliver) != 5 {
		t.Fatalf("expected five pending deliveries, got %d", len(a.deliver))
	}
	saveHook(t, a, off, "Toggle", "", false, true)
	submit(t, a, "remove-webhook", map[string]int64{"id": remove}, 200)
	saveHook(t, a, replace, "Replace", fixtureHookURL(5), true, false)
	saveHook(t, a, reenable, "Re-enable", "", false, false)
	saveHook(t, a, reenable, "Re-enable", "", true, false)
	drainHookQueue(t, a)
	if !slices.Equal(rec.calls, []string{"4/price"}) {
		t.Fatalf("stale delivery: %v", rec.calls)
	}
	// A fresh hit can reach the replacement, but never the previous URL.
	snap.Uploaded++
	snap.Listings[0].Price = 51
	a.accept(snap)
	snap.Uploaded++
	snap.Listings[0].Price = 48
	a.accept(snap)
	drainHookQueue(t, a)
	slices.Sort(rec.calls)
	if !slices.Equal(rec.calls, []string{"4/price", "4/price", "5/price", "6/price"}) {
		t.Fatalf("wrong destinations after replacement: %v", rec.calls)
	}
}

func TestNamedWebhookIndependentWorkers(t *testing.T) {
	offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	slow := saveHook(t, a, 0, "Slow", fixtureHookURL(1), true, false)
	saveHook(t, a, 0, "Ready", fixtureHookURL(2), true, false)
	saveSnipes(t, a, oreSnipe(1, "world", "Jenova"))
	// Hold the first transport until its individual context is canceled.
	// The second destination should receive its alert meanwhile.
	started, ready, canceled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	hookClient = &http.Client{Transport: fakeDiscord(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case fixtureHookURL(1) + "?wait=true":
			close(started)
			<-r.Context().Done()
			close(canceled)
			return nil, r.Context().Err()
		case fixtureHookURL(2) + "?wait=true":
			close(ready)
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		}
		t.Error("unexpected webhook request")
		return nil, errors.New("unexpected request")
	})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.notifications(ctx) }()
	defer func() { cancel(); <-done }()
	waitFor := func(ch <-chan struct{}, problem string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatal(problem)
		}
	}
	a.accept(Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{{"Rook", 49, 10, false}}})
	waitFor(started, "first destination never started")
	waitFor(ready, "slow destination blocked the other webhook")
	submit(t, a, "remove-webhook", map[string]int64{"id": slow}, 200)
	waitFor(canceled, "removing a destination did not cancel its in-flight request")
}

func TestNamedWebhookRateLimitRetry(t *testing.T) {
	offlineDiscord(t)
	a := testLocalApp(t, ":memory:")
	id := saveHook(t, a, 0, "Prices", fixtureHookURL(1), true, false)
	saveSnipes(t, a, oreSnipe(1, "world", "Jenova"))
	a.accept(Snapshot{Key: oreKey, Uploaded: 100, Listings: []Listing{{"Rook", 49, 10, false}}})
	if len(a.deliver) != 1 {
		t.Fatal("expected one queued alert")
	}
	message := <-a.deliver
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		hookClient = &http.Client{Transport: fakeDiscord(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"1"}}, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		})}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		queue := make(chan delivery, 1)
		queue <- message
		go a.sendQueue(ctx, queue)
		// Use simulated time to verify the minimum pause and error recovery.
		synctest.Wait()
		time.Sleep(2*time.Second - time.Millisecond)
		synctest.Wait()
		if calls != 1 || a.hookErrors[id] == "" {
			t.Fatal("missing rate-limit error or early retry")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if calls != 2 || a.hookErrors[id] != "" {
			t.Fatal("failed to retry and clear the error")
		}
	})
}
