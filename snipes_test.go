package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Exercise the same payloads the dashboard sends, independently of the
// in-memory representation of a snipe and its per-world results.
type snipeFixture struct {
	ID       int64    `json:"id"`
	Item     int      `json:"item"`
	Name     string   `json:"name"`
	Quality  string   `json:"quality"`
	Target   int64    `json:"target"`
	Minimum  int64    `json:"minimum"`
	Combined bool     `json:"combined"`
	Paused   bool     `json:"paused"`
	Scope    string   `json:"scope"`
	Targets  []string `json:"targets"`
}

type snipeResultFixture struct {
	ID                                      int64
	World, Item                             int
	Checked, Uploaded, Lowest, Offer, Units int64
	PriceHit                                bool
	Error                                   string
}

type snipeDashboard struct {
	Snipes       []snipeFixture
	SnipeMarkets []snipeResultFixture
	Markets      []Market
	Retainers    []Retainer
	Watches      []Watch
	Alerts       []Alert
}

func oreSnipe(id int64, scope string, targets ...string) snipeFixture {
	return snipeFixture{ID: id, Item: 5111, Name: "Iron Ore", Quality: "any", Target: 50, Minimum: 10, Scope: scope, Targets: targets}
}

func saveSnipes(t *testing.T, a *app, rules ...snipeFixture) {
	t.Helper()
	if rules == nil {
		rules = []snipeFixture{}
	}
	submit(t, a, "snipes", map[string]any{"snipes": rules}, 200)
}

func readSnipes(t *testing.T, a *app) snipeDashboard {
	t.Helper()
	raw, err := json.Marshal(a.state())
	if err != nil {
		t.Fatal(err)
	}
	var s snipeDashboard
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s.Snipes == nil || s.SnipeMarkets == nil {
		t.Fatal("expected snipes and snipeMarkets arrays")
	}
	return s
}

func (s snipeDashboard) result(t *testing.T, id int64, world int) snipeResultFixture {
	t.Helper()
	for _, m := range s.SnipeMarkets {
		if m.ID == id && m.World == world {
			return m
		}
	}
	t.Fatalf("no result for snipe %d world %d in %+v", id, world, s.SnipeMarkets)
	return snipeResultFixture{}
}

func TestSnipeScopesWithoutRetainers(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	rules := []snipeFixture{
		oreSnipe(1, "world", "Jenova", "Faerie"),
		oreSnipe(2, "dc", "Aether", "Light"),
		oreSnipe(3, "region", "Europe", "Oceania"),
	}
	saveSnipes(t, a, rules...)
	want := map[MarketKey]bool{}
	for _, w := range worlds {
		if w.DC == "Aether" || w.Region == "Europe" || w.Region == "Oceania" {
			want[MarketKey{w.ID, 5111}] = true
		}
	}
	for _, k := range a.keys() {
		if !want[k] {
			t.Fatalf("unexpected or duplicate physical market %+v", k)
		}
		delete(want, k)
	}
	if len(want) != 0 {
		t.Fatalf("missing physical markets %v", want)
	}
	// Jenova and Faerie overlap with Aether. Lich overlaps with Europe.
	// Aegis is outside every scope and must be ignored.
	for _, world := range []int{40, 54, 73, 36, 71, 21, 90} {
		a.accept(Snapshot{Key: MarketKey{world, 5111}, Uploaded: 100, UploadedMS: 100132, Listings: []Listing{{"Juniper", 49, 4, false}}})
	}
	s := readSnipes(t, a)
	if len(s.Retainers) != 0 || len(s.Watches) != 0 || len(s.Markets) != 0 || len(s.Snipes) != 3 || len(s.SnipeMarkets) != 9 {
		t.Fatalf("unexpected scope expansion: %+v", s)
	}
	for id, ids := range map[int64][]int{1: {40, 54}, 2: {40, 54, 73, 36}, 3: {36, 71, 21}} {
		for _, world := range ids {
			m := s.result(t, id, world)
			if m.Item != 5111 || m.Checked == 0 || m.Uploaded != 100 || m.Lowest != 49 || m.PriceHit || m.Error != "" {
				t.Errorf("bad world result %+v", m)
			}
		}
	}
	rules[0].Targets = []string{"Jenova", "Aegis"}
	saveSnipes(t, a, rules...)
	edited := readSnipes(t, a)
	if len(edited.SnipeMarkets) != 8 || edited.result(t, 1, 40) != s.result(t, 1, 40) ||
		edited.result(t, 2, 54) != s.result(t, 2, 54) || !slices.Contains(a.keys(), MarketKey{90, 5111}) {
		t.Fatal("changing locations should retain results for unchanged worlds and overlapping rules")
	}
}

