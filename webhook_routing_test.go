package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func routingApp(t *testing.T, path string) (*app, *discordCapture) {
	t.Helper()
	rec := offlineDiscord(t)
	a := testLocalApp(t, path)
	submit(t, a, "retainers", map[string]any{"retainers": []Retainer{{40, "Willow"}}}, 200)
	return a, rec
}

// Each watch can generate both kinds of alerts from the same market update.
func routingWatches(t *testing.T, a *app, status int, ids ...int64) {
	t.Helper()
	var rows []map[string]any
	for i, id := range ids {
		rows = append(rows, map[string]any{
			"item": 5111 + i, "name": "Test ore", "quality": "any", "undercut": true,
			"target": 50, "minimum": 10, "webhookId": id,
		})
	}
	submit(t, a, "watches", map[string]any{"watches": rows}, status)
}

func checkRouting(t *testing.T, a *app, perWatch, autoCheck bool, ids ...int64) {
	t.Helper()
	data, err := json.Marshal(a.state())
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Settings map[string]bool
		Watches  []map[string]json.RawMessage
	}
	if err = json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{"perWatch": perWatch, "autoCheck": autoCheck} {
		if got, ok := state.Settings[key]; !ok || got != want {
			t.Fatalf("expected settings.%s=%t, got %v", key, want, state.Settings)
		}
	}
	if len(state.Watches) != len(ids) {
		t.Fatal("watch count changed")
	}
	for i, row := range state.Watches {
		var id int64
		if v, ok := row["webhookId"]; ok {
			if err := json.Unmarshal(v, &id); err != nil {
				t.Fatal(err)
			}
		}
		if id != ids[i] {
			t.Fatalf("watch %d expected destination %d, got %d", i, ids[i], id)
		}
	}
}

func routingSnapshot(item int, upload, price int64) Snapshot {
	return Snapshot{Key: MarketKey{40, item}, Uploaded: upload, UploadedMS: upload*1000 + 123,
		Listings: []Listing{{"Willow", 75, 1, false}, {"Rook", price, 10, false}}}
}

func expectRoutes(t *testing.T, a *app, rec *discordCapture, want ...string) {
	t.Helper()
	drainHookQueue(t, a)
	slices.Sort(rec.calls)
	slices.Sort(want)
	if !slices.Equal(rec.calls, want) {
		t.Fatalf("expected mock deliveries %v, got %v", want, rec.calls)
	}
	rec.calls = nil
}

func TestWebhookRoutingToggleAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routing.sqlite")
	a, rec := routingApp(t, path)
	saveHook(t, a, 0, "General", fixtureHookURL(1), true, true)
	second := saveHook(t, a, 0, "Materials", fixtureHookURL(2), true, true)
	routingWatches(t, a, 200, second)
	checkRouting(t, a, false, true, second)
	a.accept(routingSnapshot(5111, 100, 49))
	expectRoutes(t, a, rec, "1/price", "1/undercut", "2/price", "2/undercut")
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	checkRouting(t, a, true, true, second)
	submit(t, a, "settings", map[string]bool{"autoCheck": false}, 200)
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a = testLocalApp(t, path)
	checkRouting(t, a, true, false, second)
	a.accept(routingSnapshot(5111, 100, 49))
	expectRoutes(t, a, rec)
	a.accept(routingSnapshot(5111, 101, 90))
	a.accept(routingSnapshot(5111, 102, 49))
	expectRoutes(t, a, rec, "2/price", "2/undercut")
	submit(t, a, "settings", map[string]bool{"perWatch": false}, 200)
	checkRouting(t, a, false, false, second)
	a.accept(routingSnapshot(5111, 103, 90))
	a.accept(routingSnapshot(5111, 104, 49))
	expectRoutes(t, a, rec, "1/price", "1/undercut", "2/price", "2/undercut")
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	checkRouting(t, a, true, false, second)
}

func TestWebhookRoutingRespectsChannelKindsAndLocalAlerts(t *testing.T) {
	a, rec := routingApp(t, ":memory:")
	buy := saveHook(t, a, 0, "Buying", fixtureHookURL(1), true, false)
	sell := saveHook(t, a, 0, "Selling", fixtureHookURL(2), false, true)
	muted := saveHook(t, a, 0, "Muted", fixtureHookURL(3), false, false)
	saveHook(t, a, 0, "Unused", fixtureHookURL(4), true, true)
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	routingWatches(t, a, 200, buy, sell, 0, muted)
	for i, expected := range [][]string{{"1/price"}, {"2/undercut"}, {}, {}} {
		a.accept(routingSnapshot(5111+i, 100, 49))
		expectRoutes(t, a, rec, expected...)
	}
	if len(a.alerts) != 8 || a.desktop.pending["undercut"].count != 4 || a.desktop.pending["price"].count != 4 {
		t.Fatal("Discord filtering suppressed local history or desktop notifications")
	}
	submit(t, a, "test-webhook", map[string]int64{"id": muted}, 200)
	expectRoutes(t, a, rec, "3/test")
}

