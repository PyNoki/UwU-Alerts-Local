package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// This short-lived diagnostic uses one public world's item summaries to
// verify timestamp units even when a particular item's market is quiet.
func TestUniversalisTimestampLive(t *testing.T) {
	if os.Getenv("UWU_TEST_EVENTS") != "1" {
		t.Skip("requires UWU_TEST_EVENTS=1")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, marketFeedURL, &websocket.DialOptions{HTTPHeader: http.Header{"User-Agent": []string{marketAgent}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	request, err := bson.Marshal(bson.M{"event": "subscribe", "channel": "item/update{world=73}"})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, request); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Event      string `bson:"event"`
		World      int    `bson:"world"`
		UploadedMS int64  `bson:"lastUploadTime"`
	}
	if err := bson.Unmarshal(data, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Event != "item/update" || msg.World != 73 || msg.UploadedMS < 1_000_000_000_000 || msg.UploadedMS > 10_000_000_000_000 {
		t.Fatalf("Unexpected item/update summary: %v", msg)
	}
	t.Logf("Timestamp %d", msg.UploadedMS)
}

// Extra opt-in because a matching market update may not occur within the window.
func TestUniversalisLiveEvent(t *testing.T) {
	if os.Getenv("UWU_TEST_EVENTS") != "1" {
		t.Skip("requires UWU_TEST_EVENTS=1")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	var keys []MarketKey
	for _, world := range []int{40, 63, 73, 79, 91, 64} {
		for item := 2; item <= 19; item++ {
			keys = append(keys, MarketKey{World: world, Item: item})
		}
	}
	events := startMarketFeed(ctx, keys)
	for {
		select {
		case e := <-events:
			if e.live {
				continue
			}
			if !slices.Contains(keys, e.key) {
				t.Fatal("Lost connection or received unrelated market")
			}
			if e.uploadedMS < 1_000_000_000_000 || e.uploadedMS > 10_000_000_000_000 {
				t.Fatalf("Expected a millisecond timestamp on the feed, received %d", e.uploadedMS)
			}
			t.Logf("Confirmed filtered item/update for item %d on world %d, timestamp %d", e.key.Item, e.key.World, e.uploadedMS)
			return
		case <-ctx.Done():
			t.Skip("No matching item update during the test window")
		}
	}
}

func TestMarketFeed(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		kind, msg, err := conn.Read(ctx)
		var cmd struct{ Event, Channel string }
		if err != nil || kind != websocket.MessageBinary || bson.Unmarshal(msg, &cmd) != nil || cmd.Event != "subscribe" || cmd.Channel != "item/update{world=40,item=5111}" {
			t.Errorf("Unexpected subscription %+v, error %v", cmd, err)
			return
		}
		// Include two unrelated messages and a valid change before ending the session.
		for _, event := range []bson.M{
			{"event": "item/update", "world": 41, "item": 5111},
			{"event": "sales/add", "world": 40, "item": 5111},
			{"event": "item/update", "world": 40, "item": 5111, "lastUploadTime": int64(1740000000888)},
			{"event": "subscribe/error"},
		} {
			b, err := bson.Marshal(event)
			if err != nil {
				t.Error(err)
				return
			}
			if err = conn.Write(ctx, websocket.MessageBinary, b); err != nil {
				t.Error(err)
				return
			}
		}
		_, _, _ = conn.Read(ctx)
	}))
	defer server.Close()
	events := make(chan marketEvent, 10)
	key := MarketKey{World: 40, Item: 5111}
	end := marketStream(ctx, server.URL, []MarketKey{key}, events)
	close(events)
	count := 0
	for e := range events {
		if e.live {
			continue
		}
		if e.key != key || e.uploadedMS != 1740000000888 || e.received.IsZero() {
			t.Fatal("unrelated market update")
		}
		count++
	}
	if ctx.Err() != nil || count != 1 || end.reason != "Universalis rejected a market subscription." {
		t.Fatal(count, end)
	}
}

func TestMarketFeedThrottled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	events := make(chan marketEvent, 1)
	if end := marketStream(t.Context(), srv.URL, []MarketKey{{World: 40, Item: 5111}}, events); end.retryAfter != time.Minute || end.httpStatus != 429 || len(events) != 0 {
		t.Error("WebSocket should honor the retry period")
	}
}
