package owner

import (
	"context"
	"fmt"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
)

// view is what the template shows.
type view struct {
	Updated  string
	Zone     string
	HasLive  bool
	Live     Live
	HasDB    bool
	Error    bool
	Today    period
	Week     period
	Month    period
	AllTime  period
	Periods  []period // the four above, in order
	Days     []day
	MaxRound int // the busiest day in the table, for the bar widths
}

// period sums player-rounds over a span of days.
type period struct {
	Label  string
	Rounds int // player-rounds: one per player per round
	Games  int // rounds: an AI round is one player-round, a human pair is two
	AI     int
}

type day struct {
	Label    string
	Rounds   int
	Games    int
	AIShare  string // "62%", or "–" with no rounds
	Accuracy string // right guesses of the rounds with a guess
	Bar      int    // 0 to 100
}

func (p period) add(c analytics.HourCount) period {
	p.Rounds += c.AI + c.Human
	p.AI += c.AI
	return p
}

func (p period) done() period {
	p.Games = p.AI + (p.Rounds-p.AI+1)/2
	return p
}

func pct(k, n int) string {
	if n == 0 {
		return "–"
	}
	return fmt.Sprintf("%d%%", (100*k+n/2)/n)
}

// stats builds the view: the live counters, then the database's per-hour rows bucketed into the owner's days.
func (p *Page) stats(ctx context.Context) view {
	now := p.now().In(p.loc)
	v := view{Updated: now.Format("Mon 2 Jan, 15:04"), Zone: p.loc.String(), HasDB: p.counts != nil}
	if p.live != nil {
		v.HasLive, v.Live = true, p.live()
	}
	if p.counts == nil {
		return v
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, p.loc)
	monthStart := today.AddDate(0, 0, -29)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	c, err := p.counts.Counts(ctx, monthStart)
	if err != nil {
		p.log.Warn("owner page: counts failed", "err", err)
		v.Error = true
		return v
	}

	type sums struct{ ai, human, voted, correct int }
	byDay := map[string]*sums{}
	v.Today.Label, v.Week.Label, v.Month.Label, v.AllTime.Label = "Today", "Last 7 days", "Last 30 days", "All time"
	weekStart := today.AddDate(0, 0, -6)
	for _, h := range c.Hours {
		t := h.Hour.In(p.loc)
		if t.Before(monthStart) {
			continue // the query rounds down to the UTC hour; a half-hour time zone can start mid-hour
		}
		v.Month = v.Month.add(h)
		if !t.Before(weekStart) {
			v.Week = v.Week.add(h)
		}
		if !t.Before(today) {
			v.Today = v.Today.add(h)
		}
		k := t.Format(time.DateOnly)
		s := byDay[k]
		if s == nil {
			s = &sums{}
			byDay[k] = s
		}
		s.ai, s.human, s.voted, s.correct = s.ai+h.AI, s.human+h.Human, s.voted+h.Voted, s.correct+h.Correct
	}
	v.AllTime.Rounds, v.AllTime.AI = c.TotalAI+c.TotalHuman, c.TotalAI
	v.Today, v.Week, v.Month, v.AllTime = v.Today.done(), v.Week.done(), v.Month.done(), v.AllTime.done()
	v.Periods = []period{v.Today, v.Week, v.Month, v.AllTime}

	for i := range tableDays {
		d := today.AddDate(0, 0, -i)
		s := byDay[d.Format(time.DateOnly)]
		if s == nil {
			s = &sums{}
		}
		row := day{Label: d.Format("Mon 2 Jan"), Rounds: s.ai + s.human, AIShare: pct(s.ai, s.ai+s.human),
			Accuracy: pct(s.correct, s.voted)}
		row.Games = s.ai + (s.human+1)/2
		v.MaxRound = max(v.MaxRound, row.Rounds)
		v.Days = append(v.Days, row)
	}
	for i := range v.Days {
		if v.MaxRound > 0 {
			v.Days[i].Bar = 100 * v.Days[i].Rounds / v.MaxRound
		}
	}
	return v
}

