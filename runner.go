package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

const runnerLimit = 500

// The queue is only observed synchronously by the scanner. No market payload,
// channel name, URL or retainer identifier belongs in the diagnostic records.
type scanOutcome struct {
	status, message string
	uploadMS        int64
	listings        int
}
type scanBatch struct {
	keys       []MarketKey
	queue      marketQueue
	at, resume time.Time
	duration   time.Duration
	view       marketView
	httpStatus int
	failed     bool
}

type runnerEntry struct {
	ID         int64  `json:"id"`
	At         int64  `json:"at"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	World      int    `json:"world"`
	Item       int    `json:"item"`
	Name       string `json:"name"`
	Message    string `json:"message"`
	Source     string `json:"source"`
	DurationMS int64  `json:"durationMs"`
	HTTPStatus int    `json:"httpStatus"`
	UploadMS   int64  `json:"uploadMs"`
	RetryMS    int64  `json:"retryMs"`
	Listings   int    `json:"listings"`
	Batch      int    `json:"batch"`
}
type runnerSummary struct {
	Revision      int64  `json:"revision"`
	Mode          string `json:"mode"`
	Markets       int    `json:"markets"`
	LastCheck     int64  `json:"lastCheck"`
	LastSuccess   int64  `json:"lastSuccess"`
	LastEvent     int64  `json:"lastEvent"`
	LastHeartbeat int64  `json:"lastHeartbeat"`
	Requests      int    `json:"requests"`
	Failures      int    `json:"failures"`
	Pending       int    `json:"pending"`
	RecentErrors  int    `json:"recentErrors"`
	Error         string `json:"error"`
	BackoffUntil  int64  `json:"backoffUntil"`
}

type runnerLog struct {
	summary runnerSummary
	entries []runnerEntry
}

func (l *runnerLog) init(db *sql.DB) {
	l.summary.Mode = "idle"
	l.entries = []runnerEntry{}
	l.summary.Error = "Could not load the previous runner logs."
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS runner_logs(id INTEGER PRIMARY KEY, data BLOB NOT NULL)"); err != nil {
		return
	}
	rows, err := db.Query("SELECT id,data FROM runner_logs ORDER BY id DESC LIMIT ?", runnerLimit)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var data []byte
		if rows.Scan(&id, &data) != nil {
			return
		}
		l.summary.Revision = max(l.summary.Revision, id)
		var e runnerEntry
		if json.Unmarshal(data, &e) == nil && e.ID == id {
			l.entries = append(l.entries, e)
		}
	}
	if rows.Err() == nil {
		l.summary.Error = ""
	}
	slices.Reverse(l.entries)
}

// Called once per batch, even when multiple rules share its result. Keep the
// live view working if log storage is temporarily unavailable.
func (a *app) logEntries(entries ...runnerEntry) {
	if len(entries) == 0 {
		return
	}
	l := &a.runner
	for i := range entries {
		l.summary.Revision++
		entries[i].ID = l.summary.Revision
	}
	if len(entries) > runnerLimit {
		entries = entries[len(entries)-runnerLimit:]
	}
	if excess := len(l.entries) + len(entries) - runnerLimit; excess > 0 {
		l.entries = l.entries[:copy(l.entries, l.entries[excess:])]
	}
	l.entries = append(l.entries, entries...)
	l.summary.Error = "Could not save recent logs. They are still available until the app closes."
	tx, err := a.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO runner_logs(id,data) VALUES(?,?)")
	if err != nil {
		return
	}
	defer stmt.Close()
	for _, e := range entries {
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		if _, err = stmt.Exec(e.ID, b); err != nil {
			return
		}
	}
	if _, err = tx.Exec("DELETE FROM runner_logs WHERE id <= ?", l.summary.Revision-runnerLimit); err != nil {
		return
	}
	if tx.Commit() == nil {
		l.summary.Error = ""
	}
}

func (a *app) runnerEntries() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	entries := slices.Clone(a.runner.entries)
	slices.Reverse(entries)
	return map[string]any{"revision": a.runner.summary.Revision, "limit": runnerLimit, "entries": entries}
}

// Treat a stale heartbeat as offline even if Windows just woke up and the
// connection has not reported an error yet.
func (a *app) runnerStatus(now time.Time) runnerSummary {
	r := a.runner.summary
	if r.Mode == "live" && now.Unix()-r.LastHeartbeat > 45 {
		r.Mode = "reconnecting"
	}
	if r.BackoffUntil <= now.Unix() {
		r.BackoffUntil = 0
	}
	failed := map[MarketKey]bool{}
	for k, m := range a.markets {
		if m.Error != "" {
			failed[k] = true
		}
	}
	for _, m := range a.snipeMarkets {
		if m.Error != "" {
			failed[MarketKey{m.World, m.Item}] = true
		}
	}
	r.RecentErrors = len(failed)
	return r
}

func (a *app) marketName(k MarketKey) string {
	if w, ok := a.active[k]; ok {
		return w.Name
	}
	if ks := a.snipes.byMarket[k]; len(ks) > 0 {
		return a.snipes.rules[ks[0]].Name
	}
	return ""
}

func (a *app) runnerEvent(e marketEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.changed()
	r := &a.runner.summary
	now := e.received
	if now.IsZero() {
		now = time.Now()
	}
	entry := runnerEntry{At: now.UnixMilli(), Kind: "feed", Status: "info", Source: "WebSocket"}
	switch {
	case e.plan:
		entry.Kind, entry.Source = "scanner", "Scheduler"
		r.Markets, r.Pending = e.markets, e.markets
		if !e.reset {
			entry.Message = fmt.Sprintf("Refresh requested for %d markets.", e.markets)
		} else {
			r.LastHeartbeat, r.LastEvent = 0, 0
			switch {
			case e.markets == 0:
				r.Mode = "idle"
				entry.Message = "No active markets. Scanner idle."
			case e.markets > marketFeedLimit:
				r.Mode = "polling"
				entry.Message = fmt.Sprintf("Scheduled polling for %d markets. The live feed supports up to %d.", e.markets, marketFeedLimit)
			default:
				r.Mode = "connecting"
				entry.Message = fmt.Sprintf("Starting scheduled checks and live subscriptions for %d markets.", e.markets)
			}
		}
	case e.live || e.key.Item > 0:
		if r.Mode != "live" {
			a.logEntries(runnerEntry{At: entry.At, Kind: "feed", Status: "ok", Source: "WebSocket", Message: "Universalis connection confirmed by a server reply."})
		}
		r.Mode = "live"
		r.LastHeartbeat = max(r.LastHeartbeat, now.Unix())
		if e.key.Item == 0 {
			return
		} // Record the time but avoid flooding logs with routine pongs.
		r.LastEvent = now.Unix()
		entry.World, entry.Item, entry.Name = e.key.World, e.key.Item, a.marketName(e.key)
		entry.UploadMS = e.uploadedMS
		entry.Message = "Watched market update received. Checking the upload timestamp."
	default:
		r.Mode = "reconnecting"
		entry.Status, entry.Message, entry.HTTPStatus, entry.RetryMS = "error", e.reason+" Scheduled checks continue.", e.httpStatus, e.retryAfter.Milliseconds()
	}
	a.logEntries(entry)
}

func resultMessage(m Market, kind string) string {
	if kind == "undercut" {
		if len(m.Own) == 0 {
			return "No matching listings from your retainers."
		}
		if n := len(undercutNames(m)); n > 0 {
			if n == 1 {
				return fmt.Sprintf("1 retainer undercut. Best rival %d gil.", m.Lowest)
			}
			return fmt.Sprintf("%d retainers undercut. Best rival %d gil.", n, m.Lowest)
		}
		return "No undercuts found."
	}
	if m.PriceHit {
		return fmt.Sprintf("Target met. %d eligible units from %d gil.", m.Units, m.Offer)
	}
	if m.Lowest == 0 {
		return "No matching market listings."
	}
	return fmt.Sprintf("Target not met. Lowest price %d gil. %d eligible units.", m.Lowest, m.Units)
}

func (a *app) runnerBatch(b scanBatch) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.changed()
	r := &a.runner.summary
	r.Requests++
	r.LastCheck = b.at.Unix()
	r.Pending = 0
	for _, p := range b.queue {
		if !p.due.After(b.at) {
			r.Pending++
		}
	}
	r.BackoffUntil = 0
	if b.failed && b.resume.After(b.at) {
		r.BackoffUntil = b.resume.Unix()
	}
	failed := b.failed
	entries := []runnerEntry{}
	for _, k := range b.keys {
		p := b.queue[k]
		out := p.outcome
		base := runnerEntry{At: b.at.UnixMilli(), Status: out.status, World: k.World, Item: k.Item, Name: a.marketName(k),
			Message: out.message, Source: [...]string{"Standard", "Expanded", "World name"}[b.view],
			DurationMS: b.duration.Milliseconds(), HTTPStatus: b.httpStatus, UploadMS: out.uploadMS, Listings: out.listings, Batch: len(b.keys)}
		if out.status != "ok" {
			base.RetryMS = max(int64(0), p.due.Sub(b.at).Milliseconds())
		}
		add := func(kind string, m Market, rule Watch) {
			entry := base
			entry.Kind = kind
			if entry.Status == "ok" {
				switch {
				case a.storageError != "":
					entry.Status, entry.Message = "error", "Could not save this market check."
				case m.Error != "":
					entry.Status, entry.Message = "error", m.Error
				default:
					entry.Message = resultMessage(m, kind)
				}
			}
			if kind == "snipe" || kind == "price" {
				stackRule := "per stack"
				if rule.Combined {
					stackRule = "combined on this world"
				}
				entry.Message += fmt.Sprintf(" Target ≤ %d gil, minimum %d %s, %s.", rule.Target, rule.Minimum, stackRule, strings.ToUpper(rule.Quality))
			}
			if entry.Status == "error" {
				failed = true
			}
			if entry.Status == "ok" {
				r.LastSuccess = r.LastCheck
			}
			entries = append(entries, entry)
		}
		if w, ok := a.active[k]; ok {
			m := a.markets[k]
			if w.Undercut {
				add("undercut", m, w)
			}
			if w.Target > 0 {
				add("price", m, w)
			}
		}
		for _, sk := range a.snipes.byMarket[k] {
			m := a.snipeMarkets[sk]
			add("snipe", Market{Lowest: m.Lowest, Units: m.Units, PriceHit: m.PriceHit, Offer: m.Offer, Error: m.Error}, a.snipes.rules[sk])
		}
	}
	if failed {
		r.Failures++
	}
	a.logEntries(entries...)
}
