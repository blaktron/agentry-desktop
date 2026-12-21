package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/blaktron/agentry-cli/pkg/runner/persistent"

	"github.com/blaktron/agentry-desktop/internal/install"
)

// reachRig installs a release that declares the web tools, a browser and
// fetch, and returns its name.
func reachRig(t *testing.T) (*persistentRig, string) {
	t.Helper()
	rig := newPersistentRig(t)
	reg := persistentStubWith(t, "    web: true\n    browser: true\n    fetch: true\n")
	rig.p.installs = &InstallAPI{app: rig.p.app, engine: install.NewEngine()}
	v, err := rig.p.Install(reg, "acme/helper")
	if err != nil {
		t.Fatal(err)
	}
	rig.asked = nil
	return rig, v.Name
}

func reachEntry(t *testing.T, v *PersistentAgentView, id string) PersistentRosterEntry {
	t.Helper()
	for _, e := range v.Roster {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("no %q entry in %+v", id, v.Roster)
	return PersistentRosterEntry{}
}

// The browser and fetch cards say they take a site list and carry its
// hosts; the web tools and the bypass take none.
func TestTheBrowserAndFetchCardsCarryTheirSiteLists(t *testing.T) {
	rig, name := reachRig(t)
	v, err := rig.p.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{persistent.EntryBrowser, persistent.EntryFetch} {
		if e := reachEntry(t, v, id); !e.Sited || len(e.Sites) != 0 || e.On {
			t.Errorf("%s: %+v", id, e)
		}
	}
	for _, id := range []string{persistent.EntryWeb, persistent.EntryUnreviewed} {
		if e := reachEntry(t, v, id); e.Sited {
			t.Errorf("%s takes a site list: %+v", id, e)
		}
	}
}

// A first host narrows any public address to a list and asks nothing. A
// host added to a list widens it, and so does emptying it: both ask in the
// native dialog, and a No leaves the list as it was. Removing a host from a
// list that keeps another asks nothing.
func TestWideningASiteListAsksAndNarrowingItDoesNot(t *testing.T) {
	rig, name := reachRig(t)
	for _, id := range []string{persistent.EntryUnreviewed, persistent.EntryBrowser, persistent.EntryFetch} {
		if _, err := rig.p.Configure(name, PersistentChange{Switch: &PersistentSwitch{ID: id, On: true}}); err != nil {
			t.Fatal(err)
		}
	}
	rig.asked = nil
	v, err := rig.p.Configure(name, PersistentChange{AddBrowserSites: []string{"Docs.Example.com"}, AddFetchSites: []string{"api.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if d := rig.dialogs(); len(d) != 0 {
		t.Errorf("a first host asked: %q", d)
	}
	if got := reachEntry(t, v, persistent.EntryBrowser).Sites; !slices.Equal(got, []string{"docs.example.com"}) {
		t.Errorf("the browser's sites: %v", got)
	}
	if got := reachEntry(t, v, persistent.EntryFetch).Sites; !slices.Equal(got, []string{"api.example.com"}) {
		t.Errorf("fetch's sites: %v", got)
	}

	rig.answer = false
	if _, err := rig.p.Configure(name, PersistentChange{AddBrowserSites: []string{"*.example.org"}}); err == nil {
		t.Fatal("a No widened the list")
	}
	if v, _ := rig.p.Get(name); !slices.Equal(reachEntry(t, v, persistent.EntryBrowser).Sites, []string{"docs.example.com"}) {
		t.Fatalf("a refused add changed the list: %v", reachEntry(t, v, persistent.EntryBrowser).Sites)
	}
	if _, err := rig.p.Configure(name, PersistentChange{RemoveFetchSites: []string{"api.example.com"}}); err == nil {
		t.Fatal("a No emptied the list")
	}

	rig.answer = true
	rig.asked = nil
	if v, err = rig.p.Configure(name, PersistentChange{AddBrowserSites: []string{"*.example.org"}}); err != nil {
		t.Fatal(err)
	}
	if d := rig.dialogs(); len(d) == 0 {
		t.Error("widening a list asked nothing")
	}
	if got := reachEntry(t, v, persistent.EntryBrowser).Sites; !slices.Equal(got, []string{"*.example.org", "docs.example.com"}) {
		t.Errorf("the browser's sites: %v", got)
	}
	rig.asked = nil
	if v, err = rig.p.Configure(name, PersistentChange{RemoveBrowserSites: []string{"docs.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if d := rig.dialogs(); len(d) != 0 {
		t.Errorf("narrowing a list asked: %q", d)
	}
	if got := reachEntry(t, v, persistent.EntryBrowser).Sites; !slices.Equal(got, []string{"*.example.org"}) {
		t.Errorf("after the removal: %v", got)
	}
	if _, err := rig.p.Configure(name, PersistentChange{AddFetchSites: []string{"https://api.example.com/x"}}); err == nil || !strings.Contains(err.Error(), "host") {
		t.Errorf("a host with a scheme and a path: %v", err)
	}
}

// The browser switches on with AI Review on, which then reads its pages, and
// Without AI Review stays a separate switch that asks first.
func TestTheBrowserSwitchesOnWithAIReviewOn(t *testing.T) {
	rig, name := reachRig(t)
	v, err := rig.p.Configure(name, PersistentChange{Switch: &PersistentSwitch{ID: persistent.EntryBrowser, On: true}})
	if err != nil {
		t.Fatalf("the browser with AI Review on: %v", err)
	}
	if !reachEntry(t, v, persistent.EntryBrowser).On || reachEntry(t, v, persistent.EntryUnreviewed).On {
		t.Errorf("the browser on and the bypass off: %+v", v.Roster)
	}
	rig.asked = nil
	v, err = rig.p.Configure(name, PersistentChange{Switch: &PersistentSwitch{ID: persistent.EntryUnreviewed, On: true}})
	if err != nil {
		t.Fatal(err)
	}
	if !reachEntry(t, v, persistent.EntryBrowser).On || !reachEntry(t, v, persistent.EntryUnreviewed).On {
		t.Errorf("the browser and the bypass: %+v", v.Roster)
	}
	if d := rig.dialogs(); len(d) == 0 || !strings.Contains(strings.Join(d, "\n"), "AI Review") {
		t.Errorf("the bypass was switched on without a dialog that names AI Review: %q", d)
	}
}
