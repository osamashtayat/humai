package persona

// The curated lists. Each entry carries the constraints the generator checks; keep them small and plausible
// rather than many and odd. Region codes: uk, ie, us, ca, au, nz.

type city struct {
	name, region, tz string
}

//archcheck:allow package-state: read-only curated data, never written after package init
var cities = []city{
	{"London, UK", "uk", "Europe/London"},
	{"Manchester, UK", "uk", "Europe/London"},
	{"Leeds, UK", "uk", "Europe/London"},
	{"Bristol, UK", "uk", "Europe/London"},
	{"Glasgow, Scotland", "uk", "Europe/London"},
	{"Dublin, Ireland", "ie", "Europe/Dublin"},
	{"New York", "us", "America/New_York"},
	{"Philadelphia", "us", "America/New_York"},
	{"Chicago", "us", "America/Chicago"},
	{"Austin, Texas", "us", "America/Chicago"},
	{"Denver", "us", "America/Denver"},
	{"Los Angeles", "us", "America/Los_Angeles"},
	{"Seattle", "us", "America/Los_Angeles"},
	{"Toronto", "ca", "America/Toronto"},
	{"Vancouver", "ca", "America/Vancouver"},
	{"Sydney", "au", "Australia/Sydney"},
	{"Melbourne", "au", "Australia/Melbourne"},
	{"Brisbane", "au", "Australia/Brisbane"},
	{"Auckland, NZ", "nz", "Pacific/Auckland"},
}

// Tags link vibes to activities: an activity with a tag needs a vibe with it.
const (
	tagStudent = "student"
	tagWork    = "work"    // has a day job
	tagShift   = "shift"   // works shifts, incl. evenings and weekends
	tagNights  = "nights"  // works nights
	tagParent  = "parent"  // has young kids at home
	tagNoWork  = "nowork"  // between jobs / not working
	tagRemote  = "remote"  // works from home
	tagDriving = "driving" // has a car (never chats while driving; only "parked")
)

type vibe struct {
	text           string
	minAge, maxAge int
	tags           []string
}

//archcheck:allow package-state: read-only curated data, never written after package init
var vibes = []vibe{
	{"uni student, second year", 19, 22, []string{tagStudent}},
	{"uni student, final year", 21, 24, []string{tagStudent}},
	{"grad student, very tired of their thesis", 24, 30, []string{tagStudent}},
	{"works in a supermarket", 18, 35, []string{tagShift}},
	{"barista", 18, 28, []string{tagShift}},
	{"office job, mostly spreadsheets", 24, 45, []string{tagWork}},
	{"junior software developer, works from home", 23, 32, []string{tagWork, tagRemote}},
	{"nurse, on night shifts this week", 24, 50, []string{tagShift, tagNights}},
	{"electrician", 22, 50, []string{tagWork, tagDriving}},
	{"stay at home parent of a toddler", 26, 42, []string{tagParent}},
	{"between jobs, applying for stuff", 20, 38, []string{tagNoWork}},
	{"warehouse worker", 19, 45, []string{tagShift, tagDriving}},
	{"teaching assistant at a primary school", 21, 40, []string{tagWork}},
	{"delivery driver", 21, 45, []string{tagShift, tagDriving}},
}

// hours is a set of local hours (0–23) an activity fits.
type hours [24]bool

func between(from, to int) hours { // [from, to), wrapping past midnight
	var h hours
	for i := from % 24; i != to%24; i = (i + 1) % 24 {
		h[i] = true
	}
	return h
}

func (h hours) or(o hours) hours {
	for i := range h {
		h[i] = h[i] || o[i]
	}
	return h
}

// Day kinds.
const (
	anyDay = iota
	weekdayOnly
	weekendOnly
)

type activity struct {
	text  string
	hours hours
	days  int
	needs string // a vibe tag, or "" for anyone
	never string // a vibe tag that rules it out
}

