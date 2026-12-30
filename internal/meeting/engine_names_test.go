package meeting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A transcript names the transcriber and the speaker separation at the
// versions the packages carry, which are the ones the licence notices list.
func TestATranscriptNamesTheProgramsThePackagesCarry(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "notices", "sidecars", "sidecars.json"))
	if err != nil {
		t.Fatal(err)
	}
	var carried []struct{ Name, Version string }
	if err := json.Unmarshal(b, &carried); err != nil {
		t.Fatal(err)
	}
	for name, said := range map[string]string{"whisper.cpp": Transcriber, "sherpa-onnx": DiarizerName} {
		found := false
		for _, c := range carried {
			if c.Name != name {
				continue
			}
			found = true
			if want := name + " " + c.Version + ","; !strings.HasPrefix(said, want) {
				t.Errorf("a transcript says %q, and the packages carry %q", said, want)
			}
		}
		if !found {
			t.Errorf("the notices list no %s", name)
		}
	}
}
