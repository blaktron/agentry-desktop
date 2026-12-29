package app

import (
	"os"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/runner/receipt"
	"github.com/blaktron/agentry-cli/pkg/runner/session"
)

// reasonDetails are the details of each reason code that has some, every one
// held to the CLI's list below.
var reasonDetails = map[receipt.ReasonCode][]string{
	receipt.ReasonMCPInstallFailed: {receipt.InstallPinChanged, receipt.InstallStoreChanged, receipt.InstallImage, receipt.InstallProxy,
		receipt.InstallBuilder, receipt.InstallRuntimeCheck, receipt.InstallRecord},
	receipt.ReasonInputRefused: {receipt.InputMalware, receipt.InputNameClash, receipt.InputUnreadable, receipt.InputFlagged,
		receipt.InputNotReviewed, receipt.InputSourceCap, receipt.InputSourceFetch},
	receipt.ReasonInputsNotDecoded: {receipt.DecodeImage, receipt.DecodeRun},
	receipt.ReasonRunnerBlocked:    {receipt.BlockedToolsUnrecorded, receipt.BlockedInputsUnread, receipt.BlockedReportUnwritten},
	receipt.ReasonOrgPolicy:        {receipt.OrgPolicyClient, receipt.OrgPolicyManagedApproval},
	receipt.ReasonModelRefused:     receipt.RefusalCategories(),
	receipt.ReasonHostRefused: {receipt.HostAddress, receipt.HostKeyUnknown, receipt.HostKeyChanged, receipt.HostAuth,
		receipt.HostCredential, receipt.HostUnreachable, receipt.HostHosted},
	receipt.ReasonDesktopRefused: receipt.DesktopDetails(),
}

// Every code of the CLI's closed list, and every detail of one, has its
// sentence in the page's table (runReason.ts), so a CLI that adds a code is
// not moved to without a word for it.
func TestEveryRunReasonHasItsSentence(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/runReason.ts")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	for _, code := range receipt.ReasonCodes() {
		if !strings.Contains(src, `case "`+string(code)+`":`) {
			t.Errorf("runReason.ts has no sentence for the reason %q", code)
		}
	}
	for code, details := range reasonDetails {
		for _, d := range details {
			if got := (&receipt.Reason{Code: code, Detail: d}).Clean(); got == nil || got.Detail != d {
				t.Errorf("%q is no detail of %q in the CLI's list", d, code)
			}
			if !strings.Contains(src, "\n  "+d+": ") && !strings.Contains(src, "\n  \""+d+"\": ") {
				t.Errorf("runReason.ts has no words for the detail %q of %q", d, code)
			}
		}
	}
}

// Every reason a session ends for has its words on the chat's page
// (sessionChat.ts), so none is shown as the engine's own code.
func TestEverySessionEndHasItsWords(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/sessionChat.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []session.EndReason{
		session.EndFinished, session.EndQuit, session.EndIdle, session.EndWall, session.EndUserTurns, session.EndToolBudget,
		session.EndCostBudget, session.EndPlanLimit, session.EndOrgPolicy, session.EndOutOfCredits, session.EndHarness, session.EndCancelled,
	} {
		if !strings.Contains(string(raw), "\n  "+string(r)+": \"") {
			t.Errorf("sessionChat.ts has no words for the end %q", r)
		}
	}
}
