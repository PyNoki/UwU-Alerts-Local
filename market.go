package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	marketURL       = "https://universalis.app/api/v2"
	marketAgent     = "FFXIV-Undercut-Alerts (+https://github.com/PyNoki/FFXIV-Undercut-Alerts)"
	marketBatchSize = 10
	marketFeedLimit = 200                    // leave large watchlists on batched polling
	marketSpacing   = 500 * time.Millisecond // one request at a time, at most two per second
	confirmAfter    = 2 * time.Minute        // age at which to cross-check another view
	confirmQuiet    = 3 * time.Minute        // avoid doubling every poll of an unchanged market
)

type marketItem struct {
	World    int   `json:"worldID"`
	Item     int   `json:"itemID"`
	Uploaded int64 `json:"lastUploadTime"`
	Count    *int  `json:"listingsCount"`
	Rows     []struct {
		Retainer string `json:"retainerName"`
		Price    int64  `json:"pricePerUnit"`
		Quantity int64  `json:"quantity"`
		HQ       *bool  `json:"hq"`
	} `json:"listings"`
}

// Missing rows are not evidence of an empty market. Preserve the last complete
// result if the server omits a field, truncates the list or returns a different item.
func (m marketItem) snapshot(key MarketKey) (Snapshot, bool) {
	if m.World != key.World || m.Item != key.Item || m.Uploaded <= 0 ||
		m.Count == nil || m.Rows == nil || *m.Count != len(m.Rows) {
		return Snapshot{}, false
	}
	s := Snapshot{Key: key, Uploaded: m.Uploaded / 1000, UploadedMS: m.Uploaded, Listings: make([]Listing, 0, len(m.Rows))}
	for _, r := range m.Rows {
		if r.Price <= 0 || r.Quantity <= 0 || r.HQ == nil || strings.TrimSpace(r.Retainer) == "" {
			return Snapshot{}, false
		}
		s.Listings = append(s.Listings, Listing{Retainer: r.Retainer, Price: r.Price, Quantity: r.Quantity, HQ: *r.HQ})
	}
	return s, true
}

// Keep errors independent of response bodies and transport details. They are
// displayed in a browser and may be included in user feedback.
type marketResult struct {
	data       map[MarketKey]Snapshot
	httpStatus int
	problem    string
	retryAfter time.Duration
	split      bool
}

func marketRetryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if deadline, err := http.ParseTime(value); err == nil && deadline.After(now) {
		return deadline.Sub(now)
	}
	return 0
}

// The same market can have different upload times across Universalis views.
// Each view requests complete listings from one world. All are stable URLs.
type marketView uint8

const (
	standardView marketView = iota
	expandedView
	namedWorldView
)

func fetchMarket(ctx context.Context, client *http.Client, base string, batch []MarketKey) marketResult {
	return fetchMarketView(ctx, client, base, batch, standardView)
}

func fetchMarketView(ctx context.Context, client *http.Client, base string, batch []MarketKey, view marketView) marketResult {
	const fields = "worldID,itemID,lastUploadTime,listingsCount,listings.retainerName,listings.pricePerUnit,listings.quantity,listings.hq"
	projection := fields
	if len(batch) > 1 {
		// The multi-item route nests each view under the items dictionary.
		projection = "worldID,items." + strings.ReplaceAll(fields, ",", ",items.")
	}
	ids := make([]string, len(batch))
	for i, k := range batch {
		ids[i] = strconv.Itoa(k.Item)
	}
	world := strconv.Itoa(batch[0].World)
	if name := worldNames[batch[0].World]; view == namedWorldView && name != "" {
		world = url.PathEscape(name)
	}
	endpoint := fmt.Sprintf("%s/%s/%s?entries=0&fields=%s", base, world, strings.Join(ids, ","), projection)
	if view != standardView {
		endpoint += "&listings=9999"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return marketResult{problem: "Could not prepare the market request."}
	}
	req.Header.Set("User-Agent", marketAgent)
	resp, err := client.Do(req)
	if err != nil {
		return marketResult{problem: "Cannot reach Universalis. Retrying automatically."}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		wait := marketRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if resp.StatusCode == http.StatusTooManyRequests {
			return marketResult{httpStatus: resp.StatusCode, problem: "Universalis requested a pause. Checks will resume automatically.", retryAfter: max(wait, 15*time.Second)}
		}
		return marketResult{httpStatus: resp.StatusCode, problem: "Universalis could not load this market. Retrying automatically.", retryAfter: wait, split: resp.StatusCode >= 400 && resp.StatusCode < 500}
	}
	var payload struct {
		marketItem
		Items map[string]marketItem `json:"items"`
	}
	const maxBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(raw) > maxBytes || json.Unmarshal(raw, &payload) != nil || payload.World != batch[0].World {
		return marketResult{httpStatus: resp.StatusCode, problem: "Incomplete market response. Retrying automatically.", split: true}
	}
	out := marketResult{httpStatus: resp.StatusCode, data: make(map[MarketKey]Snapshot, len(batch))}
	for i, key := range batch {
		item := payload.marketItem
		if len(batch) > 1 {
			item = payload.Items[ids[i]]
		}
		if s, ok := item.snapshot(key); ok {
			out.data[key] = s
		}
	}
	return out
}

