package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain points herdr and its socket at missing paths, so no test can
// reach the real herdr by accident. Tests that need herdr install fakes.
func TestMain(m *testing.M) {
	if args, ok := os.LookupEnv("HERDR_PROJECTS_TEST_MAIN"); ok {
		// TestMainExitCodes runs main in a child process, with only fakes in
		// the env it set itself, so this runs before the env below.
		os.Args = append([]string{"herdr-projects"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	os.Setenv("HERDR_BIN_PATH", "/nonexistent/herdr")
	os.Setenv("HERDR_SOCKET_PATH", "/nonexistent/herdr.sock")
	os.Unsetenv("HERDR_PLUGIN_CONFIG_DIR")
	os.Exit(m.Run())
}

// saved returns the projects in dir as "name:id,id" lines, or
// "name/color:id,id" for a project with a color.
func saved(t *testing.T, dir string) string {
	t.Helper()
	projects, err := loadProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, p := range projects {
		name := p.Name
		if p.Color != "" {
			name += "/" + p.Color
		}
		lines = append(lines, name+":"+strings.Join(p.Workspaces, ","))
	}
	return strings.Join(lines, "\n")
}

func TestStoreAddProject(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"app", "web", strings.Repeat("é", 80)} {
		if err := updateProjects(dir, addProject(name, "")); err != nil {
			t.Fatalf("add %q: %v", name, err)
		}
	}
	for _, tc := range []struct{ name, want string }{
		{"app", `a project named "app" already exists`},
		{"", "project name is empty"},
		{"  ", "project name is empty"},
		{"a\x1b[2Jb", "project name has control characters"},
		{strings.Repeat("é", 81), "project name is longer than 80 characters"},
	} {
		if err := updateProjects(dir, addProject(tc.name, "")); err == nil || err.Error() != tc.want {
			t.Errorf("add %q: err = %v, want %q", tc.name, err, tc.want)
		}
	}
	if got, want := saved(t, dir), "app:\nweb:\n"+strings.Repeat("é", 80)+":"; got != want {
		t.Fatalf("saved:\n%s\nwant:\n%s", got, want)
	}
}

func TestStoreMoveWorkspace(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"app","workspaces":["w1"]},{"name":"web"}]`)
	for _, tc := range []struct{ id, project, want string }{
		{"w2", "app", "app:w1,w2\nweb:"}, // into a project
		{"w2", "app", "app:w1,w2\nweb:"}, // again: still once
		{"w1", "web", "app:w2\nweb:w1"},  // between projects
		{"w2", "", "app:\nweb:w1"},       // out of its project
		{"w3", "", "app:\nweb:w1"},       // out, when in none
		{"w1", "web", "app:\nweb:w1"},    // into its own project
		{"w2", "web", "app:\nweb:w1,w2"}, // keeps the others
	} {
		if err := updateProjects(dir, moveWorkspace(tc.id, tc.project)); err != nil {
			t.Fatal(err)
		}
		if got := saved(t, dir); got != tc.want {
			t.Fatalf("move %s to %q:\n%s\nwant:\n%s", tc.id, tc.project, got, tc.want)
		}
	}
	err := updateProjects(dir, moveWorkspace("w1", "nope"))
	if err == nil || err.Error() != `no project named "nope"` {
		t.Fatalf("unknown project: err = %v", err)
	}
	if got := saved(t, dir); got != "app:\nweb:w1,w2" {
		t.Fatalf("a failed move changed the file:\n%s", got)
	}
}

func TestStoreDeleteKeepsOthers(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"app","workspaces":["w1"]},{"name":"web","workspaces":["w2"]}]`)
	if err := updateProjects(dir, removeProject("app")); err != nil {
		t.Fatal(err)
	}
	if err := updateProjects(dir, removeProject("app")); err == nil || err.Error() != `no project named "app"` {
		t.Fatalf("second delete err = %v", err)
	}
	if got := saved(t, dir); got != "web:w2" {
		t.Fatalf("saved:\n%s", got)
	}
}

func TestStoreOldFormatLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, storeFile)
	writeFile(t, path, `[{"name":"app","folder":"/src/app"},{"name":"web","folder":"relative"}]`)
	if err := updateProjects(dir, addProject("api", "")); err != nil {
		t.Fatal(err)
	}
	want := "[\n  {\n    \"name\": \"app\"\n  },\n  {\n    \"name\": \"web\"\n  },\n  {\n    \"name\": \"api\"\n  }\n]\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("file:\n%s\nwant:\n%s", got, want)
	}
}

