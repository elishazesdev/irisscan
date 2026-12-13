package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// newCSRFCtx builds a bare gin context over a request, so the token helpers
// (which only touch the request and the response writer) can be driven
// directly without a route chain.
func newCSRFCtx(t *testing.T, req *http.Request) *gin.Context {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req
	return c
}

// TestCSRFOriginGuard drives csrfGuard through a minimal chain (the guard
// itself, without the production 405 gate in front): a non-safe method must
// originate from this host, or be explicitly allowed for header-only clients.
func TestCSRFOriginGuard(t *testing.T) {
	const form = "http://app.example/v1/form"

	newChain := func(cfg Config) *gin.Engine {
		srv := newTestServer(&mockStore{}, nil, cfg)
		r := gin.New()
		r.Use(srv.csrfGuard)
		r.POST("/v1/form", func(c *gin.Context) { c.Status(http.StatusOK) })
		r.GET("/v1/form", func(c *gin.Context) { c.Status(http.StatusOK) })
		return r
	}

	post := func(r *gin.Engine, mutate func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, form, nil)
		if mutate != nil {
			mutate(req)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	t.Run("same-origin POST passes", func(t *testing.T) {
		rec := post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Origin", "http://app.example")
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("cross-origin POST is rejected", func(t *testing.T) {
		rec := post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Origin", "http://evil.example")
		})
		assertError(t, rec, http.StatusForbidden, codeForbidden)
		if !strings.Contains(rec.Body.String(), msgCSRFRejected) {
			t.Fatalf("body %q does not carry the CSRF message", rec.Body.String())
		}
	})

	t.Run("opaque origin null is rejected", func(t *testing.T) {
		rec := post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Origin", "null")
		})
		assertError(t, rec, http.StatusForbidden, codeForbidden)
	})

	t.Run("Origin wins over a matching Referer", func(t *testing.T) {
		// Both headers present and disagreeing = tampering: the browser's
		// authoritative Origin decides.
		rec := post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Origin", "http://evil.example")
			req.Header.Set("Referer", "http://app.example/page")
		})
		assertError(t, rec, http.StatusForbidden, codeForbidden)
	})

	t.Run("Referer fallback when Origin is absent", func(t *testing.T) {
		rec := post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Referer", "http://app.example/page")
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (same-origin Referer)", rec.Code)
		}
		rec = post(newChain(Config{}), func(req *http.Request) {
			req.Header.Set("Referer", "http://evil.example/page")
		})
		assertError(t, rec, http.StatusForbidden, codeForbidden)
	})

	t.Run("no Origin and no Referer is denied by default", func(t *testing.T) {
		assertError(t, post(newChain(Config{}), nil), http.StatusForbidden, codeForbidden)
	})

	t.Run("allow_no_origin opts header-only clients in", func(t *testing.T) {
		rec := post(newChain(Config{AllowNoOrigin: true}), nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (allow_no_origin)", rec.Code)
		}
	})

	t.Run("safe methods are never checked", func(t *testing.T) {
		r := newChain(Config{})
		req := httptest.NewRequest(http.MethodGet, form, nil)
		req.Header.Set("Origin", "http://evil.example")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET with a cross-origin Origin: status = %d, want 200 (no-op)", rec.Code)
		}
	})
}

// TestHostEquals pins the origin/Referer ↔ host comparison the guard uses.
func TestHostEquals(t *testing.T) {
	for _, tc := range []struct {
		raw, host string
		want      bool
	}{
		{"http://app.example", "app.example", true},
		{"https://app.example", "app.example", true},
		{"https://app.example", "APP.EXAMPLE", true}, // host names are case-insensitive
		{"https://app.example:8443", "app.example:8443", true},
		{"https://app.example", "other.example", false},
		{"https://app.example.evil.com", "app.example", false},
		{"null", "app.example", false}, // opaque origin: no host
		{"", "app.example", false},
		{"://broken", "app.example", false},
	} {
		if got := hostEquals(tc.raw, tc.host); got != tc.want {
			t.Errorf("hostEquals(%q, %q) = %v, want %v", tc.raw, tc.host, got, tc.want)
		}
	}
}

