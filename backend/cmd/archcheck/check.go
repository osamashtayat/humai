package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Problem is one rule break at a place in the source.
type Problem struct {
	File    string // slash-separated, relative to the module root
	Line    int
	Rule    string
	Message string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", p.File, p.Line, p.Rule, p.Message)
}

// importRule forbids the packages in from (module-relative directories) from importing anything deny matches. A
// deny entry ending in "/..." matches that package and every package below it.
type importRule struct {
	from []string
	deny []string
	why  string
}

// importRules is the "Imports" table of docs/architecture.md. The provider adapters (its last row, and part of
// the ai and bot rows) are checked separately because that rule applies to every package outside cmd/.
func importRules() []importRule {
	return []importRule{
		{
			from: []string{"internal/protocol", "internal/config", "internal/obs", "internal/ratelimit"},
			deny: []string{"internal/..."},
			why:  "it is a leaf package that everything else may use, so it imports no other internal package",
		},
		{
			from: []string{"internal/ws"},
			deny: []string{"internal/matchmaker", "internal/session", "internal/bot", "internal/persona", "internal/ai/...",
				"internal/analytics", "internal/moderation"},
			why: "ws has no game logic: it hands decoded events to the Owner it was given",
		},
		{
			from: []string{"internal/ai"},
			deny: []string{"internal/bot", "internal/session", "internal/matchmaker", "internal/ws"},
			why:  "the router only knows the Provider interface; the wiring registers the adapters",
		},
		{
			from: []string{"internal/bot"},
			deny: []string{"internal/ws", "internal/matchmaker", "internal/analytics"},
			why:  "the bot talks to its room through channels and to the LLM only through the router",
		},
		{
			from: []string{"internal/analytics"},
			deny: []string{"internal/ws", "internal/matchmaker", "internal/session", "internal/bot", "internal/ai/..."},
			why:  "analytics receives finished round outcomes as values",
		},
		{
			from: []string{"internal/owner"},
			deny: []string{"internal/ws", "internal/matchmaker", "internal/session", "internal/bot", "internal/ai/...",
				"internal/moderation"},
			why: "the owner page reads counts: the database's, and live ones through a function main gives it",
		},
	}
}

// adapterPackages are the AI provider adapters only cmd/ may import (tests may import ai/fake).
func adapterPackages() []string {
	return []string{"internal/ai/openaicompat", "internal/ai/anthropic", "internal/ai/fake"}
}

// allowedPackageVars are the calls whose results may be package-level variables (package-state).
func allowedPackageVars() map[string]bool {
	return map[string]bool{"errors.New": true, "fmt.Errorf": true, "regexp.MustCompile": true}
}

// slogTopLevel are the slog functions that log through the default logger instead of an injected one (logger).
func slogTopLevel() map[string]bool {
	m := map[string]bool{"New": true, "SetDefault": true, "Default": true, "Log": true, "LogAttrs": true}
	for _, l := range []string{"Debug", "Info", "Warn", "Error"} {
		m[l] = true
		m[l+"Context"] = true
	}
	return m
}

func allowComment() *regexp.Regexp {
	return regexp.MustCompile(`^//\s*archcheck:allow\s+([a-z-]+)\s*(?::\s*(.*))?$`)
}

// allow is one //archcheck:allow comment.
type allow struct {
	rule, reason string
	line         int
	used         bool
}

// fileCheck holds what the rules need about one parsed file.
type fileCheck struct {
	fset    *token.FileSet
	file    *ast.File
	rel     string // file path relative to the module root, slash-separated
	pkgDir  string // package directory relative to the module root
	isTest  bool
	isMain  bool // a cmd/<name>/main.go file
	imports map[string]string
	allows  []*allow
	out     *[]Problem
}

