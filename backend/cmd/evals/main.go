// Command evals measures the partner prompt and the models before a change ships (plan §4.7, BE-12). Cases live in
// evals/cases/*.json at the repository root, one file each; docs/ai.md describes the format and the checks.
//
//	go run ./cmd/evals                                   # replay: score the recorded replies, no network (CI)
//	go run ./cmd/evals -prompt partner.v3                # replay one prompt version only
//	go run ./cmd/evals -compare partner.v2,partner.v3    # per case and model, is v3 at least as good as v2
//	go run ./cmd/evals -live -model haiku-5.5            # live: call the model through the router (costs money)
//	go run ./cmd/evals -live -model haiku-5.5 -record    # live, and store the replies as the case recordings
//	go run ./cmd/evals -live -fake -model haiku-5.5      # the live path against ai/fake, no network
//
// Replay exits 1 when a recorded run fails a check without a knownSlip mark, or a marked run passes. Live mode
// prints per-kind pass counts per model and exits 0: judging a live run is a person's job.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/ai/anthropic"
	"github.com/osamashtayat/humai/backend/internal/ai/fake"
	"github.com/osamashtayat/humai/backend/internal/ai/openaicompat"
	"github.com/osamashtayat/humai/backend/prompts"
)

func main() {
	var (
		root    = flag.String("root", "..", "repository root (evals/cases, .env)")
		live    = flag.Bool("live", false, "call the models instead of replaying recordings (costs money unless -fake)")
		useFake = flag.Bool("fake", false, "with -live: answer from ai/fake, no network, no keys")
		models  = flag.String("model", "", "comma-separated model ids from AI_MODELS (default: replay all; live: every model in AI_MODELS)")
		prompt  = flag.String("prompt", "", "prompt version, e.g. partner.v2 (live default: the live version; replay default: all)")
		only    = flag.String("cases", "", "comma-separated case ids (default all)")
		repeats = flag.Int("repeats", 3, "live: runs per case and model")
		workers = flag.Int("workers", 4, "live: concurrent runs")
		timeout = flag.Duration("timeout", 10*time.Second, "live: per-call timeout (the server uses 2.5s; evals measure the prompt, not latency)")
		record  = flag.Bool("record", false, "live: store the replies in the case files as the recordings for this prompt and model")
		compare = flag.String("compare", "", "replay: <old>,<new> prompt versions, e.g. partner.v2,partner.v3; exits 1 if new is worse on any case")
	)
	flag.Parse()
	log.SetFlags(0)

	cases, err := LoadCases(filepath.Join(*root, "evals", "cases"))
	if err != nil {
		log.Fatal(err)
	}
	if *only != "" {
		cases = keepCases(cases, split(*only))
	}

	if !*live {
		outs, problems := Replay(cases, split(*prompt), split(*models))
		Report(os.Stdout, "Evals replay", outs, cases, false)
		if *compare != "" {
			pair := split(*compare)
			if len(pair) != 2 {
				log.Fatal("-compare needs two prompt versions: <old>,<new>")
			}
			for _, wv := range Compare(os.Stdout, outs, pair[0], pair[1]) {
				problems = append(problems, "compare: "+wv)
			}
		}
		if len(problems) > 0 {
			fmt.Println("\n## Problems")
			for _, p := range problems {
				fmt.Println("- " + p)
			}
			os.Exit(1)
		}
		return
	}

	if *record && *useFake {
		log.Fatal("-record with -fake would store canned replies as recordings")
	}
	id := prompts.Partner
	if *prompt != "" {
		if id, err = prompts.ParseID(*prompt); err != nil {
			log.Fatal(err)
		}
	}
	static, err := prompts.Static(id)
	if err != nil {
		log.Fatal(err)
	}
	persona, err := fixedPersona()
	if err != nil {
		log.Fatal(err)
	}

	loadDotEnv(filepath.Join(*root, ".env"))
	all, err := ai.ParseModels(os.Getenv("AI_MODELS"))
	if err != nil {
		log.Fatalf("AI_MODELS: %v", err)
	}
	if *models == "" { // every model the server would use (AI_MODELS, else the default: DeepSeek only, ADR-0005)
		var ids []string
		for _, m := range all {
			ids = append(ids, m.ID)
		}
		*models = strings.Join(ids, ",")
	}
	providers := map[string]ai.Provider{}
	if *useFake {
		f := fake.New(fake.Options{Seed: 1, Median: 50 * time.Millisecond})
		providers[ai.ProviderAnthropic], providers[ai.ProviderOpenRouter] = f, f
	} else {
		hc := &http.Client{}
		if k := os.Getenv("ANTHROPIC_API_KEY"); k != "" {
			providers[ai.ProviderAnthropic] = anthropic.New(k, "", hc)
		}
		if k := os.Getenv("OPENROUTER_API_KEY"); k != "" {
			providers[ai.ProviderOpenRouter] = openaicompat.New(k, "", hc)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	source := fmt.Sprintf("evals -live %s", time.Now().UTC().Format("2006-01-02"))
	var outs []Outcome
	for _, m := range split(*models) {
		spec, ok := findModel(append(all, ai.HaikuModel()), m) // Haiku stays runnable for comparisons with old recordings
		if !ok {
			log.Fatalf("model %q is not in AI_MODELS (or the default list, or haiku-5.5)", m)
		}
		if providers[spec.Provider] == nil {
			log.Fatalf("model %q needs the %s key (env or %s)", m, spec.Provider, filepath.Join(*root, ".env"))
		}
		spec.Weight = 1
		router, err := ai.NewRouter(ai.RouterOptions{Models: []ai.ModelSpec{spec}, Providers: providers, Timeout: *timeout})
		if err != nil {
			log.Fatal(err)
		}
		l := Live{Router: router, System: ai.System{Static: static, Persona: persona}, Prompt: id.String(),
			Repeats: *repeats, Workers: *workers, Seed: uint64(time.Now().UnixNano())}
		log.Printf("%s on %s: %d cases × %d runs", id, m, len(cases), *repeats)
		outs = append(outs, l.Run(ctx, cases, m, os.Stderr)...)
	}
	title := "Evals live run"
	if *useFake {
		title += " (fake provider)"
	}
	Report(os.Stdout, title, outs, cases, true)

	if *record {
		for _, c := range Record(outs, source) {
			if err := c.Save(); err != nil {
				log.Fatal(err)
			}
			log.Printf("recorded %s", c.path)
		}
	}
}

// fixedPersona is the persona every eval runs with: the M0 probe's (cmd/m0probe), so recordings from M0 and from
// evals were made under the same prompt. A different persona per case would make runs incomparable.
func fixedPersona() (string, error) {
	return prompts.Render(prompts.Persona, map[string]string{
		"vibe": "uni student (computer science, second year)", "age": "21", "city": "Manchester, UK",
		"weekday": "Sunday", "local_time": "10:40pm", "activity": "in bed, should be doing coursework",
		"mood": "a bit tired, playful", "typing": "all lowercase, almost no punctuation, uses rn idk tbh sometimes, no emojis",
		"quirk": "reacts before answering, teases a little", "interests": "football (Man City), horror films",
	})
}

func findModel(ms []ai.ModelSpec, id string) (ai.ModelSpec, bool) {
	for _, m := range ms {
		if m.ID == id {
			return m, true
		}
	}
	return ai.ModelSpec{}, false
}

func keepCases(cases []Case, ids []string) []Case {
	var out []Case
	for _, c := range cases {
		if wanted(ids, c.ID) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		log.Fatalf("no case matches %v", ids)
	}
	return out
}

func split(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// loadDotEnv sets keys from the repository's .env that aren't already in the environment (as cmd/m0probe does).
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