type marketPoll struct {
	outcome                scanOutcome
	due, checked, verified time.Time
	floorMS, expectedMS    int64      // last accepted upload and newest outstanding feed hint
	primary, view          marketView // starting route for this cycle and next request
	best                   *Snapshot  // only retained between requests during verification
	conflict               bool
	verify                 bool
	solo                   bool // retry a missing item separately, preserving healthy batch members
}

// Alternate the two numeric-world views between routine checks, even on a
// quiet market. This avoids repeatedly hitting a single stale cache entry.
func (view marketView) alternate() marketView {
	if view == standardView {
		return expandedView
	}
	return standardView
}

type marketQueue map[MarketKey]*marketPoll

func (q marketQueue) replace(keys []MarketKey, now time.Time) bool {
	keep := make(map[MarketKey]bool)
	changed := false
	for _, k := range keys {
		if k.World <= 0 || k.Item <= 0 {
			continue
		}
		keep[k] = true
		if q[k] == nil {
			q[k] = &marketPoll{}
			changed = true
		} else if !q[k].checked.IsZero() {
			q[k].verify = true
		}
		q[k].due = now
	}
	for k := range q {
		if !keep[k] {
			delete(q, k)
			changed = true
		}
	}
	return changed
}

func (q marketQueue) notify(event marketEvent, now time.Time) {
	if p := q[event.key]; p != nil {
		if event.uploadedMS > 0 && event.uploadedMS <= max(p.floorMS, p.expectedMS) {
			return
		}
		p.expectedMS = max(p.expectedMS, event.uploadedMS)
		if event.uploadedMS <= 0 {
			p.verify = true
		}
		// Give the updated view time to reach REST and collapse bursts into one read.
		when := now.Add(750 * time.Millisecond)
		if floor := p.checked.Add(3 * time.Second); floor.After(when) {
			when = floor
		}
		if when.Before(p.due) {
			p.due = when
		}
	}
}

func (q marketQueue) batch(now time.Time) []MarketKey {
	var ready []MarketKey
	for k, p := range q {
		if !p.due.After(now) {
			ready = append(ready, k)
		}
	}
	if len(ready) == 0 {
		return nil
	}
	slices.SortFunc(ready, func(a, b MarketKey) int {
		return cmp.Or(q[a].due.Compare(q[b].due), cmp.Compare(a.World, b.World), cmp.Compare(a.Item, b.Item))
	})
	first := ready[0]
	batch := []MarketKey{first}
	if !q[first].solo {
		for _, k := range ready[1:] {
			if k.World == first.World && !q[k].solo && q[k].view == q[first].view {
				batch = append(batch, k)
			}
			if len(batch) == marketBatchSize {
				break
			}
		}
	}
	return batch
}

func marketInterval(live bool, age time.Duration) time.Duration {
	if age < 10*time.Minute {
		if live {
			return 30 * time.Second
		}
		return 15 * time.Second
	}
	if !live {
		return 45 * time.Second
	}
	return time.Minute
}

