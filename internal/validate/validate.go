// Package validate is the check the Validate page and the Build tab run over
// a folder: the CLI's `agentry validate` (its pkg/validate), so the same
// folder gets the same answer in the app and in a terminal, and the scaffold
// lines a package still ships refuse it in both. It says which of the
// registry's stages it ran on this computer and which only the registry runs.
//
// One deliberate departure: a folder with no agent.yaml, or one that does not
// parse, is still scanned (every regular file, with a failed manifest check)
// instead of erroring out, since a drop zone that refuses to look at a folder
// teaches authors to stop dropping folders in.
package validate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"

	clivalidate "github.com/blaktron/agentry-cli/pkg/validate"
	"github.com/blaktron/agentry/pkg/archive"
	"github.com/blaktron/agentry/pkg/rules"
)

// Issue is one manifest validation result.
type Issue struct {
	Rule    string `json:"rule"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
	Warning bool   `json:"warning"`
}

// InventoryFinding is one S1-subset result.
type InventoryFinding struct {
	Scanner  string `json:"scanner"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	FilePath string `json:"filePath"`
	Detail   string `json:"detail"`
}

// ScanFinding is one S3/S4 finding, flattened for the frontend.
type ScanFinding struct {
	RuleID     string `json:"ruleId"`
	Scanner    string `json:"scanner"`
	Severity   string `json:"severity"`
	Confidence string `json:"confidence"`
	Title      string `json:"title"`
	FilePath   string `json:"filePath"`
	LineStart  int    `json:"lineStart"`
	LineEnd    int    `json:"lineEnd"`
	Excerpt    string `json:"excerpt"`
}

// Result is one drop-zone run.
type Result struct {
	Dir string `json:"dir"`

	// Manifest header (empty when agent.yaml was missing/unparsable).
	ManifestName    string   `json:"manifestName,omitempty"`
	ManifestModes   []string `json:"manifestModes,omitempty"`
	ManifestVersion string   `json:"manifestVersion,omitempty"`
	// ManifestError is set when agent.yaml is missing or does not parse; the
	// scan still runs over every file, but the run cannot pass.
	ManifestError string  `json:"manifestError,omitempty"`
	Issues        []Issue `json:"issues"`

	Inventory []InventoryFinding `json:"inventory"`
	Findings  []ScanFinding      `json:"findings"`
	// Unfinished are the scaffold lines the package still ships; any of them
	// fails the check.
	Unfinished []clivalidate.Unfinished `json:"unfinished"`
	// Stages names the registry's stages this check ran and the ones only
	// the registry runs: a pass is a pass of the first alone.
	Stages clivalidate.Stages `json:"stages"`

	BundleVersion string   `json:"bundleVersion"`
	BundleSource  string   `json:"bundleSource"`
	FileCount     int      `json:"fileCount"`
	ReadErrors    []string `json:"readErrors,omitempty"`

	ErrorCount       int  `json:"errorCount"`
	WarnCount        int  `json:"warnCount"`
	InventoryFailing int  `json:"inventoryFailing"`
	Passed           bool `json:"passed"`
}

// scanFile is one file read for the scan.
type scanFile struct {
	path    string
	content []byte
}

// Run validates dir. The error return is reserved for the engine itself
// failing (unwalkable dir, unloadable embedded bundle) — findings, manifest
// problems, and read errors are data in the Result.
func Run(dir string) (*Result, error) {
	if _, err := clivalidate.ReadManifest(dir); err != nil {
		return scanAll(dir, manifestError(err))
	}
	rep, err := clivalidate.Workspace(dir, clivalidate.Options{RefuseUnfinished: true})
	if err != nil {
		return nil, err
	}
	res := &Result{
		Dir: dir, ManifestName: rep.Manifest.Name, ManifestVersion: rep.Manifest.Version, ManifestModes: rep.Manifest.Modes,
		Issues: []Issue{}, Inventory: []InventoryFinding{}, Findings: []ScanFinding{},
		Unfinished: rep.Unfinished, Stages: rep.Stages,
		BundleVersion: rep.Bundle.Version, BundleSource: rep.Bundle.Source, FileCount: rep.FileCount, ReadErrors: rep.ReadErrors,
		ErrorCount: rep.Counts.Errors, WarnCount: rep.Counts.Warnings, InventoryFailing: rep.Counts.InventoryFailing, Passed: rep.Passed,
	}
	for _, i := range rep.Issues {
		res.Issues = append(res.Issues, Issue{Rule: i.Rule, Path: i.Path, Message: i.Message, Warning: i.Severity == "warning"})
	}
	sort.SliceStable(res.Issues, func(i, j int) bool {
		return !res.Issues[i].Warning && res.Issues[j].Warning
	})
	for _, f := range rep.Inventory {
		res.Inventory = append(res.Inventory, InventoryFinding(f))
	}
	for _, f := range rep.Findings {
		res.Findings = append(res.Findings, ScanFinding{
			RuleID: f.RuleID, Scanner: f.Scanner, Severity: f.Severity, Confidence: f.Confidence,
			Title: f.Title, FilePath: f.FilePath, LineStart: f.LineStart, LineEnd: f.LineEnd, Excerpt: f.Excerpt,
		})
	}
	return res, nil
}

// manifestError says why a folder has no manifest to check.
func manifestError(err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "no agent.yaml in this folder — manifest rules skipped, every file scanned"
	}
	return err.Error() + " — manifest rules skipped, every file scanned"
}