func TestStoreMissingFileIsEmpty(t *testing.T) {
	got, err := loadProjects(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want empty list", got, err)
	}
}

func TestStoreBadFileIsNeverOverwritten(t *testing.T) {
	for name, content := range map[string]string{
		"not json":       `{"broken`,
		"missing name":   `[{"name":"","workspaces":["w1"]}]`,
		"control chars":  `[{"name":"a\u001b[2J"}]`,
		"long name":      `[{"name":"` + strings.Repeat("x", 81) + `"}]`,
		"space at end":   `[{"name":"app "}]`,
		"space at start": `[{"name":" app"}]`,
		"used twice":     `[{"name":"a"},{"name":"b"},{"name":"a"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, storeFile)
			writeFile(t, path, content)
			err := updateProjects(dir, addProject("b", ""))
			if err == nil || !strings.Contains(err.Error(), "fix or remove it") {
				t.Fatalf("err = %v, want invalid list error", err)
			}
			if got := readFile(t, path); got != content {
				t.Fatalf("file changed to %q", got)
			}
		})
	}
}

// Parallel writers must not lose each other's projects (flock + rename).
func TestStoreConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	const n = 20
	errs := make(chan error, n)
	for i := range n {
		go func() {
			errs <- updateProjects(dir, addProject(fmt.Sprintf("p%d", i), ""))
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := loadProjects(dir)
	if err != nil || len(got) != n {
		t.Fatalf("got %d projects, %v; want %d", len(got), err, n)
	}
}

func TestSessionStore(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x")
	for _, tc := range []struct{ socket, session, want string }{
		{"", "", "/p"},
		{"", "default", "/p"},
		{"", "../evil", "/p"},
		{"", "work", "/p/sessions/work"},
		{"/x/herdr/herdr.sock", "", "/p"},
		{"/x/herdr/sessions/work/herdr.sock", "", "/p/sessions/work"},
		{"/x/herdr/sessions/work/other.sock", "", "/p/sockets/12eb54373a58b318"},
		{"/tmp/custom.sock", "", "/p/sockets/ca0a68eb403a4c77"},
		{"/x/herdr/sessions/default/herdr.sock", "", "/p/sockets/353f86011f34870a"},
		{"/x/herdr/sessions/a b/herdr.sock", "", "/p/sockets/fd6b5c64c862cc8b"},
	} {
		t.Setenv("HERDR_SOCKET_PATH", tc.socket)
		t.Setenv("HERDR_SESSION", tc.session)
		if got, err := sessionStore("/p"); err != nil || got != tc.want {
			t.Errorf("socket %q session %q: got %q, %v; want %q", tc.socket, tc.session, got, err, tc.want)
		}
	}
}

// Sessions share the plugin's config folder but number their spaces from
// w1 each: a sync in one session must not drop another session's spaces.
func TestSessionsKeepTheirOwnList(t *testing.T) {
	base := t.TempDir()
	defaultList := `[{"name":"app","workspaces":["w1"]}]`
	writeFile(t, filepath.Join(base, storeFile), defaultList)
	t.Setenv("HERDR_PLUGIN_CONFIG_DIR", base)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HERDR_SOCKET_PATH", "")
	t.Setenv("HERDR_SESSION", "work")
	fake := fakeHerdr(t)
	writeHerdrState(t, fake, `{"workspace_id":"w9","label":"nine"}`, ``)

	for _, args := range [][]string{{"sync"}, {"create", "web"}, {"move", "w9", "web"}} {
		if err := run(args, &strings.Builder{}); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if got := readFile(t, filepath.Join(base, storeFile)); got != defaultList {
		t.Fatalf("default session's list changed to:\n%s", got)
	}
	if got := saved(t, filepath.Join(base, "sessions", "work")); got != "web:w9" {
		t.Fatalf("work session's list:\n%s", got)
	}
}

func TestPaletteTokens(t *testing.T) {
	// Herdr takes at most 16 tokens in a report-metadata call, and one call
	// may clear all of ours. It is also the limit of a sidebar row.
	if len(pluginTokens) > 16 {
		t.Fatalf("%d tokens, herdr takes 16", len(pluginTokens))
	}
	if palette[0].name != "default" || palette[0].token != "project" {
		t.Fatalf("first entry = %+v, want the default with token project", palette[0])
	}
	names, tokens := map[string]bool{}, map[string]bool{}
	for _, c := range palette {
		for _, r := range c.token {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
				t.Errorf("token %q has %q, which herdr does not allow", c.token, r)
			}
		}
		if c.token == "" || names[c.name] || tokens[c.token] || len(c.hex) != 7 || c.hex[0] != '#' {
			t.Errorf("bad or duplicate entry %+v", c)
		}
		names[c.name], tokens[c.token] = true, true
	}
}

func TestStoreColors(t *testing.T) {
	dir := t.TempDir()
	if err := updateProjects(dir, addProject("app", "teal")); err != nil {
		t.Fatal(err)
	}
	if err := updateProjects(dir, addProject("web", "default")); err != nil {
		t.Fatal(err)
	}
	err := updateProjects(dir, addProject("api", "pink"))
	want := `unknown color "pink" (choose one of: default, red, orange, yellow, green, teal, blue, purple, gray)`
	if err == nil || err.Error() != want {
		t.Fatalf("bad color: err = %v, want %q", err, want)
	}
	if err := updateProjects(dir, moveWorkspace("w1", "app")); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, dir); got != "app/teal:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
	for _, tc := range []struct{ name, color, want string }{
		{"app", "red", "app/red:w1\nweb:"}, // spaces and order stay
		{"web", "blue", "app/red:w1\nweb/blue:"},
		{"app", "default", "app:w1\nweb/blue:"},
	} {
		if err := updateProjects(dir, setColor(tc.name, tc.color)); err != nil {
			t.Fatal(err)
		}
		if got := saved(t, dir); got != tc.want {
			t.Fatalf("color %s %s:\n%s\nwant:\n%s", tc.name, tc.color, got, tc.want)
		}
	}
	if err := updateProjects(dir, setColor("web", "pink")); err == nil || !strings.HasPrefix(err.Error(), `unknown color "pink"`) {
		t.Fatalf("bad color: err = %v", err)
	}
	if err := updateProjects(dir, setColor("nope", "red")); err == nil || err.Error() != `no project named "nope"` {
		t.Fatalf("unknown project: err = %v", err)
	}
	if got := saved(t, dir); got != "app:w1\nweb/blue:" {
		t.Fatalf("a failed change was saved:\n%s", got)
	}
}

// A typo in the file must not lock the list: the color counts as default.
func TestStoreUnknownColorLoadsAsDefault(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"app","color":"pinkk"}]`)
	projects, err := loadProjects(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := Group{Project: &projects[0]}
	if c := g.Color(); c.token != "project" {
		t.Fatalf("color = %+v, want the default", c)
	}
	if c := (Group{Project: &Project{Name: "x", Color: "green"}}).Color(); c.token != "project_green" {
		t.Fatalf("green project: color = %+v", c)
	}
	if c := (Group{}).Color(); c.token != "project" {
		t.Fatalf("No project: color = %+v, want the default", c)
	}
}

func TestStoreShiftProject(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"a","color":"red","workspaces":["w1"]},{"name":"b"},{"name":"c","workspaces":["w2"]}]`)
	for _, tc := range []struct {
		name  string
		delta int
		want  string
	}{
		{"c", -1, "a/red:w1\nc:w2\nb:"},
		{"a", 1, "c:w2\na/red:w1\nb:"},
	} {
		if err := updateProjects(dir, shiftProject(tc.name, tc.delta)); err != nil {
			t.Fatal(err)
		}
		if got := saved(t, dir); got != tc.want {
			t.Fatalf("shift %s %d: saved:\n%s\nwant:\n%s", tc.name, tc.delta, got, tc.want)
		}
	}
	before := readFile(t, filepath.Join(dir, storeFile))
	for _, tc := range []struct {
		name  string
		delta int
	}{{"c", -1}, {"b", 1}} {
		if err := updateProjects(dir, shiftProject(tc.name, tc.delta)); !errors.Is(err, errAtEnd) {
			t.Fatalf("shift %s %d at the end: err = %v", tc.name, tc.delta, err)
		}
	}
	if got := readFile(t, filepath.Join(dir, storeFile)); got != before {
		t.Fatalf("file changed at the end:\n%s", got)
	}
	if err := updateProjects(dir, shiftProject("x", 1)); err == nil || err.Error() != `no project named "x"` {
		t.Fatalf("unknown name: err = %v", err)
	}
}

// A symlinked projects.json is written through: the link stays and the file
// it points to gets the new list. A dangling link is an error.
func TestStoreSymlinkedFile(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	target, link := filepath.Join(other, "real.json"), filepath.Join(dir, storeFile)
	writeFile(t, target, `[{"name":"app"}]`)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := updateProjects(dir, addProject("web", "")); err != nil {
		t.Fatal(err)
	}
	isLink := func() bool {
		info, err := os.Lstat(link)
		return err == nil && info.Mode()&fs.ModeSymlink != 0
	}
	if !isLink() {
		t.Fatal("the link was replaced by a file")
	}
	if got := readFile(t, target); !strings.Contains(got, `"web"`) {
		t.Fatalf("target = %q", got)
	}
	for _, d := range []string{dir, other} {
		if left, _ := filepath.Glob(filepath.Join(d, "*.tmp")); left != nil {
			t.Fatalf("left behind: %v", left)
		}
	}

	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if _, err := loadProjects(dir); err == nil {
		t.Fatal("a dangling link was read as an empty list")
	}
	if err := updateProjects(dir, addProject("api", "")); err == nil {
		t.Fatal("a dangling link was saved over")
	}
	if !isLink() || readFile(t, target) != "" {
		t.Fatal("the dangling link was changed")
	}
}

// New names also refuse bidi controls and line separators, which clean
// drops; a saved name with them still loads. A joined emoji is fine.
func TestStoreNewNameRefusesBidi(t *testing.T) {
	for _, name := range []string{"a\u202eb", "a\u2066b", "a\u2028b", "a\u2029b"} {
		if err := checkNewName(name, nil); err == nil || err.Error() != "project name has bidi controls or line separators" {
			t.Errorf("%q: err = %v", name, err)
		}
	}
	if err := checkNewName("dev \U0001F469\u200d\U0001F4BB", nil); err != nil {
		t.Errorf("joined emoji: %v", err)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"a\u202eb"}]`)
	if got := saved(t, dir); got != "a\u202eb:" {
		t.Fatalf("saved = %q", got)
	}
}

