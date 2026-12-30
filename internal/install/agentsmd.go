package install

import (
	"os"
	"regexp"
	"strings"

	"github.com/blaktron/agentry-cli/pkg/dirpublish"
	"github.com/blaktron/agentry-cli/pkg/export"
)

// AGENTS.md is the project's own file: an install and an uninstall change
// only the lines an install writes there, and every other line stays.

// sectionOf matches a QuickAgent's section as export.AgentsMDSectionNote
// writes it: the heading, the one-line summary, the Files line, and the
// tools note the CLI adds. Nothing in the file marks where a section ends,
// and what follows one may be anything the project's people wrote, so the
// match stops at the first line that is not the next of those. Of a section
// somebody rewrote only the heading matches, and their lines stay, at the
// cost of leaving some of ours.
func sectionOf(ns, name string) *regexp.Regexp {
	const (
		eol   = `[ \t\r]*(?:\n|\z)`
		blank = `[ \t\r]*\n`
		grant = `[A-Z][A-Za-z]*(?:\([^()\n]*\))?`
		note  = `Tools(?:: none declared \(pure-text agent\)| \(host built-ins per the declared capability contract\): ` + grant + `(?:, ` + grant + `)*)\.`
	)
	return regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(ns+"/"+name) + ` \(v[0-9][^\s()]*\)` + eol +
		// A summary is looked for only when the Files line does not come
		// first, so a line of somebody's that looks like one is not taken.
		`(?:` + blank + `(?:[^\n]*[^\s][^\n]*\n` + blank + `)??Files: [^\n]*(?:\n|\z)` +
		`(?:` + blank + note + eol + `)?)?`)
}

// withoutSection takes every section for ns/name out of doc. found is
// false, and doc comes back as it was, when there is none.
func withoutSection(doc, ns, name string) (rest string, found bool) {
	section := sectionOf(ns, name)
	for {
		at := section.FindStringIndex(doc)
		if at == nil {
			return doc, found
		}
		doc, found = joined(doc[:at[0]], doc[at[1]:]), true
	}
}

// withSection puts the release's section in place of the one doc holds for
// ns/name, or at its end when there is none.
func withSection(doc, ns, name, version, summary, installPath string) string {
	before, after := doc, ""
	if at := sectionOf(ns, name).FindStringIndex(doc); at != nil {
		before = doc[:at[0]]
		after, _ = withoutSection(doc[at[1]:], ns, name)
	}
	before = strings.TrimRight(before, "\r\n")
	return joined(string(export.UpsertAgentsMDSection([]byte(before), ns, name, version, summary, installPath)), after)
}

// joined is two parts of a document with one blank line between them.
func joined(before, after string) string {
	before, after = strings.TrimRight(before, "\r\n"), strings.TrimLeft(after, "\r\n")
	switch {
	case before == "":
		return after
	case strings.TrimSpace(after) == "":
		return before + "\n"
	}
	return before + "\n\n" + after
}

// removeAgentsMDSection takes the QuickAgent's section out of the
// AGENTS.md at docPath.
func removeAgentsMDSection(docPath, ns, name string) error {
	raw, err := os.ReadFile(docPath) //nolint:gosec // fixed doc name under the project dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	rest, found := withoutSection(string(raw), ns, name)
	if !found {
		return nil
	}
	return dirpublish.ReplaceFile(docPath, []byte(rest), 0o644)
}
