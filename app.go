package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type app struct {
	db           *sql.DB
	mu           sync.Mutex
	prefs        Preferences
	markets      map[MarketKey]Market
	active       map[MarketKey]Watch
	snipes       snipePlan
	snipeMarkets map[snipeKey]SnipeMarket
	alerts       []Alert
	news         News
	checking     bool
	runner       runnerLog
	storageError string
	hookErrors   map[int64]string
	hookWake     chan struct{}
	refresh      chan struct{}
	deliver      chan delivery
	stop         context.CancelFunc
	lastRefresh  time.Time
	desktop      desktopNotifier
	listeners    map[chan struct{}]struct{}
}

func openApp(path string, stop context.CancelFunc) (*app, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	a := &app{db: db, stop: stop, markets: map[MarketKey]Market{}, refresh: make(chan struct{}, 1),
		snipeMarkets: map[snipeKey]SnipeMarket{},
		desktop:      newDesktopNotifier(), listeners: map[chan struct{}]struct{}{},
		hookErrors: map[int64]string{}, hookWake: make(chan struct{}, 1),
		deliver: make(chan delivery, 100*maxWebhooks), news: News{Notices: []Notice{}}, alerts: []Alert{},
		prefs: Preferences{Retainers: []Retainer{}, Watches: []Watch{}, Snipes: []Snipe{},
			Notifications: defaultNotifications(),
			Settings:      Settings{AutoCheck: true, SendPrice: true, SendUndercut: true}}}
	if err = a.load(); err != nil {
		db.Close()
		return nil, err
	}
	a.runner.init(db)
	return a, nil
}

func (a *app) load() error {
	_, err := a.db.Exec(`PRAGMA busy_timeout=3000;
        CREATE TABLE IF NOT EXISTS records (key TEXT PRIMARY KEY, value BLOB NOT NULL);`)
	if err != nil {
		return err
	}
	rows, err := a.db.Query("SELECT key,value FROM records")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var data []byte
		if err := rows.Scan(&key, &data); err != nil {
			return err
		}
		switch {
		case key == "prefs":
			err = json.Unmarshal(data, &a.prefs)
		case key == "alerts":
			err = json.Unmarshal(data, &a.alerts)
		case key == "news":
			err = json.Unmarshal(data, &a.news)
		case strings.HasPrefix(key, "snipe/"):
			var m SnipeMarket
			err = json.Unmarshal(data, &m)
			if err == nil {
				a.snipeMarkets[m.key()] = m
			}
		case strings.HasPrefix(key, "market/"):
			var m Market
			err = json.Unmarshal(data, &m)
			if err == nil {
				a.markets[MarketKey{m.World, m.Item}] = m
			}
		}
		if err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := a.prefs.validate(); err != nil {
		return err
	}
	if a.prefs.Notifications.validate() != nil {
		a.prefs.Notifications = defaultNotifications()
	}
	if a.prefs.migrateWebhook() {
		if err := a.persist(map[string]any{"prefs": a.prefs}); err != nil {
			return err
		}
	}
	a.active = a.prefs.keys()
	a.prefs.planWatchRoutes()
	a.snipes = a.prefs.planSnipes()
	if a.news.Notices == nil {
		a.news.Notices = []Notice{}
	}
	return nil
}

func marketID(key MarketKey) string { return fmt.Sprintf("market/%d/%d", key.World, key.Item) }

