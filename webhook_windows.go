package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const maxWebhooks = 20

var errWebhookMissing = errors.New("Select a saved Discord destination.")
var discordURL = regexp.MustCompile(`^https://discord\.com/api/(?:v[0-9]+/)?webhooks/([0-9]{10,25})/[A-Za-z0-9._-]{20,200}$`)

// Protect the entire URL with Windows DPAPI, scoped to this Windows user.
func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, errors.New("Windows could not access the saved webhook. Please enter it again.")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	result := unsafe.Slice(out.Data, out.Size)
	defer clear(result)
	return slices.Clone(result), nil
}

// Move the previous DPAPI blob intact. No plaintext or Discord calls are needed.
func (p *Preferences) migrateWebhook() bool {
	if len(p.ProtectedHook) == 0 {
		return false
	}
	if len(p.Webhooks) == 0 {
		p.LastWebhookID++
		p.Webhooks = []Webhook{{ID: p.LastWebhookID, Name: "My Discord", ProtectedHook: p.ProtectedHook,
			SendPrice: p.Settings.SendPrice, SendUndercut: p.Settings.SendUndercut}}
	}
	p.ProtectedHook = nil
	p.Settings.Webhook = false
	return true
}

func (p Preferences) webhookIndex(id int64) int {
	return slices.IndexFunc(p.Webhooks, func(h Webhook) bool { return h.ID == id })
}

func (p *Preferences) removeWebhook(id int64) error {
	i := p.webhookIndex(id)
	if i < 0 {
		return errWebhookMissing
	}
	p.Webhooks = slices.Delete(p.Webhooks, i, i+1)
	for i := range p.Watches {
		if p.Watches[i].WebhookID == id {
			p.Watches[i].WebhookID = 0
		}
	}
	return nil
}

// Compare Discord webhook IDs, even across API versions and token rotations.
// Keep the old links encrypted except for this check.
func (p Preferences) protectWebhook(id int64, raw string) ([]byte, error) {
	match := discordURL.FindStringSubmatch(raw)
	if match == nil {
		return nil, errors.New("Paste the full webhook link copied from Discord.")
	}
	endpoint := []byte(strings.TrimLeft(match[1], "0"))
	for _, h := range p.Webhooks {
		if h.ID == id {
			continue
		}
		plain, err := protect(h.ProtectedHook, false)
		if err != nil {
			return nil, errors.New("An existing Discord link could not be read. Remove the inaccessible destination first.")
		}
		saved := discordURL.FindSubmatch(plain)
		duplicate := saved != nil && bytes.Equal(bytes.TrimLeft(saved[1], "0"), endpoint)
		clear(plain)
		if duplicate {
			return nil, errors.New("That Discord webhook is already saved.")
		}
	}
	plain := []byte(raw)
	defer clear(plain)
	return protect(plain, true)
}

func (p *Preferences) saveWebhook(id int64, name string, price, undercut bool, raw string) error {
	name, raw = strings.TrimSpace(name), strings.TrimSpace(raw)
	if !cleanName(name, 60) || strings.Contains(name, "://") {
		return errors.New("Give this destination a name of 1 to 60 characters.")
	}
	for _, h := range p.Webhooks {
		if h.ID != id && strings.EqualFold(h.Name, name) {
			return errors.New("That Discord destination name is already in use.")
		}
	}
	var h Webhook
	i := p.webhookIndex(id)
	if id == 0 {
		if len(p.Webhooks) >= maxWebhooks || p.LastWebhookID >= 1<<53-1 {
			return errors.New("Use up to 20 Discord destinations.")
		}
		h.ID = p.LastWebhookID + 1
	} else {
		if id < 0 || i < 0 {
			return errWebhookMissing
		}
		h = p.Webhooks[i]
	}
	if id == 0 || raw != "" {
		encrypted, err := p.protectWebhook(id, raw)
		if err != nil {
			return err
		}
		h.ProtectedHook = encrypted
	}
	if h.SendPrice && !price {
		h.priceRevision++
	}
	if h.SendUndercut && !undercut {
		h.undercutRevision++
	}
	h.Name, h.SendPrice, h.SendUndercut = name, price, undercut
	if id == 0 {
		p.LastWebhookID = h.ID
		p.Webhooks = append(p.Webhooks, h)
	} else {
		p.Webhooks[i] = h
	}
	return nil
}

