package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	itemService        = "https://v2.xivapi.com/api"
	marketableItemsURL = marketURL + "/marketable"
)

type ItemChoice struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type searchRow struct {
	ID     int `json:"row_id"`
	Fields struct {
		Name string `json:"Name"`
	} `json:"fields"`
}

type cachedChoices struct {
	items   []ItemChoice
	expires time.Time
}

type itemCatalog struct {
	client     *http.Client
	busy       chan struct{}
	marketable map[int]bool
	refreshAt  time.Time
	nextQuery  time.Time
	cache      map[string]cachedChoices
}

var (
	itemsCatalog  = newItemCatalog(http.DefaultTransport)
	errItemSearch = errors.New("Could not search XIVAPI. Please try again shortly.")
	errMarketable = errors.New("Could not load marketable items from Universalis. Please try again shortly.")
)

func newItemCatalog(transport http.RoundTripper) *itemCatalog {
	return &itemCatalog{
		client: &http.Client{
			Transport: transport, Timeout: 6 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		busy:  make(chan struct{}, 1),
		cache: make(map[string]cachedChoices),
	}
}

func searchItems(ctx context.Context, q string) ([]ItemChoice, error) {
	return itemsCatalog.search(ctx, q)
}

func (c *itemCatalog) search(ctx context.Context, q string) ([]ItemChoice, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []ItemChoice{}, nil
	}
	// A name must stay inside a single quoted XIVAPI string literal.
	if !utf8.ValidString(q) || !cleanName(q, 180) || strings.ContainsAny(q, `"\`) {
		return nil, errors.New("Enter an item name without double quotes or backslashes, or use the item ID.")
	}
	id := 0
	if strings.Trim(q, "0123456789") == "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 1 || n > 10_000_000 {
			return nil, errors.New("Enter a valid item ID.")
		}
		id, q = n, strconv.Itoa(n)
	}

	// Serialize lookups so overlapping requests for the same term reuse the
	// first result. A superseded search can cancel while waiting its turn.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	select {
	case c.busy <- struct{}{}:
		defer func() { <-c.busy }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := strings.ToLower(q)
	if cached, ok := c.cache[key]; ok && time.Now().Before(cached.expires) {
		return slices.Clone(cached.items), nil
	}
	if err := c.ensureMarketable(ctx); err != nil {
		return nil, err
	}
	if id != 0 && !c.marketable[id] {
		return []ItemChoice{}, nil
	}

	if wait := time.Until(c.nextQuery); wait > 0 {
		if wait > time.Second {
			return nil, errItemSearch
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	c.nextQuery = time.Now().Add(300 * time.Millisecond)
	var rows []searchRow
	var backoff time.Duration
	var ok bool
	if id != 0 {
		var row searchRow
		backoff, ok = c.readJSON(ctx, itemService+"/sheet/Item/"+q+"?fields=Name", &row)
		ok = ok && row.ID == id
		rows = []searchRow{row}
	} else {
		// Fetch some extra candidates before discarding unmarketable hits.
		params := url.Values{"sheets": {"Item"}, "fields": {"Name"}, "limit": {"100"}, "query": {`Name~"` + q + `"`}}
		var response struct {
			Results []searchRow `json:"results"`
		}
		query := strings.ReplaceAll(params.Encode(), "+", "%20")
		backoff, ok = c.readJSON(ctx, itemService+"/search?"+query, &response)
		rows = response.Results
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !ok || rows == nil {
		c.nextQuery = time.Now().Add(max(backoff, 2*time.Second))
		return nil, errItemSearch
	}
	out := []ItemChoice{}
	seen := make(map[int]bool)
	for _, row := range rows {
		if row.ID <= 0 {
			return nil, errItemSearch
		}
		if !c.marketable[row.ID] || seen[row.ID] {
			continue
		}
		name := strings.TrimSpace(row.Fields.Name)
		if !cleanName(name, 180) {
			return nil, errItemSearch
		}
		seen[row.ID] = true
		out = append(out, ItemChoice{ID: row.ID, Name: name})
		if len(out) == 20 {
			break
		}
	}
	if len(c.cache) >= 64 {
		clear(c.cache)
	}
	c.cache[key] = cachedChoices{items: slices.Clone(out), expires: time.Now().Add(10 * time.Minute)}
	return out, nil
}

// Keep the last good ID set if a refresh fails. Never offer unverified items
// on first launch when the marketability list cannot be loaded.
func (c *itemCatalog) ensureMarketable(ctx context.Context) error {
	if !time.Now().Before(c.refreshAt) {
		var ids []int
		backoff, ok := c.readJSON(ctx, marketableItemsURL, &ids)
		if err := ctx.Err(); err != nil {
			return err
		}
		next := make(map[int]bool, len(ids))
		if ok {
			for _, id := range ids {
				if id > 0 && id <= 10_000_000 {
					next[id] = true
				}
			}
		}
		if len(next) > 0 {
			c.marketable = next
			c.refreshAt = time.Now().Add(12 * time.Hour)
			clear(c.cache)
		} else {
			c.refreshAt = time.Now().Add(max(backoff, 30*time.Second))
		}
	}
	if len(c.marketable) == 0 {
		return errMarketable
	}
	return nil
}

func (c *itemCatalog) readJSON(ctx context.Context, endpoint string, target any) (time.Duration, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", marketAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		wait := marketRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if resp.StatusCode == http.StatusTooManyRequests {
			wait = max(wait, 15*time.Second)
		}
		return wait, false
	}
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	return 0, err == nil && len(b) <= limit && utf8.Valid(b) && json.Unmarshal(b, target) == nil
}
