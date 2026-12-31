package main

import (
	"fmt"
	"path/filepath"
	"slices"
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

// Sidebar order: app (w1, w3), web (w2, w5), No project (w4); agents in
// that order: p1, p3a, p3b, p2, pE, p4. p9's space is not listed and pE
// has no pane id, so neither is ever picked.
func TestNextWaiting(t *testing.T) {
	projects := []Project{{Name: "app", Workspaces: []string{"w3", "w1"}}, {Name: "web", Workspaces: []string{"w2", "w5"}}}
	agent := func(space, pane, status string) herdrAgent {
		return herdrAgent{WorkspaceID: space, PaneID: pane, Status: status}
	}
	all := []herdrAgent{agent("w4", "p4", "blocked"), agent("w1", "p1", "blocked"), agent("w3", "p3a", "working"),
		agent("w3", "p3b", "blocked"), agent("w9", "p9", "blocked"), agent("w2", "p2", "blocked"), agent("w2", "", "blocked")}
	snap := func(space, pane string, agents []herdrAgent) snapshot {
		var ws []herdrWorkspace
		for _, id := range []string{"w1", "w2", "w3", "w4", "w5"} {
			ws = append(ws, herdrWorkspace{ID: id, Focused: id == space})
		}
		agents = slices.Clone(agents)
		for i := range agents {
			agents[i].Focused = agents[i].Focused || pane != "" && agents[i].PaneID == pane
		}
		return snapshot{ws, agents}
	}
	for _, tc := range []struct {
		name, space, pane string
		agents            []herdrAgent
		want              string
	}{
		{"nothing focused: from the top", "", "", all, "p1"},
		{"after the focused agent", "w1", "p1", all, "p3b"},
		{"to the next project", "w3", "p3b", all, "p2"},
		{"skips an empty pane id, into No project", "w2", "p2", all, "p4"},
		{"wraps around", "w4", "p4", all, "p1"},
		{"the focused space's own agent comes next", "w3", "", all, "p3b"},
		{"the focused agent wins over the focused space", "w2", "p1", all, "p3b"},
		{"the first of two focused agents", "", "", []herdrAgent{{WorkspaceID: "w1", PaneID: "p1", Focused: true},
			{WorkspaceID: "w2", PaneID: "p2", Status: "blocked", Focused: true}, agent("w4", "p4", "blocked")}, "p2"},
		{"a focused space without agents", "w5", "", all, "p4"},
		{"the only waiting agent stays", "w1", "p1", []herdrAgent{agent("w1", "p1", "blocked"), agent("w3", "p3a", "working")}, "p1"},
		{"none waits", "w1", "", []herdrAgent{agent("w1", "p1", "working"), agent("w2", "p2", "done")}, ""},
		{"only unlisted or without a pane", "", "", []herdrAgent{agent("w9", "p9", "blocked"), agent("w2", "", "blocked")}, ""},
		{"no agents", "w1", "", nil, ""},
	} {
		if got := nextWaiting(projects, snap(tc.space, tc.pane, tc.agents)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// next focuses the waiting agent; with none it says so, also in Herdr,
// whose failure there is only a warning. A failed focus is an error.
func TestRunNext(t *testing.T) {
	usePluginDir(t)
	fake := fakeHerdr(t)
	calls := filepath.Join(fake, "actions") // the calls the fake does not answer
	answer := func(focusReply, notifyExit string) {
		wrapHerdr(t, fake, fmt.Sprintf(`case "$1 $2" in
  "agent focus") echo "$@" >> %[1]q; echo %[2]q; exit ;;
  "notification show") echo "$@" >> %[1]q; exit %[3]s ;;
esac`, calls, focusReply, notifyExit))
	}
	runNext := func() (string, error) {
		writeFile(t, calls, "")
		var out strings.Builder
		err := run([]string{"next"}, &out)
		return out.String(), err
	}
	answer(`{"result":{"agent":{},"type":"agent"}}`, "0")
	writeHerdrState(t, fake, `{"workspace_id":"w1","focused":true},{"workspace_id":"w2"}`,
		`{"workspace_id":"w1","pane_id":"p1","agent_status":"blocked","focused":true},{"workspace_id":"w2","pane_id":"p2","agent_status":"blocked"}`)
	if out, err := runNext(); err != nil || out != "" || readFile(t, calls) != "agent focus p2\n" {
		t.Fatalf("waiting: out %q, err %v, calls %q", out, err, readFile(t, calls))
	}

	answer(`{"error":{"message":"no such pane"}}`, "0")
	if _, err := runNext(); err == nil || !strings.Contains(err.Error(), "no such pane") {
		t.Fatalf("failed focus: err = %v", err)
	}

	writeHerdrState(t, fake, `{"workspace_id":"w1","focused":true}`, `{"workspace_id":"w1","pane_id":"p1","agent_status":"working"}`)
	if out, err := runNext(); err != nil || out != "No agent is waiting for you.\n" ||
		readFile(t, calls) != "notification show No agent is waiting for you.\n" {
		t.Fatalf("none waits: out %q, err %v, calls %q", out, err, readFile(t, calls))
	}
	answer("", "1")
	if out, err := runNext(); err != nil || !strings.HasPrefix(out, "No agent is waiting for you. Warning: showing it in Herdr failed: ") {
		t.Fatalf("failed notification: out %q, err %v", out, err)
	}
}
