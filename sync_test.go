package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// space is one entry of herdr's workspace list; token "" means none. A
// space with a token is a heading as sync leaves it with no agent working
// or blocked: it also carries the done sign.
func space(id, token string) string {
	if token == "" {
		return fmt.Sprintf(`{"workspace_id":%q,"label":%q}`, id, "label-"+id)
	}
	return fmt.Sprintf(`{"workspace_id":%q,"label":%q,"tokens":{"project":%q,"project_done":"✓","other":"x"}}`, id, "label-"+id, token)
}

func spaces(s ...string) string { return strings.Join(s, ",") }

// sp is a space with the given tokens, as a JSON object body.
func sp(id, tokens string) string {
	return fmt.Sprintf(`{"workspace_id":%q,"label":%q,"tokens":{%s}}`, id, "label-"+id, tokens)
}

// treeTokens are the tree tokens sync gives a space with no agent: tree,
// before the space's label, and line. json and args give them for space id,
// as JSON in herdr's list and as the arguments of a call. JSON decodes
// \u2800 itself; a call needs the character.
type treeTokens struct{ tree, line string }

func (tt treeTokens) json(id string) string {
	return fmt.Sprintf(`"project_tree":"%slabel-%s","project_line":"%s"`, tt.tree, id, tt.line)
}

func (tt treeTokens) args(id string) string {
	return "--token project_tree=" + tt.tree + "label-" + id + " --token project_line=" + tt.line
}

var (
	treeFirst = treeTokens{"├─ ", "│"}
	treeMid   = treeTokens{"\u2800\u2800├─ ", "│"}
	treeLast  = treeTokens{"\u2800\u2800└─ ", "\u2800"}
	treeOnly  = treeTokens{"└─ ", "\u2800"}
)

// asTree is a space with only tree tokens, and toTree the call that gives
// them to a space without tokens.
func asTree(id string, tree treeTokens) string { return sp(id, tree.json(id)) }

func toTree(id string, tree treeTokens) string { return md(id, tree.args(id)) }

// head is a heading as sync leaves it with the done sign.
func head(id, name string, tree treeTokens) string {
	return sp(id, fmt.Sprintf(`"project":%q,"project_done":"✓",%s`, name, tree.json(id)))
}

// md is the report-metadata call for a space with the given arguments.
func md(id, args string) string {
	return "workspace report-metadata " + id + " --source mxrpr.projects " + args
}

// meta is the call that turns a space without tokens into a heading for
// token with the done sign and the given tree.
func meta(id, token string, tree treeTokens) string {
	return md(id, "--token project="+token+" --token project_done=✓ "+tree.args(id))
}

// syncSetup starts a socket, fakes herdr with the given spaces and saves
// projects in the store folder that run() will use for that socket.
func syncSetup(t *testing.T, projects, list string) (config, fake string, sock *fakeSocket) {
	t.Helper()
	sock = startSocket(t, okReply)
	config = usePluginDir(t)
	if projects != "" {
		writeFile(t, filepath.Join(config, storeFile), projects)
	}
	fake = fakeHerdr(t)
	writeHerdrState(t, fake, list, ``)
	return config, fake, sock
}

// usePluginDir points HERDR_PLUGIN_CONFIG_DIR at a new folder and returns
// the store folder configDir picks in it for the current socket.
func usePluginDir(t *testing.T) string {
	t.Helper()
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", t.TempDir())
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func check(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const mixedProjects = `[{"name":"app","workspaces":["w5","w2"]},{"name":"web","workspaces":["w4"]}]`

func TestSyncMixedLayout(t *testing.T) {
	// w1 has a stale heading, w5 had the heading before w2 joined app.
	config, fake, sock := syncSetup(t, mixedProjects,
		spaces(space("w1", "app"), space("w2", ""), space("w3", ""), space("w4", ""), space("w5", "app"), space("w6", "")))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	// Target: app w2 w5, web w4, No project w1 w3 w6.
	// w2, w5 and w6 are in order already and stay.
	check(t, "moves", sock.moves(), []string{
		"workspace.move w4 5",
		"workspace.move w1 5",
		"workspace.move w3 5",
	})
	check(t, "tokens", metadataCalls(t, fake), []string{
		meta("w2", "app", treeFirst),
		md("w5", "--clear-token project --clear-token project_done "+treeLast.args("w5")), // no longer the heading
		meta("w4", "web", treeOnly),
		md("w1", "--token project=No project "+treeFirst.args("w1")), // w1 had app's heading, done sign included
		toTree("w3", treeMid),
		toTree("w6", treeLast),
	})
}

func TestSyncSecondRunSendsNothing(t *testing.T) {
	// The layout the mixed sync leaves behind.
	config, fake, sock := syncSetup(t, mixedProjects,
		spaces(head("w2", "app", treeFirst), asTree("w5", treeLast), head("w4", "web", treeOnly),
			head("w1", "No project", treeFirst), asTree("w3", treeMid), asTree("w6", treeLast)))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), nil)
}

// A new space at the end of a group: the former last becomes a middle one.
func TestSyncTreeSpaceAdded(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1","w2","w3"]}]`,
		spaces(head("w1", "app", treeFirst), asTree("w2", treeLast), sp("w3", ``)))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), []string{toTree("w2", treeMid), toTree("w3", treeLast)})
}

