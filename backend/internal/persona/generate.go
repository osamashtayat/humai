package persona

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the server must not depend on the host's zoneinfo for its personas' local time
)

// Profile is the bot for one round. Text fields go into the persona prompt; the pacing knobs are for the bot
// driver (BE-11). A Profile is never sent to the player (reveal_result doesn't name the persona).
type Profile struct {
	Vibe      string
	Age       int
	City      string
	Region    string
	Weekday   string // the persona's local weekday at match time
	LocalTime string // e.g. "10:40pm"
	Activity  string
	Mood      string
	Typing    string
	Quirk     string
	Interests [2]string

	Preset PresetID

	// Pacing knobs for BE-11.
	MsPerChar       [2]int  // typing speed range, ms per character
	Burstiness      float64 // chance a turn is split over 2–3 bubbles
	TypoRate        float64 // chance a reply gets one deterministic typo
	OpenerChance    float64 // chance the bot speaks first (plan §4.5: ~45%)
	SlowReplyChance float64 // chance of a noticeably slow reply (plan §0.2-6)
	EmojiAllowed    bool
}

// PresetID is the typing preset, exported for analytics and tests.
type PresetID = presetID

const (
	PresetLowercase = presetLowercase
	PresetMobile    = presetMobile
	PresetStandard  = presetStandard
)

// Vars returns the persona prompt variables (prompts.Persona).
func (p Profile) Vars() map[string]string {
	return map[string]string{
		"vibe":       p.Vibe,
		"age":        fmt.Sprint(p.Age),
		"city":       p.City,
		"weekday":    p.Weekday,
		"local_time": p.LocalTime,
		"activity":   p.Activity,
		"mood":       p.Mood,
		"typing":     p.Typing,
		"quirk":      p.Quirk,
		"interests":  p.Interests[0] + ", " + p.Interests[1],
	}
}

// Recent is what one player has met lately; the generator avoids repeating any of it.
type Recent struct {
	Cities, Vibes, Activities []string
}

// recentDepth is how many past rounds anti-repeat looks back.
const recentDepth = 3

func (r *Recent) remember(p Profile) {
	push := func(s []string, v string) []string {
		s = append(s, v)
		if len(s) > recentDepth {
			s = s[len(s)-recentDepth:]
		}
		return s
	}
	r.Cities = push(r.Cities, p.City)
	r.Vibes = push(r.Vibes, p.Vibe)
	r.Activities = push(r.Activities, p.Activity)
}

// Generate picks a coherent profile for a match at now, avoiding what recent lists. It always succeeds: when the
// anti-repeat rules leave nothing to pick, they are relaxed one at a time (activities first, then vibes, then
// cities), never the coherence rules.
func Generate(rng *rand.Rand, now time.Time, recent Recent) Profile {
	for _, relax := range []struct{ city, vibe, act bool }{{}, {act: true}, {vibe: true, act: true}, {true, true, true}} {
		if p, ok := try(rng, now, recent, relax.city, relax.vibe, relax.act); ok {
			return p
		}
	}
	panic("persona: curated lists have no coherent profile for " + now.String()) // a test covers every hour and day
}

func try(rng *rand.Rand, now time.Time, recent Recent, anyCity, anyVibe, anyAct bool) (Profile, bool) {
	cityOrder := rng.Perm(len(cities))
	for _, ci := range cityOrder {
		c := cities[ci]
		if !anyCity && slices.Contains(recent.Cities, c.name) {
			continue
		}
		local := now.In(c.loc())
		for _, vi := range rng.Perm(len(vibes)) {
			v := vibes[vi]
			if !anyVibe && slices.Contains(recent.Vibes, v.text) {
				continue
			}
			acts := fitting(local, v, recent, anyAct)
			if len(acts) == 0 {
				continue
			}
			a := acts[rng.IntN(len(acts))]
			age := v.minAge + rng.IntN(v.maxAge-v.minAge+1)
			pr, ok := pickPreset(rng, age)
			if !ok {
				continue
			}
			q, ok := pickQuirk(rng, c.region, age, pr.id)
			if !ok {
				continue
			}
			ints := rng.Perm(len(interests))
			p := Profile{
				Vibe: v.text, Age: age, City: c.name, Region: c.region,
				Weekday: local.Weekday().String(), LocalTime: clock(local),
				Activity: a.text, Mood: moods[rng.IntN(len(moods))],
				Typing: pr.describe, Quirk: q.text, Interests: [2]string{interests[ints[0]], interests[ints[1]]},
				Preset: pr.id, MsPerChar: pr.msPerChar, Burstiness: pr.burstiness, TypoRate: pr.typoRate,
				OpenerChance: 0.45, SlowReplyChance: 0.12, EmojiAllowed: pr.emoji,
			}
			if strings.Contains(p.Mood, "tired") || strings.Contains(p.Mood, "sleepy") {
				p.SlowReplyChance = 0.2
				p.MsPerChar[1] += 10
			}
			return p, true
		}
	}
	return Profile{}, false
}

// fitting returns the activities that suit the local hour, the day of the week and the vibe.
func fitting(local time.Time, v vibe, recent Recent, anyAct bool) []activity {
	weekend := local.Weekday() == time.Saturday || local.Weekday() == time.Sunday
	var out []activity
	for _, a := range activities {
		if !a.hours[local.Hour()] ||
			(a.days == weekdayOnly && weekend) || (a.days == weekendOnly && !weekend) ||
			(a.needs != "" && !slices.Contains(v.tags, a.needs)) ||
			(a.never != "" && slices.Contains(v.tags, a.never)) ||
			(!anyAct && slices.Contains(recent.Activities, a.text)) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func pickPreset(rng *rand.Rand, age int) (preset, bool) {
	var ok []preset
	total := 0
	for _, p := range presets {
		if age >= p.minAge && age <= p.maxAge {
			ok = append(ok, p)
			total += p.weight
		}
	}
	if total == 0 {
		return preset{}, false
	}
	n := rng.IntN(total)
	for _, p := range ok {
		if n < p.weight {
			return p, true
		}
		n -= p.weight
	}
	return ok[len(ok)-1], true
}

func pickQuirk(rng *rand.Rand, region string, age int, pr presetID) (quirk, bool) {
	var ok []quirk
	for _, q := range quirks {
		if (len(q.regions) == 0 || slices.Contains(q.regions, region)) && age >= q.minAge &&
			(q.maxAge == 0 || age <= q.maxAge) && (len(q.presets) == 0 || slices.Contains(q.presets, pr)) {
			ok = append(ok, q)
		}
	}
	if len(ok) == 0 {
		return quirk{}, false
	}
	return ok[rng.IntN(len(ok))], true
}

//archcheck:allow package-state: read-only curated data, never written after package init
var locations = func() map[string]*time.Location {
	m := map[string]*time.Location{}
	for _, c := range cities {
		loc, err := time.LoadLocation(c.tz)
		if err != nil {
			panic("persona: time zone " + c.tz + ": " + err.Error())
		}
		m[c.tz] = loc
	}
	return m
}()

func (c city) loc() *time.Location { return locations[c.tz] }

// clock formats like a person would say it: "10:40pm", rounded down to 5 minutes.
func clock(t time.Time) string {
	h, m := t.Hour(), t.Minute()/5*5
	suffix := "am"
	if h >= 12 {
		suffix = "pm"
	}
	h %= 12
	if h == 0 {
		h = 12
	}
	return fmt.Sprintf("%d:%02d%s", h, m, suffix)
}
