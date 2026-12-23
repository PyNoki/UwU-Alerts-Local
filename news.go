package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	repoName        = "UwU-Alerts-Local"
	newsRepo        = "PyNoki/" + repoName
	repoURL         = "https://github.com/" + newsRepo
	releaseAPI      = "https://api.github.com/repos/" + newsRepo + "/releases/latest"
	announcementURL = "https://raw.githubusercontent.com/" + newsRepo + "/main/announcements.json"
	releasePage     = repoURL + "/releases"
	newsByteLimit   = 256 << 10
)

var (
	versionPattern  = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*))?(?:\+[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*)?$`)
	noticeIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
	errNewsMissing  = errors.New("not yet published")
	errBadNews      = errors.New("invalid news response")
)

func parseNewsVersion(s string) []string {
	m := versionPattern.FindStringSubmatch(s)
	if m != nil && m[4] != "" {
		for _, id := range strings.Split(m[4], ".") {
			if len(id) > 1 && id[0] == '0' && strings.Trim(id, "0123456789") == "" {
				return nil
			}
		}
	}
	return m
}

// Only stable releases are candidates. Compare decimal components without
// integer overflow. A stable release outranks its own development builds.
func newerStable(tag, installed string) bool {
	a, b := parseNewsVersion(tag), parseNewsVersion(installed)
	if a == nil || b == nil || a[4] != "" {
		return false
	}
	for i := 1; i <= 3; i++ {
		if len(a[i]) != len(b[i]) {
			return len(a[i]) > len(b[i])
		}
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return b[4] != ""
}

func safeReleaseURL(link string) bool {
	if link == releasePage || link == releasePage+"/latest" {
		return true
	}
	tag, ok := strings.CutPrefix(link, releasePage+"/tag/")
	return ok && parseNewsVersion(tag) != nil
}

func checkNews(ctx context.Context, previous News) News {
	return fetchNews(ctx, http.DefaultTransport, previous, version)
}

// Each source replaces only its own cached entries on a successful read.
// No settings, watchlists, or installed version are sent to either endpoint.
func fetchNews(ctx context.Context, transport http.RoundTripper, previous News, installed string) News {
	client := &http.Client{
		Timeout:       6 * time.Second,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	inbox := []Notice{}
	var notes []Notice
	for _, n := range previous.Notices {
		if !safeReleaseURL(n.URL) {
			n.URL = ""
		}
		if strings.HasPrefix(n.ID, "release:") {
			notes = append(notes, n)
		} else {
			inbox = append(inbox, n)
		}
	}
	var news News
	var problems []string
	var incoming []Notice
	if err := getNewsJSON(ctx, client, announcementURL, &incoming); err == nil && validAnnouncements(incoming) {
		inbox = incoming
	} else if !errors.Is(err, errNewsMissing) {
		problems = append(problems, "Couldn’t refresh announcements.")
	}

	var release struct {
		Tag         string     `json:"tag_name"`
		Body        string     `json:"body"`
		PublishedAt *time.Time `json:"published_at"`
		Draft       bool       `json:"draft"`
		Prerelease  bool       `json:"prerelease"`
	}
	err := getNewsJSON(ctx, client, releaseAPI, &release)
	m := parseNewsVersion(release.Tag)
	switch {
	case errors.Is(err, errNewsMissing):
		notes = nil
	case err != nil || m == nil || release.Draft || release.Prerelease || m[4] != "":
		problems = append(problems, "Couldn’t check for updates.")
		if newerStable(previous.Latest, installed) && safeReleaseURL(previous.URL) {
			news.Latest, news.URL = previous.Latest, previous.URL
		}
	default:
		// Build the link from a validated tag, ignoring API-supplied links.
		link := releasePage + "/tag/" + release.Tag
		label := strings.TrimPrefix(release.Tag, "v")
		if newerStable(release.Tag, installed) {
			news.Latest, news.URL = label, link
		}
		notes = nil
		if body := strings.TrimSpace(release.Body); body != "" {
			n := Notice{ID: "release:" + label, Title: "Release " + label, Body: body, URL: link}
			if release.PublishedAt != nil {
				n.Date = release.PublishedAt.UTC().Format(time.DateOnly)
			}
			notes = []Notice{n}
		}
	}
	news.Notices = append(inbox, notes...)
	news.Error = strings.Join(problems, " ")
	news.Checked = time.Now().Unix()
	return news
}

func validAnnouncements(items []Notice) bool {
	if items == nil || len(items) > 50 {
		return false
	}
	seen := make(map[string]bool)
	for _, n := range items {
		if !noticeIDPattern.MatchString(n.ID) || seen[n.ID] ||
			strings.TrimSpace(n.Title) == "" || len(n.Title) > 256 ||
			strings.TrimSpace(n.Body) == "" || len(n.Body) > 8192 ||
			(n.URL != "" && !safeReleaseURL(n.URL)) {
			return false
		}
		seen[n.ID] = true
		if n.Date != "" {
			if _, err := time.Parse(time.DateOnly, n.Date); err != nil {
				return false
			}
		}
	}
	return true
}

func getNewsJSON(ctx context.Context, client *http.Client, endpoint string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", repoName)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errNewsMissing
	}
	if resp.StatusCode != http.StatusOK {
		return errBadNews
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, newsByteLimit+1))
	if err != nil || len(data) > newsByteLimit || !utf8.Valid(data) {
		return errBadNews
	}
	return json.Unmarshal(data, dest)
}