type marketScheduler struct {
	queue    marketQueue
	resume   time.Time
	failures int
	live     bool
	onData   func(Snapshot)
	onError  func([]MarketKey, string)
	onBatch  func(scanBatch)
	onEvent  func(marketEvent)
}

// Different responses can order equally priced listings differently. Count
// duplicates as separate stacks, including when a retainer repeats a price.
func sameMarketRows(a, b []Listing) bool {
	if len(a) != len(b) {
		return false
	}
	if slices.Equal(a, b) {
		return true
	}
	counts := make(map[Listing]int, len(a))
	for _, l := range a {
		counts[l]++
	}
	for _, l := range b {
		if counts[l] == 0 {
			return false
		}
		counts[l]--
	}
	return true
}

func (p *marketPoll) consider(snapshot Snapshot) {
	if snapshot.UploadedMS == 0 {
		snapshot.UploadedMS = snapshot.Uploaded * 1000
	}
	if snapshot.UploadedMS < p.floorMS {
		return
	}
	if p.best == nil || snapshot.UploadedMS > p.best.UploadedMS {
		p.best = &snapshot
		p.conflict = false
	} else if snapshot.UploadedMS == p.best.UploadedMS && !sameMarketRows(p.best.Listings, snapshot.Listings) {
		p.conflict = true
	}
}

func (p *marketPoll) resetCheck() {
	p.best = nil
	p.conflict = false
	p.verify = false
	p.expectedMS = 0
	p.view = p.primary
	p.solo = false
}

// A hold does not call onData, so an old first view cannot manufacture an
// alert or erase an existing undercut while its confirmation is outstanding.
func (s *marketScheduler) reconcile(k MarketKey, snapshot Snapshot, complete bool, now time.Time) {
	p := s.queue[k]
	p.outcome = scanOutcome{uploadMS: snapshot.UploadedMS, listings: len(snapshot.Listings)}
	p.checked = now
	if complete {
		p.consider(snapshot)
	}
	behind := !complete || p.best == nil || p.conflict || p.best.UploadedMS < p.expectedMS
	if behind {
		p.outcome.status = "retry"
		switch {
		case !complete:
			p.outcome.message = "Incomplete listings. Checking another market view."
		case p.best == nil:
			p.outcome.message = "Upload older than the last verified result."
		case p.conflict:
			p.outcome.message = "Conflicting listings for the same upload."
		default:
			p.outcome.message = "Listings lag behind the live update."
		}
		if p.view != namedWorldView {
			p.solo = !complete
			if p.view == p.primary {
				p.view = p.primary.alternate()
				p.due = now.Add(3 * time.Second)
			} else {
				p.view = namedWorldView
				p.due = now.Add(8 * time.Second)
			}
			return
		}
		// Upload notifications can also be sales-only. Bound the burst and
		// leave the last good state intact until a new reconciliation cycle.
		p.resetCheck()
		p.due = now.Add(30 * time.Second)
		p.outcome.status = "error"
		p.outcome.message = "Could not verify listings after retries. Keeping the last complete result."
		s.onError([]MarketKey{k}, "Waiting for consistent Universalis listings. Will check again.")
		return
	}
	best := *p.best
	age := now.Sub(time.UnixMilli(best.UploadedMS))
	aged := age >= confirmAfter && (p.floorMS != best.UploadedMS || now.Sub(p.verified) >= confirmQuiet)
	if p.view == p.primary && (aged || p.verify) {
		p.outcome.status, p.outcome.message = "info", "Cross-checking this upload against a second market view."
		p.view = p.primary.alternate()
		p.due = now.Add(marketSpacing)
		return
	}
	if p.view != p.primary {
		p.verified = now
	}
	p.floorMS = best.UploadedMS
	p.primary = p.primary.alternate()
	p.resetCheck()
	p.due = now.Add(marketInterval(s.live, age))
	p.outcome = scanOutcome{status: "ok", uploadMS: best.UploadedMS, listings: len(best.Listings)}
	s.onData(best)
}

