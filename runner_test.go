package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestRunnerRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.sqlite")
	a := testLocalApp(t, path)
	a.logEntries(make([]runnerEntry, runnerLimit-1)...)
	a.logEntries(make([]runnerEntry, 4)...)
	a.db.Close()
	next := testLocalApp(t, path)
	next.runnerEvent(marketEvent{plan: true, reset: true, markets: 1})
	entries := next.runnerEntries()["entries"].([]runnerEntry)
	if len(entries) != runnerLimit || entries[0].ID != int64(runnerLimit+4) || entries[runnerLimit-1].ID != 5 {
		t.Fatal(len(entries), entries[0], entries[len(entries)-1])
	}
	if next.runner.summary.Requests != 0 || next.runner.summary.Error != "" {
		t.Fatal(next.runner.summary)
	}
	var count int
	if err := next.db.QueryRow("SELECT COUNT(*) FROM runner_logs").Scan(&count); err != nil || count != runnerLimit {
		t.Fatal(count, err)
	}
}

func TestRunnerSplitAndRecovery(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	submit(t, a, "retainers", map[string]any{"retainers": accounts[:1]}, 200)
	submit(t, a, "watches", map[string]any{"watches": []Watch{watchOre}}, 200)
	saveSnipes(t, a, oreSnipe(3, "world", worldNames[oreKey.World]))
	now := time.Now()
	keys := a.keys()
	if len(keys) != 1 {
		t.Fatal(keys)
	}
	s := marketScheduler{queue: marketQueue{}, onData: a.accept, onError: a.problem}
	s.queue.replace(keys, now)
	apply := func(r marketResult) {
		s.apply(keys, r, now)
		a.runnerBatch(scanBatch{keys: keys, queue: s.queue, at: now, duration: 61 * time.Millisecond, httpStatus: r.httpStatus, resume: s.resume, failed: r.problem != ""})
	}
	apply(marketResult{httpStatus: 429, retryAfter: time.Minute, problem: "Universalis requested a pause."})
	stats := a.runnerStatus(now)
	if stats.Failures != 1 || stats.Requests != 1 || stats.RecentErrors != 1 || stats.BackoffUntil < now.Add(time.Minute).Unix() {
		t.Fatal(stats)
	}
	now = s.resume
	snap := Snapshot{Key: oreKey, Uploaded: now.Unix(), UploadedMS: now.UnixMilli(), Listings: []Listing{{"Willow", 75, 100, false}, {"PrivateRetainer", 48, 1000, false}}}
	apply(marketResult{httpStatus: 200, data: map[MarketKey]Snapshot{oreKey: snap}})
	stats = a.runnerStatus(now)
	if stats.Requests != 2 || stats.Failures != 1 || stats.RecentErrors != 0 || stats.LastSuccess != now.Unix() {
		t.Fatal(stats)
	}
	const host = "127.0.0.1:17458"
	req := httptest.NewRequest("GET", "http://"+host+"/api/runner", nil)
	rec := httptest.NewRecorder()
	a.handler(host).ServeHTTP(rec, req)
	var response struct {
		Entries  []runnerEntry
		Revision int64
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != 200 || response.Revision != 6 {
		t.Fatal(rec.Code, err, response)
	}
	for _, forbidden := range []string{"Willow", "PrivateRetainer", "webhook", "discord.com"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Fatal("private data in export")
		}
	}
	kinds := map[string]int{}
	for _, e := range response.Entries {
		kinds[e.Kind]++
		if e.World != oreKey.World || e.Name != watchOre.Name || e.Item != oreKey.Item || e.DurationMS != 61 || e.Batch != 1 {
			t.Fatal(e)
		}
		if e.ID <= 3 && (e.HTTPStatus != 429 || e.Status != "error" || e.RetryMS < 60000) {
			t.Fatal(e)
		}
		if e.ID > 3 && (e.HTTPStatus != 200 || e.Status != "ok" || e.UploadMS != snap.UploadedMS || e.Listings != 2) {
			t.Fatal(e)
		}
	}
	for _, k := range []string{"undercut", "price", "snipe"} {
		if kinds[k] != 2 {
			t.Fatal(kinds)
		}
	}
}

func TestRunnerHeartbeatAndFallback(t *testing.T) {
	a := testLocalApp(t, ":memory:")
	a.runnerEvent(marketEvent{plan: true, reset: true, markets: 1})
	if a.runner.summary.Mode != "connecting" || a.state()["feed"] != false {
		t.Fatal("false positive before a reply")
	}
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	out := make(chan marketEvent, 3)
	done := make(chan marketEvent, 1)
	go func() { done <- marketStream(ctx, server.URL, []MarketKey{oreKey}, out) }()
	var e marketEvent
	select {
	case e = <-out:
	case <-ctx.Done():
		t.Fatal("no pong")
	}
	a.runnerEvent(e)
	stop()
	<-done
	if !e.live || a.state()["feed"] != true || a.runner.summary.LastHeartbeat == 0 || a.runner.summary.LastEvent != 0 {
		t.Fatal(a.runner.summary)
	}
	if a.runnerStatus(e.received.Add(time.Minute)).Mode != "reconnecting" {
		t.Fatal("stale socket reported live")
	}
	a.runnerEvent(marketEvent{key: oreKey, received: time.Now(), uploadedMS: time.Now().UnixMilli()})
	if a.runner.summary.LastEvent == 0 {
		t.Fatal("event not recorded")
	}
	a.runnerEvent(marketEvent{reason: "Disconnected.", retryAfter: 8 * time.Second})
	if a.state()["feed"] != false || a.runner.summary.Mode != "reconnecting" {
		t.Fatal(a.runner.summary)
	}
	a.runnerEvent(marketEvent{plan: true, reset: true, markets: marketFeedLimit + 1})
	if a.runner.summary.Mode != "polling" {
		t.Fatal(a.runner.summary)
	}
	a.runnerEvent(marketEvent{plan: true, reset: true})
	if a.runner.summary.Mode != "idle" {
		t.Fatal(a.runner.summary)
	}
}
