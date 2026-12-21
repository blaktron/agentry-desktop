package run

// Settings → Models' harness: the policy's containerHarness, read and
// written through the policy package the CLI reads, so `agentry harness`
// and the app agree.

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/runner/adapter"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
)

func TestContainerHarnessIsDockerAgentWithNoPolicy(t *testing.T) {
	isolateRunEnv(t)
	got, err := ContainerHarness()
	if err != nil {
		t.Fatal(err)
	}
	if got.Harness != policy.DockerAgentAdapter || got.RunsOn != policy.DockerAgentAdapter {
		t.Fatalf("no policy reads as %+v, want docker-agent", got)
	}
	if strings.Join(got.Choices, ",") != "docker-agent,agentry-harness" {
		t.Fatalf("choices %v, want docker-agent then agentry-harness", got.Choices)
	}
	// Choosing the default with no policy file writes no file.
	if _, err := SetContainerHarness(policy.DockerAgentAdapter); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(got.PolicyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("choosing the default wrote a policy file: %v", err)
	}
}

func TestSetContainerHarnessWritesTheKeyTheCLIReads(t *testing.T) {
	isolateRunEnv(t)
	got, err := SetContainerHarness(" Agentry-Harness ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Harness != adapter.AgentryHarnessAdapterName || got.RunsOn != adapter.AgentryHarnessAdapterName {
		t.Fatalf("after choosing the Agentry harness: %+v", got)
	}
	pol, _, err := policy.Load(got.PolicyPath)
	if err != nil {
		t.Fatalf("the CLI cannot load the policy the app wrote: %v", err)
	}
	if pol.ContainerHarness != adapter.AgentryHarnessAdapterName || adapter.DefaultFor(pol) != adapter.AgentryHarnessAdapterName {
		t.Fatalf("the policy holds containerHarness %q, a run takes %s", pol.ContainerHarness, adapter.DefaultFor(pol))
	}

	// The rest of the policy is kept, and the default takes the key out.
	pol.Budgets.MaxTurns = 33
	if err := policy.Save(got.PolicyPath, pol); err != nil {
		t.Fatal(err)
	}
	back, err := SetContainerHarness(policy.DockerAgentAdapter)
	if err != nil {
		t.Fatal(err)
	}
	if back.Harness != policy.DockerAgentAdapter {
		t.Fatalf("after choosing Docker Agent: %+v", back)
	}
	b, err := os.ReadFile(got.PolicyPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "\ncontainerHarness:") {
		t.Fatalf("the default left the key in the policy:\n%s", b)
	}
	after, _, _ := policy.Load(got.PolicyPath)
	if after.Budgets.MaxTurns != 33 {
		t.Fatalf("the harness write lost the budgets: %+v", after.Budgets)
	}
}

func TestSetContainerHarnessRefusesAnotherHarness(t *testing.T) {
	isolateRunEnv(t)
	for _, name := range []string{"", "claude-image", "codex"} {
		if _, err := SetContainerHarness(name); err == nil {
			t.Fatalf("%q was taken as a container harness", name)
		}
	}
	path, _ := policy.DefaultPath()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused choice wrote a policy file: %v", err)
	}
}

// A model paid by a model sign-in runs on its vendor's harness whatever the
// choice says, and the answer says so.
func TestContainerHarnessSaysASignInModelRunsOnItsVendorsHarness(t *testing.T) {
	isolateRunEnv(t)
	if _, err := SetContainerHarness(adapter.AgentryHarnessAdapterName); err != nil {
		t.Fatal(err)
	}
	path, _ := policy.DefaultPath()
	pol, _, err := policy.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	pol.Model.Provider = "openai"
	pol.Model.APIKeyKind = policy.KeyKindChatGPTPlan
	if err := policy.Save(path, pol); err != nil {
		t.Fatal(err)
	}
	got, err := ContainerHarness()
	if err != nil {
		t.Fatal(err)
	}
	if got.Harness != adapter.AgentryHarnessAdapterName || got.RunsOn != adapter.CodexImageAdapterName {
		t.Fatalf("a ChatGPT plan's default model reads as %+v, want the choice kept and runs on codex-image", got)
	}
}