func TestSyncHeadingClosed(t *testing.T) {
	// w2, the heading of app, was closed: w5 becomes the heading, and the
	// only space, so its line stays blank.
	config, fake, sock := syncSetup(t, mixedProjects,
		spaces(asTree("w5", treeLast), head("w4", "web", treeOnly), head("w1", "No project", treeFirst),
			asTree("w3", treeMid), asTree("w6", treeLast)))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), []string{md("w5", "--token project=app --token project_done=✓ --token project_tree=└─ label-w5")})
	if got := saved(t, config); got != "app:w5\nweb:w4" {
		t.Fatalf("closed id kept:\n%s", got)
	}
}

func TestSyncEmptyListDropsNothing(t *testing.T) {
	config, fake, sock := syncSetup(t, mixedProjects, ``)
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(config, storeFile)); got != mixedProjects {
		t.Fatalf("file changed to:\n%s", got)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), nil)
}

// Without projects only the plain label stays, as the user's row 2 holds
// only project_tree. An empty label has no token: herdr clears it anyway.
func TestSyncWithoutProjectsKeepsOnlyNames(t *testing.T) {
	for name, projects := range map[string]string{"missing file": "", "empty list": "[]"} {
		t.Run(name, func(t *testing.T) {
			config, fake, sock := syncSetup(t, projects,
				spaces(space("w1", "app"), asTree("w2", treeMid), space("w3", "web"), sp("w4", `"project_tree":"label-w4"`),
					`{"workspace_id":"w5","label":" "}`, `{"workspace_id":"w6","label":"","tokens":{"project_tree":"x"}}`))
			if err := syncSidebar(config); err != nil {
				t.Fatal(err)
			}
			check(t, "moves", sock.moves(), nil)
			check(t, "tokens", metadataCalls(t, fake), []string{
				md("w1", "--clear-token project --clear-token project_done --token project_tree=label-w1"),
				md("w2", "--token project_tree=label-w2 --clear-token project_line"),
				md("w3", "--clear-token project --clear-token project_done --token project_tree=label-w3"),
				md("w6", "--clear-token project_tree"),
			})
			if got := readFile(t, filepath.Join(config, storeFile)); got != projects {
				t.Fatalf("file changed to %q", got)
			}
		})
	}
}

// The name line holds the label as herdr stores it.
func TestSyncNameLine(t *testing.T) {
	long := strings.Repeat("ä", 90)
	for _, tc := range []struct {
		name, list string
		want       []string
	}{
		{"label starting with =", spaces(`{"workspace_id":"w1","label":"===docs==="}`, asTree("w2", treeLast)),
			[]string{md("w1", "--token project=app --token project_done=✓ --token project_tree=├─ ===docs=== --token project_line=│")}},
		{"renamed label is one update",
			spaces(`{"workspace_id":"w1","label":"new","tokens":{"project":"app","project_done":"✓","project_tree":"├─ old","project_line":"│"}}`,
				asTree("w2", treeLast)),
			[]string{md("w1", "--token project_tree=├─ new")}},
		{"long label is cut to 80 characters", spaces(`{"workspace_id":"w1","label":"`+long+`"}`, asTree("w2", treeLast)),
			[]string{md("w1", "--token project=app --token project_done=✓ --token project_tree=├─ "+strings.Repeat("ä", 77)+" --token project_line=│")}},
		{"long label, second sync sends nothing",
			spaces(`{"workspace_id":"w1","label":"`+long+`","tokens":{"project":"app","project_done":"✓","project_tree":"├─ `+strings.Repeat("ä", 77)+`","project_line":"│"}}`,
				asTree("w2", treeLast)),
			nil},
		{"empty label", spaces(head("w1", "app", treeFirst), `{"workspace_id":"w2","label":""}`),
			[]string{md("w2", "--token project_tree=\u2800\u2800└─ --token project_line=\u2800")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1","w2"]}]`, tc.list)
			if err := syncSidebar(config); err != nil {
				t.Fatal(err)
			}
			check(t, "moves", sock.moves(), nil)
			check(t, "tokens", metadataCalls(t, fake), tc.want)
		})
	}
}