func TestSnipeIndependentRulesAndUndercut(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	submit(t, a, "retainers", map[string]any{"retainers": []Retainer{{40, "Pine Leaf"}}}, 200)
	w := Watch{Item: 5111, Name: "Iron Ore", Quality: "any", Minimum: 1, Undercut: true}
	submit(t, a, "watches", map[string]any{"watches": []Watch{w}}, 200)
	bulk := oreSnipe(11, "world", "Jenova", "Faerie")
	bulk.Quality, bulk.Combined = "hq", true
	stack := bulk
	stack.ID, stack.Combined = 12, false
	normal := oreSnipe(13, "world", "Jenova")
	normal.Quality, normal.Target, normal.Minimum = "nq", 35, 12
	saveSnipes(t, a, bulk, stack, normal)
	if len(a.keys()) != 2 {
		t.Fatalf("expected two shared physical markets: %v", a.keys())
	}
	jenova := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100001, Listings: []Listing{
		{" PINE   Leaf ", 1, 99, true}, {"Pine Leaf", 100, 5, false},
		{"Snowcap", 45, 4, true}, {"Rook", 35, 12, false}, {"Moss", 51, 30, true},
	}}
	a.accept(jenova)
	a.accept(Snapshot{Key: MarketKey{54, 5111}, Uploaded: 100, UploadedMS: 100001, Listings: []Listing{{"Pine Leaf", 50, 6, true}}})
	s := readSnipes(t, a)
	// Four units in Jenova plus six in Faerie are not ten on either world.
	if m := s.result(t, 11, 40); m.Lowest != 45 || m.Units != 4 || m.PriceHit {
		t.Fatal(m)
	}
	if m := s.result(t, 11, 54); m.Lowest != 50 || m.Units != 6 || m.PriceHit {
		t.Fatal(m)
	}
	if m := s.result(t, 13, 40); !m.PriceHit || m.Lowest != 35 || m.Offer != 35 || m.Units != 12 {
		t.Fatal(m)
	}
	if len(s.Markets) != 1 || len(s.Markets[0].Own) != 2 || !s.Markets[0].Own[1].Undercut || len(s.Alerts) != 2 {
		t.Fatalf("expected one undercut and one NQ price alert: %+v", s)
	}
	jenova.UploadedMS++
	jenova.Listings = append(jenova.Listings, Listing{"Juniper", 50, 6, true})
	a.accept(jenova)
	s = readSnipes(t, a)
	if m := s.result(t, 11, 40); !m.PriceHit || m.Offer != 45 || m.Units != 10 {
		t.Fatal(m)
	}
	if m := s.result(t, 12, 40); m.PriceHit || m.Offer != 0 || m.Units != 0 || m.Lowest != 45 {
		t.Fatal(m)
	}
	if len(s.Alerts) != 3 || s.Alerts[0].Kind != "price" || s.Alerts[0].SnipeID != bulk.ID || !strings.Contains(s.Alerts[0].Body, "Jenova") {
		t.Fatalf("expected only the newly met combined target: %+v", s.Alerts)
	}
}

func TestSnipeMultiworldHistory(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	saveSnipes(t, a, oreSnipe(1, "region", "North America"))
	for _, world := range []int{40, 54} {
		snap := Snapshot{Key: MarketKey{world, 5111}, Uploaded: 100, UploadedMS: 100123, Listings: []Listing{{"Rook", 48, 12, false}}}
		a.accept(snap)
		a.accept(snap)
	}
	s := readSnipes(t, a)
	if len(s.Alerts) != 2 || !strings.Contains(s.Alerts[0].Body, "Faerie") || !strings.Contains(s.Alerts[1].Body, "Jenova") {
		t.Fatalf("expected one history entry per matching world: %+v", s.Alerts)
	}
	// Inspect the queue without starting the desktop or webhook workers.
	if got := a.desktop.pending["price"].count; got != 1 {
		t.Fatalf("expected a single desktop notification for the region sweep, got %d", got)
	}
}

func TestSnipeRestartAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snipe.sqlite")
	a := testLocalApp(t, path)
	rule := oreSnipe(9007199254740991, "world", "Jenova")
	saveSnipes(t, a, rule)
	snap := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100123, Listings: []Listing{{"Rook", 50, 9, false}}}
	a.accept(snap)
	if s := readSnipes(t, a); len(s.Alerts) != 0 || s.result(t, rule.ID, 40).PriceHit {
		t.Fatal("below minimum")
	}
	snap.Listings[0].Quantity = 10
	snap.UploadedMS++
	a.accept(snap)
	a.accept(snap)
	a.problem([]MarketKey{oreKey}, "Temporary outage")
	s := readSnipes(t, a)
	m := s.result(t, rule.ID, 40)
	if !m.PriceHit || m.Error == "" || m.Offer != 50 || m.Units != 10 || len(s.Alerts) != 1 || s.Alerts[0].Kind != "price" {
		t.Fatalf("last valid snipe lost or duplicated on failure: %+v", s)
	}
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a = testLocalApp(t, path)
	s = readSnipes(t, a)
	if !reflect.DeepEqual(s.Snipes, []snipeFixture{rule}) || !s.result(t, rule.ID, 40).PriceHit || a.floors()[oreKey] != snap.UploadedMS {
		t.Fatalf("lost saved snipe or upload floor after restart: %+v", s)
	}
	older := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100123, Listings: []Listing{{"Rook", 51, 10, false}}}
	a.accept(older)
	if !readSnipes(t, a).result(t, rule.ID, 40).PriceHit {
		t.Fatal("older upload replaced the last valid hit")
	}
	snap.UploadedMS++
	a.accept(snap)
	s = readSnipes(t, a)
	if len(s.Alerts) != 1 || s.result(t, rule.ID, 40).Error != "" {
		t.Fatalf("unexpected recovery state: %+v", s)
	}
	snap.Listings[0].Price = 51
	snap.UploadedMS++
	a.accept(snap)
	s = readSnipes(t, a)
	if len(s.Alerts) != 1 || s.result(t, rule.ID, 40).PriceHit {
		t.Fatal("target never cleared")
	}
	snap.Listings[0].Price = 49
	snap.UploadedMS++
	a.accept(snap)
	if s = readSnipes(t, a); len(s.Alerts) != 2 || s.Alerts[0].ID <= s.Alerts[1].ID {
		t.Fatalf("expected fresh hit: %+v", s.Alerts)
	}
}

