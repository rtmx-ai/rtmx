package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// The loopback confirmation page is the first thing a user sees after OAuth.
// It must carry the rtmx.ai dark theme, be fully self-contained (127.0.0.1,
// no network), and never leak the session token it was called with.

func renderPage(t *testing.T, status int, kind pageKind, title, detail string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	writeCallbackPage(rr, status, kind, title, detail)
	return rr
}

func TestCallbackPageCarriesSiteTheme(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	rr := renderPage(t, http.StatusOK, pageSuccess, "Signed in to RTMX", "Return to your terminal.")
	body := rr.Body.String()

	if ct := rr.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	for _, want := range []string{
		"<!doctype html>", `<meta name="viewport"`, "<title>Signed in to RTMX",
		"<svg",                                                                      // inline logo
		"#0a0a0a", "#171717", "#262626", "#10b981", "#6ee7b7", "#f9fafb", "#9ca3af", // site tokens
		"Signed in to RTMX", "Return to your terminal.", "rtmx.ai",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestCallbackPageIsSelfContained(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	body := renderPage(t, http.StatusOK, pageSuccess, "t", "d").Body.String()
	for _, banned := range []string{`src="http`, `href="http://`, "url(http", "@import", "<link", "<iframe", "fonts.googleapis"} {
		if strings.Contains(body, banned) {
			t.Errorf("page references an external resource: %q", banned)
		}
	}
	// The only absolute link allowed is the site itself.
	for _, m := range regexp.MustCompile(`href="(https://[^"]+)"`).FindAllStringSubmatch(body, -1) {
		if m[1] != "https://rtmx.ai" {
			t.Errorf("unexpected link %q", m[1])
		}
	}
}

func TestCallbackPageSecurityHeaders(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	h := renderPage(t, http.StatusOK, pageSuccess, "t", "d").Header()
	if h.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", h.Get("Cache-Control"))
	}
	if h.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", h.Get("Referrer-Policy"))
	}
	if h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", h.Get("X-Content-Type-Options"))
	}
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "style-src 'unsafe-inline'", "img-src data:", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q missing %q", csp, want)
		}
	}
}

func TestCallbackPageScrubsTokenFromAddressBarWithPinnedScript(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	rr := renderPage(t, http.StatusOK, pageSuccess, "t", "d")
	body := rr.Body.String()
	m := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("page must scrub the callback query string from the address bar")
	}
	if !strings.Contains(m[1], "history.replaceState") {
		t.Errorf("script = %q", m[1])
	}
	sum := sha256.Sum256([]byte(m[1]))
	pin := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src "+pin) {
		t.Errorf("CSP %q does not pin the inline script as %s", csp, pin)
	}
}

func TestCallbackPageEscapesUntrustedDetail(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	rr := renderPage(t, http.StatusBadRequest, pageFailure, "Sign-in failed", `<script>alert(1)</script>`)
	body := rr.Body.String()
	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d", rr.Code)
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("provider-supplied error text must be HTML-escaped")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("escaped detail missing from page")
	}
	if !strings.Contains(body, "rtmx auth login") {
		t.Errorf("failure page should tell the user how to retry")
	}
}

func TestCallbackHandlersServeThemedPages(t *testing.T) {
	rtmx.Req(t, "REQ-GO-040")

	ch := make(chan callbackResult, 1)
	rr := httptest.NewRecorder()
	callbackHandler("s", ch).ServeHTTP(rr, httptest.NewRequest("GET", "/callback?code=c&state=s", nil))
	if !strings.Contains(rr.Body.String(), "#10b981") || !strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
		t.Errorf("oidc success page is not themed HTML: %q %s", rr.Header().Get("Content-Type"), rr.Body.String())
	}

	ch = make(chan callbackResult, 1)
	rr = httptest.NewRecorder()
	callbackHandler("s", ch).ServeHTTP(rr, httptest.NewRequest("GET", "/callback?code=c&state=bad", nil))
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "#10b981") {
		t.Errorf("oidc failure page: status %d", rr.Code)
	}

	mch := make(chan managedHandoff, 1)
	rr = httptest.NewRecorder()
	managedCallbackHandler(mch).ServeHTTP(rr, httptest.NewRequest("GET", "/callback?session_token=tok&email=a@b.c", nil))
	if !strings.Contains(rr.Body.String(), "Signed in to RTMX") || !strings.Contains(rr.Body.String(), "#10b981") {
		t.Errorf("managed success page is not themed: %s", rr.Body.String())
	}

	mch = make(chan managedHandoff, 1)
	rr = httptest.NewRecorder()
	managedCallbackHandler(mch).ServeHTTP(rr, httptest.NewRequest("GET", "/callback?error=access_denied&error_description=%3Cb%3Ex%3C/b%3E", nil))
	if strings.Contains(rr.Body.String(), "<b>x</b>") || !strings.Contains(rr.Body.String(), "access_denied") && !strings.Contains(rr.Body.String(), "&lt;b&gt;") {
		t.Errorf("managed failure page must escape and show the provider reason: %s", rr.Body.String())
	}

	mch = make(chan managedHandoff, 1)
	rr = httptest.NewRecorder()
	managedCallbackHandler(mch).ServeHTTP(rr, httptest.NewRequest("GET", "/callback", nil))
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "#10b981") {
		t.Errorf("missing-token page should be themed HTML with 400, got %d", rr.Code)
	}
}