// pageHTML is the whole page: no script, inline styles only (the CSP allows nothing else), readable on a phone, and it
// reloads itself every minute.
const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<meta http-equiv="refresh" content="60">
<meta name="color-scheme" content="light dark">
<title>HUMAI · players</title>
<style>
:root { --bg:#f6f6f4; --card:#fff; --ink:#1b1b1b; --muted:#6b6b6b; --line:#e4e4e0; --bar:#4b7bec; }
@media (prefers-color-scheme: dark) { :root { --bg:#121212; --card:#1d1d1d; --ink:#f0f0f0; --muted:#9a9a9a; --line:#2c2c2c; --bar:#6e95f5; } }
* { box-sizing: border-box; }
body { margin:0; background:var(--bg); color:var(--ink); font:16px/1.4 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
main { max-width:720px; margin:0 auto; padding:20px 16px 40px; }
h1 { font-size:22px; margin:0 0 2px; }
h2 { font-size:15px; color:var(--muted); font-weight:600; margin:24px 0 8px; text-transform:uppercase; letter-spacing:.04em; }
.sub { color:var(--muted); font-size:14px; margin:0; }
.grid { display:grid; grid-template-columns:repeat(auto-fit, minmax(150px, 1fr)); gap:10px; }
.card { background:var(--card); border:1px solid var(--line); border-radius:12px; padding:12px 14px; }
.num { font-size:30px; font-weight:700; font-variant-numeric:tabular-nums; }
.lbl { color:var(--muted); font-size:13px; }
.live { grid-template-columns:repeat(3, 1fr); }
.live .num { color:#1f9d55; }
@media (max-width: 520px) { .barcell { display:none; } th, td { padding:8px 6px; } }
table { width:100%; border-collapse:collapse; background:var(--card); border:1px solid var(--line); border-radius:12px; overflow:hidden; font-variant-numeric:tabular-nums; }
th, td { padding:8px 10px; text-align:right; border-bottom:1px solid var(--line); font-size:14px; }
th:first-child, td:first-child { text-align:left; white-space:nowrap; }
th { color:var(--muted); font-weight:600; font-size:12px; }
tr:last-child td { border-bottom:0; }
.barcell { width:30%; }
.bar { height:8px; background:var(--bar); border-radius:4px; }
.note { color:var(--muted); font-size:13px; margin-top:16px; }
.err { background:#fde8e8; color:#9b1c1c; border-radius:8px; padding:10px; }
form { margin-top:24px; }
button { font:inherit; font-size:14px; padding:6px 12px; border-radius:8px; border:1px solid var(--line); background:var(--card); color:var(--muted); }
</style>
</head>
<body>
<main>
<h1>HUMAI players</h1>
<p class="sub">{{.Updated}} ({{.Zone}}) · refreshes every minute</p>
{{if .HasLive}}
<h2>Right now</h2>
<div class="grid live">
<div class="card"><div class="num">{{.Live.Online}}</div><div class="lbl">players on the site</div></div>
<div class="card"><div class="num">{{.Live.Rooms}}</div><div class="lbl">rounds running</div></div>
<div class="card"><div class="num">{{.Live.Waiting}}</div><div class="lbl">waiting for a partner</div></div>
</div>
{{end}}
{{if not .HasDB}}
<p class="note">Analytics is off on this server (ANALYTICS_DB=off), so there are no totals.</p>
{{else if .Error}}
<h2>Rounds played</h2>
<p class="err">The numbers couldn't be read just now. The server log says why.</p>
{{else}}
<h2>Rounds played</h2>
<div class="grid">
{{range .Periods}}<div class="card"><div class="num">{{.Rounds}}</div><div class="lbl">{{.Label}} · {{.Games}} games</div></div>
{{end}}
</div>
<h2>Last 14 days</h2>
<table>
<tr><th>Day</th><th>Rounds</th><th>Games</th><th>vs AI</th><th>Guessed right</th><th class="barcell"></th></tr>
{{range .Days}}<tr><td>{{.Label}}</td><td>{{.Rounds}}</td><td>{{.Games}}</td><td>{{.AIShare}}</td><td>{{.Accuracy}}</td><td class="barcell"><div class="bar" style="width:{{.Bar}}%"></div></td></tr>
{{end}}
</table>
<p class="note"><b>Rounds</b> counts each player's round once, so it is how many times someone played. <b>Games</b> counts
a human pair once. Players are anonymous, so this can't tell how many different people played; Cloudflare's dashboard
shows unique visitors (Analytics &amp; Logs → Traffic).</p>
{{end}}
<form method="post"><button type="submit">Sign this device out</button></form>
</main>
</body>
</html>
`