func TestTokenValue(t *testing.T) {
	for in, want := range map[string]string{
		"  name  ":                      "name",
		"a\tb\x1b[2Jc\u0085":            "ab[2Jc",
		"\u2800\u2800└─ x":              "\u2800\u2800└─ x",
		strings.Repeat("x", 79) + " yz": strings.Repeat("x", 79),
		"  " + strings.Repeat("x", 80):  strings.Repeat("x", 80),
		strings.Repeat("é", 81):         strings.Repeat("é", 80),
		" \t ":                          "",
	} {
		if got := tokenValue(in); got != want {
			t.Errorf("tokenValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSyncSocketError(t *testing.T) {
	config, fake, _ := syncSetup(t, mixedProjects,
		spaces(space("w1", ""), space("w2", ""), space("w4", ""), space("w5", "")))
	startSocket(t, `{"id":"x","error":{"code":"not_found","message":"no such workspace"}}`)
	err := syncSidebar(config)
	if err == nil || !strings.Contains(err.Error(), `move space "label-w4"`) || !strings.Contains(err.Error(), "no such workspace") {
		t.Fatalf("err = %v, want the move error", err)
	}
	// The headings do not depend on the moves, so they are still set.
	check(t, "tokens", metadataCalls(t, fake), []string{meta("w2", "app", treeFirst), toTree("w5", treeLast), meta("w4", "web", treeOnly), meta("w1", "No project", treeOnly)})
}

func TestSyncMetadataErrorDoesNotStopOthers(t *testing.T) {
	config, fake, _ := syncSetup(t, mixedProjects, spaces(space("w2", ""), space("w4", "")))
	writeFile(t, filepath.Join(fake, "fail_meta"), "")
	err := syncSidebar(config)
	if err == nil || strings.Count(err.Error(), "metadata refused") != 2 {
		t.Fatalf("err = %v, want both token failures", err)
	}
}

func TestSyncBrokenFileStopsSync(t *testing.T) {
	config, fake, sock := syncSetup(t, `{"broken`, spaces(space("w1", "app")))
	if err := syncSidebar(config); err == nil || !strings.Contains(err.Error(), "fix or remove it") {
		t.Fatalf("err = %v", err)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), nil)
}

func TestCommandsSync(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app"}]`, spaces(space("w1", ""), space("w2", "")))
	runOK := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := run(args, &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}

	if got := runOK("move", "w2", "app"); got != "Moved space w2 to project \"app\".\n" {
		t.Fatalf("move: %q", got)
	}
	check(t, "moves after move", sock.moves(), []string{"workspace.move w1 2"})
	check(t, "tokens after move", metadataCalls(t, fake), []string{meta("w2", "app", treeOnly), meta("w1", "No project", treeOnly)})

	if got := runOK("create", " web "); got != "Created project \"web\". Add spaces with move.\n" {
		t.Fatalf("create: %q", got)
	}
	if got := runOK("move", "w2"); got != "Moved space w2 out of its project.\n" {
		t.Fatalf("move out: %q", got)
	}
	if got := saved(t, config); got != "app:\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}

	if got := runOK("create", "api", "green"); got != "Created project \"api\". Add spaces with move.\n" {
		t.Fatalf("create with color: %q", got)
	}
	if err := run([]string{"create", "bad", "pink"}, &strings.Builder{}); err == nil || !strings.HasPrefix(err.Error(), `unknown color "pink"`) {
		t.Fatalf("create with bad color: err = %v", err)
	}
	// app has no spaces left after the move out.
	if got := runOK("color", "app", "purple"); got != "Project \"app\" is now purple. It has no spaces yet, so the sidebar does not show it.\n" {
		t.Fatalf("color: %q", got)
	}
	if got := runOK("color", "app", "default"); got != "Project \"app\" is now default. It has no spaces yet, so the sidebar does not show it.\n" {
		t.Fatalf("color default: %q", got)
	}
	if got := saved(t, config); got != "app:\nweb:\napi/green:" {
		t.Fatalf("saved:\n%s", got)
	}

	err := run([]string{"move", "w9", "app"}, &strings.Builder{})
	if err == nil || err.Error() != `no open space with id "w9" (see list)` {
		t.Fatalf("unknown id: err = %v", err)
	}
	err = run([]string{"move", "w1", "nope"}, &strings.Builder{})
	if err == nil || err.Error() != `no project named "nope"` {
		t.Fatalf("unknown project: err = %v", err)
	}
}

func TestDeleteKeepsSpaces(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1"]},{"name":"web","workspaces":["w2"]}]`,
		spaces(space("w1", "app"), space("w2", "web")))
	var out strings.Builder
	if err := run([]string{"delete", "app"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Deleted project \"app\". Its spaces stay open.\n" {
		t.Fatalf("delete: %q", out.String())
	}
	if got := saved(t, config); got != "web:w2" {
		t.Fatalf("saved:\n%s", got)
	}
	// w1 goes after web's space, as the first of "No project".
	check(t, "moves", sock.moves(), []string{"workspace.move w1 2"})
	check(t, "tokens", metadataCalls(t, fake), []string{toTree("w2", treeOnly), md("w1", "--token project=No project "+treeOnly.args("w1"))})
}

// The change is saved first, so a failing sync is only a warning.
func TestSyncFailureIsOnlyAWarning(t *testing.T) {
	config, fake, _ := syncSetup(t, `[{"name":"app"}]`, spaces(space("w1", ""), space("w2", "")))
	t.Setenv("HERDR_SOCKET_PATH", filepath.Join(t.TempDir(), "missing.sock"))
	writeFile(t, filepath.Join(fake, "fail_meta"), "")

	for _, tc := range []struct {
		do   func() (string, error)
		want string
	}{
		{func() (string, error) { return moveSpace(config, "w2", "app") }, `Moved space w2 to project "app".`},
		{func() (string, error) { return createProject(config, "web", "") }, `Created project "web".`},
		{func() (string, error) { return deleteProject(config, "web") }, `Deleted project "web".`},
	} {
		msg, err := tc.do()
		if err != nil || !strings.HasPrefix(msg, tc.want) || !strings.Contains(msg, "Warning: updating the sidebar failed") {
			t.Errorf("got %q, %v; want %q with a warning", msg, err, tc.want)
		}
	}
	if got := saved(t, config); got != "app:w2" {
		t.Fatalf("saved:\n%s", got)
	}
}

// Overlapping syncs: one that starts while another holds sync.lock must
// wait, and read projects and spaces only once it has the lock.
func TestSyncWaitsForLockThenReadsState(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1"]}]`, spaces(space("w1", ""), space("w2", "")))
	lock, err := lockFile(config, "sync.lock", true)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- syncSidebar(config) }()
	// A sync without the lock calls herdr within milliseconds.
	for range 20 {
		if calls := readFile(t, filepath.Join(fake, "calls")); calls != "" {
			lock.Close()
			t.Fatalf("sync called herdr while the lock was held:\n%s", calls)
		}
		time.Sleep(10 * time.Millisecond)
	}
	writeFile(t, filepath.Join(config, storeFile), `[{"name":"app","workspaces":["w2"]}]`)
	writeHerdrState(t, fake, spaces(space("w1", "app"), space("w2", "")), ``)
	lock.Close()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), []string{"workspace.move w1 2"})
	check(t, "tokens", metadataCalls(t, fake), []string{meta("w2", "app", treeOnly), md("w1", "--token project=No project "+treeOnly.args("w1"))})
}

