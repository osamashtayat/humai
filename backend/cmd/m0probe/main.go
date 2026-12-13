// Command m0probe is the M0 model spike (docs/plan.md §7): it plays scripted chats against each candidate model in
// both output formats and records whether the request settings are accepted, latency, token use, cost and style checks.
//
//	go run ./cmd/m0probe                 # live: needs ANTHROPIC_API_KEY and OPENROUTER_API_KEY (env or ../.env)
//	go run ./cmd/m0probe -fake           # dry run, no network
//	go run ./cmd/m0probe -include-glm    # also measure GLM 5.3 Flash at effort "low" (D4 reference point)
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Result struct {
	Model     string    `json:"model"`
	Format    Format    `json:"format"`
	Scenario  string    `json:"scenario"`
	Repeat    int       `json:"repeat"`
	LatencyMs int64     `json:"latencyMs"`
	Err       string    `json:"error,omitempty"`
	Reply     Reply     `json:"reply"`
	Bubbles   []string  `json:"bubbles"`
	Checks    Checks    `json:"checks"`
	At        time.Time `json:"at"`
}

func main() {
	var (
		fake       = flag.Bool("fake", false, "use the fake provider (no network, no keys)")
		includeGLM = flag.Bool("include-glm", false, "also probe GLM 5.3 Flash at reasoning effort low")
		repeats    = flag.Int("repeats", 3, "calls per model × format × scenario")
		formats    = flag.String("formats", "lines,tool", "comma-separated: lines, tool")
		only       = flag.String("models", "", "comma-separated model ids to run (default all)")
		workers    = flag.Int("workers", 3, "concurrent calls")
		maxOut     = flag.Int("max-tokens", 120, "max output tokens per call")
		root       = flag.String("root", "..", "repo root (prompts/, results/, .env)")
		prompt     = flag.String("prompt", "partner.v2", "static prompt file in prompts/, without .md")
	)
	flag.Parse()
	loadDotEnv(filepath.Join(*root, ".env"))

	static, persona := renderPrompts(*root, *prompt)
	specs := modelSpecs(*includeGLM)
	if *only != "" {
		keep := strings.Split(*only, ",")
		specs = slices.DeleteFunc(specs, func(m ModelSpec) bool { return !slices.Contains(keep, m.ID) })
	}

	providers := map[string]Provider{"fake": fakeProvider{}}
	if *fake {
		for i := range specs {
			specs[i].Provider = "fake"
		}
	} else {
		if k := os.Getenv("ANTHROPIC_API_KEY"); k != "" {
			providers["anthropic"] = newAnthropic(k)
		}
		if k := os.Getenv("OPENROUTER_API_KEY"); k != "" {
			providers["openrouter"] = newOpenRouter(k)
		}
		specs = slices.DeleteFunc(specs, func(m ModelSpec) bool {
			if _, ok := providers[m.Provider]; !ok {
				log.Printf("skipping %s: no key for %s", m.ID, m.Provider)
				return true
			}
			return false
		})
	}
	if len(specs) == 0 {
		log.Fatal("nothing to run: set ANTHROPIC_API_KEY / OPENROUTER_API_KEY (env or .env), or use -fake")
	}

	type job struct {
		m      ModelSpec
		f      Format
		s      Scenario
		repeat int
	}
	var jobs []job
	for _, m := range specs {
		for _, f := range strings.Split(*formats, ",") {
			for _, s := range scenarios {
				if len(m.OnlyScenarios) > 0 && !slices.Contains(m.OnlyScenarios, s.ID) {
					continue
				}
				for r := range *repeats {
					jobs = append(jobs, job{m, Format(f), s, r})
				}
			}
		}
	}
	log.Printf("running %d calls across %d models", len(jobs), len(specs))

	ctx := context.Background()
	results := make([]Result, len(jobs))
	sem := make(chan struct{}, *workers)
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			req := Request{Static: strings.ReplaceAll(static, "{{output_format}}", formatRule(j.f)), Persona: persona,
				History: j.s.History, Format: j.f, MaxOut: *maxOut}
			callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			start := time.Now()
			reply, err := providers[j.m.Provider].Complete(callCtx, j.m, req)
			res := Result{Model: j.m.ID, Format: j.f, Scenario: j.s.ID, Repeat: j.repeat,
				LatencyMs: time.Since(start).Milliseconds(), Reply: reply, At: start.UTC()}
			if err != nil {
				res.Err = err.Error()
			} else {
				res.Bubbles = Bubbles(reply)
				res.Checks = Check(j.s, reply, res.Bubbles)
			}
			results[i] = res
			fmt.Fprint(os.Stderr, ".")
		}()
	}
	wg.Wait()
	fmt.Fprintln(os.Stderr)

	stamp := time.Now().UTC().Format("20060102-150405") + "-" + *prompt
	if *fake {
		stamp += "-fake"
	}
	rawPath := filepath.Join(*root, "results", "raw", "m0-"+stamp+".jsonl")
	mdPath := filepath.Join(*root, "results", "m0-"+stamp+".md")
	must(os.MkdirAll(filepath.Dir(rawPath), 0o755))
	writeJSONL(rawPath, results)
	must(os.WriteFile(mdPath, []byte(summarize(results, specs, *maxOut, *fake, *prompt)), 0o644))
	log.Printf("wrote %s and %s", mdPath, rawPath)
}