// TestCSRFToken covers the double-submit pair that the first form handler
// will wire in: a 64-hex token is minted into a JS-readable, Lax, release-
// Secure cookie, re-issued only when malformed, and accepted only when the
// X-CSRF-Token header echoes the cookie exactly.
func TestCSRFToken(t *testing.T) {
	t.Run("issue mints the cookie and returns its value", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{})
		c := newCSRFCtx(t, httptest.NewRequest(http.MethodGet, "/v1/form", nil))
		token, err := srv.issueCSRFToken(c)
		if err != nil {
			t.Fatalf("issueCSRFToken: %v", err)
		}
		if !validCSRFToken(token) {
			t.Fatalf("token = %q, want 64 hex chars", token)
		}
		cookies := c.Writer.Header().Values("Set-Cookie")
		if len(cookies) != 1 || !strings.Contains(cookies[0], csrfCookieName+"="+token) {
			t.Fatalf("Set-Cookie = %v, want one %s=%s", cookies, csrfCookieName, token)
		}
		if strings.Contains(cookies[0], "HttpOnly") {
			t.Fatalf("Set-Cookie = %q, HttpOnly must be off (the form JS reads the token)", cookies[0])
		}
		if strings.Contains(cookies[0], "Secure") {
			t.Fatalf("Set-Cookie = %q, Secure must be release-only (test mode is plain HTTP)", cookies[0])
		}
		if !strings.Contains(cookies[0], "SameSite=Lax") {
			t.Fatalf("Set-Cookie = %q, want SameSite=Lax", cookies[0])
		}
	})

	t.Run("release mode marks the cookie Secure", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{Mode: string(ModeRelease)})
		c := newCSRFCtx(t, httptest.NewRequest(http.MethodGet, "/v1/form", nil))
		if _, err := srv.issueCSRFToken(c); err != nil {
			t.Fatalf("issueCSRFToken: %v", err)
		}
		cookies := c.Writer.Header().Values("Set-Cookie")
		if len(cookies) != 1 || !strings.Contains(cookies[0], "Secure") {
			t.Fatalf("Set-Cookie = %v, want Secure in release", cookies)
		}
	})

	t.Run("an existing valid token is reused, a malformed one is reissued", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{})
		existing := strings.Repeat("ab", csrfTokenBytes)

		req := httptest.NewRequest(http.MethodGet, "/v1/form", nil)
		req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: existing})
		c := newCSRFCtx(t, req)
		token, err := srv.issueCSRFToken(c)
		if err != nil {
			t.Fatalf("issueCSRFToken: %v", err)
		}
		if token != existing {
			t.Fatalf("token = %q, want the existing %q", token, existing)
		}
		if len(c.Writer.Header().Values("Set-Cookie")) != 0 {
			t.Fatal("a valid existing token must not re-stamp the cookie")
		}

		badReq := httptest.NewRequest(http.MethodGet, "/v1/form", nil)
		badReq.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "tossed"})
		badTok, err := srv.issueCSRFToken(newCSRFCtx(t, badReq))
		if err != nil {
			t.Fatalf("issueCSRFToken: %v", err)
		}
		if badTok == "tossed" || !validCSRFToken(badTok) {
			t.Fatalf("malformed cookie was echoed: %q", badTok)
		}
	})

	t.Run("csrfTokenOK requires header and cookie to agree", func(t *testing.T) {
		srv := newTestServer(&mockStore{}, nil, Config{})
		token := strings.Repeat("cd", csrfTokenBytes)

		check := func(cookie, header string) bool {
			req := httptest.NewRequest(http.MethodPost, "/v1/form", nil)
			if cookie != "" {
				req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: cookie})
			}
			if header != "" {
				req.Header.Set(csrfHeaderName, header)
			}
			return srv.csrfTokenOK(newCSRFCtx(t, req))
		}

		if !check(token, token) {
			t.Fatal("matching cookie + header must pass")
		}
		if check(token, "") {
			t.Fatal("cookie without the header must fail (a browser sends the cookie automatically)")
		}
		if check("", token) {
			t.Fatal("header without the cookie must fail")
		}
		if check(token, strings.Repeat("ee", csrfTokenBytes)) {
			t.Fatal("header differing from the cookie must fail")
		}
		if check("tossed", "tossed") {
			t.Fatal("a malformed cookie must fail even when the header echoes it")
		}
	})
}
