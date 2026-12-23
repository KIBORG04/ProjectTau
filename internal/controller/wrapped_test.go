package controller

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	c "ssstatistics/internal/config"
	"ssstatistics/internal/service/stats/wrapped"
)

func setupWrappedTestRouter(t *testing.T) *gin.Engine {
	t.Helper()

	prevAdmin := c.Config.AdminConfig
	prevRouter := router
	t.Cleanup(func() {
		c.Config.AdminConfig = prevAdmin
		router = prevRouter
	})

	c.Config.AdminConfig.Login = "testadmin"
	c.Config.AdminConfig.Password = "testpass"
	wrappedSearchLimiter.Reset()
	wrappedReportLimiter.Reset()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.LoadHTMLGlob("../../web/templates/*")
	router = r
	initializeRoutes()
	return r
}

func TestWrappedPageNoIndexAndNoParamLeak(t *testing.T) {
	r := setupWrappedTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/wrapped?year=2025&ckey=secretckey&chars=SecretChar", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Errorf("expected X-Robots-Tag 'noindex, nofollow', got %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("expected Cache-Control 'private, no-store', got %q", got)
	}

	body := rec.Body.String()
	if !strings.Contains(body, `<meta name="robots" content="noindex, nofollow">`) {
		t.Errorf("expected robots noindex meta tag in HTML")
	}
	if !strings.Contains(body, `content="https:///wrapped"`) && !strings.Contains(body, `/wrapped"`) {
		t.Errorf("expected neutral og:url ending with /wrapped")
	}
	if strings.Contains(body, "secretckey") {
		t.Errorf("response HTML leaked ckey query param")
	}
	if strings.Contains(body, "SecretChar") {
		t.Errorf("response HTML leaked chars query param")
	}
}

func TestWrappedOldRoutesRemoved(t *testing.T) {
	r := setupWrappedTestRouter(t)

	removedPaths := []string{
		"/wrapped/2025",
		"/wrapped/2025/secretckey",
		"/api/wrapped/2026/server",
		"/api/wrapped/2026/player?ckey=foo",
		"/api/wrapped/2026/player/characters?ckey=foo",
		"/api/wrapped/2026/omnibox?q=ab",
		"/api/wrapped/2026/search_character?q=ab",
	}

	for _, path := range removedPaths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: expected 404, got %d", path, rec.Code)
		}
	}
}

