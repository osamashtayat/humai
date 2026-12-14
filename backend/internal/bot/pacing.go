package bot

import "time"

// Pacing is how fast the bot answers, modelled on a person chatting on a phone (BE-26). A turn goes:
//
//	the player's last message → settle (they may send more) → read the new messages → think → type each bubble
//
// The model call starts when the turn does, so its latency hides inside reading and thinking; when it runs longer,
// the typing indicator shows while it waits and that time counts as typing. Typing speed comes from the persona
// (about 30 to 55 words a minute), scaled by TypingSpeed. Every draw comes from the room's seeded rng, so a round
// replays the same timings. Zero fields take DefaultPacing's values.
type Pacing struct {
	// TypingSpeed multiplies the persona's typing speed: 1 is the persona's own, 2 types twice as fast.
	TypingSpeed float64
	// ReadPerChar is the reading time per character of the player's unread messages (±20%), kept within
	// [ReadMin, ReadMax].
	ReadPerChar      time.Duration
	ReadMin, ReadMax time.Duration
	// ThinkMin and ThinkMax bound the pause between reading and the first keystroke.
	ThinkMin, ThinkMax time.Duration
	// MinReply is the soonest a reply's first bubble arrives after the player's last message.
	MinReply time.Duration
	// MaxTyping caps the typing time of one bubble, so a long bubble doesn't eat the two-minute round.
	MaxTyping time.Duration
}

// DefaultPacing: a short message ("hi, where are you from?") gets its first bubble about 6 to 12 s later, a
// one-word answer never sooner than 4 s.
func DefaultPacing() Pacing {
	return Pacing{
		TypingSpeed: 1,
		ReadPerChar: 40 * time.Millisecond, // ≈ 300 words a minute, skimming chat on a screen
		ReadMin:     800 * time.Millisecond,
		ReadMax:     5 * time.Second,
		ThinkMin:    time.Second,
		ThinkMax:    3 * time.Second,
		MinReply:    4 * time.Second,
		MaxTyping:   18 * time.Second,
	}
}

// withDefaults fills the zero fields from DefaultPacing.
func (p Pacing) withDefaults() Pacing {
	d := DefaultPacing()
	set := func(v *time.Duration, def time.Duration) {
		if *v <= 0 {
			*v = def
		}
	}
	if p.TypingSpeed <= 0 {
		p.TypingSpeed = d.TypingSpeed
	}
	set(&p.ReadPerChar, d.ReadPerChar)
	set(&p.ReadMin, d.ReadMin)
	set(&p.ReadMax, d.ReadMax)
	set(&p.ThinkMin, d.ThinkMin)
	set(&p.ThinkMax, d.ThinkMax)
	set(&p.MinReply, d.MinReply)
	set(&p.MaxTyping, d.MaxTyping)
	p.ReadMax = max(p.ReadMax, p.ReadMin)
	p.ThinkMax = max(p.ThinkMax, p.ThinkMin)
	return p
}
