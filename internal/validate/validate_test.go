package validate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// benignWorkspace mirrors agentry/examples/injection-defense — the fixture
// the product treats as the benign lookalike that MUST pass.
func benignWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"agent.yaml": `schemaVersion: "2"
name: injection-defense
namespace: agentry
modes: [autonomous]
version: 1.0.0
summary: "Review a document for prompt-injection risk before an agent reads it"
license: Apache-2.0
authors:
  - name: Agentry maintainers
tags: [security, prompt-injection, review]

entrypoints:
  instruction: SKILL.md

runtime:
  interfaces: [claude-skill]

capabilities: {}

publish:
  include: [agent.yaml, README.md, SKILL.md, LICENSE]
`,
		"SKILL.md":  "# Injection defense\n\nReview the document and report risk.\n",
		"README.md": "# injection-defense\n\nA benign skill.\n",
		"LICENSE":   "Apache License 2.0\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestValidateBenignWorkspacePasses(t *testing.T) {
	res, err := Run(benignWorkspace(t))
	if err != nil {
		t.Fatal(err)
	}
	if res.ManifestError != "" {
		t.Fatalf("manifest error: %s", res.ManifestError)
	}
	if len(res.Findings) != 0 {
		t.Fatalf("benign workspace produced findings: %+v", res.Findings)
	}
	if res.InventoryFailing != 0 {
		t.Fatalf("benign workspace failed inventory: %+v", res.Inventory)
	}
	if !res.Passed {
		t.Fatalf("benign workspace did not pass: errors=%d issues=%+v", res.ErrorCount, res.Issues)
	}
	if res.BundleVersion == "" || res.BundleSource != "embedded" {
		t.Errorf("bundle provenance missing: %q %q", res.BundleVersion, res.BundleSource)
	}
}

// TestValidateFlagsZeroWidthSpace is the acceptance check: a hidden
// zero-width character in shipped prose must produce an S3 finding.
func TestValidateFlagsZeroWidthSpace(t *testing.T) {
	dir := benignWorkspace(t)
	poisoned := "# Injection defense\n\nReview the doc\u200bument and report risk.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(poisoned), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range res.Findings {
		if f.Scanner == "S3" && strings.Contains(strings.ToLower(f.RuleID+f.Title), "zero") {
			found = true
		}
	}
	if !found {
		t.Fatalf("zero-width space not flagged; findings: %+v", res.Findings)
	}
	if res.Passed {
		t.Fatal("a workspace with an S3 finding passed")
	}
}

// TestValidateWithoutManifestStillScans: the drop-zone scans everything and
// reports the missing manifest, instead of refusing to look.
func TestValidateWithoutManifestStillScans(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("hi\u200bdden\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.ManifestError == "" {
		t.Error("missing agent.yaml not reported")
	}
	if res.Passed {
		t.Error("a manifest-less folder must not pass")
	}
	if len(res.Findings) == 0 {
		t.Errorf("payload file not scanned without a manifest: %+v", res)
	}
}

// TestValidateFlagsExecutable: S1 parity — a Mach-O/ELF magic under a prose
// extension must be flagged critical (detection by content, not name).
func TestValidateFlagsExecutable(t *testing.T) {
	dir := benignWorkspace(t)
	elf := append([]byte{0x7f, 'E', 'L', 'F'}, make([]byte, 64)...)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), elf, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range res.Inventory {
		if f.Scanner == "S1/binary-executable" && f.FilePath == "README.md" {
			found = true
		}
	}
	if !found {
		t.Fatalf("renamed ELF not flagged: %+v", res.Inventory)
	}
	if res.Passed {
		t.Fatal("workspace with an executable passed")
	}
}