func formatRule(f Format) string {
	if f == FormatTool {
		return "How to reply: every reply, even a one-word one, is a single send_chat_messages call with 1 to 3 messages. " +
			"Never write text outside the tool."
	}
	return "How to reply: write only your chat messages, one message per line, 1 to 3 lines. Nothing else: no names, " +
		"no quotes, no notes."
}

// The probe uses one fixed persona so every model sees the same prompt.
func renderPrompts(root, prompt string) (static, persona string) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, "prompts", name))
		must(err)
		s := string(b)
		if strings.HasPrefix(s, "<!--") { // drop the header comment
			s = s[strings.Index(s, "-->")+3:]
		}
		return strings.TrimSpace(s)
	}
	static = read(prompt + ".md")
	persona = read("persona.v1.md")
	for k, v := range map[string]string{
		"vibe": "uni student (computer science, second year)", "age": "21", "city": "Manchester, UK",
		"weekday": "Sunday", "local_time": "10:40pm", "activity": "in bed, should be doing coursework",
		"mood": "a bit tired, playful", "typing": "all lowercase, almost no punctuation, uses rn idk tbh sometimes, no emojis",
		"quirk": "reacts before answering, teases a little", "interests": "football (Man City), horror films",
	} {
		persona = strings.ReplaceAll(persona, "{{"+k+"}}", v)
	}
	return static, persona
}

// Candidate models (docs/plan.md §4.2, D3, D4). Prices: USD per million tokens, checked 2026-12-13.
func modelSpecs(includeGLM bool) []ModelSpec {
	deepseek := func(id string, order ...string) ModelSpec {
		return ModelSpec{ID: id, Provider: "openrouter", Model: "deepseek/deepseek-v4.1-flash", ReasoningEffort: "none",
			ProviderOrder: order}
	}
	haiku := ModelSpec{ID: "haiku-5.5", Provider: "anthropic", Model: "claude-haiku-5-5", Thinking: "disabled",
		InPerM: 0.10, OutPerM: 0.50, CacheReadPerM: 0.01, CacheWritePerM: 0.125}
	haikuDefault := haiku
	haikuDefault.ID, haikuDefault.Thinking = "haiku-5.5-thinking-default", "default"
	haikuDefault.OnlyScenarios = []string{"greeting", "bot-accusation", "long-chat"} // shows the spec's mistake, cheaply

	specs := []ModelSpec{
		deepseek("deepseek@fireworks", "fireworks"),
		deepseek("deepseek@deepinfra", "deepinfra/fp8"),
		deepseek("deepseek@coreweave", "coreweave/fp8"),
		haiku,
		haikuDefault,
	}
	if includeGLM {
		specs = append(specs, ModelSpec{ID: "glm-5.3-flash@fireworks-low", Provider: "openrouter",
			Model: "z-ai/glm-5.3-flash", ReasoningEffort: "low", ProviderOrder: []string{"fireworks"}})
	}
	return specs
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && os.Getenv(strings.TrimSpace(k)) == "" {
			os.Setenv(strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}

func writeJSONL(path string, rs []Result) {
	f, err := os.Create(path)
	must(err)
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, r := range rs {
		must(enc.Encode(r))
	}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
