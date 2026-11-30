package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
)

// pageKind selects the visual treatment of the loopback confirmation page.
type pageKind int

const (
	pageSuccess pageKind = iota
	pageFailure
)

// scrubScript removes the callback query string (which carries the session
// token or authorization code) from the address bar and history. It is pinned
// in the page's Content-Security-Policy by hash.
const scrubScript = `if (window.history && history.replaceState) { history.replaceState(null, "", location.pathname); }`

// callbackCSS mirrors the rtmx.ai design tokens (rtmx.ai/src/styles/custom.css):
// dark-only, emerald accent, #171717 cards on #0a0a0a. It is inlined because the
// page is served from the loopback interface and must not depend on the network.
const callbackCSS = `
:root {
  --rtmx-emerald: #10b981;
  --rtmx-emerald-light: #6ee7b7;
  --rtmx-bg: #0a0a0a;
  --rtmx-bg-card: #171717;
  --rtmx-bg-elevated: #1f1f1f;
  --rtmx-border: #262626;
  --rtmx-border-hover: #404040;
  --rtmx-text: #f9fafb;
  --rtmx-text-muted: #9ca3af;
  --rtmx-text-dim: #6b7280;
  --rtmx-error: #f87171;
  color-scheme: dark;
}
* { box-sizing: border-box; }
html, body { margin: 0; min-height: 100%; }
body {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--rtmx-bg);
  color: var(--rtmx-text);
  font-family: ui-sans-serif, system-ui, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
  line-height: 1.6;
  -webkit-font-smoothing: antialiased;
}
.bar {
  display: flex;
  align-items: center;
  gap: 0.6rem;
  padding: 0.5rem 1.25rem;
  min-height: 3.25rem;
  background: var(--rtmx-bg-card);
  border-bottom: 1px solid var(--rtmx-border);
}
.bar a { display: inline-flex; align-items: center; gap: 0.6rem; color: var(--rtmx-text); text-decoration: none; font-weight: 700; letter-spacing: 0.02em; }
.bar svg { display: block; }
main { flex: 1; display: flex; align-items: center; justify-content: center; padding: 2rem 1.25rem; }
.card {
  width: 100%;
  max-width: 28rem;
  padding: 2.25rem 2rem;
  text-align: center;
  background: var(--rtmx-bg-card);
  border: 1px solid var(--rtmx-border);
  border-radius: 0.75rem;
}
.mark {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 3.5rem;
  height: 3.5rem;
  margin-bottom: 1.25rem;
  border-radius: 50%;
  border: 1px solid var(--rtmx-emerald);
  background: color-mix(in srgb, var(--rtmx-emerald) 14%, var(--rtmx-bg-card));
  color: var(--rtmx-emerald-light);
}
.failure .mark {
  border-color: var(--rtmx-error);
  background: color-mix(in srgb, var(--rtmx-error) 14%, var(--rtmx-bg-card));
  color: var(--rtmx-error);
}
h1 {
  margin: 0 0 0.75rem;
  font-size: 1.75rem;
  font-weight: 700;
  line-height: 1.2;
  background: linear-gradient(135deg, var(--rtmx-emerald) 0%, var(--rtmx-emerald-light) 100%);
  -webkit-background-clip: text;
  -webkit-text-fill-color: transparent;
  background-clip: text;
}
.failure h1 { background: none; -webkit-text-fill-color: var(--rtmx-error); color: var(--rtmx-error); }
p { margin: 0; color: var(--rtmx-text-muted); font-size: 1rem; }
.reason {
  margin: 1.25rem 0 0;
  padding: 0.75rem 1rem;
  text-align: left;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Liberation Mono', monospace;
  font-size: 0.85rem;
  color: var(--rtmx-text);
  background: var(--rtmx-bg);
  border: 1px solid var(--rtmx-border);
  border-radius: 0.5rem;
  overflow-wrap: anywhere;
}
.hint { margin-top: 1.25rem; font-size: 0.9rem; color: var(--rtmx-text-dim); }
code {
  padding: 0.1rem 0.4rem;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Liberation Mono', monospace;
  font-size: 0.85em;
  color: var(--rtmx-emerald-light);
  background: var(--rtmx-bg-elevated);
  border: 1px solid var(--rtmx-border);
  border-radius: 0.25rem;
}
footer { padding: 1rem 1.25rem 1.5rem; text-align: center; font-size: 0.8rem; color: var(--rtmx-text-dim); }
footer a { color: var(--rtmx-text-muted); text-decoration: none; border-bottom: 1px solid var(--rtmx-border-hover); }
footer a:hover { color: var(--rtmx-emerald-light); border-bottom-color: var(--rtmx-emerald); }
`

const callbackLogo = `<svg width="28" height="28" viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">` +
	`<rect width="32" height="32" rx="6" fill="#1e293b"/>` +
	`<path d="M8 10h4v12H8V10z" fill="#0ea5e9"/>` +
	`<path d="M14 10h4v6h-4V10z" fill="#22c55e"/>` +
	`<path d="M20 10h4v12h-4V10z" fill="#0ea5e9"/>` +
	`<path d="M14 18h4v4h-4v-4z" fill="#f59e0b"/></svg>`

const callbackPageSource = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<meta name="referrer" content="no-referrer">
<title>{{.Title}} | RTMX</title>
<style>` + callbackCSS + `</style>
</head>
<body class="{{.Class}}">
<header class="bar"><a href="https://rtmx.ai" rel="noopener noreferrer">` + callbackLogo + `<span>RTMX</span></a></header>
<main>
<section class="card" role="status">
<div class="mark">{{if .Failure}}` +
	`<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>` +
	`{{else}}` +
	`<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5"/></svg>` +
	`{{end}}</div>
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{if .Reason}}<div class="reason">{{.Reason}}</div>{{end}}
{{if .Failure}}<p class="hint">Run <code>rtmx auth login</code> in your terminal to try again.</p>{{else}}<p class="hint">You can close this tab.</p>{{end}}
</section>
</main>
<footer><a href="https://rtmx.ai" rel="noopener noreferrer">rtmx.ai</a></footer>
<script>` + scrubScript + `</script>
</body>
</html>
`

var callbackPage = template.Must(template.New("callback").Parse(callbackPageSource))

// callbackCSP locks the page down: styles are inline, images are data URIs, and
// the single inline script is pinned by hash.
var callbackCSP = func() string {
	sum := sha256.Sum256([]byte(scrubScript))
	return "default-src 'none'; style-src 'unsafe-inline'; img-src data:; " +
		"script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; " +
		"frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
}()

// writeCallbackPage renders the themed loopback confirmation page. For
// failures, detail is shown as an escaped reason; for success it is the body
// copy.
func writeCallbackPage(w http.ResponseWriter, status int, kind pageKind, title, detail string) {
	data := struct {
		Title, Message, Reason, Class string
		Failure                       bool
	}{Title: title, Class: "success"}
	if kind == pageFailure {
		data.Failure = true
		data.Class = "failure"
		data.Message = "RTMX could not complete the sign-in."
		data.Reason = detail
	} else {
		data.Message = detail
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", callbackCSP)
	w.WriteHeader(status)
	_ = callbackPage.Execute(w, data)
}
