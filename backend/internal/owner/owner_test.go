package owner

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
)

const token = "0123456789abcdef0123456789abcdef0123456789abcdef"

type fakeCounts struct {
	c     analytics.Counts
	err   error
	since time.Time
}

func (f *fakeCounts) Counts(_ context.Context, since time.Time) (analytics.Counts, error) {
	f.since = since
	return f.c, f.err
}

func newPage(t *testing.T, tok string, counts CountSource, now time.Time) *Page {
	t.Helper()
	amman, err := time.LoadLocation("Asia/Amman")
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Token: tok, Location: amman, Counts: counts, Now: func() time.Time { return now },
		Live: func() Live { return Live{Online: 7, Waiting: 1, Rooms: 3} }})
}

func do(h http.Handler, method, path, cookie string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// sameAsNotFound: status, headers and body exactly as http.NotFound, which is what the mux sends for an unknown path.
func sameAsNotFound(t *testing.T, name string, got *httptest.ResponseRecorder) {
	t.Helper()
	want := do(http.HandlerFunc(http.NotFound), "GET", "/api/nothing-here", "")
	if got.Code != want.Code || got.Body.String() != want.Body.String() || len(got.Header()) != len(want.Header()) {
		t.Fatalf("%s: %d %v %q, want %d %v %q", name, got.Code, got.Header(), got.Body, want.Code, want.Header(), want.Body)
	}
	for k := range want.Header() {
		if got.Header().Get(k) != want.Header().Get(k) {
			t.Fatalf("%s: header %s = %q, want %q", name, k, got.Header().Get(k), want.Header().Get(k))
		}
	}
}

func signIn(t *testing.T, p *Page) string {
	t.Helper()
	rec := do(p, "GET", PagePath+"/"+token, "")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != PagePath {
		t.Fatalf("token path = %d %v", rec.Code, rec.Header())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != cookieName || !cookies[0].Secure || !cookies[0].HttpOnly ||
		cookies[0].Path != "/" || cookies[0].MaxAge < 300*24*3600 {
		t.Fatalf("cookie = %+v", cookies)
	}
	if strings.Contains(cookies[0].Value, token) {
		t.Fatal("the cookie holds the token itself")
	}
	return cookies[0].Name + "=" + cookies[0].Value
}

func TestStrangersGetAPlain404(t *testing.T) {
	p := newPage(t, token, &fakeCounts{}, time.Now())
	for _, c := range []struct{ method, path, cookie string }{
		{"GET", PagePath, ""},
		{"HEAD", PagePath, ""},
		{"POST", PagePath, ""},
		{"DELETE", PagePath, ""},
		{"GET", PagePath + "/", ""},
		{"GET", PagePath + "/wrong", ""},
		{"GET", PagePath + "/" + token[:len(token)-1], ""},
		{"GET", PagePath + "/" + token + "x", ""},
		{"GET", PagePath + "/" + token + "/", ""},
		{"POST", PagePath + "/" + token, ""},
		{"GET", PagePath, cookieName + "=forged"},
		{"GET", PagePath, cookieName + "=" + token},
	} {
		sameAsNotFound(t, c.method+" "+c.path+" "+c.cookie, do(p, c.method, c.path, c.cookie))
	}
}

func TestNoTokenNoPage(t *testing.T) {
	p := newPage(t, "", &fakeCounts{}, time.Now())
	sameAsNotFound(t, "empty token path", do(p, "GET", PagePath+"/", ""))
	sameAsNotFound(t, "page", do(p, "GET", PagePath, cookieName+"="+string(p.session)))
}

func TestOwnerSeesTheNumbers(t *testing.T) {
	// 2026-12-14 15:30 UTC is 18:30 in Amman (UTC+3), so Amman's "today" began at 21:00 UTC the day before.
	now := time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC)
	hour := func(s string) time.Time { t, _ := time.Parse(analytics.HourFormat, s); return t }
	f := &fakeCounts{c: analytics.Counts{TotalAI: 500, TotalHuman: 1000, Hours: []analytics.HourCount{
		{Hour: hour("2026-12-07T20"), AI: 9, Human: 0},                       // 23:00 Dec 7 in Amman: before the week (from Dec 8)
		{Hour: hour("2026-12-12T10"), AI: 2, Human: 4, Voted: 6, Correct: 3}, // Dec 12
		{Hour: hour("2026-12-13T20"), AI: 1, Human: 2, Voted: 2, Correct: 2}, // 23:00 Dec 13 in Amman: yesterday
		{Hour: hour("2026-12-13T21"), AI: 3, Human: 2, Voted: 4, Correct: 1}, // 00:00 Dec 14 in Amman: today
		{Hour: hour("2026-12-14T15"), AI: 1, Human: 0},                       // today
	}}}
	p := newPage(t, token, f, now)
	cookie := signIn(t, p)
	rec := do(p, "GET", PagePath, cookie)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("page = %d %v", rec.Code, rec.Header())
	}
	if want := time.Date(2026, 11, 15, 0, 0, 0, 0, p.loc); !f.since.Equal(want) {
		t.Errorf("since = %v, want %v", f.since, want)
	}
	v := p.stats(context.Background())
	check := func(name string, got period, rounds, games int) {
		t.Helper()
		if got.Rounds != rounds || got.Games != games {
			t.Errorf("%s = %d rounds %d games, want %d %d", name, got.Rounds, got.Games, rounds, games)
		}
	}
	check("today", v.Today, 6, 5)   // AI 4, human 2 → 4 + 1
	check("week", v.Week, 15, 11)   // AI 7, human 8 → 7 + 4
	check("month", v.Month, 24, 20) // + Dec 8's 9 AI rounds
	check("all", v.AllTime, 1500, 1000)
	if len(v.Days) != tableDays || v.Days[0].Label != "Mon 14 Dec" || v.Days[0].Rounds != 6 ||
		v.Days[0].AIShare != "67%" || v.Days[0].Accuracy != "25%" || v.Days[1].Rounds != 3 || v.Days[2].Accuracy != "50%" {
		t.Errorf("days = %+v", v.Days[:3])
	}
	body := rec.Body.String()
	for _, want := range []string{"players on the site", ">7<", "1500", "Last 14 days", "Asia/Amman"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "<script") {
		t.Error("the page has a script")
	}

	rec = do(p, "POST", PagePath, cookie)
	if rec.Code != http.StatusSeeOther || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("sign out = %d %v", rec.Code, rec.Result().Cookies())
	}
}

func TestCountsFailOrOff(t *testing.T) {
	p := newPage(t, token, &fakeCounts{err: errors.New("disk")}, time.Now())
	if rec := do(p, "GET", PagePath, signIn(t, p)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "couldn't be read") {
		t.Fatalf("failed counts = %d %s", rec.Code, rec.Body)
	}
	p = newPage(t, token, nil, time.Now())
	if rec := do(p, "GET", PagePath, signIn(t, p)); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Analytics is off") {
		t.Fatalf("no db = %d %s", rec.Code, rec.Body)
	}
}