func TestSyncColors(t *testing.T) {
	const red = `[{"name":"app","color":"red","workspaces":["w1","w2"]}]`
	for _, tc := range []struct {
		name, projects, list string
		want                 []string
	}{
		{"sets the color token", red,
			spaces(sp("w1", ``), sp("w2", ``), sp("w3", ``)),
			[]string{md("w1", "--token project_red=app --token project_done=✓ "+treeFirst.args("w1")), toTree("w2", treeLast),
				md("w3", "--token project=No project --token project_done=✓ "+treeOnly.args("w3"))}},
		// The color changed from default to red: one call swaps the tokens,
		// and the token that is not ours stays.
		{"swaps the token in one call", red,
			spaces(sp("w1", `"project":"app","project_done":"✓","other":"x",`+treeFirst.json("w1")), asTree("w2", treeLast), head("w3", "No project", treeOnly)),
			[]string{md("w1", "--clear-token project --token project_red=app")}},
		{"back to default", `[{"name":"app","workspaces":["w1","w2"]}]`,
			spaces(sp("w1", `"project_red":"app","project_done":"✓",`+treeFirst.json("w1")), asTree("w2", treeLast), head("w3", "No project", treeOnly)),
			[]string{md("w1", "--token project=app --clear-token project_red")}},
		// w2 is now first of app: the heading passes from w1 to w2.
		{"heading passes to another space", red,
			spaces(sp("w2", ``), sp("w1", `"project_red":"app","project_done":"✓",`+treeFirst.json("w1")), head("w3", "No project", treeOnly)),
			[]string{md("w2", "--token project_red=app --token project_done=✓ "+treeFirst.args("w2")),
				md("w1", "--clear-token project_red --clear-token project_done "+treeLast.args("w1"))}},
		{"second sync sends nothing", red,
			spaces(sp("w1", `"project_red":"app","project_done":"✓","other":"x",`+treeFirst.json("w1")), asTree("w2", treeLast), head("w3", "No project", treeOnly)),
			nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, fake, sock := syncSetup(t, tc.projects, tc.list)
			if err := syncSidebar(config); err != nil {
				t.Fatal(err)
			}
			check(t, "moves", sock.moves(), nil)
			check(t, "tokens", metadataCalls(t, fake), tc.want)
		})
	}
}

func TestStatusSign(t *testing.T) {
	g := Group{Workspaces: []Workspace{{ID: "w1"}, {ID: "w2"}}}
	agent := func(id, status string) herdrAgent { return herdrAgent{WorkspaceID: id, Status: status} }
	for _, tc := range []struct {
		name   string
		agents []herdrAgent
		want   string
	}{
		{"working beats blocked in one space", []herdrAgent{agent("w1", "blocked"), agent("w1", "working")}, "project_working ●"},
		{"working beats blocked across spaces", []herdrAgent{agent("w1", "blocked"), agent("w2", "working")}, "project_working ●"},
		{"a later done does not hide working", []herdrAgent{agent("w1", "working"), agent("w2", "idle")}, "project_working ●"},
		{"blocked beats done", []herdrAgent{agent("w1", "done"), agent("w2", "blocked")}, "project_blocked !"},
		{"done", []herdrAgent{agent("w1", "done"), agent("w2", "unknown")}, "project_done ✓"},
		{"idle", []herdrAgent{agent("w2", "idle")}, "project_done ✓"},
		{"unknown only", []herdrAgent{agent("w1", "unknown"), agent("w2", "sleeping")}, "project_done ✓"},
		{"no agents", nil, "project_done ✓"},
		{"agents of other spaces do not count", []herdrAgent{agent("w3", "working"), agent("w1", "idle")}, "project_done ✓"},
	} {
		if token, sign := statusSign(g, tc.agents); token+" "+sign != tc.want {
			t.Errorf("%s: got %q %q, want %q", tc.name, token, sign, tc.want)
		}
	}
}