// Persist related changes together before exposing them to the dashboard or webhook.
func (a *app) persist(values map[string]any) (err error) {
	defer a.changed()
	defer func() {
		if err != nil {
			a.storageError = "Could not save local data. Check available disk space."
			err = errors.New(a.storageError)
		} else {
			a.storageError = ""
		}
	}()
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, value := range values {
		if value == nil {
			if _, err = tx.Exec("DELETE FROM records WHERE key=?", key); err != nil {
				return err
			}
			continue
		}
		raw, e := json.Marshal(value)
		if e != nil {
			return e
		}
		if _, err = tx.Exec("INSERT OR REPLACE INTO records(key,value) VALUES(?,?)", key, raw); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *app) signal() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

func (a *app) update(edit func(*Preferences) error, rescan bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.prefs
	next.Watches = slices.Clone(next.Watches)
	next.Retainers = slices.Clone(next.Retainers)
	next.Snipes = slices.Clone(next.Snipes)
	next.Webhooks = slices.Clone(next.Webhooks)
	for i := range next.Snipes {
		next.Snipes[i].Targets = slices.Clone(next.Snipes[i].Targets)
	}
	if err := edit(&next); err != nil {
		return err
	}
	if err := next.validate(); err != nil {
		return err
	}
	active := next.keys()
	snipes := next.planSnipes()
	values := map[string]any{"prefs": next}
	var remove []MarketKey
	changedWorlds := map[int]bool{}
	old := map[Retainer]bool{}
	for _, r := range a.prefs.Retainers {
		old[r] = true
	}
	for _, r := range next.Retainers {
		if !old[r] {
			changedWorlds[r.World] = true
		}
		delete(old, r)
	}
	for r := range old {
		changedWorlds[r.World] = true
	}
	for k := range a.markets {
		if w, ok := active[k]; !ok || w != a.active[k] || changedWorlds[k.World] {
			values[marketID(k)] = nil
			remove = append(remove, k)
		}
	}
	var removeSnipes []snipeKey
	for k := range a.snipeMarkets {
		if w, ok := snipes.rules[k]; !ok || w != a.snipes.rules[k] || changedWorlds[k.world] {
			values[k.record()] = nil
			removeSnipes = append(removeSnipes, k)
		}
	}
	if err := a.persist(values); err != nil {
		return err
	}
	for _, k := range remove {
		delete(a.markets, k)
	}
	for _, k := range removeSnipes {
		delete(a.snipeMarkets, k)
	}
	a.refreshWebhooks(next)
	next.planWatchRoutes()
	a.prefs, a.active = next, active
	a.snipes = snipes
	if rescan {
		a.signal()
	}
	return nil
}

func (a *app) keys() []MarketKey {
	a.mu.Lock()
	defer a.mu.Unlock()
	keys := make([]MarketKey, 0, len(a.active)+len(a.snipes.byMarket))
	for k := range a.active {
		keys = append(keys, k)
	}
	for k := range a.snipes.byMarket {
		if _, exists := a.active[k]; !exists {
			keys = append(keys, k)
		}
	}
	return keys
}

// Older profiles stored seconds. Never discard the user's last snapshot on
// restart just because a different upstream cache answered first.
func (a *app) floors() map[MarketKey]int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	latest := make(map[MarketKey]int64, len(a.markets))
	for k, m := range a.markets {
		latest[k] = max(m.Uploaded*1000, m.UploadedMS)
	}
	for _, m := range a.snipeMarkets {
		k := MarketKey{World: m.World, Item: m.Item}
		latest[k] = max(latest[k], m.Uploaded*1000, m.UploadedMS)
	}
	return latest
}

func sameComparison(prev, next Market) bool {
	if prev.Lowest != next.Lowest || prev.PriceHit != next.PriceHit || prev.Offer != next.Offer || prev.Units != next.Units {
		return false
	}
	if prev.Ahead != nil {
		return slices.Equal(prev.Own, next.Own) && slices.Equal(prev.Ahead, next.Ahead)
	}
	// Old profiles have no position data. Verify everything they did store
	// before filling in the missing fields from the same market upload.
	return slices.EqualFunc(prev.Own, next.Own, func(old, fresh OwnListing) bool {
		fresh.AheadCount, fresh.AheadRetainers, fresh.AheadUnits = 0, 0, 0
		return old == fresh
	})
}

const (
	olderMarket       = "Older data received. Keeping the last complete snapshot."
	conflictingMarket = "Conflicting prices for the same upload. Keeping the last verified listings."
)