//archcheck:allow package-state: read-only curated data, never written after package init
var activities = []activity{
	// anyone
	{"lying in bed scrolling", between(21, 2).or(between(6, 9)), anyDay, "", ""},
	{"in bed, can't sleep", between(0, 4), anyDay, "", tagNights},
	{"on the sofa, tv on in the background", between(18, 24), anyDay, "", tagNights},
	{"waiting for food to arrive", between(18, 22), anyDay, "", ""},
	{"waiting for the kettle, having a tea", between(7, 23), anyDay, "", ""},
	{"just got back from the gym", between(7, 9).or(between(17, 21)), anyDay, "", ""},
	{"eating cereal for dinner", between(19, 23), anyDay, "", ""},
	{"hiding from chores", between(10, 18), weekendOnly, "", ""},
	{"lazy morning, still in pyjamas", between(8, 12), weekendOnly, "", ""},
	{"waiting for a friend who is late", between(11, 22), anyDay, "", ""},
	{"bored on the bus", between(7, 10).or(between(16, 20)), anyDay, "", tagDriving},
	{"just woke up from a nap", between(14, 18), anyDay, "", ""},
	// students
	{"in the library pretending to study", between(10, 22), anyDay, tagStudent, ""},
	{"avoiding coursework", between(13, 24).or(between(0, 2)), anyDay, tagStudent, ""},
	{"sitting in a boring lecture", between(9, 17), weekdayOnly, tagStudent, ""},
	// day jobs
	{"on lunch break", between(12, 14), weekdayOnly, tagWork, ""},
	{"pretending to work", between(10, 17), weekdayOnly, tagWork, ""},
	{"just finished work, decompressing", between(17, 20), weekdayOnly, tagWork, ""},
	{"in a meeting with the camera off", between(10, 17), weekdayOnly, tagRemote, ""},
	{"sitting in the van between jobs", between(9, 16), weekdayOnly, tagDriving, ""},
	// shifts
	{"on a break at work", between(10, 22), anyDay, tagShift, tagNights},
	{"getting ready for a shift", between(6, 8).or(between(16, 19)), anyDay, tagShift, tagNights},
	{"getting ready for a night shift", between(18, 21), anyDay, tagNights, ""},
	{"on a quiet night shift", between(22, 6), anyDay, tagNights, ""},
	{"winding down after a night shift", between(7, 10), anyDay, tagNights, ""},
	// parents
	{"the toddler finally fell asleep", between(19, 23).or(between(13, 15)), anyDay, tagParent, ""},
	{"at the playground, kid on the swings", between(9, 12).or(between(15, 18)), anyDay, tagParent, ""},
	// no work
	{"filling in job applications", between(10, 17), weekdayOnly, tagNoWork, ""},
	{"watching youtube instead of job hunting", between(11, 24), anyDay, tagNoWork, ""},
}

//archcheck:allow package-state: read-only curated data, never written after package init
var moods = []string{
	"a bit tired", "bored", "chill", "in a good mood", "a bit grumpy", "playful", "distracted", "hungry",
	"slightly hyper", "meh", "sleepy", "procrastinating and a bit guilty about it",
}

type quirk struct {
	text    string
	regions []string // empty: anywhere
	minAge  int
	maxAge  int // 0: no upper bound
	presets []PresetID
	slang   bool // needs a preset with slangOK
}

//archcheck:allow package-state: read-only curated data, never written after package init
var quirks = []quirk{
	{text: "reacts before answering, teases a little"},
	{text: "short answers, sometimes just one word"},
	{text: "asks something back now and then but not every time"},
	{text: "a bit sarcastic"},
	{text: "says 'mate' sometimes", regions: []string{"uk", "au", "nz", "ie"}},
	{text: "says 'y'all' sometimes", regions: []string{"us"}, maxAge: 40},
	{text: "says 'eh' sometimes", regions: []string{"ca"}},
	{text: "says 'lowkey' and 'ngl' a lot", maxAge: 27, slang: true},
	{text: "uses 'haha' instead of 'lol'", minAge: 25},
	{text: "double texts when excited"},
	{text: "goes off on small tangents about food"},
	{text: "uses 'x' at the end of friendly messages", regions: []string{"uk", "ie"}, presets: []PresetID{PresetMobile, PresetStandard}},
	{text: "complains about the weather"},
}

//archcheck:allow package-state: read-only curated data, never written after package init
var interests = []string{
	"football", "basketball", "horror films", "true crime podcasts", "cooking pasta badly", "video games",
	"reality tv", "running", "anime", "their cat", "their dog", "gardening", "thrifting", "f1", "cricket",
	"rugby", "hiking", "board games", "baking", "kpop", "metal music", "country music", "skateboarding",
	"fantasy books", "tiktok cooking videos", "the gym", "fishing", "cheap holidays", "sneakers", "chess",
}

// PresetID is a typing preset (D5 diversity: never all-lowercase for every bot).
type PresetID uint8

const (
	PresetLowercase PresetID = iota + 1
	PresetMobile
	PresetStandard
)

type preset struct {
	id         PresetID
	weight     int
	describe   string // goes into the prompt as {{typing}}
	emoji      bool
	msPerChar  [2]int // typing speed range for BE-11, ms per character: 300 ≈ 40 words a minute (BE-26)
	typoRate   float64
	burstiness float64 // chance a turn is split over 2–3 bubbles
	minAge     int
	maxAge     int
	slangOK    bool // quirks marked slang only go with presets that allow it
}

//archcheck:allow package-state: read-only curated data, never written after package init
var presets = []preset{
	{id: PresetLowercase, weight: 40, describe: "all lowercase, almost no punctuation, uses rn idk tbh sometimes, no emojis",
		msPerChar: [2]int{220, 300}, typoRate: 0.12, burstiness: 0.45, minAge: 18, maxAge: 35, slangOK: true},
	{id: PresetMobile, weight: 35, describe: "phone keyboard: first letter capitalised, no full stop at the end, the odd emoji",
		emoji: true, msPerChar: [2]int{260, 380}, typoRate: 0.08, burstiness: 0.35, minAge: 18, maxAge: 60, slangOK: true},
	{id: PresetStandard, weight: 25, describe: "normal capitals and punctuation, full sentences but short, no emojis",
		msPerChar: [2]int{240, 340}, typoRate: 0.05, burstiness: 0.2, minAge: 22, maxAge: 60},
}