// Folders the store creates are private; an existing one keeps its mode.
func TestStoreFolderModes(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "sockets", "abc")
	if err := updateProjects(dir, addProject("app", "")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{base: 0o755, filepath.Dir(dir): 0o700, dir: 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %o", path, info.Mode().Perm(), err, want)
		}
	}
}

func TestSaveReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	path, old := filepath.Join(dir, storeFile), filepath.Join(dir, "old")
	writeFile(t, path, `[]`)
	if err := os.Link(path, old); err != nil {
		t.Fatal(err)
	}
	if err := updateProjects(dir, addProject("app", "")); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, old); got != `[]` { // a rename leaves the old file alone
		t.Fatalf("the file was written in place: %q", got)
	}
}

func TestFailedSaveLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, storeFile), 0o755); err != nil { // the rename fails
		t.Fatal(err)
	}
	if err := saveProjects(dir, nil); err == nil {
		t.Fatal("want an error")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); left != nil {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := loadProjects(dir); err == nil {
		t.Fatal("an unreadable list loaded as empty")
	}
}

func TestSaveEmptyListIsArray(t *testing.T) {
	dir := t.TempDir()
	if err := saveProjects(dir, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, storeFile)); got != "[]\n" {
		t.Fatalf("file = %q, want []", got)
	}
}

