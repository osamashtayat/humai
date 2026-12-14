package bot

import (
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/persona"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

func TestPacingDefaults(t *testing.T) {
	if got := (Pacing{}).withDefaults(); got != DefaultPacing() {
		t.Fatalf("zero pacing = %+v", got)
	}
	got := Pacing{TypingSpeed: 2, ThinkMin: 5 * time.Second, ThinkMax: time.Second}.withDefaults()
	if got.TypingSpeed != 2 || got.ThinkMax != 5*time.Second || got.MinReply != DefaultPacing().MinReply {
		t.Fatalf("partial pacing = %+v", got)
	}
}

// Reading scales with what the player wrote and stays within its bounds.
func TestDriverReading(t *testing.T) {
	d := &Driver{rng: rand.New(rand.NewPCG(1, 2)), pacing: DefaultPacing()}
	pace := d.pacing
	for range 100 {
		if got := d.reading(0); got != pace.ReadMin {
			t.Fatalf("nothing to read: %v", got)
		}
		if got := d.reading(1000); got != pace.ReadMax {
			t.Fatalf("a wall of text: %v", got)
		}
		// 60 runes × 40 ms = 2.4 s, ±20%.
		if got := d.reading(60); got < 1920*time.Millisecond || got > 2880*time.Millisecond {
			t.Fatalf("60 runes: %v", got)
		}
	}
}

// Typing follows the persona's speed, scaled by TypingSpeed and capped by MaxTyping.
func TestDriverTypingScale(t *testing.T) {
	p := quietProfile()
	p.MsPerChar = [2]int{300, 300}
	for _, tc := range []struct {
		speed  float64
		text   string
		lo, hi time.Duration
	}{
		{1, "where are you from", 4590 * time.Millisecond, 6210 * time.Millisecond}, // 18 × 300 ms ± 15%
		{2, "where are you from", 2295 * time.Millisecond, 3105 * time.Millisecond},
		{1, string(make([]rune, 200)), DefaultPacing().MaxTyping, DefaultPacing().MaxTyping},
	} {
		d := &Driver{rng: rand.New(rand.NewPCG(3, 4)), profile: p, pacing: Pacing{TypingSpeed: tc.speed}.withDefaults()}
		for range 50 {
			if got := d.typing(tc.text); got < tc.lo || got > tc.hi {
				t.Fatalf("speed %v, %d runes: %v", tc.speed, len([]rune(tc.text)), got)
			}
		}
	}
}

// Every persona types like a person on a phone: about 30 to 55 words a minute (5 characters a word).
func TestPersonaTypingSpeedIsHuman(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 9))
	for i := range 500 {
		p := persona.Generate(rng, time.Date(2026, 12, 14, i%24, 0, 0, 0, time.UTC), persona.Recent{})
		for _, ms := range p.MsPerChar {
			if wpm := 60000.0 / float64(ms*5); wpm < 28 || wpm > 56 {
				t.Fatalf("persona %d (%v): %d ms per char is %.0f wpm", i, p.Preset, ms, wpm)
			}
		}
	}
}

// However fast the model and however short the answer, the first bubble comes MinReply after the player's message.
func TestDriverReplyFloor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for seed := range uint64(20) {
			m := &model{delay: 10 * time.Millisecond, replies: []string{"ok"}}
			r := start(t, m, quietProfile(), seed)
			r.say("hi")
			said := time.Now()
			time.Sleep(time.Minute)
			synctest.Wait()
			r.mu.Lock()
			var sent time.Time
			for i, ev := range r.acts {
				if _, ok := ev.(protocol.ChatMessage); ok {
					sent = r.at[i]
					break
				}
			}
			r.mu.Unlock()
			if sent.IsZero() || sent.Sub(said) < DefaultPacing().MinReply {
				t.Fatalf("seed %d: answered after %v", seed, sent.Sub(said))
			}
			r.stop()
		}
	})
}

// A slow model: the typing indicator goes on after reading and thinking, and that time counts as typing, so the
// bubble follows the model's answer closely instead of being typed all over again.
func TestDriverSlowModelCountsAsTyping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for seed := range uint64(10) {
			m := &model{delay: 8 * time.Second, replies: []string{"thats a long one honestly"}} // 25 × 50 ms ≈ 1.25 s
			r := start(t, m, quietProfile(), seed)
			r.say("hi")
			time.Sleep(time.Minute)
			synctest.Wait()
			m.mu.Lock()
			answered := m.at[0].Add(m.delay)
			m.mu.Unlock()
			r.mu.Lock()
			var sent time.Time
			for i, ev := range r.acts {
				if _, ok := ev.(protocol.ChatMessage); ok {
					sent = r.at[i]
				}
			}
			r.mu.Unlock()
			if after := sent.Sub(answered); after < typingFloor || after > typingFloor+pauseMax {
				t.Fatalf("seed %d: sent %v after the model answered", seed, after)
			}
			r.stop()
		}
	})
}