func (s *marketScheduler) apply(batch []MarketKey, result marketResult, now time.Time) {
	if result.split && result.retryAfter == 0 && len(batch) == 1 {
		// An invalid single response cannot be split further. Try the next
		// valid route through the same limiter instead of starving other items.
		s.resume = now.Add(marketSpacing)
		s.reconcile(batch[0], Snapshot{}, false, now)
		return
	}
	if result.problem != "" {
		// Rate limits and outages affect the whole service. Hold even manual
		// refreshes until the pause expires and keep otherwise healthy batches.
		s.failures = min(s.failures+1, 6)
		delay := max(result.retryAfter, time.Second<<s.failures) + rand.N(time.Second)
		s.resume = now.Add(delay)
		for _, k := range batch {
			p := s.queue[k]
			p.outcome = scanOutcome{status: "error", message: result.problem}
			p.due = s.resume
			if result.split {
				p.solo = true
			}
		}
		s.onError(batch, result.problem)
		return
	}
	s.resume = now.Add(marketSpacing)
	s.failures = 0
	for _, k := range batch {
		snapshot, ok := result.data[k]
		s.reconcile(k, snapshot, ok, now)
	}
}

func (s *marketScheduler) observe(event marketEvent) {
	now := time.Now().UTC()
	s.onEvent(event)
	if event.key.Item != 0 {
		s.live = true
		s.queue.notify(event, now)
		return
	}
	if event.live == s.live {
		return
	}
	s.live = event.live
	if !s.live {
		for _, p := range s.queue {
			if sooner := now.Add(5 * time.Second); p.due.After(sooner) {
				p.due = sooner
			}
		}
	}
}

func (s *marketScheduler) step(ctx context.Context, client *http.Client, events <-chan marketEvent) {
	now := time.Now().UTC()
	if now.Before(s.resume) {
		return
	}
	batch := s.queue.batch(now)
	if len(batch) == 0 {
		return
	}
	view := s.queue[batch[0]].view
	started := time.Now()
	result := fetchMarketView(ctx, client, marketURL, batch, view)
	elapsed := time.Since(started)
	if ctx.Err() == nil {
		// Newer uploads can arrive while a slower snapshot is in flight.
		// Drain the hints already queued before deciding whether to notify.
		for range len(events) {
			s.observe(<-events)
		}
		done := time.Now().UTC()
		s.apply(batch, result, done)
		s.onBatch(scanBatch{keys: batch, queue: s.queue, at: done, duration: elapsed, view: view,
			httpStatus: result.httpStatus, failed: result.problem != "", resume: s.resume})
	}
}

// All callbacks run serially on this goroutine. WebSocket events are hints only.
// Even with a connected socket, periodically reconcile against full REST views.
func runMarkets(ctx context.Context, keys func() []MarketKey, refresh <-chan struct{}, onData func(Snapshot), onError func([]MarketKey, string), onEvent func(marketEvent), floors func() map[MarketKey]int64, onBatch func(scanBatch)) {
	client := &http.Client{Timeout: 12 * time.Second}
	q := marketQueue{}
	s := marketScheduler{queue: q, onData: onData, onError: onError, onEvent: onEvent, onBatch: onBatch}
	var events <-chan marketEvent
	var stop context.CancelFunc
	reload := func(first bool) {
		changed := q.replace(keys(), time.Now().UTC())
		onEvent(marketEvent{plan: true, reset: changed || first, markets: len(q)})
		if floors != nil {
			for k, stamp := range floors() {
				if p := q[k]; p != nil {
					p.floorMS = max(p.floorMS, stamp)
				}
			}
		}
		if !changed {
			return
		}
		if stop != nil {
			stop()
			stop = nil
		}
		events = nil
		s.live = false
		if len(q) > 0 && len(q) <= marketFeedLimit {
			subs := make([]MarketKey, 0, len(q))
			for k := range q {
				subs = append(subs, k)
			}
			var child context.Context
			child, stop = context.WithCancel(ctx)
			events = startMarketFeed(child, subs)
		}
	}
	reload(true)
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	// Use wall time so that sleeping PCs check overdue markets after waking.
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		s.step(ctx, client, events)
		select {
		case <-ctx.Done():
			return
		case _, ok := <-refresh:
			if !ok {
				refresh = nil
				continue
			}
			reload(false)
		case event := <-events:
			s.observe(event)
		case <-tick.C:
		}
	}
}