// A rename keeps the color, place and spaces, and refuses what a new name
// refuses, against the other projects only. Refusals save nothing.
func TestStoreRenameProject(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, storeFile), `[{"name":"a","color":"red","workspaces":["w1"]},{"name":"b"},{"name":"c","workspaces":["w2"]}]`)
	if err := updateProjects(dir, renameProject("a", "z")); err != nil {
		t.Fatal(err)
	}
	if err := updateProjects(dir, renameProject("b", "x")); err != nil {
		t.Fatal(err)
	}
	if got := saved(t, dir); got != "z/red:w1\nx:\nc:w2" {
		t.Fatalf("saved:\n%s", got)
	}
	before := readFile(t, filepath.Join(dir, storeFile))
	for _, tc := range []struct{ name, newName, wantErr string }{
		{"z", "c", `a project named "c" already exists`},
		{"z", "", "project name is empty"},
		{"z", "a\u202eb", "project name has bidi controls or line separators"},
		{"a", "y", `no project named "a"`},
		{"z", "z", errSameName.Error()},
	} {
		if err := updateProjects(dir, renameProject(tc.name, tc.newName)); err == nil || err.Error() != tc.wantErr {
			t.Errorf("rename %q to %q: err = %v, want %q", tc.name, tc.newName, err, tc.wantErr)
		}
	}
	if got := readFile(t, filepath.Join(dir, storeFile)); got != before {
		t.Fatalf("a refused rename changed the file:\n%s", got)
	}
}
