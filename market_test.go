package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const sampleMarket = `{"worldID":40,"itemID":5111,"lastUploadTime":1740000000888,"listingsCount":1,"listings":[{"retainerName":"Sample","pricePerUnit":30,"quantity":5,"hq":false}]}`
const emptyMarket = `{"worldID":40,"itemID":5112,"lastUploadTime":1740000000888,"listingsCount":0,"listings":[]}`

func TestMarketFetch(t *testing.T) {
	first, second := MarketKey{World: 40, Item: 5111}, MarketKey{World: 40, Item: 5112}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("entries") != "0" || r.Header.Get("User-Agent") != marketAgent {
			t.Error("Unexpected request parameters")
		}
		fields := r.URL.Query().Get("fields")
		switch r.URL.Path {
		case "/40/5111":
			if !strings.Contains(fields, ",listings.retainerName") || strings.Contains(fields, "items.") {
				t.Error(fields)
			}
			fmt.Fprint(w, sampleMarket)
		case "/40/5111,5112":
			if !strings.Contains(fields, ",items.listings.retainerName") || !strings.Contains(fields, ",items.listingsCount") {
				t.Error(fields)
			}
			fmt.Fprintf(w, `{"worldID":40,"items":{"5111":%s,"5112":%s}}`, sampleMarket, emptyMarket)
		default:
			t.Error("Unexpected request path", r.URL.Path)
		}
	}))
	defer srv.Close()
	for _, batch := range [][]MarketKey{{first}, {first, second}} {
		got := fetchMarket(t.Context(), srv.Client(), srv.URL, batch)
		m := got.data[first]
		if got.problem != "" || len(got.data) != len(batch) || m.Uploaded != 1740000000 || m.UploadedMS != 1740000000888 || m.Key != first || len(m.Listings) != 1 || m.Listings[0].Price != 30 || m.Listings[0].Retainer != "Sample" || m.Listings[0].Quantity != 5 || m.Listings[0].HQ {
			t.Fatalf("Unexpected snapshot %+v", got)
		}
		if len(batch) == 2 && (got.data[second].Key != second || len(got.data[second].Listings) != 0) {
			t.Error("Missing empty market")
		}
	}
}