func (a *app) webhookState() []map[string]any {
	list := make([]map[string]any, 0, len(a.prefs.Webhooks))
	for _, h := range a.prefs.Webhooks {
		list = append(list, map[string]any{"id": h.ID, "name": h.Name, "sendPrice": h.SendPrice,
			"sendUndercut": h.SendUndercut, "error": a.hookErrors[h.ID]})
	}
	return list
}

var hookClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func sendDiscord(ctx context.Context, client *http.Client, secret []byte, alert Alert) (time.Duration, error) {
	plain, err := protect(secret, false)
	if err != nil {
		return 0, err
	}
	defer clear(plain)
	if !discordURL.Match(plain) {
		return 0, errors.New("Save a Discord webhook first.")
	}
	payload, _ := json.Marshal(map[string]any{
		"allowed_mentions": map[string]any{"parse": []string{}},
		"embeds":           []map[string]any{{"title": alert.Title, "description": alert.Body, "color": 15569293}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, string(plain)+"?wait=true", bytes.NewReader(payload))
	if err != nil {
		return 0, errors.New("Check the saved Discord link.")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("Could not reach Discord. Your dashboard is still active.")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 429:
		// Discord may supply a fractional retry_after in the response body.
		pause := marketRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		var limit struct {
			Seconds float64 `json:"retry_after"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&limit) == nil && limit.Seconds > 0 {
			pause = max(pause, time.Duration(limit.Seconds*float64(time.Second)))
		}
		return max(2*time.Second, pause), errors.New("Discord requested a pause. Try again later.")
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return 0, errors.New("Discord rejected this message. Check your webhook settings.")
	}
	return 0, nil
}

// Keep a stable route per active item. A queued alert holds its original
// route, so changing the channel and then changing it back cannot revive it.
type watchRoute struct {
	item      int
	webhookID int64 // zero means Global. An unassigned per-watch item has no route.
}

func (p *Preferences) planWatchRoutes() {
	next := make(map[int]*watchRoute, len(p.Watches))
	for _, w := range p.Watches {
		if w.Paused || (p.Settings.PerWatch && w.WebhookID == 0) {
			continue
		}
		route := watchRoute{item: w.Item}
		if p.Settings.PerWatch {
			route.webhookID = w.WebhookID
		}
		if old := p.watchRoutes[w.Item]; old != nil && *old == route {
			next[w.Item] = old
		} else {
			next[w.Item] = &route
		}
	}
	p.watchRoutes = next
}

type delivery struct {
	alert       Alert
	watch       *watchRoute
	id          int64
	destination []byte
	revision    uint64
}

// Revisions keep old queued messages suppressed even after a route is
// disabled and re-enabled. Like the queues, these counters are in memory only.
func (h Webhook) route(kind string) (uint64, bool) {
	switch kind {
	case "price":
		return h.priceRevision, h.SendPrice
	case "undercut":
		return h.undercutRevision, h.SendUndercut
	case "test":
		return 0, true
	}
	return 0, false
}

func (p Preferences) matches(id int64, secret []byte) bool {
	i := p.webhookIndex(id)
	return i >= 0 && bytes.Equal(secret, p.Webhooks[i].ProtectedHook)
}

func (p Preferences) currentDelivery(m delivery) bool {
	if m.watch != nil && p.watchRoutes[m.watch.item] != m.watch {
		return false
	}
	i := p.webhookIndex(m.id)
	if i < 0 || !bytes.Equal(m.destination, p.Webhooks[i].ProtectedHook) {
		return false
	}
	revision, enabled := p.Webhooks[i].route(m.alert.Kind)
	return enabled && revision == m.revision
}

// Called after committing preferences, with app.mu held.
func (a *app) refreshWebhooks(next Preferences) {
	for _, h := range a.prefs.Webhooks {
		if !next.matches(h.ID, h.ProtectedHook) {
			delete(a.hookErrors, h.ID)
			select {
			case a.hookWake <- struct{}{}:
			default:
			}
		}
	}
}

func (a *app) hookOverflow(id int64) {
	a.hookErrors[id] = "Discord queue full. Some notifications are only on the dashboard."
	a.changed()
}

func (a *app) enqueueWebhooks(alert Alert, item int) {
	var route *watchRoute
	if alert.SnipeID == 0 {
		route = a.prefs.watchRoutes[item]
		if route == nil {
			return
		}
	}
	for _, h := range a.prefs.Webhooks {
		if route != nil && route.webhookID != 0 && route.webhookID != h.ID {
			continue
		}
		if revision, ok := h.route(alert.Kind); ok {
			select {
			case a.deliver <- delivery{alert: alert, watch: route, id: h.ID, destination: h.ProtectedHook, revision: revision}:
			default:
				a.hookOverflow(h.ID)
			}
		}
	}
}

func (a *app) testWebhook(ctx context.Context, id int64) error {
	a.mu.Lock()
	i := a.prefs.webhookIndex(id)
	if i < 0 {
		a.mu.Unlock()
		return errWebhookMissing
	}
	m := delivery{id: id, destination: a.prefs.Webhooks[i].ProtectedHook,
		alert: Alert{Kind: "test", Title: "UwU Alerts · Test notification", Body: "This channel is connected to UwU Alerts."}}
	a.mu.Unlock()
	_, err := a.deliverOne(ctx, m)
	return err
}

func (a *app) deliverOne(ctx context.Context, m delivery) (time.Duration, error) {
	a.mu.Lock()
	if !a.prefs.currentDelivery(m) {
		a.mu.Unlock()
		if m.alert.Kind == "test" {
			return 0, errWebhookMissing
		}
		return 0, nil
	}
	a.mu.Unlock()
	delay, err := sendDiscord(ctx, hookClient, m.destination, m.alert)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prefs.currentDelivery(m) {
		issue := ""
		if err != nil {
			issue = err.Error()
		}
		if issue != a.hookErrors[m.id] {
			a.hookErrors[m.id] = issue
			a.changed()
		}
	}
	return delay, err
}

// Each destination has its own bounded queue and cooldown. Removing a
// destination or replacing its secret also cancels its in-flight requests.
func (a *app) notifications(ctx context.Context) {
	type worker struct {
		secret []byte
		queue  chan delivery
		cancel context.CancelFunc
	}
	workers := map[int64]worker{}
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		var m delivery
		select {
		case <-ctx.Done():
			return
		case <-a.hookWake:
		case m = <-a.deliver:
		}
		a.mu.Lock()
		for id, w := range workers {
			if !a.prefs.matches(id, w.secret) {
				w.cancel()
				delete(workers, id)
			}
		}
		if a.prefs.currentDelivery(m) {
			w, exists := workers[m.id]
			if !exists {
				child, cancel := context.WithCancel(ctx)
				w = worker{m.destination, make(chan delivery, 100), cancel}
				workers[m.id] = w
				wg.Go(func() { a.sendQueue(child, w.queue) })
			}
			select {
			case w.queue <- m:
			default:
				a.hookOverflow(m.id)
			}
		}
		a.mu.Unlock()
	}
}

func (a *app) sendQueue(ctx context.Context, queue <-chan delivery) {
	for {
		select {
		case <-ctx.Done():
			return
		case message := <-queue:
			// Drain stale entries without spending a cooldown on each one.
			a.mu.Lock()
			active := a.prefs.currentDelivery(message)
			a.mu.Unlock()
			if !active {
				continue
			}
			for tries := 0; tries < 2; tries++ {
				delay, _ := a.deliverOne(ctx, message)
				select {
				case <-ctx.Done():
					return
				case <-time.After(max(delay, time.Second)):
				}
				if delay == 0 {
					break
				}
			}
		}
	}
}
