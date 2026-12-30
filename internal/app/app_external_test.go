package app

import (
	"context"
	"strings"
	"testing"
)

// The frontend renders content other people wrote, and its links come here:
// a web address is handed to the system browser as it is, and anything else
// is refused with nothing opened and no part of the address in the refusal,
// since a failed call's message is shown and its arguments stay out of the
// log.
func TestOpenExternalOpensOnlyWebAddresses(t *testing.T) {
	var opened []string
	old := browserOpenURL
	browserOpenURL = func(_ context.Context, url string) { opened = append(opened, url) }
	t.Cleanup(func() { browserOpenURL = old })
	a := &App{ctx: context.Background()}

	for _, url := range []string{
		"https://registry.example/agents/me/reader?tab=readme#top",
		"http://127.0.0.1:8080/",
	} {
		opened = nil
		if err := a.OpenExternal(url); err != nil {
			t.Errorf("%s: refused: %v", url, err)
		}
		if len(opened) != 1 || opened[0] != url {
			t.Errorf("%s: the browser was handed %q", url, opened)
		}
	}

	for name, url := range map[string]string{
		"a file":                         "file:///etc/marker-passwd",
		"a script":                       "javascript:alert('marker')",
		"a script in capitals":           "JavaScript:alert('marker')",
		"data":                           "data:text/html,<p>marker</p>",
		"another program's scheme":       "vscode://marker/open",
		"a bare host":                    "marker.example/path",
		"no scheme":                      "//marker.example/path",
		"a scheme with no slashes":       "https:marker.example",
		"a web address behind a space":   " https://marker.example/",
		"a web address behind a newline": "\nhttps://marker.example/",
		"a web address inside another":   "file:///marker?https://marker.example/",
		"nothing":                        "",
	} {
		opened = nil
		err := a.OpenExternal(url)
		if err == nil {
			t.Errorf("%s: not refused", name)
			continue
		}
		if len(opened) != 0 {
			t.Errorf("%s: refused, and the browser was handed %q", name, opened)
		}
		if strings.Contains(err.Error(), "marker") {
			t.Errorf("%s: the refusal repeats the address: %v", name, err)
		}
	}
}