func TestMarketInvalidSnapshots(t *testing.T) {
	first, second := MarketKey{World: 40, Item: 5111}, MarketKey{World: 40, Item: 5112}
	for _, bad := range []string{
		strings.Replace(sampleMarket, `"listingsCount":1`, `"listingsCount":2`, 1),
		strings.Replace(sampleMarket, `"hq":false`, `"hq":null`, 1),
		strings.Replace(sampleMarket, `"quantity":5`, `"quantity":0`, 1),
		strings.Replace(sampleMarket, "5111", "5113", 1),
		strings.Replace(sampleMarket, "40", "41", 1),
		strings.Replace(sampleMarket, "Sample", "", 1),
		"null",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"worldID":40,"items":{"5111":%s,"5112":%s}}`, bad, emptyMarket)
		}))
		got := fetchMarket(t.Context(), srv.Client(), srv.URL, []MarketKey{first, second})
		srv.Close()
		if len(got.data) != 1 || got.data[second].Key != second {
			t.Errorf("Bad market must not hide healthy batch members: %+v", got)
		}
	}
}

func TestMarketBackoff(t *testing.T) {
	now := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	if got := marketRetryAfter(now.Add(time.Minute).Format(http.TimeFormat), now); got != time.Minute {
		t.Errorf("Date delay %s", got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		http.Error(w, "Do not display", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	r := fetchMarket(t.Context(), srv.Client(), srv.URL, []MarketKey{{World: 40, Item: 5111}})
	if r.problem == "" || strings.Contains(r.problem, "Do not display") || r.retryAfter != 90*time.Second || len(r.data) != 0 {
		t.Errorf("Unexpected rate limit result %+v", r)
	}
}

func TestMarketQueue(t *testing.T) {
	now := time.Now()
	a, b, c := MarketKey{World: 1, Item: 3}, MarketKey{World: 1, Item: 4}, MarketKey{World: 2, Item: 3}
	q := marketQueue{}
	if !q.replace([]MarketKey{c, b, a, a, {}}, now) || len(q) != 3 || !slices.Equal(q.batch(now), []MarketKey{a, b}) {
		t.Fatal("Expected one batch for both items on world 1")
	}
	if q.replace([]MarketKey{a, b, c}, now) {
		t.Fatal("Same markets should not reconnect the feed")
	}
	if !q.replace([]MarketKey{a, c}, now) || q[b] != nil {
		t.Fatal("Deleted item still monitored")
	}
	q[a].due = now.Add(time.Minute)
	q[c].due = now.Add(time.Minute)
	q[a].checked = now
	q.notify(marketEvent{key: b}, now)
	q.notify(marketEvent{key: a}, now)
	q.notify(marketEvent{key: a}, now.Add(2*time.Second))
	if len(q.batch(now.Add(time.Second))) != 0 || !slices.Equal(q.batch(now.Add(3*time.Second)), []MarketKey{a}) {
		t.Fatal("Event burst failed to coalesce")
	}
	if marketInterval(false, time.Minute) >= marketInterval(false, time.Hour) || marketInterval(false, time.Minute) >= marketInterval(true, time.Minute) || marketInterval(true, time.Hour) > time.Minute {
		t.Fatal("Busy markets should poll fastest in fallback mode")
	}
	keys := make([]MarketKey, 27)
	for i := range keys {
		keys[i] = MarketKey{World: 40, Item: i + 1}
	}
	q.replace(keys, now)
	if len(q.batch(now)) != marketBatchSize {
		t.Fatal("Batch size was not bounded")
	}
}

func TestMarketSchedulerRecovery(t *testing.T) {
	now := time.Now()
	a, b := MarketKey{World: 1, Item: 10}, MarketKey{World: 1, Item: 11}
	batch := []MarketKey{a, b}
	var accepted, failed []MarketKey
	s := marketScheduler{
		queue:   marketQueue{},
		onData:  func(snapshot Snapshot) { accepted = append(accepted, snapshot.Key) },
		onError: func(keys []MarketKey, _ string) { failed = append(failed, keys...) },
	}
	s.queue.replace(batch, now)
	s.apply(batch, marketResult{problem: "Rate limited", retryAfter: time.Minute}, now)
	s.queue.replace(batch, now)
	if s.resume.Before(now.Add(time.Minute)) || s.queue[a].solo || s.queue[b].solo || !slices.Equal(failed, batch) {
		t.Fatal("Failed to pause intact batch")
	}

	now = s.resume
	s.queue[a].floorMS = now.Unix() * 1000
	s.apply(batch, marketResult{data: map[MarketKey]Snapshot{
		a: {Key: a, Uploaded: now.Unix() - 60},
		b: {Key: b, Uploaded: now.Unix()},
	}}, now)
	if !slices.Equal(accepted, []MarketKey{b}) || s.queue[a].view != expandedView || s.failures != 0 || !slices.Equal(s.queue.batch(now.Add(3*time.Second)), []MarketKey{a}) {
		t.Fatal("Stale snapshot must be retried separately")
	}

	now = now.Add(3 * time.Second)
	s.apply([]MarketKey{a}, marketResult{data: map[MarketKey]Snapshot{a: {Key: a, Uploaded: now.Unix()}}}, now)
	if !slices.Equal(accepted, []MarketKey{b, a}) || s.queue[a].solo {
		t.Fatal("Recovered market must rejoin the batch")
	}
	s.queue.notify(marketEvent{key: a, uploadedMS: now.UnixMilli() + 1}, now)
	cached := marketResult{data: map[MarketKey]Snapshot{a: {Key: a, Uploaded: now.Unix()}}}
	s.apply([]MarketKey{a}, cached, now)
	if s.queue[a].due.Sub(now) != 3*time.Second {
		t.Fatal("Lagging REST view should be retried")
	}
	s.apply([]MarketKey{a}, cached, now.Add(3*time.Second))
	if s.queue[a].view != namedWorldView || len(accepted) != 2 {
		t.Fatal("A newer feed hint must survive a second lagging response")
	}
	s.apply([]MarketKey{a}, cached, now.Add(11*time.Second))
	if len(accepted) != 2 || s.queue[a].due.Sub(now) < 30*time.Second || s.queue[a].view != s.queue[a].primary || len(failed) != 3 {
		t.Fatal("A single feed hint must not cause an endless retry burst or publish stale data")
	}
}

func TestMarketAgedFirstReadAndUndercut(t *testing.T) {
	now := time.Now()
	k := MarketKey{World: 73, Item: 2}
	keys := []MarketKey{k}
	owner := []Retainer{{World: k.World, Name: "Example"}}
	w := Watch{Item: k.Item, Name: "Fire Shard", Undercut: true, Quality: "any", Minimum: 1}
	var accepted []Market
	var alerts []Alert
	var prev Market
	s := marketScheduler{queue: marketQueue{}, live: true, onData: func(snapshot Snapshot) {
		m := evaluate(snapshot, w, owner, now)
		alerts = append(alerts, changes(prev, m, w)...)
		prev = m
		accepted = append(accepted, m)
	}, onError: func(_ []MarketKey, msg string) { t.Fatal(msg) }}
	s.queue.replace(keys, now)
	old := Snapshot{Key: k, Uploaded: now.Add(-3 * time.Hour).Unix(), Listings: []Listing{{Retainer: "Outside", Price: 74, Quantity: 50}}}
	fresh := Snapshot{Key: k, Uploaded: now.Add(-15 * time.Minute).Unix(), Listings: []Listing{{Retainer: "Outside", Price: 73, Quantity: 50}, {Retainer: "Example", Price: 75, Quantity: 100}}}
	apply := func(data Snapshot) {
		s.apply(keys, marketResult{data: map[MarketKey]Snapshot{k: data}}, now)
		now = s.queue[k].due
	}
	apply(old)
	if len(accepted) != 0 || s.queue[k].view != expandedView {
		t.Fatal("published unverified first view")
	}
	apply(fresh)
	if len(alerts) != 1 || len(prev.Own) != 1 || !prev.Own[0].Undercut || prev.Own[0].Quantity != 100 || prev.Own[0].Competitor != 73 {
		t.Fatal("missing expected undercut")
	}
	apply(old)
	apply(fresh)
	if len(alerts) != 1 || len(accepted) != 2 {
		t.Fatal("old response cleared current state or caused repeat alert")
	}
	apply(fresh)
	if s.queue[k].view != s.queue[k].primary || len(accepted) != 3 {
		t.Fatal("unnecessary extra check on an unchanged quiet market")
	}
	s.queue.replace(keys, now)
	apply(fresh)
	if s.queue[k].view == s.queue[k].primary {
		t.Fatal("manual refresh skipped verification")
	}
	competitive := Snapshot{Key: k, Uploaded: now.Unix(), Listings: []Listing{{Retainer: "Example", Price: 75, Quantity: 100}, {Retainer: "Outside", Price: 76, Quantity: 1}}}
	apply(competitive)
	if prev.Own[0].Undercut || len(alerts) != 1 {
		t.Fatal("did not clear the old undercut")
	}
	now = now.Add(10 * time.Minute)
	apply(competitive)
	if s.queue[k].view != expandedView {
		t.Fatal("periodic cross-check missing")
	}
}

func TestMarketFalseAlertAndConflict(t *testing.T) {
	k := MarketKey{World: 73, Item: 2}
	now := time.Now()
	var data []Snapshot
	var errors int
	s := marketScheduler{queue: marketQueue{k: {}}, onData: func(m Snapshot) { data = append(data, m) }, onError: func(_ []MarketKey, _ string) { errors++ }}
	old := Snapshot{Key: k, Uploaded: now.Add(-time.Hour).Unix(), Listings: []Listing{{"Example", 75, 100, false}, {"Outside", 73, 1, false}}}
	current := Snapshot{Key: k, Uploaded: now.Unix(), Listings: []Listing{{"Example", 75, 100, false}, {"Outside", 76, 1, false}}}
	s.reconcile(k, old, true, now)
	s.apply([]MarketKey{k}, marketResult{problem: "Rate limited", retryAfter: time.Minute}, now)
	if len(data) != 0 || s.resume.Before(now.Add(time.Minute)) || s.queue[k].view != expandedView {
		t.Fatal("stale primary published during backoff")
	}
	s.reconcile(k, current, true, s.resume)
	if len(data) != 1 || data[0].Listings[1].Price != 76 {
		t.Fatal("older undercut should never be delivered")
	}
	s.queue[k].verify = true
	conflict := current
	conflict.Listings = old.Listings
	s.reconcile(k, current, true, now)
	s.reconcile(k, conflict, true, now)
	s.reconcile(k, conflict, true, now)
	if errors != 2 || len(data) != 1 {
		t.Fatal("same-time contradictory listings replaced last good view")
	}
	if !sameMarketRows(old.Listings, []Listing{old.Listings[1], old.Listings[0]}) || sameMarketRows(old.Listings, []Listing{old.Listings[1], old.Listings[1]}) {
		t.Fatal("listing comparison must preserve duplicates and tolerate reordered responses")
	}
}

func TestMarketMillisecondFloorAndFeedRecovery(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	k := MarketKey{World: 73, Item: 2}
	floor := now.UnixMilli() + 120
	var data []Snapshot
	s := marketScheduler{queue: marketQueue{k: {floorMS: floor}}, onData: func(m Snapshot) { data = append(data, m) }, onError: func(_ []MarketKey, msg string) { t.Fatal(msg) }}
	first := Snapshot{Key: k, Uploaded: now.Unix(), UploadedMS: floor - 1}
	newer := Snapshot{Key: k, Uploaded: now.Unix(), UploadedMS: floor + 1}
	s.reconcile(k, first, true, now)
	if len(data) != 0 {
		t.Fatal("regressed behind stored floor on startup")
	}
	s.reconcile(k, newer, true, now)
	s.queue.notify(marketEvent{key: k, uploadedMS: floor + 2}, now)
	s.reconcile(k, newer, true, now)
	s.reconcile(k, newer, true, now)
	newer.UploadedMS = floor + 2
	s.reconcile(k, newer, true, now)
	if len(data) != 2 || data[1].UploadedMS != floor+2 {
		t.Fatal("missed newer upload in the same second")
	}
}

func TestMarketUnstampedHint(t *testing.T) {
	k := MarketKey{World: 73, Item: 2}
	now := time.Now()
	var count int
	s := marketScheduler{queue: marketQueue{k: {}}, onData: func(m Snapshot) { count++ }, onError: func(_ []MarketKey, msg string) { t.Fatal(msg) }}
	snapshot := Snapshot{Key: k, Uploaded: now.Unix(), UploadedMS: now.UnixMilli()}
	s.reconcile(k, snapshot, true, now)
	if s.queue[k].view != expandedView || count != 1 {
		t.Fatal("next routine poll must rotate to another view")
	}
	s.queue.notify(marketEvent{key: k}, now)
	s.reconcile(k, snapshot, true, now)
	if s.queue[k].view != standardView || count != 1 {
		t.Fatal("untimed feed hint did not force a second view")
	}
	s.reconcile(k, snapshot, true, now)
	if count != 2 || s.queue[k].verify {
		t.Fatal("verification did not complete")
	}
}

func TestMarketAlternateLive(t *testing.T) {
	if os.Getenv("UWU_TEST_LIVE") != "1" {
		t.Skip("requires UWU_TEST_LIVE=1")
	}
	keys := []MarketKey{{World: 73, Item: 2}, {World: 73, Item: 3}}
	client := &http.Client{Timeout: 12 * time.Second}
	for _, view := range []marketView{standardView, expandedView, namedWorldView} {
		for _, batch := range [][]MarketKey{keys[:1], keys} {
			got := fetchMarketView(t.Context(), client, marketURL, batch, view)
			if got.problem != "" || len(got.data) != len(batch) {
				t.Fatalf("View %d, %d of %d complete. %s", view, len(got.data), len(batch), got.problem)
			}
			t.Logf("View %d, %d complete, first upload %v", view, len(got.data), time.UnixMilli(got.data[keys[0]].UploadedMS))
			time.Sleep(marketSpacing)
		}
	}
}

// Explicit opt-in keeps CI and the normal test suite fully offline.
func TestUniversalisLive(t *testing.T) {
	if os.Getenv("UWU_TEST_LIVE") != "1" {
		t.Skip("requires UWU_TEST_LIVE=1")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	keys := []MarketKey{{World: 40, Item: 5111}, {World: 40, Item: 5112}}
	client := &http.Client{Timeout: 12 * time.Second}
	for _, batch := range [][]MarketKey{keys[:1], keys} {
		got := fetchMarket(ctx, client, marketURL, batch)
		if got.problem != "" || len(got.data) != len(batch) {
			t.Fatalf("Expected %d results, got %d. %s", len(batch), len(got.data), got.problem)
		}
		t.Logf("Received %d complete market views", len(batch))
		time.Sleep(marketSpacing)
	}
	events := startMarketFeed(ctx, keys)
	select {
	case e := <-events:
		if !e.live && e.key.Item == 0 {
			t.Fatal("Market feed did not connect")
		}
		t.Log("Confirmed WebSocket reply after sending filtered subscriptions")
	case <-ctx.Done():
		t.Fatal("Market feed timed out")
	}
}