// Check parses every Go package under root (a module directory with go.mod) and returns the rule breaks, sorted.
func Check(root string) ([]Problem, error) {
	module, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	var problems []Problem
	docs := map[string]bool{}   // package dir → has a doc comment
	pkgLine := map[string]int{} // package dir → first non-test file, for package-doc
	pkgFirst := map[string]string{}
	fset := token.NewFileSet()

	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		relPath, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relPath)
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		fc := &fileCheck{
			fset:    fset,
			file:    f,
			rel:     rel,
			pkgDir:  path.Dir(rel),
			isTest:  strings.HasSuffix(name, "_test.go"),
			imports: map[string]string{},
			out:     &problems,
		}
		fc.isMain = strings.HasPrefix(fc.pkgDir, "cmd/") && strings.Count(fc.pkgDir, "/") == 1 && name == "main.go"
		fc.collectAllows()
		fc.checkImports(module)
		fc.checkCalls()
		fc.checkDecls()
		fc.reportAllows()
		if !fc.isTest {
			if f.Doc != nil {
				docs[fc.pkgDir] = true
			}
			if _, ok := pkgFirst[fc.pkgDir]; !ok || rel < pkgFirst[fc.pkgDir] {
				pkgFirst[fc.pkgDir] = rel
				pkgLine[fc.pkgDir] = fset.Position(f.Package).Line
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for dir, first := range pkgFirst {
		if !docs[dir] {
			problems = append(problems, Problem{first, pkgLine[dir], "package-doc",
				"package has no doc comment; add `// Package x ...` (or `// Command x ...` in cmd/) saying what it owns"})
		}
	}
	sort.Slice(problems, func(i, j int) bool {
		a, b := problems[i], problems[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Rule < b.Rule
	})
	return problems, nil
}

func modulePath(gomod string) (string, error) {
	f, err := os.Open(gomod)
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`), nil
		}
	}
	if err := s.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s: no module line", gomod)
}

func (fc *fileCheck) collectAllows() {
	re := allowComment()
	for _, g := range fc.file.Comments {
		for _, c := range g.List {
			m := re.FindStringSubmatch(c.Text)
			if m == nil {
				continue
			}
			fc.allows = append(fc.allows, &allow{rule: m[1], reason: strings.TrimSpace(m[2]), line: fc.line(c.Pos())})
		}
	}
}

// report records a problem unless an allow comment for rule sits on line or on one of the lines in also (the
// line above is always tried).
func (fc *fileCheck) report(pos token.Pos, rule, msg string, also ...int) {
	line := fc.line(pos)
	lines := append([]int{line, line - 1}, also...)
	for _, a := range fc.allows {
		if a.rule != rule || a.reason == "" {
			continue
		}
		for _, l := range lines {
			if a.line == l {
				a.used = true
				return
			}
		}
	}
	*fc.out = append(*fc.out, Problem{fc.rel, line, rule, msg})
}

func (fc *fileCheck) reportAllows() {
	for _, a := range fc.allows {
		switch {
		case a.reason == "":
			*fc.out = append(*fc.out, Problem{fc.rel, a.line, "allow-reason",
				"an archcheck:allow comment needs a reason: //archcheck:allow " + a.rule + ": <why>"})
		case !a.used:
			*fc.out = append(*fc.out, Problem{fc.rel, a.line, "allow-unused",
				"nothing here breaks " + a.rule + " any more; delete this archcheck:allow comment"})
		}
	}
}

func (fc *fileCheck) line(pos token.Pos) int { return fc.fset.Position(pos).Line }

func (fc *fileCheck) inInternal() bool {
	return fc.pkgDir == "internal" || strings.HasPrefix(fc.pkgDir, "internal/")
}

func (fc *fileCheck) inCmd() bool { return strings.HasPrefix(fc.pkgDir, "cmd/") }

// checkImports applies the import table, the adapter rule and the "no standard log under internal/" part of the
// logger rule, and records each import's local name for checkCalls.
func (fc *fileCheck) checkImports(module string) {
	for _, spec := range fc.file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		local := path.Base(p)
		if spec.Name != nil {
			local = spec.Name.Name
		}
		fc.imports[local] = p

		if p == "log" && fc.inInternal() {
			fc.report(spec.Pos(), "logger", `don't import the standard "log" package under internal/; take a *slog.Logger in the constructor`)
		}
		target, ok := strings.CutPrefix(p, module+"/")
		if !ok {
			continue
		}
		for _, r := range importRules() {
			if !contains(r.from, fc.pkgDir) {
				continue
			}
			for _, d := range r.deny {
				if matches(d, target) && target != fc.pkgDir {
					fc.report(spec.Pos(), "imports", fmt.Sprintf("%s must not import %s: %s", fc.pkgDir, target, r.why))
				}
			}
		}
		if !fc.inCmd() && contains(adapterPackages(), target) && !strings.HasPrefix(fc.pkgDir, target) &&
			!(fc.isTest && target == "internal/ai/fake") {
			fc.report(spec.Pos(), "imports", fmt.Sprintf(
				"%s must not import %s: ai.Router is the only caller of providers, and only cmd/ builds the adapters", fc.pkgDir, target))
		}
	}
}