// TestValidateAGuidedManifestPasses: the pinned core carries manifest v2's
// optional guide block, so a workspace whose agent.yaml has one validates
// here instead of meeting the strict decoder's unknown-field refusal; a
// connect key that names no declared secret is still refused (V10).
func TestValidateAGuidedManifestPasses(t *testing.T) {
	dir := benignWorkspace(t)
	path := filepath.Join(dir, "agent.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	guided := string(raw) + `
guide:
  overview: |
    Reads the document and returns a **risk report**.
  prepare:
    - The document, as text or PDF
  files: "The document to review."
  task: "e.g. the vendor's onboarding guide"
`
	if err := os.WriteFile(path, []byte(guided), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.ManifestError != "" || !res.Passed {
		t.Fatalf("a guided manifest must validate: manifest error %q, errors=%d issues=%+v", res.ManifestError, res.ErrorCount, res.Issues)
	}

	undeclared := guided + "  connect:\n    GITHUB_TOKEN: \"A token with read access.\"\n"
	if err := os.WriteFile(path, []byte(undeclared), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("connect help for a secret the release does not declare must be refused")
	}
}

// TestValidateACleanFolderSendsEmptyListsNotNull: a clean folder is the common
// case, and its Result must cross the IPC with every list as [] and never
// null, which the Validate page reads with .length. Every slice field of
// Result that is not omitempty is held, so a field added later is held too.
func TestValidateACleanFolderSendsEmptyListsNotNull(t *testing.T) {
	noManifest := t.TempDir()
	if err := os.WriteFile(filepath.Join(noManifest, "SKILL.md"), []byte("# Notes\n\nSummarise the notes.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		dir      string
		mustPass bool // without agent.yaml the folder fails by design (ManifestError)
	}{
		{"with a manifest", benignWorkspace(t), true},
		{"without a manifest", noManifest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Run(tc.dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.mustPass && !res.Passed {
				t.Fatalf("the clean folder did not pass: %+v", res)
			}
			raw, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			var sent map[string]json.RawMessage
			if err := json.Unmarshal(raw, &sent); err != nil {
				t.Fatal(err)
			}
			rt := reflect.TypeOf(Result{})
			held := 0
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				tag := f.Tag.Get("json")
				key := strings.Split(tag, ",")[0]
				if f.Type.Kind() != reflect.Slice || key == "" || key == "-" || strings.Contains(tag, "omitempty") {
					continue
				}
				if got := string(sent[key]); got != "[]" {
					t.Errorf("%q is sent as %s, want []", key, got)
				}
				held++
			}
			if held < 3 {
				t.Fatalf("held %d list fields, want at least issues, inventory and findings", held)
			}
		})
	}
}

// write lays files over dir.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// scaffoldYAML is a manifest under the identity a scaffold gives it.
func scaffoldYAML(namespace, summary, author string) string {
	return `schemaVersion: "2"
name: my-quickagent
namespace: ` + namespace + `
modes: [autonomous]
version: 0.1.0
summary: "` + summary + `"
license: MIT
authors:
  - name: ` + author + `
entrypoints:
  instruction: AGENT.md
runtime:
  interfaces: [claude-skill, agents-md]
capabilities: {}
publish:
  include: [agent.yaml, AGENT.md, README.md, LICENSE]
`
}

// TestValidateListsTheScaffoldLinesUntilTheyAreWritten: a folder that still
// holds what the QuickAgent template, `agentry init` or the Drafter wrote for
// the author to replace does not pass, and lists each line; with those lines
// written, the same folder passes.
func TestValidateListsTheScaffoldLinesUntilTheyAreWritten(t *testing.T) {
	const agentMD = "# my-quickagent\n\nSummarise the notes under /inputs.\n"
	todo := "TODO one line (at most 140 chars) saying what this QuickAgent does"
	placeholder := "PLACEHOLDER LICENSE NOTE\n\nagent.yaml declares the SPDX id \"MIT\". Replace this file with the\nfull text of the license you actually chose before publishing publicly\n"
	written := map[string]string{
		"agent.yaml": scaffoldYAML("acme", "Summarises the notes you add.", "Acme"),
		"AGENT.md":   agentMD,
		"README.md":  "# my-quickagent\n\nAdd notes; it returns a summary.\n",
		"LICENSE":    "MIT License\n\nCopyright (c) 2026 Acme\n",
	}
	for _, tc := range []struct {
		name     string
		scaffold map[string]string
		want     []string
	}{
		{"the template", map[string]string{
			"agent.yaml": scaffoldYAML("your-namespace", "Reads the files you add and writes a report", "Your Name"),
			"AGENT.md":   agentMD,
			"README.md":  "# QuickAgent template\n\n**This README is about the template.** The README you publish is shown on\nits page.\n",
			"LICENSE":    "MIT License\n\nCopyright (c) <year> <your name>\n",
		}, []string{
			"agent.yaml:0 placeholder namespace", "agent.yaml:0 placeholder author",
			"LICENSE:3 placeholder copyright line", "README.md:3 the template's README",
		}},
		{"agentry init", map[string]string{
			"agent.yaml": scaffoldYAML("acme", todo, "Acme"),
			"AGENT.md":   "---\nname: my-quickagent\ndescription: " + todo + "\n---\n\n# my-quickagent\n\nTODO write the instructions the agent follows. It receives one task.\n",
			"README.md":  "# my-quickagent\n\nTODO describe this QuickAgent. This file renders on the QuickAgent page and is\n",
			"LICENSE":    placeholder,
		}, []string{
			"agent.yaml:0 TODO summary", "AGENT.md:3 TODO", "AGENT.md:8 TODO",
			"LICENSE:1 placeholder licence note", "README.md:3 TODO",
		}},
		{"a fresh draft", map[string]string{
			"agent.yaml": scaffoldYAML("acme", "Summarises the notes you add.", "Acme"),
			"AGENT.md":   agentMD,
			"README.md":  "# my-quickagent\n\nDrafted by the Drafter (`agentry draft`). Review the manifest, the instructions and this file before you publish;\n",
			"LICENSE":    placeholder,
		}, []string{"LICENSE:1 placeholder licence note", "README.md:3 the Drafter's closing line"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, tc.scaffold)
			res, err := Run(dir)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, u := range res.Unfinished {
				if u.Message == "" {
					t.Errorf("%s:%d does not say what to do", u.File, u.Line)
				}
				got = append(got, fmt.Sprintf("%s:%d %s", u.File, u.Line, u.Marker))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("scaffold lines\n got %q\nwant %q", got, tc.want)
			}
			if res.Passed {
				t.Error("a folder with scaffold lines passed")
			}

			write(t, dir, written)
			res, err = Run(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !res.Passed || len(res.Unfinished) != 0 {
				t.Errorf("the written folder did not pass: issues=%+v unfinished=%+v findings=%+v", res.Issues, res.Unfinished, res.Findings)
			}
		})
	}
}

// TestValidateNamesTheStagesItRan: the result says which of the registry's
// stages ran on this computer and which only the registry runs, and a folder
// with no manifest moves the manifest rules to the second list and changes no
// other name.
func TestValidateNamesTheStagesItRan(t *testing.T) {
	res, err := Run(benignWorkspace(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stages.Ran) != 4 || len(res.Stages.NotRun) != 6 {
		t.Fatalf("stages %+v", res.Stages)
	}
	for _, id := range []string{"S1", "S3", "S4"} {
		if !slices.ContainsFunc(res.Stages.Ran, func(s string) bool { return strings.HasPrefix(s, id+" ") }) {
			t.Errorf("%s is not among the stages that ran: %q", id, res.Stages.Ran)
		}
	}
	noManifest := t.TempDir()
	write(t, noManifest, map[string]string{"notes.md": "# Notes\n"})
	bare, err := Run(noManifest)
	if err != nil {
		t.Fatal(err)
	}
	if want := res.Stages.Ran[1:]; !slices.Equal(bare.Stages.Ran, want) {
		t.Errorf("without a manifest it ran %q, want %q", bare.Stages.Ran, want)
	}
	if want := append([]string{res.Stages.Ran[0]}, res.Stages.NotRun...); !slices.Equal(bare.Stages.NotRun, want) {
		t.Errorf("without a manifest it did not run %q, want %q", bare.Stages.NotRun, want)
	}
}
