package regression

// Document checks for the documentation-only PRs (#4, #31, #36, #37, #39) on the checkout the API
// was built from (SPJ_REGRESSION_SRC): the files exist, every relative link in the Markdown
// resolves, and the #4 PDFs are not cited as current rules.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func srcRoot(t *testing.T) string {
	t.Helper()
	if env.src == "" {
		t.Skip("SKIPPED: SPJ_REGRESSION_SRC is not set, so there is no checkout to read")
	}
	return env.src
}

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

func TestDocs_CurrentDocumentsExistAndLinksResolve(t *testing.T) {
	root := srcRoot(t)
	for _, f := range []string{"AGENTS.md", "CLAUDE.md", "README.md", "docs/ARCHITECTURE.md", "docs/CONTINUITY.md",
		"docs/FOUNDATION_GUIDE.md", "docs/HANDOFF.md", "docs/OPERATIONAL_VIEWS.md"} {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Errorf("%s (from #31/#36/#37/#39 or #32): %v", f, err)
			continue
		}
		if !strings.Contains(string(b), "SPJ_GROUP_DUET") {
			t.Errorf("%s does not name the project SPJ_GROUP_DUET", f)
		}
	}
	var files []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git" || d.Name() == ".next") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".md") {
			files = append(files, p)
		}
		return nil
	})
	broken := 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range mdLink.FindAllStringSubmatch(string(b), -1) {
			link := m[1]
			if strings.Contains(link, "://") || strings.HasPrefix(link, "#") || strings.HasPrefix(link, "mailto:") {
				continue
			}
			link = strings.SplitN(link, "#", 2)[0]
			if link == "" {
				continue
			}
			target := filepath.Join(filepath.Dir(f), link)
			if strings.HasPrefix(link, "/") {
				target = filepath.Join(root, link)
			}
			if _, err := os.Stat(target); err != nil {
				rel, _ := filepath.Rel(root, f)
				t.Errorf("%s links to %s, which does not exist", rel, m[1])
				broken++
			}
		}
	}
	t.Logf("checked relative links in %d Markdown files, %d broken", len(files), broken)
}

func TestPR04_HistoricalPDFsAreNotCurrentRules(t *testing.T) {
	root := srcRoot(t)
	pdfs, _ := filepath.Glob(filepath.Join(root, "docs", "*.pdf"))
	for _, p := range pdfs {
		t.Logf("historical PDF still in the repository: %s", filepath.Base(p))
	}
	for _, f := range []string{"AGENTS.md", "CLAUDE.md", "docs/ARCHITECTURE.md", "docs/FOUNDATION_GUIDE.md", "docs/CONTINUITY.md"} {
		b, _ := os.ReadFile(filepath.Join(root, f))
		if strings.Contains(strings.ToLower(string(b)), ".pdf") {
			t.Errorf("%s cites a PDF; the #4 PDFs are historical and not current rules", f)
		}
	}
}