func TestSyncStatusSigns(t *testing.T) {
	const app = `[{"name":"app","workspaces":["w1","w2"]}]`
	for _, tc := range []struct {
		name, projects, list, agents string
		want                         []string
	}{
		{"sets the signs", app,
			spaces(sp("w1", ``), sp("w2", ``), sp("w3", ``)),
			`{"workspace_id":"w2","agent_status":"working"},{"workspace_id":"w3","agent_status":"blocked"}`,
			[]string{md("w1", "--token project=app --token project_working=● "+treeFirst.args("w1")),
				md("w2", "--token project_tree=\u2800\u2800└● label-w2 --token project_line=\u2800"),
				md("w3", "--token project=No project --token project_blocked=! --token project_tree=└! label-w3 --token project_line=\u2800")}},
		// Each space has its own connector; blocked wins over working in one space.
		{"connector per space", `[{"name":"app","workspaces":["w1","w2","w3"]}]`,
			spaces(head("w1", "app", treeFirst), asTree("w2", treeMid), asTree("w3", treeLast)),
			`{"workspace_id":"w1","agent_status":"working"},{"workspace_id":"w2","agent_status":"working"},{"workspace_id":"w2","agent_status":"blocked"},{"workspace_id":"w3","agent_status":"done"}`,
			[]string{md("w1", "--token project_working=● --clear-token project_done --token project_tree=├● label-w1"),
				md("w2", "--token project_tree=\u2800\u2800├! label-w2")}},
		{"connector back to the line", app,
			spaces(sp("w1", `"project":"app","project_working":"●",`+treeFirst.json("w1")), sp("w2", `"project_tree":"\u2800\u2800└● label-w2","project_line":"\u2800"`),
				head("w3", "No project", treeOnly)),
			`{"workspace_id":"w2","agent_status":"idle"},{"workspace_id":"w1","agent_status":"working"}`,
			[]string{md("w1", "--token project_tree=├● label-w1"), md("w2", "--token project_tree=\u2800\u2800└─ label-w2")}},
		{"changes the sign", app,
			spaces(sp("w1", `"project":"app","project_working":"●",`+treeFirst.json("w1")), asTree("w2", treeLast), head("w3", "No project", treeOnly)),
			`{"workspace_id":"w2","agent_status":"done"}`,
			[]string{md("w1", "--clear-token project_working --token project_done=✓")}},
		{"back to done when only unknown agents are left", app,
			spaces(sp("w1", `"project":"app","project_blocked":"!",`+treeFirst.json("w1")), asTree("w2", treeLast), head("w3", "No project", treeOnly)),
			`{"workspace_id":"w1","agent_status":"unknown"}`,
			[]string{md("w1", "--clear-token project_blocked --token project_done=✓")}},
		// w2 is now first of app: the sign passes from w1 to w2 with the name.
		{"sign moves with the heading", app,
			spaces(sp("w2", ``), sp("w1", `"project":"app","project_working":"●",`+treeFirst.json("w1")), head("w3", "No project", treeOnly)),
			`{"workspace_id":"w1","agent_status":"working"}`,
			[]string{md("w2", "--token project=app --token project_working=● "+treeFirst.args("w2")),
				md("w1", "--clear-token project --clear-token project_working --token project_tree=\u2800\u2800└● label-w1 --token project_line=\u2800")}},
		{"no call when nothing differs", app,
			spaces(sp("w1", `"project":"app","project_working":"●","other":"x",`+treeFirst.json("w1")),
				sp("w2", `"project_tree":"\u2800\u2800└● label-w2","project_line":"\u2800"`), head("w3", "No project", treeOnly)),
			`{"workspace_id":"w2","agent_status":"working"}`,
			nil},
		{"cleared without projects", `[]`,
			spaces(sp("w1", `"project":"app","project_working":"●",`+treeFirst.json("w1")), asTree("w2", treeLast), sp("w3", `"project_blocked":"!","other":"x"`)),
			`{"workspace_id":"w1","agent_status":"working"}`,
			[]string{md("w1", "--clear-token project --clear-token project_working --token project_tree=label-w1 --clear-token project_line"),
				md("w2", "--token project_tree=label-w2 --clear-token project_line"), md("w3", "--clear-token project_blocked --token project_tree=label-w3")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, fake, sock := syncSetup(t, tc.projects, tc.list)
			writeHerdrState(t, fake, tc.list, tc.agents)
			if err := syncSidebar(config); err != nil {
				t.Fatal(err)
			}
			check(t, "moves", sock.moves(), nil)
			check(t, "tokens", metadataCalls(t, fake), tc.want)
		})
	}
}

func TestSyncAgentListErrorStopsSync(t *testing.T) {
	config, fake, sock := syncSetup(t, mixedProjects, spaces(space("w1", "app")))
	writeFile(t, filepath.Join(fake, "agents.json"), `broken`)
	if err := syncSidebar(config); err == nil || !strings.Contains(err.Error(), "herdr agent list: unexpected reply") {
		t.Fatalf("err = %v", err)
	}
	if got := readFile(t, filepath.Join(config, storeFile)); got != mixedProjects {
		t.Fatalf("file changed to:\n%s", got)
	}
	check(t, "moves", sock.moves(), nil)
	check(t, "tokens", metadataCalls(t, fake), nil)
}

