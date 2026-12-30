package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/trust"
)

// retiredNoteFixture is what the frontend's tests hold their own words for a
// retired signing key to (frontend/tests/attestation.test.ts): the CLI's, for
// every form of date a registry may give. AGENTRY_UPDATE_FIXTURES=1 rewrites
// it after a CLI bump. The path is from this package, two levels below the
// root.
const retiredNoteFixture = "../../frontend/tests/fixtures/retiredNotes.json"

func TestTheFrontendsRetiredKeyWordsAreTheCLIs(t *testing.T) {
	type noted struct {
		RetiredAt string `json:"retiredAt"`
		Note      string `json:"note"`
	}
	var cases []noted
	for _, at := range []string{
		"", "2026-09-20T10:00:00Z", "2026-09-20T23:30:00-05:00", "2026-09-20T00:30:00.250+02:00", "2026-09-20",
		"2026-02-30T10:00:00Z", "2026-09-20T10:00:00", "last\nweek", "caf\u00e9", strings.Repeat("x", 41),
	} {
		cases = append(cases, noted{at, trust.AttestationResult{KeyRetired: true, KeyRetiredAt: at}.RetiredNote()})
	}
	want, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("AGENTRY_UPDATE_FIXTURES") == "1" {
		if err := os.WriteFile(retiredNoteFixture, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(retiredNoteFixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s is not the pinned CLI's words; rerun with AGENTRY_UPDATE_FIXTURES=1\ngot:\n%s\nwant:\n%s", retiredNoteFixture, got, want)
	}
}
