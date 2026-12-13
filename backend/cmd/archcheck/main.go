// Command archcheck enforces the backend rules in docs/architecture.md that a program can check: imports,
// env-access, init-func, package-state, process-exit, logger and package-doc. It reads the source with go/parser
// only, so it needs no build and no network.
//
//	go run ./cmd/archcheck            # from backend/: prints file:line: rule: problem, exits 1 on any
//
// A line may opt out of one rule with a comment on it or on the line above, which must give a reason:
//
//	//archcheck:allow package-state: read-only lookup table
//
// In GitHub Actions (GITHUB_ACTIONS=true) each problem is also printed as an ::error annotation on its line.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	root := flag.String("root", ".", "the backend module directory (the one with go.mod)")
	flag.Parse()

	problems, err := Check(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "archcheck:", err)
		os.Exit(2)
	}
	annotate := os.Getenv("GITHUB_ACTIONS") == "true"
	repoRel := repoRelative(*root)
	for _, p := range problems {
		fmt.Println(p)
		if annotate {
			fmt.Printf("::error file=%s,line=%d,title=archcheck %s::%s\n",
				filepath.ToSlash(filepath.Join(repoRel, p.File)), p.Line, p.Rule, p.Message)
		}
	}
	if len(problems) > 0 {
		fmt.Printf("archcheck: %d problem(s); the rules are in docs/architecture.md\n", len(problems))
		os.Exit(1)
	}
	fmt.Println("archcheck: no problems")
}

// repoRelative returns root's path relative to the git repository that holds it, for annotation paths, or ""
// when there is no repository above it.
func repoRelative(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			rel, err := filepath.Rel(dir, abs)
			if err != nil || rel == "." {
				return ""
			}
			return rel
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}
