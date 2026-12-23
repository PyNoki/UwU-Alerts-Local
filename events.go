package main

import (
	"io"
	"net/http"
	"time"
)

// Call with app.mu held. Browsers read /api/state for the current snapshot.
// Never block market ingestion on a background tab or transmit credentials.
func (a *app) changed() {
	for ch := range a.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (a *app) events(w http.ResponseWriter, r *http.Request) {
	ctrl := http.NewResponseController(w)
	ch := make(chan struct{}, 1)
	a.mu.Lock()
	a.listeners[ch] = struct{}{}
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.listeners, ch); a.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	keepAlive := time.NewTicker(12 * time.Second)
	defer keepAlive.Stop()
	// Immediately re-sync after reconnecting, including after a laptop wakes.
	msg := "retry: 3000\ndata: state\n\n"
	for {
		if ctrl.SetWriteDeadline(time.Now().Add(20*time.Second)) != nil {
			return
		}
		if _, err := io.WriteString(w, msg); err != nil || ctrl.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			msg = ": keep-alive\n\n"
		case <-ch:
			msg = "data: state\n\n"
		}
	}
}
