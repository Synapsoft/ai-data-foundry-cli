package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// repoRoot is the repository root as seen from this package (internal/cli).
const repoRoot = "../.."

func docFiles(t *testing.T, patterns ...string) []string {
	t.Helper()
	var files []string
	for _, p := range patterns {
		m, err := filepath.Glob(filepath.Join(repoRoot, p))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	if len(files) == 0 {
		t.Fatalf("no docs found: %v", patterns)
	}
	return files
}

var (
	fenceRe  = regexp.MustCompile("(?ms)^\\s*```[^\\n]*\\n(.*?)^\\s*```")
	inlineRe = regexp.MustCompile("`([^`\\n]+)`")
	// "aidf" counts as a command invocation only at the start of code or after whitespace, followed by whitespace.
	// So aidf-mcp, aidf@synap-aidf, aidf:aidf, .../bin/aidf and <AIDF> mcp are not matched.
	invokeRe = regexp.MustCompile(`(?:^|\s)aidf((?:[ \t]+\S+){1,2})`)
	wordRe   = regexp.MustCompile(`^[a-z][a-z-]*$`)
	linkRe   = regexp.MustCompile(`\]\(([^)\s]+)\)`)
)

// codeSpans returns the contents of fenced code blocks and inline code.
func codeSpans(md string) []string {
	var spans []string
	for _, m := range fenceRe.FindAllStringSubmatch(md, -1) {
		spans = append(spans, strings.Split(m[1], "\n")...)
	}
	for _, m := range inlineRe.FindAllStringSubmatch(fenceRe.ReplaceAllString(md, ""), -1) {
		spans = append(spans, m[1])
	}
	return spans
}

// checkInvocation checks that the one or two tokens after "aidf" are in the command table. A leading flag is treated as a
// global-flag form (aidf --help etc.); a token that is not a lowercase word (<command>, file names) is not a command name and is skipped.
// A group name on its own (the `aidf flow` command) is allowed as a reference to the whole group.
func checkInvocation(tokens []string) bool {
	first := tokens[0]
	if strings.HasPrefix(first, "-") || !wordRe.MatchString(first) || first == "help" {
		return true
	}
	if len(tokens) > 1 && find(first+" "+tokens[1]) != nil {
		return true
	}
	return find(first) != nil || (len(tokens) == 1 && len(subcommands(first)) > 0)
}

func TestDocsUseOnlyKnownCommands(t *testing.T) {
	files := docFiles(t, "README.md", "docs/*.md", "docs/install/*.md", "packaging/install.md",
		"plugins/aidf/skills/*/*.md", "plugins/aidf/skills/*/references/*.md")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, span := range codeSpans(string(b)) {
			for _, m := range invokeRe.FindAllStringSubmatch(span, -1) {
				if tokens := strings.Fields(m[1]); !checkInvocation(tokens) {
					t.Errorf("%s: invocation not in the command table %q", f, strings.TrimSpace(m[0]))
				}
			}
		}
	}
}

// slug is the anchor GitHub/GitLab derive from a heading: lowercase, drop characters other than letters, digits, spaces, - and _, then replace spaces with -.
func slug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

var headingRe = regexp.MustCompile(`(?m)^#{1,6}\s+(.+?)\s*$`)

func anchors(md string) map[string]bool {
	set := map[string]bool{}
	for _, m := range headingRe.FindAllStringSubmatch(fenceRe.ReplaceAllString(md, ""), -1) {
		set[slug(m[1])] = true
	}
	return set
}

func TestDocLinksResolve(t *testing.T) {
	for _, f := range docFiles(t, "README.md", "docs/*.md", "docs/install/*.md") {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range linkRe.FindAllStringSubmatch(fenceRe.ReplaceAllString(string(b), ""), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path, anchor, _ := strings.Cut(target, "#")
			resolved := f
			if path != "" {
				resolved = filepath.Join(filepath.Dir(f), path)
			}
			body, err := os.ReadFile(resolved)
			if err != nil {
				t.Errorf("%s: link to a missing file %q", f, target)
				continue
			}
			if anchor != "" && strings.HasSuffix(resolved, ".md") && !anchors(string(body))[anchor] {
				t.Errorf("%s: link to an anchor missing from %s %q", f, path, target)
			}
		}
	}
}