func TestWebhookRoutingLeavesSnipesGlobal(t *testing.T) {
	a, rec := routingApp(t, ":memory:")
	saveHook(t, a, 0, "General", fixtureHookURL(1), true, true)
	saveHook(t, a, 0, "Prices", fixtureHookURL(2), true, false)
	sell := saveHook(t, a, 0, "Sales", fixtureHookURL(3), false, true)
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	routingWatches(t, a, 200, sell)
	saveSnipes(t, a, oreSnipe(22, "world", "Jenova"))
	a.accept(routingSnapshot(5111, 100, 49))
	expectRoutes(t, a, rec, "1/price", "2/price", "3/undercut")
	if len(a.alerts) != 3 || !slices.ContainsFunc(a.alerts, func(alert Alert) bool { return alert.SnipeID == 22 }) {
		t.Fatal("the separate snipe and watch alerts should all remain in local history")
	}
}

func TestWebhookRoutingDropsStaleQueueWithoutResettingMarket(t *testing.T) {
	a, rec := routingApp(t, ":memory:")
	first := saveHook(t, a, 0, "First", fixtureHookURL(1), true, true)
	second := saveHook(t, a, 0, "Second", fixtureHookURL(2), true, true)
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	routingWatches(t, a, 200, first)
	hit := routingSnapshot(5111, 100, 49)
	a.accept(hit)
	before := readSnipes(t, a)
	if len(a.deliver) != 2 || len(before.Alerts) != 2 || len(before.Markets) != 1 {
		t.Fatal("expected two pending alert types")
	}
	routingWatches(t, a, 200, second)
	after := readSnipes(t, a)
	if !reflect.DeepEqual(before.Markets, after.Markets) || !reflect.DeepEqual(before.Alerts, after.Alerts) {
		t.Fatal("changing only the destination reset market state or history")
	}
	expectRoutes(t, a, rec)
	a.accept(hit)
	a.accept(routingSnapshot(5111, 101, 49))
	expectRoutes(t, a, rec)
	if len(a.alerts) != 2 {
		t.Fatal("rerouting a watch duplicated its existing alerts")
	}
	a.accept(routingSnapshot(5111, 102, 90))
	a.accept(routingSnapshot(5111, 103, 49))
	expectRoutes(t, a, rec, "2/price", "2/undercut")
}

func TestWebhookRoutingInvalidAndRemovedIDs(t *testing.T) {
	a, rec := routingApp(t, ":memory:")
	first := saveHook(t, a, 0, "First", fixtureHookURL(1), true, true)
	other := saveHook(t, a, 0, "Other", fixtureHookURL(2), true, true)
	routingWatches(t, a, 200, first, other, first)
	for _, id := range []int64{-1, 9999, 1 << 53} {
		routingWatches(t, a, 400, id)
		checkRouting(t, a, false, true, first, other, first)
	}
	submit(t, a, "remove-webhook", map[string]int64{"id": first}, 200)
	checkRouting(t, a, false, true, 0, other, 0)
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	routingWatches(t, a, 400, first)
	checkRouting(t, a, true, true, 0, other, 0)
	a.accept(routingSnapshot(5111, 100, 49))
	a.accept(routingSnapshot(5113, 100, 49))
	expectRoutes(t, a, rec)
	a.accept(routingSnapshot(5112, 100, 49))
	expectRoutes(t, a, rec, "2/price", "2/undercut")
}

func TestWebhookRoutingChangingBackDoesNotReviveQueuedAlerts(t *testing.T) {
	a, rec := routingApp(t, ":memory:")
	first := saveHook(t, a, 0, "First", fixtureHookURL(1), true, true)
	second := saveHook(t, a, 0, "Second", fixtureHookURL(2), true, true)
	submit(t, a, "settings", map[string]bool{"perWatch": true}, 200)
	routingWatches(t, a, 200, first, second)
	a.accept(routingSnapshot(5111, 100, 49))
	a.accept(routingSnapshot(5112, 100, 49))
	routingWatches(t, a, 200, second, second)
	routingWatches(t, a, 200, first, second)
	// Only the second item kept its original route throughout the edits.
	expectRoutes(t, a, rec, "2/price", "2/undercut")
}
