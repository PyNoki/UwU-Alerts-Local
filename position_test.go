package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func positionMarket(rows []Listing, quality string, undercut bool) Market {
	s := Snapshot{Key: MarketKey{World: 40, Item: 5111}, Listings: rows}
	w := Watch{Item: 5111, Quality: quality, Undercut: undercut, Target: 15, Minimum: 9999}
	owners := []Retainer{{40, "Tallow Finch"}, {40, "Mossby"}, {54, "Elm Spark"}}
	return evaluate(s, w, owners, time.Unix(100, 0))
}

func TestPositionCheaperStacks(t *testing.T) {
	cheaper := []Listing{{"Snowcap", 73, 600, true}, {"Rook", 74, 1000, false}}
	rows := []Listing{cheaper[1], {"Tallow Finch", 75, 90, false}, {"Poppy", 75, 8, false}, cheaper[0], {"Mist", 76, 1, false}}
	for _, enabled := range []bool{false, true} {
		m := positionMarket(rows, "any", enabled)
		if len(m.Own) != 1 || !slices.Equal(m.Ahead, cheaper) {
			t.Fatalf("expected only the two cheaper stacks, got %+v", m)
		}
		own := m.Own[0]
		if own.AheadCount != 2 || own.AheadRetainers != 2 || own.AheadUnits != 1600 || own.Undercut != enabled {
			t.Fatalf("position with undercut alerts set to %t: %+v", enabled, own)
		}
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{`"ahead":[{`, `"retainer":"Snowcap"`, `"price":73`, `"quantity":600`, `"hq":true`,
			`"aheadCount":2`, `"aheadRetainers":2`, `"aheadUnits":1600`} {
			if !bytes.Contains(data, []byte(key)) {
				t.Errorf("missing %s in %s", key, data)
			}
		}
	}
}

func TestPositionPerOwnedStack(t *testing.T) {
	// Elm Spark belongs to the player on a different world. Two identical
	// Cloud Tail stacks and a third spelling are three listings by one rival.
	rows := []Listing{
		{"Kite", 75, 13, true}, {"Tallow Finch", 79, 8, false}, {"Cloud Tail", 73, 6, false},
		{"Mossby", 75, 1, true}, {"Kite", 75, 1, true}, {"  CLOUD   tail ", 74, 10, true},
		{" tallow   FINCH ", 73, 3, false}, {"Elm Spark", 72, 4, false}, {"Cloud Tail", 73, 6, false},
		{"Vio", 75, 2, false}, {"Kite", 75, 1, false}, {"MOSSBY", 68, 20, true},
		{"Slate", 79, 100, true}, {"Bad price", 0, 99, true}, {"Empty", 64, 0, true},
	}
	m := positionMarket(rows, "any", true)
	want := []struct {
		price           int64
		stacks, sellers int
		units           int64
	}{{68, 0, 0, 0}, {73, 1, 1, 4}, {75, 4, 2, 26}, {79, 8, 4, 43}}
	if len(m.Own) != len(want) || len(m.Ahead) != 8 {
		t.Fatalf("unexpected stack counts: %+v", m)
	}
	for i, o := range m.Own {
		p := want[i]
		if o.Price != p.price || o.AheadCount != p.stacks || o.AheadRetainers != p.sellers || o.AheadUnits != p.units {
			t.Errorf("own stack %+v, expected %+v", o, p)
		}
		for j, r := range m.Ahead {
			if (j < o.AheadCount) != (r.Price < o.Price) {
				t.Errorf("incorrect rival prefix for %+v at index %d: %+v", o, j, r)
			}
		}
	}
	wantAhead := []Listing{
		{"Elm Spark", 72, 4, false}, {"Cloud Tail", 73, 6, false}, {"Cloud Tail", 73, 6, false},
		{"  CLOUD   tail ", 74, 10, true}, {"Kite", 75, 1, true}, {"Kite", 75, 1, false},
		{"Kite", 75, 13, true}, {"Vio", 75, 2, false},
	}
	if !slices.Equal(m.Ahead, wantAhead) {
		t.Errorf("invalid rival order or ownership: %+v", m.Ahead)
	}
	slices.Reverse(rows)
	reversed := positionMarket(rows, "any", true)
	if !slices.Equal(m.Ahead, reversed.Ahead) || !slices.Equal(m.Own, reversed.Own) {
		t.Errorf("reversing input changed position data: %+v vs %+v", m, reversed)
	}
}

func TestPositionQuality(t *testing.T) {
	rows := []Listing{
		{"Mossby", 100, 2, false}, {"Tallow Finch", 75, 3, true},
		{"Rook", 85, 10, true}, {"Poppy", 74, 6, true}, {"Mist", 70, 4, false},
	}
	for _, tc := range []struct {
		quality  string
		ownPrice int64
		rival    Listing
	}{{"hq", 75, rows[3]}, {"nq", 100, rows[4]}} {
		m := positionMarket(rows, tc.quality, true)
		if len(m.Own) != 1 || m.Own[0].Price != tc.ownPrice || !slices.Equal(m.Ahead, []Listing{tc.rival}) ||
			m.Own[0].AheadCount != 1 || m.Own[0].AheadRetainers != 1 || m.Own[0].AheadUnits != tc.rival.Quantity {
			t.Errorf("quality %s: %+v", tc.quality, m)
		}
	}
}

func TestPositionEmptyAhead(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []Listing
		own  int
	}{
		{"no listings", nil, 0},
		{"only competitors", []Listing{{"Rook", 73, 600, true}}, 0},
		{"own filtered out", []Listing{{"Mossby", 75, 90, false}, {"Rook", 73, 600, true}}, 0},
		{"only tied or higher", []Listing{{"Mossby", 75, 90, true}, {"Rook", 75, 600, true}, {"Poppy", 76, 2, true}}, 1},
	} {
		m := positionMarket(tc.rows, "hq", true)
		if len(m.Own) != tc.own || m.Ahead == nil || len(m.Ahead) != 0 {
			t.Fatalf("%s: expected a non-nil empty rival list, got %+v", tc.name, m)
		}
		for _, o := range m.Own {
			if o.Undercut || o.AheadCount != 0 || o.AheadRetainers != 0 || o.AheadUnits != 0 {
				t.Errorf("%s: unexpected position %+v", tc.name, o)
			}
		}
		data, err := json.Marshal(m)
		if err != nil || !bytes.Contains(data, []byte(`"ahead":[]`)) {
			t.Errorf("%s: expected empty array in JSON: %s, %v", tc.name, data, err)
		}
	}
}
