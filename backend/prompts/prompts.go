// Package prompts embeds the versioned prompt files that sit next to it (`<name>.vN.md`) and renders them.
//
// The files live here, under backend/, because go:embed can only read files in or below the package directory
// (ADR-0002). A file that has been used for a recorded result or shipped is never edited: a change is a new
// version, `<name>.vN+1.md`, and the live version is the ID constant below (AGENTS.md §2).
//
// Rendering keeps the two parts of the system prompt apart (plan §4.3): Static is byte-identical for every session
// on a model, so providers can cache it; the persona tail is filled per session and goes after it. Player text is
// never rendered into either: it only ever travels as a user message.
package prompts

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed *.md
var files embed.FS

// ID names one prompt version, e.g. partner.v2.
type ID struct {
	Name    string
	Version int
}

func (id ID) String() string { return id.Name + ".v" + strconv.Itoa(id.Version) }

// ParseID parses "partner.v2".
func ParseID(s string) (ID, error) {
	m := idPattern.FindStringSubmatch(s)
	if m == nil {
		return ID{}, fmt.Errorf("prompts: %q is not <name>.v<N>", s)
	}
	v, _ := strconv.Atoi(m[2])
	return ID{Name: m[1], Version: v}, nil
}

var idPattern = regexp.MustCompile(`^([a-z][a-z0-9_-]*)\.v([1-9][0-9]*)$`)

// The live versions. Analytics records Partner.String() as prompt_version. partner.v6 since ADR-0006 (BE-25,
// owner 2026-12-14): it passed every eval case on DeepSeek and was never worse than v5.
var (
	Partner = ID{"partner", 6}
	Persona = ID{"persona", 1}
)

// LinesFormat fills {{output_format}} in a partner prompt: the reply format chosen in ADR-0001 (one chat message
// per line, for every model). It is part of the static prefix, so it never changes per session.
const LinesFormat = "How to reply: write only your chat messages, one message per line, 1 to 3 lines. Nothing else: " +
	"no names, no quotes, no notes."

// All lists every embedded prompt, sorted by name then version.
func All() []ID {
	entries, _ := fs.ReadDir(files, ".")
	var ids []ID
	for _, e := range entries {
		if id, err := ParseID(strings.TrimSuffix(e.Name(), ".md")); err == nil && strings.HasSuffix(e.Name(), ".md") {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b ID) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return a.Version - b.Version
	})
	return ids
}

// Text returns a prompt's text without its leading `<!-- … -->` header comment (notes for people, not the model).
func Text(id ID) (string, error) {
	b, err := files.ReadFile(id.String() + ".md")
	if err != nil {
		return "", fmt.Errorf("prompts: %s: %w", id, err)
	}
	s := string(b)
	if strings.HasPrefix(s, "<!--") {
		if end := strings.Index(s, "-->"); end >= 0 {
			s = s[end+3:]
		}
	}
	return strings.TrimSpace(s), nil
}

var placeholder = regexp.MustCompile(`\{\{([a-z_]+)\}\}`)

// Placeholders lists the {{names}} a prompt expects, in order of first use.
func Placeholders(id ID) ([]string, error) {
	t, err := Text(id)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, m := range placeholder.FindAllStringSubmatch(t, -1) {
		if !slices.Contains(names, m[1]) {
			names = append(names, m[1])
		}
	}
	return names, nil
}

// Render fills every {{name}} in a prompt from vars. A missing or unused variable is an error, so a template and
// its caller can't drift apart silently. Values must not contain "{{" (no second-pass expansion).
func Render(id ID, vars map[string]string) (string, error) {
	t, err := Text(id)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	var missing []string
	out := placeholder.ReplaceAllStringFunc(t, func(m string) string {
		name := m[2 : len(m)-2]
		used[name] = true
		v, ok := vars[name]
		if !ok {
			missing = append(missing, name)
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("prompts: %s: missing %v", id, missing)
	}
	for k, v := range vars {
		if !used[k] {
			return "", fmt.Errorf("prompts: %s: unused variable %q", id, k)
		}
		if strings.Contains(v, "{{") {
			return "", fmt.Errorf("prompts: %s: value for %q contains {{", id, k)
		}
	}
	return out, nil
}

// Static renders a partner prompt's static, cacheable part with the lines output format.
func Static(id ID) (string, error) {
	return Render(id, map[string]string{"output_format": LinesFormat})
}