// w9 is closed: sync drops it before the check, so app counts as empty.
func TestColorHintAfterClosedSpaceDropped(t *testing.T) {
	config, _, _ := syncSetup(t, `[{"name":"app","workspaces":["w9"]}]`, spaces(space("w1", "")))
	msg, err := colorProject(config, "app", "red")
	if err != nil || msg != `Project "app" is now red. It has no spaces yet, so the sidebar does not show it.` {
		t.Fatalf("got %q, %v", msg, err)
	}
	if got := saved(t, config); got != "app/red:" {
		t.Fatalf("saved:\n%s", got)
	}
}

// Moving web above app moves its space to the front; colors and spaces stay.
func TestShiftProjectSyncs(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","color":"red","workspaces":["w5","w2"]},{"name":"web","workspaces":["w4"]}]`,
		spaces(sp("w2", `"project_red":"app","project_done":"✓",`+treeFirst.json("w2")), asTree("w5", treeLast), head("w4", "web", treeOnly),
			head("w1", "No project", treeFirst), asTree("w3", treeLast)))
	msg, err := shiftProjectAndSync(config, "web", -1)
	if err != nil || msg != `Moved project "web" up.` {
		t.Fatalf("got %q, %v", msg, err)
	}
	if got := saved(t, config); got != "web:w4\napp/red:w5,w2" {
		t.Fatalf("saved:\n%s", got)
	}
	check(t, "moves", sock.moves(), []string{"workspace.move w4 0"})
	check(t, "tokens", metadataCalls(t, fake), nil)
}

// The file is newer than the popup's rows: the project is already at the
// end there, so nothing is saved or synced, and the notice says so.
func TestShiftProjectAlreadyAtEnd(t *testing.T) {
	const projects = `[{"name":"app","workspaces":["w1"]},{"name":"web","workspaces":["w2"]}]`
	for _, tc := range []struct {
		name  string
		delta int
		want  string
	}{
		{"app", -1, `Project "app" is already first.`},
		{"web", 1, `Project "web" is already last.`},
	} {
		config, fake, sock := syncSetup(t, projects, spaces(space("w1", "app"), space("w2", "")))
		msg, err := shiftProjectAndSync(config, tc.name, tc.delta)
		if err != nil || msg != tc.want {
			t.Fatalf("got %q, %v; want %q", msg, err, tc.want)
		}
		if got := readFile(t, filepath.Join(config, storeFile)); got != projects {
			t.Fatalf("file changed to:\n%s", got)
		}
		check(t, "herdr calls", strings.Fields(readFile(t, filepath.Join(fake, "calls"))), nil)
		check(t, "moves", sock.moves(), nil)
	}
}

// The fake socket only logs moves, so this applies them as herdr does and
// checks the order they lead to, whatever moves reorder picks.
func TestReorderReachesWantedOrder(t *testing.T) {
	sock := startSocket(t, okReply)
	rnd := rand.New(rand.NewSource(1))
	for range 100 {
		projects := []Project{{Name: "a"}, {Name: "b"}, {Name: "c"}}
		var list []herdrWorkspace
		var order, want []string
		for _, k := range rnd.Perm(1 + rnd.Intn(8)) {
			id := fmt.Sprintf("w%d", k)
			list, order = append(list, herdrWorkspace{ID: id}), append(order, id)
			if p := rnd.Intn(4); p < 3 {
				projects[p].Workspaces = append(projects[p].Workspaces, id)
			}
		}
		groups := groupWorkspaces(projects, snapshot{Workspaces: list})
		for _, g := range groups {
			for _, w := range g.Workspaces {
				want = append(want, w.ID)
			}
		}
		before := len(sock.moves())
		if err := reorder(list, groups); err != nil {
			t.Fatal(err)
		}
		for _, call := range sock.moves()[before:] {
			var id string
			var at int
			fmt.Sscanf(call, "workspace.move %s %d", &id, &at)
			from := slices.Index(order, id)
			if from < at { // herdr counts the index before it removes the space
				at--
			}
			order = slices.Insert(slices.Delete(order, from, from+1), at, id)
		}
		if !slices.Equal(order, want) {
			t.Fatalf("got %v, want %v", order, want)
		}
		if got, min := len(sock.moves())-before, len(list)-longestInOrder(list, want); got != min {
			t.Fatalf("%v to %v took %d moves, want %d", list, want, got, min)
		}
	}
}

// longestInOrder is the size of the largest set of spaces whose relative
// order is the same in list and want, by trying every subset (n <= 8).
func longestInOrder(list []herdrWorkspace, want []string) int {
	best := 0
	for set := range 1 << len(want) {
		var picked []string
		for k, id := range want {
			if set&(1<<k) != 0 {
				picked = append(picked, id)
			}
		}
		var inList []string
		for _, w := range list {
			if slices.Contains(picked, w.ID) {
				inList = append(inList, w.ID)
			}
		}
		if slices.Equal(picked, inList) {
			best = max(best, len(picked))
		}
	}
	return best
}

