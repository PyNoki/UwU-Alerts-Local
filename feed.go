package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const marketFeedURL = "wss://universalis.app/api/ws"

// Zero key represents a connection state change. A matching item update only
// schedules a complete listing check, never an alert based on summary prices.
type marketEvent struct {
	key         MarketKey
	live        bool
	uploadedMS  int64
	plan, reset bool
	markets     int
	received    time.Time
	reason      string
	retryAfter  time.Duration
	httpStatus  int
}

func startMarketFeed(ctx context.Context, keys []MarketKey) <-chan marketEvent {
	out := make(chan marketEvent, 128)
	go func() {
		// Rapid edits should open only the final watchlist's connection.
		delay := 500 * time.Millisecond
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			started := time.Now()
			failure := marketStream(ctx, marketFeedURL, keys, out)
			if ctx.Err() != nil {
				return
			}
			if time.Since(started) > time.Minute {
				delay = 0
			}
			delay = max(failure.retryAfter, min(2*time.Minute, max(3*time.Second, 2*delay))) + rand.N(time.Second)
			failure.retryAfter = delay
			select {
			case <-ctx.Done():
				return
			case out <- failure:
			}
		}
	}()
	return out
}

func marketStream(ctx context.Context, endpoint string, keys []MarketKey, out chan<- marketEvent) marketEvent {
	dialCtx, cancelDial := context.WithTimeout(ctx, 10*time.Second)
	conn, resp, err := websocket.Dial(dialCtx, endpoint, &websocket.DialOptions{
		HTTPHeader: http.Header{"User-Agent": []string{marketAgent}},
	})
	cancelDial()
	if err != nil {
		end := marketEvent{reason: "Could not connect to the Universalis WebSocket."}
		if resp != nil {
			end.httpStatus = resp.StatusCode
			end.retryAfter = marketRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		}
		return end
	}
	defer conn.CloseNow()
	conn.SetReadLimit(64 << 10)
	watching := make(map[MarketKey]bool, len(keys))
	subCtx, cancelSub := context.WithTimeout(ctx, 15*time.Second)
	for _, k := range keys {
		if watching[k] {
			continue
		}
		watching[k] = true
		payload, err := bson.Marshal(bson.D{
			{Key: "event", Value: "subscribe"},
			{Key: "channel", Value: fmt.Sprintf("item/update{world=%d,item=%d}", k.World, k.Item)},
		})
		if err != nil || conn.Write(subCtx, websocket.MessageBinary, payload) != nil {
			cancelSub()
			return marketEvent{reason: "Could not send market subscriptions."}
		}
	}
	cancelSub()
	// A write only means our OS accepted the subscription. Wait for an actual
	// pong or a matching event before reporting this connection as live.
	ctx, cancel := context.WithCancel(ctx)
	pingDone := make(chan struct{})
	defer func() { cancel(); <-pingDone }()
	pingFailed := make(chan struct{})
	go func() {
		defer close(pingDone)
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			pingCtx, done := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pingCtx)
			done()
			if err != nil {
				close(pingFailed)
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case out <- marketEvent{live: true, received: time.Now()}:
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			select {
			case <-pingFailed:
				return marketEvent{reason: "WebSocket heartbeat failed."}
			default:
				return marketEvent{reason: "Universalis WebSocket disconnected."}
			}
		}
		var msg struct {
			Event          string `bson:"event"`
			Item           int    `bson:"item"`
			World          int    `bson:"world"`
			LastUploadTime int64  `bson:"lastUploadTime"`
		}
		if kind != websocket.MessageBinary || bson.Unmarshal(data, &msg) != nil {
			return marketEvent{reason: "Could not decode a market feed message."}
		}
		if msg.Event == "subscribe/error" {
			return marketEvent{reason: "Universalis rejected a market subscription."}
		}
		key := MarketKey{World: msg.World, Item: msg.Item}
		if msg.Event == "item/update" && watching[key] {
			select {
			case out <- marketEvent{key: key, uploadedMS: msg.LastUploadTime, received: time.Now()}:
			case <-ctx.Done():
				return marketEvent{}
			default: // a full channel is safe: reconciliation still runs
			}
		}
	}
}
