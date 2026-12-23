package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Exercise the embedded dashboard without a network connection or any user data.
func TestEmbeddedHelp(t *testing.T) {
	const host = "127.0.0.1:17458"
	handler := testLocalApp(t, ":memory:").handler(host)
	get := func(path, mime string) string {
		t.Helper()
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), mime) || w.Body.Len() == 0 {
			t.Fatalf("missing dashboard asset %s (%d, %s)", path, w.Code, w.Header().Get("Content-Type"))
		}
		return w.Body.String()
	}
	index := get("/", "text/html")
	for _, ref := range []string{`href="#help"`, `src="/help.js"`, `href="/help.css"`} {
		if !strings.Contains(index, ref) {
			t.Errorf("dashboard missing %s", ref)
		}
	}
	get("/help.css", "text/css")
	help := get("/help.js", "text/javascript")
	links := regexp.MustCompile(`href="([^"]+)"`).FindAllStringSubmatch(help, -1)
	if len(links) == 0 {
		t.Fatal("help has no dashboard links")
	}
	for _, link := range links {
		if !strings.HasPrefix(link[1], "#") || !strings.Contains(index, link[0]) {
			t.Errorf("help links outside the dashboard or to a missing destination: %s", link[1])
		}
	}
}
