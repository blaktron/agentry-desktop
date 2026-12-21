package run

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/blaktron/agentry-cli/pkg/runner/adapter"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
)

// HarnessChoice is Settings → Models' harness: the container harness the
// runner policy chooses, the two it is chosen from, and the harness a run on
// the default model takes, which is the vendor's own for a model paid by a
// model sign-in whatever the choice says. It is what `agentry harness
// --json` reports, read through the same packages.
type HarnessChoice struct {
	// Harness is the container harness the policy chooses: docker-agent
	// when the policy does not name one.
	Harness string `json:"harness"`
	// Choices are the container harnesses, the default first.
	Choices []string `json:"choices"`
	// RunsOn is the harness a run on the default model uses when it names
	// none: Harness, or the vendor's for a model paid by a model sign-in.
	RunsOn string `json:"runsOn"`
	// PolicyPath is the policy file that holds the choice.
	PolicyPath string `json:"policyPath"`
	// Overseer is the saved model that is the Agentry harness's overseer,
	// nil when there is none.
	Overseer *OverseerChoice `json:"overseer,omitempty"`
	// OverseerOptions is each saved model, with whether it can be the
	// overseer and, when it cannot, why not.
	OverseerOptions []OverseerOption `json:"overseerOptions"`
}

// OverseerChoice is the overseer the policy names.
type OverseerChoice struct {
	// ID and Name are the saved model's.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Occasions is what it does, in words: its summaries, loop messages,
	// reading of a turn's end and checks.
	Occasions string `json:"occasions"`
}

// OverseerOption is a saved model as the overseer's choice offers it.
type OverseerOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Reason is why the model cannot be the overseer, empty when it can.
	Reason string `json:"reason,omitempty"`
}

// ContainerHarness reads the container harness this computer's runs use.
// With no policy file yet it is the default, and nothing is written.
func ContainerHarness() (*HarnessChoice, error) {
	pol, path, _, err := readModelsPolicy()
	if err != nil {
		return nil, err
	}
	return harnessChoice(pol, path), nil
}

// SetContainerHarness chooses the container harness runs, chats and
// persistent agents on this computer use from their next start, as
// `agentry harness use` does. The default is written as no key at all, so
// a policy that never chose stays as it was and an older CLI or app on the
// same computer keeps reading it; choosing the default with no policy file
// writes nothing. Every other key of the policy is kept.
func SetContainerHarness(name string) (*HarnessChoice, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || policy.CheckContainerHarness(name) != nil {
		return nil, fmt.Errorf("%q is not a container harness: choose %s", name, strings.Join(policy.ContainerHarnesses(), " or "))
	}
	path, err := policy.DefaultPath()
	if err != nil {
		return nil, err
	}
	if name == policy.DockerAgentAdapter {
		pol, _, err := policy.Load(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return harnessChoice(policy.Default(), path), nil
		case err != nil:
			return nil, fmt.Errorf("operator policy: %w", err)
		}
		if pol.ContainerHarness == "" {
			return harnessChoice(pol, path), nil
		}
		pol.ContainerHarness = ""
		if err := policy.Save(path, pol); err != nil {
			return nil, err
		}
		return harnessChoice(pol, path), nil
	}
	pol, _, err := policy.EnsureDefault(path)
	if err != nil {
		return nil, fmt.Errorf("operator policy: %w", err)
	}
	pol.ContainerHarness = name
	if err := policy.Save(path, pol); err != nil {
		return nil, err
	}
	return harnessChoice(pol, path), nil
}

func harnessChoice(pol *policy.Policy, path string) *HarnessChoice {
	c := &HarnessChoice{
		Harness:         pol.RunContainerHarness(),
		Choices:         policy.ContainerHarnesses(),
		RunsOn:          adapter.DefaultFor(pol),
		PolicyPath:      path,
		OverseerOptions: []OverseerOption{},
	}
	if sm, ok := pol.OverseerSaved(); ok {
		c.Overseer = &OverseerChoice{ID: sm.ID, Name: sm.Name, Occasions: pol.OverseerBlock.Occasions()}
	}
	_, models, _ := pol.SavedModels()
	for _, sm := range models {
		o := OverseerOption{ID: sm.ID, Name: sm.Name}
		// The model as the overseer: the harness must reach it and its
		// window must hold what the default model's does.
		if with, err := pol.WithOverseer(sm.ID); err != nil {
			o.Reason = err.Error()
		} else if err := adapter.CheckOverseer(with); err != nil {
			o.Reason = err.Error()
		}
		c.OverseerOptions = append(c.OverseerOptions, o)
	}
	return c
}

// SetOverseer chooses the saved model that is the Agentry harness's
// overseer, by its id or name, or turns it off with "off", as `agentry
// harness overseer` does. A model the harness cannot use, or any choice
// while the Agentry harness is not the one chosen, is refused with its
// reason. Off removes the key, so a policy that never chose stays as it was
// for an older CLI or app on the same computer.
func SetOverseer(ref string) (*HarnessChoice, error) {
	path, err := policy.DefaultPath()
	if err != nil {
		return nil, err
	}
	pol, _, err := policy.Load(path)
	switch {
	case errors.Is(err, os.ErrNotExist) && strings.EqualFold(strings.TrimSpace(ref), policy.OverseerOff):
		return harnessChoice(policy.Default(), path), nil
	case err != nil:
		return nil, fmt.Errorf("operator policy: %w", err)
	}
	next, err := pol.WithOverseer(ref)
	if err != nil {
		return nil, err
	}
	if next.OverseerBlock != nil {
		if next.RunContainerHarness() != policy.AgentryHarnessAdapter {
			return nil, fmt.Errorf("the overseer is part of the Agentry harness: choose it first")
		}
		if err := adapter.CheckOverseer(next); err != nil {
			return nil, err
		}
	}
	if err := policy.Save(path, next); err != nil {
		return nil, err
	}
	return harnessChoice(next, path), nil
}