// scanAll is the check of a folder with no manifest to read: the inventory
// and the content scan over every regular file. It never passes.
func scanAll(dir, why string) (*Result, error) {
	res := &Result{
		Dir: dir, ManifestError: why,
		Issues: []Issue{}, Inventory: []InventoryFinding{}, Findings: []ScanFinding{}, Unfinished: []clivalidate.Unfinished{},
	}
	files, err := archive.WalkWorkspace(dir)
	if err != nil {
		return nil, fmt.Errorf("walk workspace %s: %w", dir, err)
	}
	loaded := make([]scanFile, 0, len(files))
	for _, fi := range files {
		if fi.Symlink {
			continue // no package ships one
		}
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(fi.Path))) //nolint:gosec // paths come from WalkWorkspace
		if err != nil {
			res.ReadErrors = append(res.ReadErrors, err.Error())
			res.ErrorCount++
			continue
		}
		loaded = append(loaded, scanFile{path: fi.Path, content: content})
	}
	res.FileCount = len(loaded)

	res.Inventory = scanS1(loaded)
	for _, f := range res.Inventory {
		if f.Severity != "info" {
			res.InventoryFailing++
		}
	}

	// A bundle that will not load is a hard error, never a skipped scan.
	bundle, source, err := clivalidate.Embedded()
	if err != nil {
		return nil, err
	}
	res.BundleVersion, res.BundleSource = bundle.Version(), source
	rf := make([]rules.File, len(loaded))
	for i, f := range loaded {
		rf[i] = rules.File{Path: f.path, Content: f.content}
	}
	findings := rules.Scan(bundle, rf)
	sortFindings(findings)
	for _, f := range findings {
		res.Findings = append(res.Findings, ScanFinding{
			RuleID: f.RuleID, Scanner: f.Scanner,
			Severity: string(f.Severity), Confidence: string(f.Confidence),
			Title: f.Title, FilePath: f.FilePath,
			LineStart: f.LineStart, LineEnd: f.LineEnd, Excerpt: f.Excerpt,
		})
	}
	res.Stages = scanStages(bundle.Version())
	return res, nil
}

// scanStages are the stages scanAll ran, named as the CLI's check names
// them, with the manifest rules among the ones it did not.
func scanStages(bundle string) clivalidate.Stages {
	return clivalidate.Stages{
		Ran: []string{
			"S1 inventory (binaries, nested archives, encoding)",
			"S3 hidden content",
			"S4 injection signatures (bundle " + bundle + ")",
		},
		NotRun: []string{
			"manifest rules " + clivalidate.ManifestRules(),
			"S2 secrets",
			"S5 AI Review",
			"S6 support scripts and undeclared tools",
			"S7 declared MCP servers",
			"S8 publisher signals",
			"S9 the diff against the previous version",
		},
	}
}

// scanS1 runs the S1 subset over already-read file contents — the same
// classification, severities, and wording the pipeline's S1 stage and the
// CLI's local scan produce, built on the same pkg/archive predicates. A
// clean folder answers an empty list, never nil: the Result crosses the IPC as
// JSON and the Validate page reads the list's length.
func scanS1(files []scanFile) []InventoryFinding {
	out := []InventoryFinding{}
	for _, f := range files {
		switch {
		case archive.IsExecutable(f.content):
			out = append(out, InventoryFinding{
				Scanner: "S1/binary-executable", Severity: "critical",
				Title:    "Executable binary in package",
				FilePath: f.path,
				Detail:   "executables and shared libraries are blocked for all kinds in v1",
			})
		case archive.IsArchiveData(f.content):
			out = append(out, InventoryFinding{
				Scanner: "S1/nested-archive", Severity: "critical",
				Title:    "Nested archive in package",
				FilePath: f.path,
				Detail:   "nested archives are not allowed (unpack depth > 1)",
			})
		case archive.IsImagePath(f.path):
			// An image: not text, not a finding.
		case archive.LooksText(archive.Head(f.content)):
			if !utf8.Valid(f.content) {
				out = append(out, InventoryFinding{
					Scanner: "S1/non-utf8", Severity: "low",
					Title:    "Non-UTF-8 text file",
					FilePath: f.path,
					Detail:   "the registry inventories package text as UTF-8",
				})
			}
		default:
			out = append(out, InventoryFinding{
				Scanner: "S1/opaque-binary", Severity: "info",
				Title:    "Opaque binary file",
				FilePath: f.path,
				Detail:   "not text, not an image — a reviewer will be asked to look",
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].FilePath != out[j].FilePath {
			return out[i].FilePath < out[j].FilePath
		}
		return out[i].Scanner < out[j].Scanner
	})
	return out
}

// severityRank orders finding severities most-severe-first for display.
var severityRank = map[rules.Severity]int{
	rules.SeverityCritical: 0,
	rules.SeverityHigh:     1,
	rules.SeverityMedium:   2,
	rules.SeverityLow:      3,
	rules.SeverityInfo:     4,
}

// sortFindings sorts findings by severity, then path, then line, then rule.
func sortFindings(findings []rules.Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
		if severityRank[a.Severity] != severityRank[b.Severity] {
			return severityRank[a.Severity] < severityRank[b.Severity]
		}
		if a.FilePath != b.FilePath {
			return a.FilePath < b.FilePath
		}
		if a.LineStart != b.LineStart {
			return a.LineStart < b.LineStart
		}
		return a.RuleID < b.RuleID
	})
}