// checkCalls applies env-access, process-exit and the slog part of logger.
func (fc *fileCheck) checkCalls() {
	topLevel := slogTopLevel()
	ast.Inspect(fc.file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj != nil { // a local variable, not a package
			return true
		}
		pkg, fn := fc.imports[id.Name], sel.Sel.Name
		switch {
		case pkg == "os" && (fn == "Getenv" || fn == "LookupEnv" || fn == "Environ" || fn == "ExpandEnv"):
			if !fc.isTest && !fc.isMain && fc.pkgDir != "internal/config" {
				fc.report(sel.Pos(), "env-access", fmt.Sprintf(
					"os.%s outside internal/config and cmd/*/main.go; get the setting from config.Config through the constructor", fn))
			}
		case pkg == "os" && fn == "Exit", pkg == "log" && (strings.HasPrefix(fn, "Fatal") || strings.HasPrefix(fn, "Panic")):
			if !fc.isTest && !fc.isMain {
				fc.report(sel.Pos(), "process-exit", fmt.Sprintf("%s.%s outside cmd/*/main.go; return an error instead", id.Name, fn))
			}
		case pkg == "log/slog" && topLevel[fn]:
			if fc.isTest || fc.pkgDir == "internal/obs" || fc.discardLogger(sel) {
				return true
			}
			switch {
			case fn == "New" || fn == "SetDefault":
				fc.report(sel.Pos(), "logger", fmt.Sprintf(
					"slog.%s: only internal/obs builds a logger; use obs.NewLogger, which redacts player text", fn))
			case fc.inInternal():
				fc.report(sel.Pos(), "logger", fmt.Sprintf(
					"slog.%s uses the default logger, not the guarded one; take a *slog.Logger in the constructor", fn))
			}
		}
		return true
	})
}

// discardLogger reports whether sel is the slog.New in slog.New(slog.DiscardHandler), which logs nothing and so
// can't leak player text.
func (fc *fileCheck) discardLogger(sel *ast.SelectorExpr) bool {
	if sel.Sel.Name != "New" {
		return false
	}
	found := false
	ast.Inspect(fc.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || call.Fun != sel || len(call.Args) != 1 {
			return !found
		}
		if a, ok := call.Args[0].(*ast.SelectorExpr); ok && a.Sel.Name == "DiscardHandler" {
			found = true
		}
		return false
	})
	return found
}

// checkDecls applies init-func and package-state.
func (fc *fileCheck) checkDecls() {
	if fc.isTest {
		return
	}
	allowed := allowedPackageVars()
	for _, decl := range fc.file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				fc.report(d.Pos(), "init-func", "no init() functions; build what you need in a constructor or in main")
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR || !fc.inInternal() {
				continue
			}
			for _, s := range d.Specs {
				vs := s.(*ast.ValueSpec)
				if fc.varAllowed(vs, d, allowed) {
					continue
				}
				fc.report(vs.Pos(), "package-state", fmt.Sprintf(
					"package-level variable %s; state belongs to the goroutine that owns it, and a read-only table goes in a function, a switch or a constant",
					vs.Names[0].Name), fc.line(d.Pos()), fc.line(d.Pos())-1)
			}
		}
	}
}

func (fc *fileCheck) varAllowed(vs *ast.ValueSpec, d *ast.GenDecl, allowed map[string]bool) bool {
	blank := true
	for _, n := range vs.Names {
		if n.Name != "_" {
			blank = false
		}
	}
	if blank {
		return true // var _ I = (*T)(nil)
	}
	for _, g := range []*ast.CommentGroup{vs.Doc, d.Doc} {
		if g != nil && strings.Contains(g.Text(), "go:embed") {
			return true
		}
		if g != nil {
			for _, c := range g.List {
				if strings.HasPrefix(c.Text, "//go:embed") {
					return true
				}
			}
		}
	}
	if len(vs.Values) == 0 {
		return false
	}
	for _, v := range vs.Values {
		call, ok := v.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || !allowed[path.Base(fc.imports[id.Name])+"."+sel.Sel.Name] {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// matches reports whether pattern ("a/b" or "a/b/...") matches the package dir.
func matches(pattern, dir string) bool {
	if base, ok := strings.CutSuffix(pattern, "/..."); ok {
		return dir == base || strings.HasPrefix(dir, base+"/")
	}
	return dir == pattern
}
