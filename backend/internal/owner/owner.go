// Package owner serves the owner's private stats page (BE-27): players online now and rounds played today, this week
// and in total, read from the anonymous round outcomes. It is one server-rendered HTML page with no script, behind a
// secret token (OWNER_TOKEN) the owner types once and a cookie that remembers it. Counts only: nothing on the page is
// about one player, and nothing new is collected for it (docs/owner-stats.md).
package owner

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
)

// Paths and limits.
const (
	// PagePath is the page. Without the cookie it, and every path under it, answers exactly like a route that doesn't
	// exist: the mux's plain 404. PagePath + "/" + OWNER_TOKEN sets the cookie and opens the page.
	PagePath = "/api/owner"

	cookieName   = "__Host-humai_owner" // __Host-: Secure, Path=/, no Domain, so no subdomain can set or read it
	cookieMaxAge = 365 * 24 * time.Hour
	maxFormBytes = 1 << 10

	queryTimeout = 5 * time.Second
	tableDays    = 14
)

// Live is what is happening right now, from the running server's own counters.
type Live struct {
	Online  int // open game connections
	Waiting int // players in the queue
	Rooms   int // rounds running
}

// CountSource is the analytics database (analytics.DB).
type CountSource interface {
	Counts(ctx context.Context, since time.Time) (analytics.Counts, error)
}

// Options configures the page.
type Options struct {
	Token    string         // required; the page refuses every login without one
	Location *time.Location // the owner's time zone for "today"; nil is UTC
	Counts   CountSource    // nil: analytics is off, the page shows live numbers only
	Live     func() Live    // nil: no live numbers
	Logger   *slog.Logger
	Now      func() time.Time // tests
}

// Page is the owner page's three routes.
type Page struct {
	session []byte // the cookie value: an HMAC of the token, so the cookie never holds the token itself
	token   []byte
	loc     *time.Location
	counts  CountSource
	live    func() Live
	log     *slog.Logger
	now     func() time.Time
	tmpl    *template.Template
}

// New builds the page.
func New(o Options) *Page {
	if o.Location == nil {
		o.Location = time.UTC
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	p := &Page{token: []byte(o.Token), loc: o.Location, counts: o.Counts, live: o.Live, log: o.Logger, now: o.Now,
		tmpl: template.Must(template.New("page").Parse(pageHTML))}
	mac := hmac.New(sha256.New, p.token)
	mac.Write([]byte("humai owner session v1"))
	p.session = []byte(base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	return p
}

// signedIn reports whether the request carries the session cookie.
func (p *Page) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && len(p.token) > 0 && hmac.Equal([]byte(c.Value), p.session)
}

// headers: never cached, never indexed, never framed, no script at all. Only for the signed-in page: a request without
// the cookie gets http.NotFound with nothing added, the same bytes as any unknown path.
func headers(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; "+
		"frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
}

// ServeHTTP answers PagePath and everything under it, for every method, so the mux never shows a 405 that would give
// the route away:
//
//	GET  /api/owner          the stats, with the cookie
//	POST /api/owner          sign this device out, with the cookie
//	GET  /api/owner/<token>  set the cookie and go to the page
//
// Anything else, a wrong token included, is http.NotFound.
func (p *Page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == PagePath && r.Method == http.MethodGet && p.signedIn(r):
		headers(w)
		w.WriteHeader(http.StatusOK)
		if err := p.tmpl.Execute(w, p.stats(r.Context())); err != nil {
			p.log.Warn("owner page: render failed", "err", err)
		}
	case r.URL.Path == PagePath && r.Method == http.MethodPost && p.signedIn(r):
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		headers(w)
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, Secure: true,
			HttpOnly: true, SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	case r.Method == http.MethodGet && p.tokenPath(r.URL.Path):
		headers(w)
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: string(p.session), Path: "/",
			MaxAge: int(cookieMaxAge / time.Second), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, PagePath, http.StatusSeeOther)
	default:
		http.NotFound(w, r)
	}
}

// tokenPath reports whether path is PagePath/<token>. Hashes are compared, so the time taken says nothing about how
// much of the token was right, or about its length.
func (p *Page) tokenPath(path string) bool {
	given, ok := strings.CutPrefix(path, PagePath+"/")
	if !ok || len(p.token) == 0 {
		return false
	}
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256(p.token)
	return hmac.Equal(a[:], b[:])
}