func TestTheOverseerIsChosenAmongTheSavedModelsAndOnlyWhileTheAgentryHarnessIs(t *testing.T) {
	l := newLab(t)
	mustSave(t)(AddProviderModel(context.Background(), labEndpoint, ModelDraft{Name: "Qwen", Model: "qwen3"}, io.Discard))
	llama := mustSave(t)(AddModel(context.Background(), "custom-lab", ModelDraft{Name: "Llama", Model: "llama4", ContextWindow: 65536}, io.Discard))
	mustSave(t)(AddModel(context.Background(), "custom-lab", ModelDraft{Name: "Small", Model: "qwen3", ContextWindow: 16384}, io.Discard))

	got, err := ContainerHarness()
	if err != nil || got.Overseer != nil || len(got.OverseerOptions) != 3 {
		t.Fatalf("a policy with none: %+v %v", got, err)
	}
	// The default is the Agentry harness's to take it, and not yet chosen.
	if _, err := SetOverseer("Llama"); err == nil || !strings.Contains(err.Error(), "choose it first") {
		t.Fatalf("on Docker Agent: %v", err)
	}
	if _, err := SetContainerHarness("agentry-harness"); err != nil {
		t.Fatal(err)
	}
	got, err = SetOverseer("Llama")
	if err != nil {
		t.Fatal(err)
	}
	if got.Overseer == nil || got.Overseer.ID != llama.ID || got.Overseer.Name != "Llama" || !strings.Contains(got.Overseer.Occasions, "summaries") {
		t.Fatalf("after choosing: %+v", got.Overseer)
	}
	pol := l.policy(t)
	if pol.OverseerBlock == nil || pol.OverseerBlock.Model != llama.ID {
		t.Fatalf("the CLI's policy holds %+v", pol.OverseerBlock)
	}
	// Models whose window is smaller than the default's are not offered, with the reason.
	reasons := map[string]string{}
	for _, o := range got.OverseerOptions {
		reasons[o.Name] = o.Reason
	}
	if reasons["Qwen"] != "" || reasons["Llama"] != "" || !strings.Contains(reasons["Small"], "smaller than the default model's") {
		t.Fatalf("options: %+v", got.OverseerOptions)
	}
	if _, err := SetOverseer("Small"); err == nil || !strings.Contains(err.Error(), "smaller than the default model's") {
		t.Fatalf("a model with a small window: %v", err)
	}
	if _, err := SetOverseer("nope"); err == nil || !strings.Contains(err.Error(), "not a saved model") {
		t.Fatalf("an unknown model: %v", err)
	}

	// Off takes the key out.
	got, err = SetOverseer("off")
	if err != nil || got.Overseer != nil {
		t.Fatalf("off: %+v %v", got, err)
	}
	if text, _ := os.ReadFile(got.PolicyPath); strings.Contains(string(text), "\noverseer:") {
		t.Fatalf("off leaves the key:\n%s", text)
	}
}

func TestASavedModelsSummarySizeIsSetAndClearedAndLeftAloneByAnEditThatDoesNotSetIt(t *testing.T) {
	newLab(t)
	sm := mustSave(t)(AddProviderModel(context.Background(), labEndpoint, ModelDraft{Name: "Qwen", Model: "qwen3"}, io.Discard))
	edit := func(d ModelDraft) *SavedModel {
		t.Helper()
		res, err := EditModel(context.Background(), sm.ID, d, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return res.Saved
	}
	if got := edit(ModelDraft{SetCompactAt: true, CompactAt: 20000}); got.CompactAt != 20000 {
		t.Fatalf("set: %+v", got)
	}
	if got := edit(ModelDraft{Name: "Renamed"}); got.CompactAt != 20000 || got.Name != "Renamed" {
		t.Fatalf("an edit that does not set it: %+v", got)
	}
	if _, err := EditModel(context.Background(), sm.ID, ModelDraft{SetCompactAt: true, CompactAt: 40000}, io.Discard); err == nil || !strings.Contains(err.Error(), "summary size") {
		t.Fatalf("past the window: %v", err)
	}
	if got := edit(ModelDraft{SetCompactAt: true}); got.CompactAt != 0 {
		t.Fatalf("cleared: %+v", got)
	}
}
