package main

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const version = "0.1.0-dev.10"

//go:embed worlds.json
var worldData []byte
var worlds []World
var worldNames = map[int]string{}

func init() {
	if err := json.Unmarshal(worldData, &worlds); err != nil {
		panic(err)
	}
	for _, world := range worlds {
		worldNames[world.ID] = world.Name
	}
}

type MarketKey struct{ World, Item int }
type Listing struct {
	Retainer string `json:"retainer"`
	Price    int64  `json:"price"`
	Quantity int64  `json:"quantity"`
	HQ       bool   `json:"hq"`
}
type Snapshot struct {
	Key        MarketKey
	Uploaded   int64
	UploadedMS int64
	Listings   []Listing
}

type World struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	DC     string `json:"dc"`
	Region string `json:"region"`
}
type Retainer struct {
	World int    `json:"world"`
	Name  string `json:"name"`
}
type Watch struct {
	Item      int    `json:"item"`
	Name      string `json:"name"`
	Quality   string `json:"quality"`
	Target    int64  `json:"target"`
	Minimum   int64  `json:"minimum"`
	Combined  bool   `json:"combined"`
	Paused    bool   `json:"paused"`
	Undercut  bool   `json:"undercut"`
	WebhookID int64  `json:"webhookId,omitempty"`
}
type Settings struct {
	AutoCheck bool `json:"autoCheck"`
	PerWatch  bool `json:"perWatch"`
	// The single-destination settings below are read only during migration.
	Webhook      bool `json:"webhook"`
	SendPrice    bool `json:"sendPrice"`
	SendUndercut bool `json:"sendUndercut"`
}

