package install

import (
	"os"

	"github.com/blaktron/agentry-cli/pkg/dirpublish"
	"github.com/blaktron/agentry-cli/pkg/export"
)

// removeAgentsMDSection takes the QuickAgent's section out of the
// AGENTS.md at docPath. The file is the project's own: only the lines an
// install wrote there go (export.RemoveAgentsMDSection), and every other
// line stays.
func removeAgentsMDSection(docPath, ns, name string) error {
	raw, err := os.ReadFile(docPath) //nolint:gosec // fixed doc name under the project dir
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	rest, found := export.RemoveAgentsMDSection(raw, ns, name)
	if !found {
		return nil
	}
	return dirpublish.ReplaceFile(docPath, rest, 0o644)
}