func TestSyncFirstSpaceToEndIsOneMove(t *testing.T) {
	config, _, sock := syncSetup(t, `[{"name":"app","workspaces":["w2","w3","w4","w5"]}]`,
		spaces(space("w1", ""), space("w2", ""), space("w3", ""), space("w4", ""), space("w5", "")))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), []string{"workspace.move w1 5"})
}

func TestSyncBadReplyChangesNothing(t *testing.T) {
	for name, r := range map[string]struct{ file, reply string }{
		"id missing":         {"workspaces.json", `{"result":{"workspaces":[{"id":"w1","label":"one"}]}}`},
		"error reply":        {"workspaces.json", `{"error":{"message":"starting"}}`},
		"error with result":  {"workspaces.json", `{"result":{"workspaces":[{"workspace_id":"w2"}]},"error":{"message":"starting"}}`},
		"workspaces missing": {"workspaces.json", `{"result":{}}`},
		"workspaces null":    {"workspaces.json", `{"result":{"workspaces":null}}`},
		"agents missing":     {"agents.json", `{"result":{}}`},
	} {
		t.Run(name, func(t *testing.T) {
			config, fake, sock := syncSetup(t, mixedProjects, spaces(space("w2", ""), space("w4", ""), space("w5", "")))
			writeFile(t, filepath.Join(fake, r.file), r.reply)
			if err := syncSidebar(config); err == nil || !strings.Contains(err.Error(), "herdr ") {
				t.Errorf("err = %v, want a herdr error", err)
			}
			if got := readFile(t, filepath.Join(config, storeFile)); got != mixedProjects {
				t.Errorf("file changed to:\n%s", got)
			}
			check(t, "moves", sock.moves(), nil)
			check(t, "tokens", metadataCalls(t, fake), nil)
		})
	}
}

func TestLockGivesUp(t *testing.T) {
	setTimeout(t, 50*time.Millisecond)
	dir := t.TempDir()
	lock, err := lockFile(dir, "sync.lock", true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	start := time.Now()
	_, err = lockFile(dir, "sync.lock", true)
	if err == nil || err.Error() != "lock sync.lock: held by another process, gave up after 100ms" {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d < 100*time.Millisecond || d > 2*time.Second {
		t.Fatalf("gave up after %s, want about 100ms", d)
	}
}

// While one sync holds sync.lock and one waits, a third has nothing to add:
// it returns at once, and the waiting one applies the newest state.
func TestSyncCommandMerges(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1"]}]`, spaces(space("w1", ""), space("w2", "")))
	lock, err := lockFile(config, "sync.lock", true) // the sync that runs
	if err != nil {
		t.Fatal(err)
	}
	// Whichever of the two takes sync.wait first waits; the other returns.
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- syncCommand(config) }()
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		lock.Close()
		t.Fatal("both syncs wait")
	}
	if calls := readFile(t, filepath.Join(fake, "calls")); calls != "" {
		lock.Close()
		t.Fatalf("a sync called herdr while the lock was held:\n%s", calls)
	}
	writeFile(t, filepath.Join(config, storeFile), `[{"name":"app","workspaces":["w2"]}]`)
	writeHerdrState(t, fake, spaces(space("w1", "app"), space("w2", "")), ``)
	lock.Close()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
	check(t, "moves", sock.moves(), []string{"workspace.move w1 2"})
	check(t, "tokens", metadataCalls(t, fake), []string{meta("w2", "app", treeOnly), md("w1", "--token project=No project "+treeOnly.args("w1"))})
}