// Webhook is the private SQLite record. Only webhookState may go to the browser.
type Webhook struct {
	ID                              int64  `json:"id"`
	Name                            string `json:"name"`
	SendPrice                       bool   `json:"sendPrice"`
	SendUndercut                    bool   `json:"sendUndercut"`
	ProtectedHook                   []byte `json:"protectedHook"`
	priceRevision, undercutRevision uint64
}
type Preferences struct {
	Retainers     []Retainer           `json:"retainers"`
	Watches       []Watch              `json:"watches"`
	Snipes        []Snipe              `json:"snipes"`
	Settings      Settings             `json:"settings"`
	Notifications NotificationSettings `json:"notifications"`
	Webhooks      []Webhook            `json:"webhooks"`
	LastWebhookID int64                `json:"lastWebhookID,omitempty"`
	ProtectedHook []byte               `json:"protectedHook,omitempty"`
	watchRoutes   map[int]*watchRoute
}
type OwnListing struct {
	Name           string `json:"name"`
	Price          int64  `json:"price"`
	Quantity       int64  `json:"quantity"`
	HQ             bool   `json:"hq"`
	Undercut       bool   `json:"undercut"`
	Competitor     int64  `json:"competitor"`
	AheadCount     int    `json:"aheadCount"`
	AheadRetainers int    `json:"aheadRetainers"`
	AheadUnits     int64  `json:"aheadUnits"`
}
type Market struct {
	Item       int          `json:"item"`
	World      int          `json:"world"`
	Checked    int64        `json:"checked"`
	Uploaded   int64        `json:"uploaded"`
	UploadedMS int64        `json:"uploadedMS,omitempty"`
	Error      string       `json:"error"`
	Lowest     int64        `json:"lowest"`
	Offer      int64        `json:"offer"`
	Units      int64        `json:"units"`
	PriceHit   bool         `json:"priceHit"`
	Own        []OwnListing `json:"own"`
	Ahead      []Listing    `json:"ahead"`
}
type Alert struct {
	ID      int64  `json:"id"`
	SnipeID int64  `json:"snipeId,omitempty"`
	At      int64  `json:"at"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Read    bool   `json:"read"`
}
type Notice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Date  string `json:"date"`
	URL   string `json:"url"`
}
type News struct {
	Latest  string   `json:"latest"`
	URL     string   `json:"url"`
	Notices []Notice `json:"notices"`
	Checked int64    `json:"checked"`
	Error   string   `json:"error"`
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
func cleanName(s string, max int) bool {
	return s != "" && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) == -1
}
func (p Preferences) validate() error {
	if len(p.Retainers) > 40 || len(p.Watches) > 100 {
		return errors.New("Use up to 40 retainers and 100 watched items.")
	}
	seen := make(map[Retainer]bool)
	for i, r := range p.Retainers {
		p.Retainers[i].Name = strings.TrimSpace(r.Name)
		if worldNames[r.World] == "" || !cleanName(p.Retainers[i].Name, 40) {
			return errors.New("Select a world and enter a valid retainer name.")
		}
		r.Name = normalize(r.Name)
		if seen[r] {
			return errors.New("That retainer is already on this world.")
		}
		seen[r] = true
	}
	ids := make(map[int]bool)
	for i, w := range p.Watches {
		p.Watches[i].Name = strings.TrimSpace(w.Name)
		if ids[w.Item] {
			return errors.New("This item is already on the watchlist. Edit its existing watch.")
		}
		ids[w.Item] = true
		if w.WebhookID != 0 && p.webhookIndex(w.WebhookID) < 0 {
			return errors.New("That Discord webhook is unavailable. Select a saved webhook or leave it blank.")
		}
		if w.Item <= 0 || w.Item > 10000000 || !cleanName(p.Watches[i].Name, 180) {
			return errors.New("Choose an item from search results.")
		}
		if w.Quality != "any" && w.Quality != "hq" && w.Quality != "nq" {
			return errors.New("Choose a quality filter.")
		}
		if w.Minimum < 1 || w.Minimum > 999999999 || w.Target < 0 || w.Target > 999999999 || (!w.Undercut && w.Target == 0) {
			return errors.New("Choose undercut tracking or a price target. Use positive whole quantities.")
		}
	}
	return validateSnipes(p.Snipes)
}

func (p Preferences) keys() map[MarketKey]Watch {
	out := map[MarketKey]Watch{}
	for _, r := range p.Retainers {
		for _, w := range p.Watches {
			if !w.Paused {
				// Changing Discord delivery must not reset market comparisons.
				w.WebhookID = 0
				out[MarketKey{r.World, w.Item}] = w
			}
		}
	}
	return out
}

// Upstream may return identical listings in different orders.
func compareListings(a, b Listing) int {
	if d := cmp.Or(cmp.Compare(a.Price, b.Price), cmp.Compare(a.Retainer, b.Retainer), cmp.Compare(a.Quantity, b.Quantity)); d != 0 {
		return d
	}
	if a.HQ == b.HQ {
		return 0
	}
	if a.HQ {
		return -1
	}
	return 1
}

// Compare each owned stack to outsiders only. Minimum quantity applies to
// price alerts, independently of undercut detection.
func evaluate(s Snapshot, w Watch, retainers []Retainer, now time.Time) Market {
	return evaluateMarket(s, w, retainers, now, true)
}

func evaluateMarket(s Snapshot, w Watch, retainers []Retainer, now time.Time, positions bool) Market {
	m := Market{Item: s.Key.Item, World: s.Key.World, Uploaded: s.Uploaded, UploadedMS: s.UploadedMS, Checked: now.Unix(), Own: []OwnListing{}, Ahead: []Listing{}}
	names := map[string]string{}
	for _, r := range retainers {
		if r.World == m.World {
			names[normalize(r.Name)] = r.Name
		}
	}
	eligible := func(l Listing) bool {
		return l.Price > 0 && l.Quantity > 0 && (w.Quality != "hq" || l.HQ) && (w.Quality != "nq" || !l.HQ)
	}
	for _, l := range s.Listings {
		if !eligible(l) {
			continue
		}
		if name, ok := names[normalize(l.Retainer)]; ok {
			if positions {
				m.Own = append(m.Own, OwnListing{Name: name, Price: l.Price, Quantity: l.Quantity, HQ: l.HQ})
			}
			continue
		}
		if m.Lowest == 0 || l.Price < m.Lowest {
			m.Lowest = l.Price
		}
		if l.Price <= w.Target && (w.Combined || l.Quantity >= w.Minimum) {
			if m.Offer == 0 || l.Price < m.Offer {
				m.Offer = l.Price
			}
			m.Units += l.Quantity
			if m.Units >= w.Minimum {
				m.PriceHit = true
			}
		}
	}
	if len(m.Own) == 0 {
		return m
	}
	slices.SortFunc(m.Own, func(a, b OwnListing) int {
		return compareListings(Listing{a.Name, a.Price, a.Quantity, a.HQ}, Listing{b.Name, b.Price, b.Quantity, b.HQ})
	})
	// Retain only rivals that beat at least one owned stack. Each owned stack
	// can then refer to a prefix of the same list, including repeated stacks.
	highest := m.Own[len(m.Own)-1].Price
	for _, l := range s.Listings {
		if l.Price < highest && eligible(l) {
			if _, owned := names[normalize(l.Retainer)]; !owned {
				m.Ahead = append(m.Ahead, l)
			}
		}
	}
	slices.SortFunc(m.Ahead, compareListings)
	sellers := map[string]struct{}{}
	count := 0
	var units int64
	for i := range m.Own {
		o := &m.Own[i]
		for count < len(m.Ahead) && m.Ahead[count].Price < o.Price {
			rival := m.Ahead[count]
			sellers[normalize(rival.Retainer)] = struct{}{}
			units += rival.Quantity
			count++
		}
		o.AheadCount, o.AheadRetainers, o.AheadUnits = count, len(sellers), units
		o.Competitor = m.Lowest
		o.Undercut = w.Undercut && m.Lowest != 0 && m.Lowest < o.Price
	}
	return m
}

// Group stacks by retainer for notifications. All stacks remain visible in the table.
func undercutNames(m Market) map[string]bool {
	names := map[string]bool{}
	for _, o := range m.Own {
		if o.Undercut {
			names[normalize(o.Name)] = true
		}
	}
	return names
}

func marketAge(m Market) string {
	age := "Market upload under a minute old."
	if elapsed := m.Checked - m.Uploaded; elapsed >= 86400 {
		age = fmt.Sprintf("Market data was %dd old at check.", elapsed/86400)
	} else if elapsed >= 3600 {
		age = fmt.Sprintf("Market data was %dh old at check.", elapsed/3600)
	} else if elapsed >= 60 {
		age = fmt.Sprintf("Market data was %dm old at check.", elapsed/60)
	}
	return age
}

func priceAlert(m Market, w Watch, label string) Alert {
	return Alert{At: m.Checked, Kind: "price", Title: label + " · " + w.Name,
		Body: fmt.Sprintf("%s · %d units at or below %d gil each. Best qualifying price %d gil. %s", worldNames[m.World], m.Units, w.Target, m.Offer, marketAge(m))}
}

func changes(prev, m Market, w Watch) []Alert {
	var out []Alert
	if m.PriceHit && !prev.PriceHit {
		out = append(out, priceAlert(m, w, "Price target met"))
	}
	already := undercutNames(prev)
	sent := map[string]bool{}
	for _, o := range m.Own {
		name := normalize(o.Name)
		if !o.Undercut || sent[name] || (already[name] && m.Lowest >= prev.Lowest) {
			continue
		}
		out = append(out, Alert{At: m.Checked, Kind: "undercut", Title: "Undercut · " + w.Name,
			Body: fmt.Sprintf("%s on %s · Your price is %d gil. Another seller lists at %d gil. %s", o.Name, worldNames[m.World], o.Price, m.Lowest, marketAge(m))})
		sent[name] = true
	}
	return out
}
