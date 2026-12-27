package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummary(t *testing.T) {
	ws := func(statuses ...string) []Workspace {
		var out []Workspace
		for _, s := range statuses {
			out = append(out, Workspace{Status: s})
		}
		return out
	}
	for _, tc := range []struct {
		in   []Workspace
		want string
	}{
		{ws("working", "blocked", "working", "idle"), "! 1 blocked  ● 2 working"},
		{ws("idle", "working"), "● 1 working"},
		{ws("idle", "done", noAgent), "done"},
		{ws(noAgent, "unknown", "idle"), "idle"},
		{ws(noAgent, "unknown"), "unknown"},
		{ws(noAgent), noAgent},
		{nil, noAgent},
	} {
		if got := summary(tc.in); got != tc.want {
			t.Errorf("summary(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// render turns groups into one comparable string.
func render(groups []Group) string {
	var b strings.Builder
	for _, g := range groups {
		fmt.Fprintf(&b, "%s:", g.Name())
		for _, w := range g.Workspaces {
			fmt.Fprintf(&b, " %s=%s", w.Label, w.Status)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestLoadGroups(t *testing.T) {
	config := t.TempDir()
	// The hand-edited file also lists w1 under web: the first project wins.
	writeFile(t, filepath.Join(config, storeFile),
		`[{"name":"app","workspaces":["w3","w1","gone"]},{"name":"web","workspaces":["w2","w1"]},{"name":"empty"}]`)
	fake := fakeHerdr(t)
	writeHerdrState(t, fake,
		`{"workspace_id":"w1","label":"one"},{"workspace_id":"w2","label":"two"},
		 {"workspace_id":"w3","label":"three"},{"workspace_id":"w4","label":"four"},
		 {"workspace_id":"w5","label":"five"}`,
		// w1 has three agents, the most urgent wins; w4's status is new to us.
		`{"workspace_id":"w1","agent_status":"idle"},{"workspace_id":"w1","agent_status":"blocked"},
		 {"workspace_id":"w1","agent_status":"done"},{"workspace_id":"w2","agent_status":"working"},
		 {"workspace_id":"w4","agent_status":"sleeping"}`)

	groups, err := loadGroups(config)
	if err != nil {
		t.Fatal(err)
	}
	// Inside a group, herdr's order wins over the saved order.
	want := "app: one=blocked three=no agent\n" +
		"web: two=working\n" +
		"empty:\n" +
		"No project: four=unknown five=no agent\n"
	if got := render(groups); got != want {
		t.Fatalf("groups:\n%s\nwant:\n%s", got, want)
	}
}

func TestLoadGroupsAllAssigned(t *testing.T) {
	config := t.TempDir()
	writeFile(t, filepath.Join(config, storeFile), `[{"name":"app","workspaces":["w1"]}]`)
	fake := fakeHerdr(t)
	writeHerdrState(t, fake, `{"workspace_id":"w1","label":"one"}`, ``)
	groups, err := loadGroups(config)
	if err != nil {
		t.Fatal(err)
	}
	if got := render(groups); got != "app: one=no agent\n" {
		t.Fatalf("groups:\n%s\nwant no empty No project group", got)
	}
}

func TestLoadGroupsHerdrFails(t *testing.T) {
	fake := fakeHerdr(t)
	writeFile(t, filepath.Join(fake, "workspaces.json"), `not json`)
	if _, err := loadGroups(t.TempDir()); err == nil || !strings.Contains(err.Error(), "herdr workspace list") {
		t.Fatalf("err = %v, want a herdr workspace list error", err)
	}
}
