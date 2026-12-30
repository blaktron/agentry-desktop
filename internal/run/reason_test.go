package run

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/runner/engine"
	"github.com/blaktron/agentry-cli/pkg/runner/policy"
	"github.com/blaktron/agentry-cli/pkg/runner/receipt"
)

// A release that declares a command the operator policy does not catalogue is
// refused before the engine starts, and the error still carries the class and
// the reason, naming the command, for the app to say.
func TestARefusedCommandKeepsItsReason(t *testing.T) {
	_, regURL, _, _ := runFixture(t)
	path, err := policy.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.Save(path, policy.Default()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUN_TEST_TOKEN", "env-secret")
	res, err := Run(context.Background(), request(regURL, filepath.Join(t.TempDir(), "out")), &strings.Builder{})
	if res != nil || err == nil {
		t.Fatalf("res %+v, err %v, want a refusal", res, err)
	}
	want := &receipt.Reason{Code: receipt.ReasonExecNotProvided, Names: []string{"echo"}}
	if got := receipt.ReasonOf(err); !reflect.DeepEqual(got, want) {
		t.Fatalf("reason = %+v, want %+v (%v)", got, want, err)
	}
	refused := Refused("ab12cd34", "acme/reporter@1.0.0", err)
	if refused == nil || refused.ExitCode != engine.ExitPolicy || refused.ExitClass != "policy" || refused.Status != "error" ||
		refused.RunID != "ab12cd34" || refused.OutDir != "" || !reflect.DeepEqual(refused.Reason, want) || refused.Error != err.Error() {
		t.Fatalf("refused = %+v", refused)
	}
}

// An error with no reason, and none at all, stay as they are.
func TestAnErrorWithNoReasonIsNoRefusal(t *testing.T) {
	for _, err := range []error{nil, context.Canceled, engine.Classify(engine.ExitGateway, context.DeadlineExceeded)} {
		if r := Refused("ab12cd34", "acme/reporter@1.0.0", err); r != nil {
			t.Fatalf("%v: %+v", err, r)
		}
	}
}
