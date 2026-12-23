package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRepositoryLinks(t *testing.T) {
	module, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	firstLine, _, _ := strings.Cut(string(module), "\n")
	if strings.TrimSpace(firstLine) != "module github.com/"+newsRepo {
		t.Fatal("GitHub repository and Go module disagree")
	}
	js, err := web.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), repoURL) {
		t.Fatal("dashboard feedback and trusted links must use the same repository as update checks")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{releasePage + "/download/", releasePage + "/tag/", repoURL + "/issues/new"} {
		if !strings.Contains(string(readme), link) {
			t.Errorf("README is missing a link to %s", link)
		}
	}
}

func TestNewerStable(t *testing.T) {
	for _, tc := range []struct {
		tag, installed string
		want           bool
	}{
		{"v0.1.0", "0.1.0-dev", true},
		{"v1.10.0", "v1.9.99", true},
		{"1.2.4+build.3", "1.2.3", true},
		{"1.2.3+build.3", "1.2.3+build.1", false},
		{"1.2.3", "1.2.3", false},
		{"1.2.3", "2.0.0-dev", false},
		{"1.2.4-beta.1", "1.2.3", false},
		{"1.02.3", "1.0.0", false},
		{"2.0", "1.0.0", false},
		{"v1.0.0", "1.0.0-01", false},
		{"v1.0.0", "unknown", false},
		{"1.0.99999999999999999999", "1.0.9", true},
	} {
		if got := newerStable(tc.tag, tc.installed); got != tc.want {
			t.Errorf("newerStable(%q, %q) = %v", tc.tag, tc.installed, got)
		}
	}
}

type newsFixtures map[string]struct {
	status int
	body   string
}

func (f newsFixtures) RoundTrip(r *http.Request) (*http.Response, error) {
	response, ok := f[r.URL.String()]
	if !ok || r.Method != "GET" || r.Body != nil || r.Header.Get("Authorization") != "" ||
		r.Header.Get("Cookie") != "" || r.UserAgent() != repoName {
		return nil, errors.New("unexpected outgoing request")
	}
	if _, ok := r.Context().Deadline(); !ok {
		return nil, errors.New("request has no timeout")
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: response.status,
		Body:       io.NopCloser(strings.NewReader(response.body)),
		Header:     http.Header{"Location": {releaseAPI}},
	}, nil
}

const testAnnouncement = `[{"id":"update-1","title":"Status","body":"Back online","date":"2026-12-22"}]`
const testRelease = `{"tag_name":"v0.2.0","published_at":"2026-12-21T14:00:00Z","body":"Improved matching","html_url":"https://example.org/fake"}`

func TestNewsAndUpdate(t *testing.T) {
	sources := newsFixtures{announcementURL: {200, testAnnouncement}, releaseAPI: {200, testRelease}}
	before := time.Now().Unix()
	news := fetchNews(t.Context(), sources, News{}, "0.1.0")
	if news.Checked < before || news.Checked > time.Now().Unix() || news.Error != "" ||
		news.Latest != "0.2.0" || news.URL != releasePage+"/tag/v0.2.0" ||
		len(news.Notices) != 2 || news.Notices[0].ID != "update-1" ||
		news.Notices[1].ID != "release:0.2.0" || news.Notices[1].Date != "2026-12-21" ||
		news.Notices[1].Body != "Improved matching" || news.Notices[1].URL != news.URL {
		t.Fatalf("unexpected result: %+v", news)
	}
	updated := fetchNews(t.Context(), sources, news, "0.2.0")
	if updated.Error != "" || updated.Latest != "" || updated.URL != "" || !reflect.DeepEqual(updated.Notices, news.Notices) {
		t.Errorf("installed release should keep notes only: %+v", updated)
	}
}

func TestNoPublishedRelease(t *testing.T) {
	sources := newsFixtures{announcementURL: {200, testAnnouncement}, releaseAPI: {404, "not found"}}
	old := News{Latest: "0.3.0", URL: releasePage, Notices: []Notice{{ID: "release:0.3.0"}}}
	news := fetchNews(t.Context(), sources, old, "0.1.0")
	if news.Error != "" || news.Latest != "" || news.URL != "" || len(news.Notices) != 1 || news.Notices[0].ID != "update-1" {
		t.Errorf("404 should leave just the announcement: %+v", news)
	}
	unpublished := newsFixtures{announcementURL: {404, ""}, releaseAPI: {404, ""}}
	for _, cached := range []News{{}, news} {
		got := fetchNews(t.Context(), unpublished, cached, "0.1.0")
		if got.Error != "" || got.Latest != "" || len(got.Notices) != len(cached.Notices) {
			t.Errorf("missing announcements file should preserve the inbox: %+v", got)
		}
	}
}

func TestNewsSourcesFailIndependently(t *testing.T) {
	sources := newsFixtures{announcementURL: {200, testAnnouncement}, releaseAPI: {200, testRelease}}
	old := fetchNews(t.Context(), sources, News{}, "0.1.0")
	for _, bad := range []string{
		"null", "[", "[] trailing", "[]" + strings.Repeat(" ", newsByteLimit),
		`[{"id":"a","title":"test","body":"message","url":"https://example.org/"}]`,
		`[{"id":"a","title":"test","body":"message","date":"2026-02-31"}]`,
		`[{"id":"a","title":"A","body":"1"},{"id":"a","title":"B","body":"2"}]`,
	} {
		sources := newsFixtures{announcementURL: {200, bad}, releaseAPI: {404, ""}}
		news := fetchNews(t.Context(), sources, old, "0.1.0")
		if news.Error == "" || news.Latest != "" || len(news.Notices) != 1 || news.Notices[0].ID != "update-1" {
			t.Fatalf("bad announcement failed to preserve cache: %+v", news)
		}
	}
	for _, bad := range []string{"null", "{", `{"tag_name":"v1.0.0","draft":true}`, `{"tag_name":"v1.0.0","prerelease":true}`, `{"tag_name":"../fake"}`} {
		sources := newsFixtures{announcementURL: {200, "[]"}, releaseAPI: {200, bad}}
		news := fetchNews(t.Context(), sources, old, "0.1.0")
		if news.Error == "" || news.Latest != old.Latest || len(news.Notices) != 1 || news.Notices[0].ID != "release:0.2.0" {
			t.Fatalf("bad release failed to preserve cache: %+v", news)
		}
	}
	offline := newsFixtures{announcementURL: {503, ""}, releaseAPI: {403, ""}}
	news := fetchNews(t.Context(), offline, old, "0.2.0")
	if news.Error == "" || news.Latest != "" || !reflect.DeepEqual(news.Notices, old.Notices) {
		t.Errorf("offline after installing update: %+v", news)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	news = fetchNews(ctx, sources, old, "0.1.0")
	if news.Error == "" || news.Latest != old.Latest || !reflect.DeepEqual(news.Notices, old.Notices) {
		t.Errorf("lost cache on cancellation: %+v", news)
	}
}

func TestTrustedReleaseLinks(t *testing.T) {
	for _, suffix := range []string{"", "/latest", "/tag/v1.2.3"} {
		if !safeReleaseURL(releasePage + suffix) {
			t.Errorf("expected valid release suffix %q", suffix)
		}
	}
	for _, link := range []string{
		"javascript:alert(1)", "https://github.com/Other/Repo/releases", releasePage + "/../issues",
		releasePage + "/tag/v1.0.0?redirect=bad", releasePage + "/tag/v1.0.0%2f..", releasePage + "/download/evil",
	} {
		if safeReleaseURL(link) {
			t.Errorf("unexpectedly accepted %q", link)
		}
	}
}
