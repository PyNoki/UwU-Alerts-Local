package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A price snipe is independent of the player's selling worlds and watchlist.
// Each target expands to one or more world checks, never a cross-world stack.
type Snipe struct {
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

func (r Snipe) watch() Watch {
	return Watch{Item: r.Item, Name: r.Name, Quality: r.Quality, Target: r.Target, Minimum: r.Minimum, Combined: r.Combined}
}

func (r Snipe) label(w World) string {
	switch r.Scope {
	case "world":
		return w.Name
	case "dc":
		return w.DC
	case "region":
		return w.Region
	}
	return ""
}

func validateSnipes(rules []Snipe) error {
	if len(rules) > 100 {
		return errors.New("Use up to 100 price snipes.")
	}
	ids := map[int64]bool{}
	type signature struct {
		Watch
		scope, targets string
	}
	seen := map[signature]bool{}
	for i := range rules {
		r := &rules[i]
		r.Name = strings.TrimSpace(r.Name)
		if r.ID < 1 || r.ID > 1<<53-1 || ids[r.ID] {
			return errors.New("Each price snipe needs a unique positive ID.")
		}
		ids[r.ID] = true
		if r.Item < 1 || r.Item > 10000000 || !cleanName(r.Name, 180) {
			return errors.New("Choose a marketable item from search results.")
		}
		if r.Quality != "any" && r.Quality != "hq" && r.Quality != "nq" {
			return errors.New("Choose a quality filter.")
		}
		if r.Minimum < 1 || r.Minimum > 999999999 || r.Target < 1 || r.Target > 999999999 {
			return errors.New("Set a price and quantity from 1 to 999,999,999.")
		}
		if len(r.Targets) == 0 || len(r.Targets) > len(worlds) {
			return errors.New("Choose at least one world, data center or region.")
		}
		valid := map[string]bool{}
		for _, w := range worlds {
			valid[r.label(w)] = true
		}
		for _, name := range r.Targets {
			if name == "" || !valid[name] {
				return errors.New("Choose distinct locations that match the selected scope.")
			}
			delete(valid, name)
		}
		names := slices.Clone(r.Targets)
		slices.Sort(names)
		watch := r.watch()
		watch.Name = "" // the item ID identifies it even if a display label changes
		sig := signature{watch, r.Scope, strings.Join(names, "\x00")}
		if seen[sig] {
			return errors.New("This price snipe already exists. Edit the existing rule.")
		}
		seen[sig] = true
	}
	return nil
}

type snipeKey struct {
	id    int64
	world int
}

func (k snipeKey) record() string { return fmt.Sprintf("snipe/%d/%d", k.id, k.world) }

// Compile once per settings change. Multiple rules may share the exact same
// network response, even if a regular watch also covers this item and world.
type snipePlan struct {
	byMarket map[MarketKey][]snipeKey
	rules    map[snipeKey]Watch
	counts   map[int64]int
	order    []snipeKey
}

func (p Preferences) planSnipes() snipePlan {
	plan := snipePlan{byMarket: map[MarketKey][]snipeKey{}, rules: map[snipeKey]Watch{}, counts: map[int64]int{}}
	for _, r := range p.Snipes {
		if r.Paused {
			continue
		}
		for _, w := range worlds {
			if !slices.Contains(r.Targets, r.label(w)) {
				continue
			}
			key := snipeKey{r.ID, w.ID}
			mk := MarketKey{World: w.ID, Item: r.Item}
			plan.byMarket[mk] = append(plan.byMarket[mk], key)
			plan.rules[key] = r.watch()
			plan.counts[r.ID]++
			plan.order = append(plan.order, key)
		}
	}
	return plan
}

type SnipeMarket struct {
	ID         int64  `json:"id"`
	Item       int    `json:"item"`
	World      int    `json:"world"`
	Checked    int64  `json:"checked"`
	Uploaded   int64  `json:"uploaded"`
	UploadedMS int64  `json:"uploadedMS,omitempty"`
	Lowest     int64  `json:"lowest"`
	Offer      int64  `json:"offer"`
	Units      int64  `json:"units"`
	PriceHit   bool   `json:"priceHit"`
	Error      string `json:"error"`
}

func (m SnipeMarket) key() snipeKey { return snipeKey{m.ID, m.World} }

func (a *app) snipeState() []SnipeMarket {
	out := make([]SnipeMarket, 0, len(a.snipeMarkets))
	for _, k := range a.snipes.order {
		if m, ok := a.snipeMarkets[k]; ok {
			out = append(out, m)
		}
	}
	return out
}

// Keep per-world matches in history. For a multi-world search, avoid a burst
// of desktop and Discord notifications during a region's initial sweep.
func (a *app) snipeDelivery(alert Alert) (Alert, bool) {
	if alert.SnipeID == 0 || a.snipes.counts[alert.SnipeID] < 2 {
		return alert, true
	}
	for _, prior := range a.alerts {
		if prior.At <= alert.At-60 {
			break
		}
		if prior.ID < alert.ID && prior.SnipeID == alert.SnipeID {
			return alert, false
		}
	}
	alert.Body += " See Alerts for additional matching worlds."
	return alert, true
}

// Stage all results and alerts for one physical market. The caller commits
// these in the same transaction as the watch and alert history.
func (a *app) evaluateSnipes(s Snapshot, now time.Time, values map[string]any) ([]SnipeMarket, []Alert, string) {
	var results []SnipeMarket
	var alerts []Alert
	for _, key := range a.snipes.byMarket[s.Key] {
		w := a.snipes.rules[key]
		old := a.snipeMarkets[key]
		if max(s.Uploaded*1000, s.UploadedMS) < max(old.Uploaded*1000, old.UploadedMS) {
			return nil, nil, olderMarket
		}
		m := evaluateMarket(s, w, a.prefs.Retainers, now, false)
		next := SnipeMarket{ID: key.id, World: m.World, Item: m.Item, Checked: m.Checked, Uploaded: m.Uploaded, UploadedMS: m.UploadedMS, Lowest: m.Lowest, Offer: m.Offer, Units: m.Units, PriceHit: m.PriceHit}
		results = append(results, next)
		if old.Checked > 0 && old.Uploaded == m.Uploaded && old.UploadedMS == m.UploadedMS {
			old.Checked, old.Error = next.Checked, ""
			if old == next {
				continue
			}
			if old.UploadedMS > 0 {
				return nil, nil, conflictingMarket
			}
		}
		values[key.record()] = next
		if m.PriceHit && !old.PriceHit {
			alert := priceAlert(m, w, "Price snipe")
			alert.SnipeID = key.id
			alerts = append(alerts, alert)
		}
	}
	return results, alerts, ""
}