func TestSnipeEditsAndRemoval(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	submit(t, a, "retainers", map[string]any{"retainers": []Retainer{{40, "Willow"}}}, 200)
	w := Watch{Item: 5111, Name: "Iron Ore", Quality: "any", Minimum: 1, Undercut: true}
	submit(t, a, "watches", map[string]any{"watches": []Watch{w}}, 200)
	base, other := oreSnipe(1, "world", "Jenova"), oreSnipe(2, "world", "Jenova", "Faerie")
	other.Target = 60
	saveSnipes(t, a, base, other)
	snap := Snapshot{Key: oreKey, Uploaded: 100, UploadedMS: 100200, Listings: []Listing{{"Willow", 75, 2, false}, {"Rook", 49, 10, false}}}
	a.accept(snap)
	before := readSnipes(t, a)
	if len(before.Alerts) != 3 || len(before.SnipeMarkets) != 2 {
		t.Fatal(before)
	}
	other.Target = 45
	saveSnipes(t, a, base, other)
	if s := readSnipes(t, a); len(s.SnipeMarkets) != 1 || s.result(t, 1, 40) != before.result(t, 1, 40) {
		t.Fatal("editing a threshold should invalidate only that rule")
	}
	a.accept(snap)
	if readSnipes(t, a).result(t, 2, 40).PriceHit {
		t.Fatal("edited target did not apply to the same market upload")
	}
	other.Paused = true
	saveSnipes(t, a, base, other)
	if keys := a.keys(); !slices.Equal(keys, []MarketKey{oreKey}) {
		t.Fatal(keys)
	}
	a.accept(Snapshot{Key: MarketKey{54, 5111}, Uploaded: 101, Listings: []Listing{{"Rook", 20, 20, true}}})
	if s := readSnipes(t, a); len(s.Snipes) != 2 || len(s.SnipeMarkets) != 1 || !s.result(t, 1, 40).PriceHit {
		t.Fatal(s)
	}
	other.Paused = false
	other.Targets = []string{"Faerie"}
	saveSnipes(t, a, base, other)
	if len(a.keys()) != 2 {
		t.Fatal("resuming did not restore the other world")
	}
	saveSnipes(t, a)
	a.accept(snap)
	s := readSnipes(t, a)
	if len(s.Snipes) != 0 || len(s.SnipeMarkets) != 0 || !slices.Equal(a.keys(), []MarketKey{oreKey}) ||
		!slices.Equal(s.Watches, []Watch{w}) || len(s.Markets) != 1 || len(s.Markets[0].Own) != 1 || !s.Markets[0].Own[0].Undercut ||
		!reflect.DeepEqual(before.Alerts, s.Alerts) {
		t.Fatalf("editing snipes disturbed the undercut watch or alert history: %+v", s)
	}
}

func TestSnipeValidationIsAtomic(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	good := oreSnipe(1, "world", "Jenova", "Faerie")
	saveSnipes(t, a, good)
	submit(t, a, "snipes", map[string]any{}, 400)
	submit(t, a, "snipes", map[string]any{"snipes": nil}, 400)
	tooMany := make([]snipeFixture, 101)
	for i := range tooMany {
		tooMany[i] = oreSnipe(int64(i+1), "world", "Jenova")
		tooMany[i].Target = int64(i + 1)
	}
	submit(t, a, "snipes", map[string]any{"snipes": tooMany}, 400)
	for name, mutate := range map[string]func(*snipeFixture){
		"zero ID":         func(r *snipeFixture) { r.ID = 0 },
		"unsafe ID":       func(r *snipeFixture) { r.ID = 1 << 53 },
		"reused ID":       func(r *snipeFixture) { r.ID = 1 },
		"equivalent rule": func(r *snipeFixture) { r.Targets = []string{"Faerie", "Jenova"} },
		"invalid item":    func(r *snipeFixture) { r.Item = 0 },
		"missing name":    func(r *snipeFixture) { r.Name = "  " },
		"invalid quality": func(r *snipeFixture) { r.Quality = "both" },
		"zero price":      func(r *snipeFixture) { r.Target = 0 },
		"excess price":    func(r *snipeFixture) { r.Target = 1_000_000_000 },
		"zero quantity":   func(r *snipeFixture) { r.Minimum = 0 },
		"excess quantity": func(r *snipeFixture) { r.Minimum = 1_000_000_000 },
		"bad scope":       func(r *snipeFixture) { r.Scope = "global" },
		"empty targets":   func(r *snipeFixture) { r.Targets = []string{} },
		"duplicate world": func(r *snipeFixture) { r.Targets = []string{"Jenova", "Jenova"} },
		"unknown world":   func(r *snipeFixture) { r.Targets = []string{"Nowhere"} },
		"world as DC":     func(r *snipeFixture) { r.Scope = "dc" },
		"world as region": func(r *snipeFixture) { r.Scope = "region" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := oreSnipe(2, "world", "Jenova")
			mutate(&bad)
			submit(t, a, "snipes", map[string]any{"snipes": []snipeFixture{good, bad}}, 400)
			if s := readSnipes(t, a); !reflect.DeepEqual(s.Snipes, []snipeFixture{good}) || len(a.keys()) != 2 {
				t.Fatal("invalid save changed active rules")
			}
		})
	}
}