// A sync that starts while another reads the state must not stop: it waits
// and syncs again, so a change saved during that read is applied.
func TestSyncCommandAfterReadSyncsAgain(t *testing.T) {
	config, fake, sock := syncSetup(t, `[{"name":"app","workspaces":["w1"]}]`, spaces(head("w1", "app", treeOnly), head("w2", "No project", treeOnly)))
	entered, release := filepath.Join(fake, "entered"), filepath.Join(fake, "release")
	wrapHerdr(t, fake, fmt.Sprintf(`[ "$1 $2" = "workspace list" ] && [ ! -f %[2]q ] && { : > %[1]q; while [ ! -f %[2]q ]; do sleep 0.01; done; }`, entered, release))
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- syncCommand(config) }()
	for range 500 {
		if _, err := os.Stat(entered); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(entered); err != nil {
		writeFile(t, release, "")
		t.Fatalf("the first sync never listed the spaces: %v", <-first)
	}
	go func() { second <- syncCommand(config) }()
	select {
	case err := <-second:
		writeFile(t, release, "")
		<-first
		t.Fatalf("the second sync returned while the first read the state: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	writeFile(t, filepath.Join(config, storeFile), `[{"name":"app","workspaces":["w2"]}]`)
	writeFile(t, release, "")
	for _, done := range []chan error{first, second} {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	check(t, "moves", sock.moves(), []string{"workspace.move w1 2"})
	check(t, "tokens", metadataCalls(t, fake), []string{md("w2", "--token project=app"), md("w1", "--token project=No project")})
}

func TestSetHeadingsStopsAfterTimeout(t *testing.T) {
	setTimeout(t, 100*time.Millisecond)
	config, fake, _ := syncSetup(t, mixedProjects, spaces(space("w2", ""), space("w4", "")))
	tried := filepath.Join(fake, "tried")
	wrapHerdr(t, fake, fmt.Sprintf(`[ "$2" = report-metadata ] && { echo "$3" >> %q; exec sleep 6; }`, tried))
	err := syncSidebar(config)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "timed out after 100ms") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if got := readFile(t, tried); got != "w2\n" {
		t.Fatalf("report-metadata tried for %q, want only w2", got)
	}
}

// Before a sync drops closed ids, it copies the file to projects.json.bak;
// a failed copy drops nothing, and with nothing to drop there is no copy.
func TestSyncBacksUpBeforeDropping(t *testing.T) {
	const before = `[{"name":"app","workspaces":["w9","w1"]}]`
	bak := func(config string) string { return filepath.Join(config, storeFile+".bak") }

	config, _, _ := syncSetup(t, `[{"name":"app","workspaces":["w1"]}]`, spaces(space("w1", "")))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bak(config)); !os.IsNotExist(err) {
		t.Fatalf("a backup with nothing dropped: %v", err)
	}

	config, _, _ = syncSetup(t, before, spaces(space("w1", "")))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, bak(config)); got != before {
		t.Fatalf("backup = %q", got)
	}
	if info, err := os.Stat(bak(config)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode: %v, %v", info, err)
	}
	if got := saved(t, config); got != "app:w1" {
		t.Fatalf("saved:\n%s", got)
	}

	config, _, _ = syncSetup(t, before, spaces(space("w1", "")))
	if err := os.Mkdir(bak(config), 0o755); err != nil { // the rename fails
		t.Fatal(err)
	}
	if err := syncSidebar(config); err == nil || !strings.Contains(err.Error(), "back up the project list") {
		t.Fatalf("err = %v, want the backup error", err)
	}
	if got := readFile(t, filepath.Join(config, storeFile)); got != before {
		t.Fatalf("ids dropped without a backup:\n%s", got)
	}
}

// Projects are read before the space list: an id saved while the list was
// fetched is not in that list, and must not be taken for a closed one.
func TestSyncKeepsIDSavedDuringList(t *testing.T) {
	config, fake, _ := syncSetup(t, `[{"name":"app"}]`, spaces(space("w1", "")))
	newer := filepath.Join(fake, "newer.json")
	writeFile(t, newer, `[{"name":"app","workspaces":["w2"]}]`)
	wrapHerdr(t, fake, fmt.Sprintf(`[ "$1 $2" = "workspace list" ] && cp %q %q`, newer, filepath.Join(config, storeFile)))
	if err := syncSidebar(config); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, config); got != "app:w2" {
		t.Fatalf("the new id was taken for a closed one:\n%s", got)
	}
}

// rename trims the new name, saves it and syncs the heading; the same name
// saves and syncs nothing.
func TestRenameSyncs(t *testing.T) {
	config, fake, _ := syncSetup(t, `[{"name":"app","color":"red","workspaces":["w1"]},{"name":"web"}]`,
		spaces(sp("w1", `"project_red":"app","project_done":"✓",`+treeOnly.json("w1"))))
	var out strings.Builder
	if err := run([]string{"rename", "app", " api "}, &out); err != nil || out.String() != "Renamed project \"app\" to \"api\".\n" {
		t.Fatalf("got %q, %v", out.String(), err)
	}
	if got := saved(t, config); got != "api/red:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
	check(t, "tokens", metadataCalls(t, fake), []string{md("w1", "--token project_red=api")})

	writeFile(t, filepath.Join(fake, "calls"), "")
	out.Reset()
	if err := run([]string{"rename", "web", "web"}, &out); err != nil || out.String() != "Project \"web\" already has that name.\n" {
		t.Fatalf("same name: got %q, %v", out.String(), err)
	}
	check(t, "herdr calls", strings.Fields(readFile(t, filepath.Join(fake, "calls"))), nil)
}

// The hook sets project_steps; sync clears it only on a space without an
// agent, also without projects, and never sends a call just to keep it.
func TestSyncStepsToken(t *testing.T) {
	const steps = `"project_steps":"3/7",`
	for _, tc := range []struct {
		name, projects, list string
		want                 []string
	}{
		{"cleared without an agent", `[{"name":"app","workspaces":["w1","w2"]}]`,
			spaces(sp("w1", steps+`"project":"app","project_working":"●","project_tree":"├● label-w1","project_line":"│"`), sp("w2", steps+treeLast.json("w2"))),
			[]string{md("w2", "--clear-token project_steps")}},
		{"cleared without projects", `[]`,
			spaces(sp("w1", steps+`"project_tree":"label-w1"`), sp("w2", steps+`"project_tree":"label-w2"`)),
			[]string{md("w2", "--clear-token project_steps")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, fake, _ := syncSetup(t, tc.projects, tc.list)
			writeHerdrState(t, fake, tc.list, `{"workspace_id":"w1","agent_status":"working"}`)
			if err := syncSidebar(config); err != nil {
				t.Fatal(err)
			}
			check(t, "tokens", metadataCalls(t, fake), tc.want)
		})
	}
}
