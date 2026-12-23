package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type searchTransport func(*http.Request) (int, string)

func (f searchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := f(r)
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Retry-After": {"60"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestSearchItemsFiltersAndCaches(t *testing.T) {
	var fetches, searches int
	c := newItemCatalog(searchTransport(func(r *http.Request) (int, string) {
		if _, ok := r.Context().Deadline(); !ok || r.Method != "GET" || r.UserAgent() != marketAgent {
			t.Errorf("unexpected request %v", r)
		}
		if r.URL.String() == marketableItemsURL {
			fetches++
			return 200, "[5111,5112]"
		}
		searches++
		params := r.URL.Query()
		if r.URL.Host != "v2.xivapi.com" || r.URL.Path != "/api/search" ||
			params.Get("sheets") != "Item" || params.Get("fields") != "Name" ||
			params.Get("query") != `Name~"Iron Ore & Ore+"` || len(params) != 4 {
			t.Errorf("unexpected search %s", r.URL)
		}
		return 200, `{"results":[
			{"row_id":22,"fields":{"Name":"Not tradable"}},
			{"row_id":5111,"fields":{"Name":"Iron Ore"}},
			{"row_id":5111,"fields":{"Name":"Duplicate"}}
		]}`
	}))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			hits, err := c.search(t.Context(), " Iron Ore & Ore+ ")
			if err != nil || !slices.Equal(hits, []ItemChoice{{5111, "Iron Ore"}}) {
				t.Errorf("unexpected results %+v, %v", hits, err)
				return
			}
			hits[0].Name = "local change"
		})
	}
	wg.Wait()
	hits, err := c.search(t.Context(), "22")
	if err != nil || len(hits) != 0 || fetches != 1 || searches != 1 {
		t.Fatalf("unexpected market filtering or cache calls: %v %v (%d, %d)", hits, err, fetches, searches)
	}
}

func TestSearchItemID(t *testing.T) {
	for _, id := range []int{5111, 5112} {
		c := newItemCatalog(searchTransport(func(r *http.Request) (int, string) {
			if r.URL.String() == marketableItemsURL {
				return 200, "[5111,5112]"
			}
			if r.URL.String() != itemService+"/sheet/Item/5111?fields=Name" {
				t.Errorf("wrong path %s", r.URL)
			}
			return 200, fmt.Sprintf(`{"row_id":%d,"fields":{"Name":"Iron Ore"}}`, id)
		}))
		hits, err := c.search(t.Context(), "005111")
		if id == 5111 && (err != nil || !slices.Equal(hits, []ItemChoice{{5111, "Iron Ore"}})) {
			t.Errorf("ID lookup: %v %v", hits, err)
		}
		if id != 5111 && (err == nil || len(hits) > 0) {
			t.Errorf("accepted mismatched item %v", hits)
		}
	}
}

func TestSearchItemLimit(t *testing.T) {
	var ids, rows []string
	for i := 1; i <= 25; i++ {
		ids = append(ids, strconv.Itoa(i))
		rows = append(rows, fmt.Sprintf(`{"row_id":%d,"fields":{"Name":"Ore %d"}}`, i, i))
	}
	c := newItemCatalog(searchTransport(func(r *http.Request) (int, string) {
		if r.URL.String() == marketableItemsURL {
			return 200, "[" + strings.Join(ids, ",") + "]"
		}
		return 200, `{"results":[` + strings.Join(rows, ",") + `]}`
	}))
	hits, err := c.search(t.Context(), "Ore")
	if err != nil || len(hits) != 20 || hits[19].ID != 20 {
		t.Errorf("unexpected search limit %v %v", hits, err)
	}
}

func TestSearchInvalidInputAndCancellation(t *testing.T) {
	c := newItemCatalog(searchTransport(func(r *http.Request) (int, string) {
		t.Errorf("unexpected outgoing request %s", r.URL)
		return 500, ""
	}))
	for _, q := range []string{`Ore" +Name~"foo`, `foo\bar`, "a\nb", "000", "12345678901234567890123", strings.Repeat("x", 181)} {
		if _, err := c.search(t.Context(), q); err == nil {
			t.Errorf("accepted %q", q)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.search(ctx, "Iron Ore"); err != context.Canceled {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestSearchOutagesAndRateLimits(t *testing.T) {
	var calls int
	c := newItemCatalog(searchTransport(func(r *http.Request) (int, string) {
		calls++
		if r.URL.String() == marketableItemsURL {
			return 503, "private details"
		}
		return 429, "private details"
	}))
	for range 2 {
		if _, err := c.search(t.Context(), "Iron"); err != errMarketable {
			t.Fatalf("missing catalog: %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one attempt, got %d", calls)
	}
	c.marketable = map[int]bool{5111: true}
	c.refreshAt = time.Time{}
	for range 2 {
		if _, err := c.search(t.Context(), "5111"); err != errItemSearch {
			t.Fatalf("stale catalog fallback: %v", err)
		}
	}
	if calls != 3 || time.Until(c.nextQuery) < 55*time.Second {
		t.Errorf("Retry-After ignored: %d calls, next %v", calls, c.nextQuery)
	}
}
