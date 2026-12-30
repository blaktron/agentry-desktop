package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/export"
)

const (
	noTools   = "Tools: none declared (pure-text agent)."
	someTools = "Tools (host built-ins per the declared capability contract): Read, Grep, Bash(g++:*), WebFetch(domain:*.example.com), WebFetch."
)

// updateSection and removeSection change a document as an update and an
// uninstall change the project's AGENTS.md.
func updateSection(doc string) string {
	return string(export.UpsertAgentsMDSection([]byte(doc), "acme", "demo", "1.1.0", "Demo, better", "agents/demo"))
}

func removeSection(doc string) (string, bool) {
	rest, found := export.RemoveAgentsMDSection([]byte(doc), "acme", "demo")
	return string(rest), found
}

// TestTheProjectsOwnTextStaysInAgentsMD: an uninstall and an update take
// only the lines an install writes, by this app or the CLI, and leave what
// somebody wrote below them, which no "## " heading need separate from it.
func TestTheProjectsOwnTextStaysInAgentsMD(t *testing.T) {
	below := map[string]string{
		"a top-level heading":    "# House rules\n\nNever push to main.\n",
		"a third-level heading":  "### Notes\n\nAsk Anna first.\n",
		"plain text":             "Use it for changelogs only.\n",
		"a list with blank rows": "- one\n- two\n\n\n- three\n",
		"a line like the tools":  "Tools (host built-ins per the declared capability contract): Read. Never use Bash.\n",
		"a line like the files":  "Files: see docs/files.md\n",
		"another QuickAgent":     "## acme/demo-two (v1.0.0)\n\nFiles: agents/demo-two\n\n# Mine\n",
		"a heading of their own": "## acme/demo (how we use it)\n\nOn Fridays.\n",
	}
	for what, text := range below {
		for _, note := range []string{"", noTools, someTools} {
			for _, summary := range []string{"", "Demo agent"} {
				for _, eol := range []string{"\n", "\r\n"} {
					project := t.TempDir()
					path := filepath.Join(project, "AGENTS.md")
					doc := "# Project\n\n" + export.AgentsMDSectionNote("acme", "demo", "1.0.0", summary, "agents/demo", note) + "\n" + text
					if err := os.WriteFile(path, []byte(strings.ReplaceAll(doc, "\n", eol)), 0o644); err != nil {
						t.Fatal(err)
					}
					updated := strings.ReplaceAll(updateSection(strings.ReplaceAll(doc, "\n", eol)), "\r\n", "\n")
					if want := "# Project\n\n" + export.AgentsMDSection("acme", "demo", "1.1.0", "Demo, better", "agents/demo") + "\n" + text; updated != want {
						t.Errorf("update above %s (note %q, summary %q, eol %q):\ngot  %q\nwant %q", what, note, summary, eol, updated, want)
					}
					if again := updateSection(updated); again != updated {
						t.Errorf("a second update above %s:\ngot  %q\nwant %q", what, again, updated)
					}
					if err := removeAgentsMDSection(path, "acme", "demo"); err != nil {
						t.Fatal(err)
					}
					got, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					if want := "# Project\n\n" + text; strings.ReplaceAll(string(got), "\r\n", "\n") != want {
						t.Errorf("uninstall above %s (note %q, summary %q, eol %q):\ngot  %q\nwant %q", what, note, summary, eol, got, want)
					}
				}
			}
		}
	}
}

// TestAnEditedSectionKeepsItsLines: a section somebody rewrote is no longer
// the lines an install writes, so only its heading goes.
func TestAnEditedSectionKeepsItsLines(t *testing.T) {
	const theirs = "Demo agent.\nRun it before a release.\n\nFiles: agents/demo\n"
	rest, found := removeSection("## acme/demo (v1.0.0)\n\n" + theirs)
	if !found || rest != theirs {
		t.Errorf("found %v, left %q, want %q", found, rest, theirs)
	}
}

// TestEverySectionForAQuickAgentGoes, and a document without one, or with
// nothing else, is what is left.
func TestEverySectionForAQuickAgentGoes(t *testing.T) {
	section := export.AgentsMDSection("acme", "demo", "1.0.0", "Demo agent", "agents/demo")
	for doc, want := range map[string]string{
		"Intro.\n\n" + section + "\n" + section + "\nBetween.\n\n" + section: "Intro.\n\nBetween.\n",
		section:           "",
		"# Project\n\n\n": "# Project\n\n\n",
	} {
		if rest, found := removeSection(doc); rest != want || found != (doc != want) {
			t.Errorf("%q: found %v, left %q, want %q", doc, found, rest, want)
		}
	}
}

// TestTheProjectsFilesAreReplacedWhole: AGENTS.md and .mcp.json keep their
// permissions and a symbolic link, and no other file is left beside them.
func TestTheProjectsFilesAreReplacedWhole(t *testing.T) {
	project := t.TempDir()
	mcp, agents := filepath.Join(project, ".mcp.json"), filepath.Join(project, "AGENTS.md")
	real := filepath.Join(project, "CLAUDE.md")
	section := export.AgentsMDSection("acme", "demo", "1.0.0", "Demo agent", "agents/demo")
	for path, content := range map[string]string{
		mcp:  `{"mcpServers":{"demo":{"command":"x"},"other":{"command":"y"}}}`,
		real: "# Project\n\n" + section,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("CLAUDE.md", agents); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	stat := func(path string) os.FileInfo {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	before := map[string]os.FileInfo{mcp: stat(mcp), real: stat(real)}
	if err := removeMCPEntry(mcp, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := removeAgentsMDSection(agents, "acme", "demo"); err != nil {
		t.Fatal(err)
	}
	for path, was := range before {
		if now := stat(path); now.Mode() != was.Mode() || os.SameFile(was, now) {
			t.Errorf("%s: mode %v, was %v; written in place %v", filepath.Base(path), now.Mode(), was.Mode(), os.SameFile(was, now))
		}
	}
	if target, err := os.Readlink(agents); err != nil || target != "CLAUDE.md" {
		t.Errorf("AGENTS.md is now a link to %q (%v)", target, err)
	}
	if got, err := os.ReadFile(real); err != nil || string(got) != "# Project\n" {
		t.Errorf("the document is %q (%v)", got, err)
	}
	if entries, err := os.ReadDir(project); err != nil || len(entries) != 3 {
		t.Errorf("the project holds %v (%v)", entries, err)
	}
}
