package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	cfg "ssstatistics/internal/config"
)

func setupAdminTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	oldLogin := cfg.Config.AdminConfig.Login
	oldPass := cfg.Config.AdminConfig.Password
	oldProxy := cfg.Config.Proxy
	cfg.Config.AdminConfig.Login = "admin"
	cfg.Config.AdminConfig.Password = "secret-pass"
	cfg.Config.Proxy = ""
	t.Cleanup(func() {
		cfg.Config.AdminConfig.Login = oldLogin
		cfg.Config.AdminConfig.Password = oldPass
		cfg.Config.Proxy = oldProxy
		cardScoresLimiter.Reset()
		cardLeadersLimiter.Reset()
	})

	router = gin.New()
	router.LoadHTMLGlob("../../web/templates/*")
	initializeRoutes()
	return router
}

func TestAdminSecretsCSRFAndNoAnalytics(t *testing.T) {
	r := setupAdminTestRouter(t)

	// 1. GET /admin/secrets sets CSRF cookie, embeds token, disables Yandex.Metrika and uses strict CSP.
	req := httptest.NewRequest(http.MethodGet, "/admin/secrets", nil)
	req.SetBasicAuth("admin", "secret-pass")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /admin/secrets status = %d, want 200 (body=%s)", w.Code, w.Body.String())
	}
	var csrfCookie *http.Cookie
	for _, ck := range w.Result().Cookies() {
		if ck.Name == adminCSRFCookie {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil || csrfCookie.Value == "" {
		t.Fatalf("expected %s cookie to be set", adminCSRFCookie)
	}
	if !csrfCookie.HttpOnly || csrfCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected CSRF cookie flags: HttpOnly=%v SameSite=%v", csrfCookie.HttpOnly, csrfCookie.SameSite)
	}
	body := w.Body.String()
	if !strings.Contains(body, `name="csrf_token" value="`+csrfCookie.Value+`"`) {
		t.Fatalf("expected form csrf_token matching cookie")
	}
	if strings.Contains(body, "mc.yandex.ru") {
		t.Fatalf("expected Yandex.Metrika to be disabled on /admin/secrets")
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if strings.Contains(w.Header().Get("Content-Security-Policy"), "mc.yandex.ru") {
		t.Fatalf("expected admin CSP to exclude mc.yandex.ru, got %q", w.Header().Get("Content-Security-Policy"))
	}

	// 2. POST without CSRF token, wrong token, or cross-site Sec-Fetch-Site must be rejected with 403.
	for _, tc := range []struct {
		name  string
		path  string
		token string
		site  string
		sendC bool
	}{
		{"secrets missing token", "/admin/secrets", "", "same-origin", true},
		{"secrets wrong token", "/admin/secrets", "wrong-token", "same-origin", true},
		{"secrets cross-site", "/admin/secrets", csrfCookie.Value, "cross-site", true},
		{"chronicle missing token", "/admin/add_chronicle", "", "same-origin", true},
		{"chronicle missing cookie", "/admin/add_chronicle", csrfCookie.Value, "same-origin", false},
		{"chronicle cross-site", "/admin/add_chronicle", csrfCookie.Value, "cross-site", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			if tc.token != "" {
				form.Set("csrf_token", tc.token)
			}
			pr := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(form.Encode()))
			pr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			pr.Header.Set("Sec-Fetch-Site", tc.site)
			pr.SetBasicAuth("admin", "secret-pass")
			if tc.sendC {
				pr.AddCookie(csrfCookie)
			}
			pw := httptest.NewRecorder()
			r.ServeHTTP(pw, pr)
			if pw.Code != http.StatusForbidden {
				t.Fatalf("got %d, want 403", pw.Code)
			}
		})
	}

	// 3. Valid CSRF token passes middleware into AddChronicle (returns 400 for empty required fields, not 403).
	form := url.Values{"csrf_token": {csrfCookie.Value}}
	pr := httptest.NewRequest(http.MethodPost, "/admin/add_chronicle", strings.NewReader(form.Encode()))
	pr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	pr.Header.Set("Sec-Fetch-Site", "same-origin")
	pr.SetBasicAuth("admin", "secret-pass")
	pr.AddCookie(csrfCookie)
	pw := httptest.NewRecorder()
	r.ServeHTTP(pw, pr)
	if pw.Code != http.StatusBadRequest {
		t.Fatalf("valid CSRF AddChronicle status = %d, want 400", pw.Code)
	}
	if strings.Contains(pw.Body.String(), "mc.yandex.ru") {
		t.Fatalf("expected Yandex.Metrika to remain disabled after POST /admin/add_chronicle")
	}
	if !strings.Contains(pw.Body.String(), `name="csrf_token" value="`+csrfCookie.Value+`"`) {
		t.Fatalf("expected csrf_token preserved after POST /admin/add_chronicle")
	}
}

func TestStaticFileGuard(t *testing.T) {
	r := setupAdminTestRouter(t)
	for _, path := range []string{
		"/web/static/data/state.json",
		"/web/static/config.yaml",
		"/web/static/data/secret.yml",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", path, w.Code)
		}
	}
}

func TestBallotCookieForwardedProtoRequiresProxy(t *testing.T) {
	oldProxy := cfg.Config.Proxy
	t.Cleanup(func() { cfg.Config.Proxy = oldProxy })

	cfg.Config.Proxy = ""
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodPost, "http://example.test/", nil)
	c1.Request.Header.Set("X-Forwarded-Proto", "https")
	ballotIdentity(c1, "secret", true)
	if ck := w1.Result().Cookies()[0]; ck.Secure {
		t.Fatalf("expected Secure=false when Proxy is empty and TLS is nil")
	}

	cfg.Config.Proxy = "10.0.0.1"
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPost, "http://example.test/", nil)
	c2.Request.Header.Set("X-Forwarded-Proto", "https")
	ballotIdentity(c2, "secret", true)
	if ck := w2.Result().Cookies()[0]; !ck.Secure {
		t.Fatalf("expected Secure=true when Proxy is configured and X-Forwarded-Proto is https")
	}
}

func TestCardVotesRateLimitMiddleware(t *testing.T) {
	lim := newIPRateLimiter(2, time.Minute)
	r := gin.New()
	r.GET("/limited", lim.Middleware("rate limited"), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "198.51.100.10:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d = %d, want 200", i+1, w.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("request 3 = %d, want 429", w.Code)
	}
}
