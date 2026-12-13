package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// csrfGuard rejects a non-safe request whose Origin does not name this
// request's host — the browser's own declaration of where the request came
// from. When Origin is present it is authoritative (a forged cross-origin
// request keeps the attacker's Origin even if Referer is stripped); Referer
// is the fallback for clients that send only that; a request with NEITHER
// header is denied unless api.allow_no_origin opts non-browser clients in —
// fail closed, because absence of Origin proves nothing.
//
// Two things this comment exists to pin down, because they keep being
// mistaken for CSRF protection:
//
//   - SameSite=Lax on the session cookie is NOT a substitute for a token: it
//     only constrains cross-site *cookie* sending (Lax still sends cookies on
//     top-level GET navigations), so at best it covers the cookie-auth path
//     and says nothing about any other credential.
//   - CORS is NOT CSRF protection: Access-Control-Allow-Origin only decides
//     whether foreign script may READ the response — the request itself has
//     already been delivered by then.
//
// The guard covers the origin side for every non-safe method. The
// double-submit token (issueCSRFToken on the GET that renders a form,
// csrfTokenOK on its submit) is the second, independent half and is wired in
// with the first form handler — neither replaces the other.
//
// On the current GET-only surface this middleware is a no-op: safe methods
// cannot change state, so there is nothing to prove.
func (s *Server) csrfGuard(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		c.Next()
		return
	}
	if origin := c.GetHeader("Origin"); origin != "" {
		if !hostEquals(origin, c.Request.Host) {
			s.rejectCSRF(c, "origin mismatch", origin)
			return
		}
	} else if referer := c.GetHeader("Referer"); referer != "" {
		if !hostEquals(referer, c.Request.Host) {
			s.rejectCSRF(c, "referer mismatch", referer)
			return
		}
	} else if !s.cfg.AllowNoOrigin {
		s.rejectCSRF(c, "no origin", "")
		return
	}
	c.Next()
}

// rejectCSRF logs the reason (at Warn — denied cross-origin requests are
// likely abuse, see logAPIError's 403 handling) and answers with the JSON
// error contract, then aborts the chain.
func (s *Server) rejectCSRF(c *gin.Context, reason, value string) {
	s.logger.Warn("csrf origin check failed",
		"reason", reason, "value", value,
		"method", c.Request.Method, "path", c.Request.URL.Path,
		"remote", c.Request.RemoteAddr)
	writeError(c, http.StatusForbidden, msgCSRFRejected)
	c.Abort()
}

// hostEquals parses raw (an Origin or Referer value) and reports whether its
// host is exactly the request host, case-insensitively. Unparsable input —
// including the opaque origin "null" from sandboxed iframes — has no host
// and is never equal.
func hostEquals(raw, host string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// Double-submit token pair: the cookie is readable by JS on purpose (the
// page echoes it into the X-CSRF-Token header of the submit), so the cookie
// flags are defense in depth, not the mechanism — the mechanism is that a
// cross-site attacker can make the browser SEND the cookie but cannot READ
// it to fill the header.
const (
	csrfCookieName = "csrf_token"
	csrfHeaderName = "X-CSRF-Token"
	csrfTokenBytes = 32
	// csrfTokenTTL mirrors the session cookie's MaxAge.
	csrfTokenTTL = 24 * time.Hour
)

// issueCSRFToken returns the double-submit token for this request, minting
// and setting the csrf_token cookie when the request carries none (or a
// malformed one). Secure follows the same release/debug split as the session
// cookie; HttpOnly is deliberately false — the form's JS must read the value
// — and SameSite=Lax adds a second, independent layer on top of the header
// comparison (see csrfGuard: it is NOT the layer you rely on).
//
// UNUSED today: no mutating route exists. The first form handler wires this
// in — render the form with it, verify the submit with csrfTokenOK.
func (s *Server) issueCSRFToken(c *gin.Context) (string, error) {
	if existing, err := c.Cookie(csrfCookieName); err == nil && validCSRFToken(existing) {
		return existing, nil
	}
	raw := make([]byte, csrfTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		// No entropy, no token: the caller fails the request rather than
		// serving a predictable value.
		return "", err
	}
	token := hex.EncodeToString(raw)
	// SetSameSite must precede SetCookie: gin consumes c.sameSite when it
	// serializes the cookie.
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(csrfCookieName, token, int(csrfTokenTTL.Seconds()), "/", "",
		parseMode(s.cfg.Mode) == ModeRelease, // Secure: release only (dev is plain HTTP)
		false)                                // HttpOnly=false: the JS gateway reads it
	return token, nil
}

// csrfTokenOK verifies the double-submit pair: the X-CSRF-Token header must
// carry exactly the value of the csrf_token cookie. Compared in constant
// time — the token is a secret and the check runs on every submit.
// A missing cookie or header fails closed.
func (s *Server) csrfTokenOK(c *gin.Context) bool {
	cookie, err := c.Cookie(csrfCookieName)
	if err != nil || !validCSRFToken(cookie) {
		return false
	}
	want := c.GetHeader(csrfHeaderName)
	if want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie), []byte(want)) == 1
}

// validCSRFToken rejects anything that is not a freshly minted token (64 hex
// chars): a garbled or tossed cookie is reissued instead of being echoed
// into a comparison it can never win.
func validCSRFToken(v string) bool {
	if len(v) != csrfTokenBytes*2 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}
