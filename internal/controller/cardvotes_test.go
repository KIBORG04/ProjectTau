package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestBallotCookie(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "https://example.test/", nil)
	if ballotIdentity(c, "secret", false) != "" {
		t.Fatal("missing cookie accepted")
	}
	id := ballotIdentity(c, "secret", true)
	cookie := w.Result().Cookies()[0]
	c.Request.AddCookie(cookie)
	if !cookie.HttpOnly || !cookie.Secure || id == "" || ballotIdentity(c, "secret", false) != id || ballotIdentity(c, "other", false) != "" {
		t.Fatal("cookie verification")
	}
}
func TestCardVoteRejectsInvalid(t *testing.T) {
	for _, tc := range []struct {
		site, body string
		code       int
	}{
		{"cross-site", `{"kind":"phrase","id":1,"value":1}`, 403},
		{"same-origin", `{"kind":"phrase","id":1,"value":2}`, 400},
		{"same-origin", `{"kind":"other","id":1,"value":1}`, 400},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Card-Vote", "1")
		c.Request.Header.Set("Sec-Fetch-Site", tc.site)
		cardVote(c)
		if c.Writer.Status() != tc.code {
			t.Fatal(c.Writer.Status())
		}
	}
}

func TestCardLeadersValidation(t *testing.T) {
	if y, ok := parseCardLeadersYear(""); !ok || y != 0 {
		t.Fatalf("empty year = (%d, %v), want (0, true)", y, ok)
	}
	if y, ok := parseCardLeadersYear("2026"); !ok || y != 2026 {
		t.Fatalf("2026 = (%d, %v), want (2026, true)", y, ok)
	}
	for _, raw := range []string{"abc", "0", "-1", "1999", "2101"} {
		if y, ok := parseCardLeadersYear(raw); ok {
			t.Fatalf("parseCardLeadersYear(%q) = (%d, true), want false", raw, y)
		}
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/cards/ratings/:kind", cardLeaders)

	cases := []struct {
		url  string
		want int
	}{
		{"/api/cards/ratings/unknown", http.StatusNotFound},
		{"/api/cards/ratings/unknown?order=top", http.StatusNotFound},
		{"/api/cards/ratings/awards", http.StatusNotFound},
		{"/api/cards/ratings/phrase?year=abc", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?year=0", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?year=-1", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?year=1999", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?year=2101", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?order=bad", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?offset=-1", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?limit=0", http.StatusBadRequest},
		{"/api/cards/ratings/phrase?limit=51", http.StatusBadRequest},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		r.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %s = %d, want %d", tc.url, rec.Code, tc.want)
		}
	}
}

func TestCardLeadersCacheKeyIsolation(t *testing.T) {
	defer invalidateCardLeadersCache()
	invalidateCardLeadersCache()

	kAll := cardLeadersCacheKey("phrase", 0)
	k2025 := cardLeadersCacheKey("phrase", 2025)
	k2026 := cardLeadersCacheKey("phrase", 2026)
	kPage0 := cardLeadersPageCacheKey("phrase", 2026, "top", 0, 10)
	kPage1 := cardLeadersPageCacheKey("phrase", 2026, "top", 10, 10)
	kAwards := cardLeadersPageCacheKey("awards", 2026, "top", 0, 10)
	if kAll == k2025 || kAll == k2026 || k2025 == k2026 || kPage0 == kPage1 || kPage0 == kAwards || k2026 == kPage0 {
		t.Fatalf("cache keys collide: %q %q %q %q %q %q", kAll, k2025, k2026, kPage0, kPage1, kAwards)
	}

	expiry := time.Now().Add(time.Minute)
	cardLeadersCacheMu.Lock()
	cardLeadersCache[k2025] = cachedCardLeaders{data: []byte(`{"year":2025}`), expiresAt: expiry}
	cardLeadersCache[k2026] = cachedCardLeaders{data: []byte(`{"year":2026}`), expiresAt: expiry}
	cardLeadersCache[kPage1] = cachedCardLeaders{data: []byte(`{"offset":10}`), expiresAt: expiry}
	cardLeadersCache[kAwards] = cachedCardLeaders{data: []byte(`{"awards":true}`), expiresAt: expiry}
	cardLeadersCacheMu.Unlock()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/cards/ratings/:kind", cardLeaders)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/cards/ratings/phrase?year=2025", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"year":2025}` {
		t.Fatalf("got (%d, %q), want (200, 2025 payload)", rec.Code, rec.Body.String())
	}
	recPage := httptest.NewRecorder()
	r.ServeHTTP(recPage, httptest.NewRequest(http.MethodGet, "/api/cards/ratings/phrase?year=2026&order=top&offset=10&limit=10", nil))
	if recPage.Code != http.StatusOK || recPage.Body.String() != `{"offset":10}` {
		t.Fatalf("got (%d, %q), want (200, offset 10 payload)", recPage.Code, recPage.Body.String())
	}
	recAwards := httptest.NewRecorder()
	r.ServeHTTP(recAwards, httptest.NewRequest(http.MethodGet, "/api/cards/ratings/awards?year=2026&order=top&offset=0&limit=10", nil))
	if recAwards.Code != http.StatusOK || recAwards.Body.String() != `{"awards":true}` {
		t.Fatalf("got (%d, %q), want (200, awards payload)", recAwards.Code, recAwards.Body.String())
	}

	invalidateCardLeadersCache()
	cardLeadersCacheMu.RLock()
	remaining := len(cardLeadersCache)
	cardLeadersCacheMu.RUnlock()
	if remaining != 0 {
		t.Fatalf("expected cache cleared, got %d entries", remaining)
	}
}