func (a *app) accept(s Snapshot) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w, watched := a.active[s.Key]
	if !watched && len(a.snipes.byMarket[s.Key]) == 0 {
		return
	}
	now := time.Now()
	values := map[string]any{}
	results, added, problem := a.evaluateSnipes(s, now, values)
	if problem != "" {
		a.marketProblem(s.Key, problem)
		a.changed()
		return
	}
	var m Market
	if watched {
		prev := a.markets[s.Key]
		if max(s.Uploaded*1000, s.UploadedMS) < max(prev.Uploaded*1000, prev.UploadedMS) {
			a.marketProblem(s.Key, olderMarket)
			a.changed()
			return
		}
		m = evaluate(s, w, a.prefs.Retainers, now)
		unchanged := false
		if m.Uploaded == prev.Uploaded && m.UploadedMS == prev.UploadedMS && prev.Checked > 0 {
			same := sameComparison(prev, m)
			if !same && prev.UploadedMS > 0 {
				a.marketProblem(s.Key, conflictingMarket)
				a.changed()
				return
			}
			unchanged = same && prev.Ahead != nil
		}
		if !unchanged {
			values[marketID(s.Key)] = m
			added = append(added, changes(prev, m, w)...)
		}
	}
	history := a.alerts
	if len(added) > 0 {
		var id int64
		if len(history) > 0 {
			id = history[0].ID
		}
		for i := range added {
			added[i].ID = id + int64(len(added)-i)
		}
		history = slices.Concat(added, history)
		history = history[:min(200, len(history))]
		values["alerts"] = history
	}
	if len(values) == 0 {
		a.changed() // update check times without rewriting unchanged prices
	} else if a.persist(values) != nil {
		return
	}
	if watched {
		a.markets[s.Key] = m
	}
	for _, result := range results {
		a.snipeMarkets[result.key()] = result
	}
	a.alerts = history
	for _, item := range added {
		alert, deliver := a.snipeDelivery(item)
		if !deliver {
			continue
		}
		a.enqueueDesktop(alert)
		a.enqueueWebhooks(alert, s.Key.Item)
	}
}

func (a *app) problem(keys []MarketKey, problem string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.changed()
	for _, k := range keys {
		a.marketProblem(k, problem)
	}
}

// Call with a.mu held. Leave both watch and snipe match state intact.
func (a *app) marketProblem(k MarketKey, problem string) {
	if _, ok := a.active[k]; ok {
		m := a.markets[k]
		m.World, m.Item, m.Error = k.World, k.Item, problem
		if m.Own == nil {
			m.Own = []OwnListing{}
		}
		a.markets[k] = m
	}
	for _, sk := range a.snipes.byMarket[k] {
		m := a.snipeMarkets[sk]
		m.ID, m.World, m.Item, m.Error = sk.id, k.World, k.Item, problem
		a.snipeMarkets[sk] = m
	}
}

func (a *app) readAlerts() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	updated := slices.Clone(a.alerts)
	for i := range updated {
		updated[i].Read = true
	}
	if err := a.persist(map[string]any{"alerts": updated}); err != nil {
		return err
	}
	a.alerts = updated
	return nil
}

func (a *app) state() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	markets := make([]Market, 0, len(a.markets))
	for _, w := range a.prefs.Watches {
		seen := map[int]bool{}
		for _, r := range a.prefs.Retainers {
			if m, ok := a.markets[MarketKey{r.World, w.Item}]; ok && !seen[r.World] {
				markets = append(markets, m)
				seen[r.World] = true
			}
		}
	}
	status := a.runnerStatus(time.Now())
	return map[string]any{"version": version, "worlds": worlds, "retainers": a.prefs.Retainers,
		"notifications": a.prefs.Notifications, "tones": tones, "toastAvailable": a.desktop.available, "notificationError": a.desktop.issue,
		"watches": a.prefs.Watches, "settings": map[string]bool{"autoCheck": a.prefs.Settings.AutoCheck, "perWatch": a.prefs.Settings.PerWatch}, "markets": markets,
		"snipes": a.prefs.Snipes, "snipeMarkets": a.snipeState(),
		"alerts": a.alerts, "feed": status.Mode == "live", "runner": status, "news": a.news, "checking": a.checking,
		"webhooks": a.webhookState(), "storageError": a.storageError}
}

func (a *app) check(ctx context.Context) {
	a.mu.Lock()
	if a.checking {
		a.mu.Unlock()
		return
	}
	previous := a.news
	a.checking = true
	a.changed()
	a.mu.Unlock()
	n := checkNews(ctx, previous)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checking = false
	if ctx.Err() == nil && a.persist(map[string]any{"news": n}) == nil {
		a.news = n
	}
}

func (a *app) monitor(ctx context.Context) {
	runMarkets(ctx, a.keys, a.refresh, a.accept, a.problem, a.runnerEvent, a.floors, a.runnerBatch)
}