func TestWrappedPostAPIsHeadersAndValidation(t *testing.T) {
	r := setupWrappedTestRouter(t)

	cases := []struct {
		name     string
		path     string
		body     string
		wantCode int
	}{
		{
			name:     "server invalid year",
			path:     "/api/wrapped/server",
			body:     `{"year": 1999}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "server invalid json",
			path:     "/api/wrapped/server",
			body:     `{bad`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "player invalid year",
			path:     "/api/wrapped/player",
			body:     `{"year": 1999, "ckey": "foo"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "player missing ckey and chars",
			path:     "/api/wrapped/player",
			body:     `{"year": 2026}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "player invalid json",
			path:     "/api/wrapped/player",
			body:     `{bad`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "player characters missing ckey",
			path:     "/api/wrapped/player/characters",
			body:     `{"year": 2026, "ckey": "   "}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "player characters invalid year",
			path:     "/api/wrapped/player/characters",
			body:     `{"year": 1999, "ckey": "foo"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "omnibox short query returns empty without db",
			path:     "/api/wrapped/omnibox",
			body:     `{"year": 2026, "q": "a"}`,
			wantCode: http.StatusOK,
		},
		{
			name:     "omnibox invalid year",
			path:     "/api/wrapped/omnibox",
			body:     `{"year": 1999, "q": "ab"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "search_character short query returns empty without db",
			path:     "/api/wrapped/search_character",
			body:     `{"year": 2026, "q": "a"}`,
			wantCode: http.StatusOK,
		},
		{
			name:     "search_character invalid year",
			path:     "/api/wrapped/search_character",
			body:     `{"year": 1999, "q": "ab"}`,
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode {
				t.Errorf("POST %s (%s): expected %d, got %d (body: %s)", tc.path, tc.body, tc.wantCode, rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
				t.Errorf("POST %s: expected X-Robots-Tag 'noindex, nofollow', got %q", tc.path, got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Errorf("POST %s: expected Cache-Control 'private, no-store', got %q", tc.path, got)
			}
		})
	}
}

func TestReportStream(t *testing.T) {
	for _, tc := range []struct {
		name, accept, want string
		fail               bool
	}{
		{"json", "application/json", "42", false},
		{"partial", "application/x-ndjson", "{\"done\":0,\"stage\":\"overview\",\"total\":11}\n{\"partial\":7,\"section\":\"overview\"}\n{\"data\":42}\n", false},
		{"cold", "application/x-ndjson", "{\"done\":0,\"stage\":\"overview\",\"total\":11}\n{\"data\":42}\n", false},
		{"error", "application/x-ndjson", "{\"done\":0,\"stage\":\"overview\",\"total\":11}\n{\"error\":\"внутренняя ошибка сервера\"}\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			ctx.Request.Header.Set("Accept", tc.accept)
			if tc.name == "partial" {
				ctx.Request.Header.Set("X-Wrapped-Preview", "1")
			}
			sendReport(ctx, "test", func(progress wrapped.Progress, preview wrapped.Preview) (any, error) {
				if progress != nil {
					progress(0, 11, "overview")
					if !w.Flushed {
						t.Fatal("progress buffered until completion")
					}
				}
				if preview != nil {
					preview("overview", 7)
				}
				if tc.fail {
					return nil, errors.New("db secret detail")
				}
				return 42, nil
			})
			if got := w.Body.String(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if strings.Contains(w.Body.String(), "db secret detail") {
				t.Fatal("internal error leaked to client")
			}
		})
	}
}

func TestWrappedSecurityLimitsAndHeaders(t *testing.T) {
	r := setupWrappedTestRouter(t)

	// Security headers on /wrapped
	req := httptest.NewRequest(http.MethodGet, "/wrapped", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("missing X-Frame-Options: DENY")
	}
	if rec.Header().Get("Referrer-Policy") != "same-origin" {
		t.Errorf("missing Referrer-Policy: same-origin")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("missing frame-ancestors 'none' in CSP")
	}

	// Body > 16KB -> 413
	huge := `{"year":2026,"ckey":"` + strings.Repeat("a", maxWrappedBodyBytes+100) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/wrapped/player", strings.NewReader(huge))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: expected 413, got %d", rec.Code)
	}

	// Too many chars (> 25) -> 400
	chars := make([]string, maxWrappedChars+1)
	for i := range chars {
		chars[i] = `"` + "Char" + strings.Repeat("x", i%5) + string(rune('A'+i)) + `"`
	}
	body := `{"year":2026,"chars":[` + strings.Join(chars, ",") + `]}`
	req = httptest.NewRequest(http.MethodPost, "/api/wrapped/player", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("too many chars: expected 400, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Too long ckey -> 400
	body = `{"year":2026,"ckey":"` + strings.Repeat("a", maxWrappedCkeyRunes+1) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/wrapped/player/characters", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("long ckey: expected 400, got %d", rec.Code)
	}

	// Too long search query -> 400
	body = `{"year":2026,"q":"` + strings.Repeat("q", maxWrappedQueryRunes+1) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/wrapped/omnibox", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("long query: expected 400, got %d", rec.Code)
	}

	// Rate limit on search_character (60/min)
	wrappedSearchLimiter.Reset()
	t.Cleanup(wrappedSearchLimiter.Reset)
	for i := 0; i < 60; i++ {
		req = httptest.NewRequest(http.MethodPost, "/api/wrapped/search_character", strings.NewReader(`{"year":2026,"q":"a"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.10:1234"
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/api/wrapped/search_character", strings.NewReader(`{"year":2026,"q":"a"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "198.51.100.10:1234"
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("rate limit: expected 429, got %d", rec.Code)
	}
}

func TestWrappedPlayerAnnouncesValidation(t *testing.T) {
	r := setupWrappedTestRouter(t)

	tooManyChars := make([]string, maxWrappedChars+1)
	for i := range tooManyChars {
		tooManyChars[i] = `"Char` + string(rune('A'+i)) + `"`
	}

	cases := []struct {
		name     string
		body     string
		wantCode int
	}{
		{
			name:     "invalid year",
			body:     `{"year": 1999, "ckey": "foo"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "invalid json",
			body:     `{bad`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "missing ckey and chars",
			body:     `{"year": 2026}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "too many chars",
			body:     `{"year": 2026, "chars": [` + strings.Join(tooManyChars, ",") + `]}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "invalid kind",
			body:     `{"year": 2026, "ckey": "foo", "kind": "unknown"}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "negative offset",
			body:     `{"year": 2026, "ckey": "foo", "offset": -1}`,
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "negative limit",
			body:     `{"year": 2026, "ckey": "foo", "limit": -5}`,
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/wrapped/player/announces", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode {
				t.Errorf("%s: expected %d, got %d (body: %s)", tc.name, tc.wantCode, rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
				t.Errorf("%s: expected X-Robots-Tag 'noindex, nofollow', got %q", tc.name, got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Errorf("%s: expected Cache-Control 'private, no-store', got %q", tc.name, got)
			}
		})
	}
}

func TestValidateWrappedPlayerIdentityCharLimits(t *testing.T) {
	makeChars := func(n int) []string {
		chars := make([]string, n)
		for i := range chars {
			chars[i] = "Char " + strings.Repeat("a", i/26) + string(rune('A'+i%26))
		}
		return chars
	}

	cases := []struct {
		name      string
		ckey      string
		chars     []string
		wantErr   string
		wantCount int
	}{
		{
			name:      "ckey with empty chars",
			ckey:      "testplayer",
			chars:     nil,
			wantCount: 0,
		},
		{
			name:      "ckey with more than maxWrappedChars",
			ckey:      "testplayer",
			chars:     makeChars(maxWrappedChars + 1),
			wantCount: maxWrappedChars + 1,
		},
		{
			name:      "ckey at maxWrappedCkeyChars",
			ckey:      "testplayer",
			chars:     makeChars(maxWrappedCkeyChars),
			wantCount: maxWrappedCkeyChars,
		},
		{
			name:    "ckey over maxWrappedCkeyChars",
			ckey:    "testplayer",
			chars:   makeChars(maxWrappedCkeyChars + 1),
			wantErr: "слишком много персонажей в запросе",
		},
		{
			name:      "char only at maxWrappedChars",
			ckey:      "",
			chars:     makeChars(maxWrappedChars),
			wantCount: maxWrappedChars,
		},
		{
			name:    "char only over maxWrappedChars",
			ckey:    "",
			chars:   makeChars(maxWrappedChars + 1),
			wantErr: "слишком много персонажей в запросе",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ckey, gotChars, errMsg := validateWrappedPlayerIdentity(tc.ckey, tc.chars)
			if errMsg != tc.wantErr {
				t.Fatalf("errMsg = %q, want %q", errMsg, tc.wantErr)
			}
			if tc.wantErr != "" {
				return
			}
			if ckey != tc.ckey {
				t.Errorf("ckey = %q, want %q", ckey, tc.ckey)
			}
			if len(gotChars) != tc.wantCount {
				t.Errorf("len(gotChars) = %d, want %d", len(gotChars), tc.wantCount)
			}
		})
	}
}

func TestWrappedServerFeedsValidation(t *testing.T) {
	r := setupWrappedTestRouter(t)
	longSeed := strings.Repeat("s", maxWrappedCkeyRunes+1)

	cases := []struct {
		name     string
		path     string
		body     string
		wantCode int
	}{
		{"phrases bad year", "/api/wrapped/server/phrases", `{"year":1999}`, http.StatusBadRequest},
		{"phrases neg offset", "/api/wrapped/server/phrases", `{"year":2026,"offset":-1}`, http.StatusBadRequest},
		{"phrases high limit", "/api/wrapped/server/phrases", `{"year":2026,"limit":41}`, http.StatusBadRequest},
		{"phrases long seed", "/api/wrapped/server/phrases", `{"year":2026,"seed":"` + longSeed + `"}`, http.StatusBadRequest},
		{"announces bad year", "/api/wrapped/server/announces", `{"year":1999}`, http.StatusBadRequest},
		{"announces bad kind", "/api/wrapped/server/announces", `{"year":2026,"kind":"other"}`, http.StatusBadRequest},
		{"announces neg offset", "/api/wrapped/server/announces", `{"year":2026,"offset":-1}`, http.StatusBadRequest},
		{"announces high limit", "/api/wrapped/server/announces", `{"year":2026,"limit":41}`, http.StatusBadRequest},
		{"announces long seed", "/api/wrapped/server/announces", `{"year":2026,"seed":"` + longSeed + `"}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("POST %s %s = %d, want %d", tc.path, tc.body, rec.Code, tc.wantCode)
			}
			if got := rec.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
				t.Errorf("X-Robots-Tag = %q, want noindex, nofollow", got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Errorf("Cache-Control = %q, want private, no-store", got)
			}
		})
	}
}
