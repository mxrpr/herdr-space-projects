package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

// testModel has rows: 0 app, 1 app/w1, 2 web, 3 No project, 4 No project/w2.
func testModel(t *testing.T) model {
	dir := t.TempDir()
	projects := []Project{{Name: "app", Workspaces: []string{"w1"}}, {Name: "web"}}
	if err := saveProjects(dir, projects); err != nil {
		t.Fatal(err)
	}
	m := newModel(dir)
	m.loaded = true
	m.groups = []Group{
		{Project: &projects[0], Workspaces: []Workspace{{ID: "w1", Label: "one"}}},
		{Project: &projects[1]},
		{Workspaces: []Workspace{{ID: "w2", Label: "two"}}},
	}
	return m
}

func press(m model, keys ...string) (model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var next tea.Model
		next, cmd = m.Update(key(k))
		m = next.(model)
	}
	return m, cmd
}

func TestPopupDeleteConfirm(t *testing.T) {
	m, _ := press(testModel(t), "j", "j", "d") // on "web"
	if m.mode != confirmDelete || m.deleteName != "web" {
		t.Fatalf("mode %v name %q, want confirm for web", m.mode, m.deleteName)
	}
	m, cmd := press(m, "y")
	if m.mode != browsing || cmd == nil {
		t.Fatal("y should leave confirm mode and start the delete")
	}
	msg := cmd().(actionMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	got, _ := loadProjects(m.dir)
	if len(got) != 1 || got[0].Name != "app" {
		t.Fatalf("projects = %+v, want only app", got)
	}
}

func TestPopupDeleteCancel(t *testing.T) {
	for _, k := range []string{"n", "esc", "q"} {
		m, _ := press(testModel(t), "d") // on "app"
		m, cmd := press(m, k)
		if m.mode != browsing || cmd != nil || m.notice != "Delete cancelled" {
			t.Fatalf("%q: mode %v cmd %v notice %q, want cancelled", k, m.mode, cmd != nil, m.notice)
		}
		if got, _ := loadProjects(m.dir); len(got) != 2 {
			t.Fatalf("%q: projects = %+v, want both kept", k, got)
		}
	}
}

func TestPopupDeleteIgnoredOffProjects(t *testing.T) {
	for name, moves := range map[string][]string{
		"workspace":  {"j"},
		"no project": {"j", "j", "j"},
	} {
		m, _ := press(testModel(t), append(moves, "d")...)
		if m.mode != browsing || m.notice != `Select a project line first; "No project" cannot be deleted` {
			t.Errorf("%s: d gave mode %v notice %q", name, m.mode, m.notice)
		}
	}
}

func TestPopupFoldAndKeepCursor(t *testing.T) {
	m, _ := press(testModel(t), "enter") // fold app
	if len(m.rows()) != 4 {
		t.Fatalf("rows after fold = %d, want 4", len(m.rows()))
	}
	m, _ = press(m, "j", "j") // on "No project"
	// A refresh adds a project in front; the cursor must stay on "No project".
	extra := Project{Name: "new"}
	groups := append([]Group{{Project: &extra}}, m.groups...)
	next, _ := m.Update(groupsMsg{groups: groups})
	m = next.(model)
	if m.selectedKey() != "none" {
		t.Fatalf("cursor on %q, want No project", m.selectedKey())
	}
}

func TestPopupKeepsDataOnRefreshError(t *testing.T) {
	m := testModel(t)
	m.loading = true
	next, _ := m.Update(groupsMsg{err: errUsage})
	m = next.(model)
	if len(m.groups) != 3 || m.refreshErr == "" || m.loading {
		t.Fatalf("groups %d err %q loading %v", len(m.groups), m.refreshErr, m.loading)
	}
}

func TestPopupSingleRefresh(t *testing.T) {
	m := testModel(t) // the first load from Init is still running
	if m.refresh() != nil {
		t.Fatal("refresh should not start while the first load runs")
	}
	next, _ := m.Update(groupsMsg{groups: m.groups})
	m = next.(model)
	if m.refresh() == nil {
		t.Fatal("refresh should start once the load is done")
	}
	if m.refresh() != nil {
		t.Fatal("second refresh should not start while one runs")
	}
}

func TestPopupScroll(t *testing.T) {
	m := testModel(t)
	m.height = 4 // header + 2 rows + footer
	m, _ = press(m, "j", "j", "j")
	if m.offset != 2 {
		t.Fatalf("offset = %d, want 2", m.offset)
	}
}

func TestPopupView(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 40, 10
	m.groups[0].Workspaces[0].Status = "blocked"
	m.groups[0].Workspaces[0].Label = "one\x1b[2J"
	lines := strings.Split(plain(m), "\n")
	if len(lines) != 10 {
		t.Fatalf("view has %d lines, want 10", len(lines))
	}
	for i, want := range []string{
		"▾ app                        ! 1 blocked",
		"    one[2J                     ! blocked",
		"▾ web                           no agent",
	} {
		if !strings.Contains(lines[i+1], want) {
			t.Errorf("line %d = %q, want %q", i+1, lines[i+1], want)
		}
	}
}

func TestPopupDeletePromptNarrow(t *testing.T) {
	for _, tc := range []struct {
		width      int
		name, want string
	}{
		{56, "company-app", `y/n: delete "company-app"? Workspaces stay open`},
		{44, "a-very-long-project-name", `y/n: delete "a-very-…"? Workspaces stay open`},
		{20, "company-app", `y/n: delete "c…"? Wo`}, // too narrow: y/n still leads
	} {
		m := testModel(t)
		m.width, m.height = tc.width, 8
		m.mode, m.deleteName = confirmDelete, tc.name
		lines := strings.Split(plain(m), "\n")
		if got := lines[len(lines)-1]; got != tc.want {
			t.Errorf("width %d: footer = %q, want %q", tc.width, got, tc.want)
		}
	}
}

// popupHerdr fakes herdr with the two spaces of testModel for actions that sync.
func popupHerdr(t *testing.T) *fakeSocket {
	fake := fakeHerdr(t)
	writeHerdrState(t, fake, spaces(space("w1", "app"), space("w2", "")), ``)
	return startSocket(t, okReply)
}

func TestPopupMove(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"to another project", []string{"j", "m", "j", "enter"}, "app:\nweb:w1"},
		{"to no project", []string{"j", "m", "j", "j", "j", "enter"}, "app:\nweb:"}, // down stops at the end
		{"into a project", []string{"j", "j", "j", "j", "m", "k", "k", "k", "enter"}, "app:w1,w2\nweb:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			popupHerdr(t)
			m, cmd := press(testModel(t), tc.keys...)
			if m.mode != browsing || cmd == nil {
				t.Fatal("enter should start the move")
			}
			msg := cmd().(actionMsg)
			if msg.err != nil || !strings.HasPrefix(msg.notice, "Moved space") {
				t.Fatalf("notice %q, err %v", msg.notice, msg.err)
			}
			if got := saved(t, m.dir); got != tc.want {
				t.Fatalf("saved:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestPopupMoveStartsAtCurrentGroup(t *testing.T) {
	m, _ := press(testModel(t), "j", "j", "j", "j", "m") // on w2, in No project
	if m.mode != pickTarget || m.targets[m.pick] != "" || len(m.targets) != 3 {
		t.Fatalf("mode %v targets %q pick %d, want No project picked", m.mode, m.targets, m.pick)
	}
	m.width, m.height = 40, 6
	check(t, "menu", trimmed(plain(m)), []string{
		`Move "two" to`,
		"  app",
		"  web",
		"  No project",
		"",
		"↑/↓ choose  enter move  esc cancel",
	})
}

// plain is the view without colors and styles, which Lip Gloss v2 always
// writes; the program lowers them to what the terminal can show.
func plain(m model) string { return ansi.Strip(m.View().Content) }

// trimmed splits a view into lines without trailing spaces.
func trimmed(view string) []string {
	lines := strings.Split(view, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}

func TestPopupMoveCancel(t *testing.T) {
	m, cmd := press(testModel(t), "j", "m", "j", "esc")
	if m.mode != browsing || cmd != nil || m.notice != "Cancelled" {
		t.Fatalf("mode %v cmd %v notice %q, want cancelled", m.mode, cmd != nil, m.notice)
	}
	if got := saved(t, m.dir); got != "app:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
}

func TestPopupMoveIgnoredOnProjects(t *testing.T) {
	for name, moves := range map[string][]string{
		"project":    {},
		"no project": {"j", "j", "j"},
	} {
		m, _ := press(testModel(t), append(moves, "m")...)
		if m.mode != browsing || m.notice != "Select a space first, then press m" {
			t.Errorf("%s: m gave mode %v notice %q", name, m.mode, m.notice)
		}
	}
}

func TestPopupCreate(t *testing.T) {
	popupHerdr(t)
	m, _ := press(testModel(t), "n")
	if m.mode != askName {
		t.Fatalf("n: mode %v, want askName", m.mode)
	}
	m, cmd := press(m, "api", "enter")
	if m.mode != pickNewColor || cmd != nil || m.pick != 0 {
		t.Fatalf("enter: mode %v pick %d, want the color step at default and nothing saved yet", m.mode, m.pick)
	}
	m.width, m.height = 40, 6
	m, _ = press(m, "j", "j")
	check(t, "menu", trimmed(plain(m)), []string{
		`Color of "api"`,
		"● default",
		"● red",
		"● orange",
		"● yellow",
		"↑/↓ choose  enter save  esc cancel",
	})
	m, cmd = press(m, "enter")
	if m.mode != browsing || cmd == nil {
		t.Fatal("enter should start the create")
	}
	if msg := cmd().(actionMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
	if got := saved(t, m.dir); got != "app:w1\nweb:\napi/orange:" {
		t.Fatalf("saved:\n%s", got)
	}
}

func TestPopupCreateCancel(t *testing.T) {
	for name, keys := range map[string][]string{
		"at the name":  {"n", "x", "esc"},
		"at the color": {"n", "x", "enter", "j", "esc"},
	} {
		m, cmd := press(testModel(t), keys...)
		if m.mode != browsing || cmd != nil {
			t.Fatalf("%s: esc should cancel the create", name)
		}
		if got := saved(t, m.dir); got != "app:w1\nweb:" {
			t.Fatalf("%s: saved after esc:\n%s", name, got)
		}
	}
}

func TestPopupColor(t *testing.T) {
	popupHerdr(t)
	m := testModel(t)
	writeFile(t, filepath.Join(m.dir, storeFile), `[{"name":"app","color":"blue","workspaces":["w1"]},{"name":"web"}]`)
	m.groups[0].Project.Color = "blue"
	m, _ = press(m, "c") // on app
	if m.mode != pickColor || m.targets[m.pick] != "blue" {
		t.Fatalf("mode %v pick %q, want the color step on blue", m.mode, m.targets[m.pick])
	}
	m, cmd := press(m, "k", "enter")
	if m.mode != browsing || cmd == nil {
		t.Fatal("enter should save the color")
	}
	if msg := cmd().(actionMsg); msg.err != nil || msg.notice != `Project "app" is now teal.` {
		t.Fatalf("notice %q, err %v", msg.notice, msg.err)
	}
	if got := saved(t, m.dir); got != "app/teal:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
}

func TestPopupColorIgnoredOffProjects(t *testing.T) {
	for name, moves := range map[string][]string{
		"space":      {"j"},
		"no project": {"j", "j", "j"},
	} {
		m, _ := press(testModel(t), append(moves, "c")...)
		if m.mode != browsing || m.notice != `Select a project line first; "No project" has no color` {
			t.Errorf("%s: c gave mode %v notice %q", name, m.mode, m.notice)
		}
	}
}

func TestPopupColorMenuScrolls(t *testing.T) {
	m := testModel(t)
	m.groups[0].Project.Color = "blue"
	m.width, m.height = 40, 4 // title + 2 colors + footer
	m, _ = press(m, "c")
	check(t, "on blue", trimmed(plain(m)), []string{
		`Color of "app"`,
		"● teal",
		"● blue",
		"↑/↓ choose  enter save  esc cancel",
	})
	m, _ = press(m, "k", "k", "k", "k", "k", "k", "k") // past the top
	check(t, "at the top", trimmed(plain(m))[1:3], []string{"● default", "● red"})
	m, _ = press(m, "j", "j", "j")
	check(t, "down again", trimmed(plain(m))[1:3], []string{"● orange", "● yellow"})
}

// The highlight must not hide the color: the swatch keeps its color
// outside the reversed name, and other names are drawn in their color.
func TestPopupColorMenuKeepsColors(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 40, 12
	m, _ = press(m, "c", "j") // on app, red picked
	lines := strings.Split(m.View().Content, "\n")
	red, reverse := "\x1b[38;2;247;118;142m", "\x1b[7m"
	if got := lines[2]; !strings.HasPrefix(got, red+"●") || !strings.Contains(got, reverse+"red") {
		t.Errorf("picked line = %q, want a red swatch and a reversed name", got)
	}
	if got := lines[3]; !strings.Contains(got, "\x1b[38;2;255;158;100morange") {
		t.Errorf("orange line = %q, want the name in orange", got)
	}
}

func TestPopupMenuNarrow(t *testing.T) {
	m := testModel(t)
	m.groups[0].Project.Name = "a-very-long-project-name"
	m.width, m.height = 12, 6
	m, _ = press(m, "j", "m") // move w1: the long project is a target
	lines := trimmed(plain(m))
	check(t, "narrow", lines[:3], []string{`Move "one" t`, "  a-very-lo", "  web"})
	for i, l := range strings.Split(plain(m), "\n") {
		if w := lipgloss.Width(l); w > 12 {
			t.Errorf("line %d is %d wide: %q", i, w, l)
		}
	}
}

func TestPopupShiftProject(t *testing.T) {
	for _, tc := range []struct {
		name   string
		keys   []string
		notice string
	}{
		{"J on app", []string{"J"}, `Moved project "app" down.`},
		{"shift+down on app", []string{"shift+down"}, `Moved project "app" down.`},
		{"K on web", []string{"j", "j", "K"}, `Moved project "web" up.`},
		{"shift+up on web", []string{"j", "j", "shift+up"}, `Moved project "web" up.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			popupHerdr(t)
			m, cmd := press(testModel(t), tc.keys...)
			if cmd == nil {
				t.Fatal("the key should start the move")
			}
			if msg := cmd().(actionMsg); msg.err != nil || msg.notice != tc.notice {
				t.Fatalf("notice %q, err %v", msg.notice, msg.err)
			}
			if got := saved(t, m.dir); got != "web:\napp:w1" {
				t.Fatalf("saved:\n%s", got)
			}
		})
	}
}

// The ends are checked under the lock, not on the rows, which can be older
// than the file: at an end nothing is saved, and a notice says so.
func TestPopupShiftProjectAtEdges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		keys   []string
		notice string
	}{
		{"app up", []string{"K"}, `Project "app" is already first.`},
		{"app up too", []string{"shift+up"}, `Project "app" is already first.`},
		{"web down", []string{"j", "j", "J"}, `Project "web" is already last.`},
	} {
		m, cmd := press(testModel(t), tc.keys...)
		if cmd == nil {
			t.Fatalf("%s: no command", tc.name)
		}
		if msg := cmd().(actionMsg); msg.err != nil || msg.notice != tc.notice {
			t.Errorf("%s: notice %q, err %v", tc.name, msg.notice, msg.err)
		}
		if got := saved(t, m.dir); got != "app:w1\nweb:" {
			t.Errorf("%s: saved:\n%s", tc.name, got)
		}
	}
}

// A quick J then K: the second key comes while the rows still show app
// first, but the file already has it second. K must still move it up.
func TestPopupShiftProjectRowsOlderThanFile(t *testing.T) {
	popupHerdr(t)
	m := testModel(t)
	writeFile(t, filepath.Join(m.dir, storeFile), `[{"name":"web"},{"name":"app","workspaces":["w1"]}]`)
	m, cmd := press(m, "K") // on app, the first row on screen
	if cmd == nil {
		t.Fatal("K was dropped")
	}
	if msg := cmd().(actionMsg); msg.err != nil || msg.notice != `Moved project "app" up.` {
		t.Fatalf("notice %q, err %v", msg.notice, msg.err)
	}
	if got := saved(t, m.dir); got != "app:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
}

func TestPopupShiftProjectNotice(t *testing.T) {
	for name, moves := range map[string][]string{
		"space":      {"j"},
		"no project": {"j", "j", "j"},
	} {
		for _, k := range []string{"K", "J"} {
			m, cmd := press(testModel(t), append(moves, k)...)
			if cmd != nil || m.notice != `Select a project line first; "No project" stays last` {
				t.Errorf("%s %s: cmd %v notice %q", name, k, cmd != nil, m.notice)
			}
		}
	}
}

// A load that started before a save finished may hold the old order: it is
// dropped and a new load starts, and the cursor stays on the moved project.
func TestPopupDropsLoadStartedBeforeAction(t *testing.T) {
	m := testModel(t) // the first load is still running
	next, cmd := m.Update(actionMsg{notice: `Moved project "app" down.`})
	m = next.(model)
	if cmd != nil || !m.stale {
		t.Fatal("the action should mark the running load as stale")
	}
	old := m.groups
	next, cmd = m.Update(groupsMsg{groups: []Group{old[0], old[1], old[2]}})
	m = next.(model)
	if cmd == nil || !m.loading || m.stale {
		t.Fatal("the stale load should be dropped and a new one started")
	}
	next, _ = m.Update(groupsMsg{groups: []Group{old[1], old[0], old[2]}}) // web, app, No project
	m = next.(model)
	if m.selectedKey() != "project:app" || m.cursor != 1 {
		t.Fatalf("cursor %d on %q, want app on row 1", m.cursor, m.selectedKey())
	}
}

func TestPopupFooterFits77(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 77, 8
	lines := strings.Split(plain(m), "\n")
	if got := lines[len(lines)-1]; !strings.HasSuffix(got, "q close") || !strings.Contains(got, "K/J up/down") || !strings.Contains(got, "r rename") {
		t.Fatalf("footer = %q", got)
	}
}

// With no load running, an action starts one and its result is applied.
func TestPopupActionWithoutRunningLoadIsNotStale(t *testing.T) {
	m := testModel(t)
	m.loading = false
	next, cmd := m.Update(actionMsg{notice: `Moved project "app" down.`})
	m = next.(model)
	if cmd == nil || !m.loading || m.stale {
		t.Fatalf("cmd %v loading %v stale %v, want a fresh load, not stale", cmd != nil, m.loading, m.stale)
	}
	old := m.groups
	next, cmd = m.Update(groupsMsg{groups: []Group{old[1], old[0], old[2]}})
	m = next.(model)
	if cmd != nil || m.loading || m.groups[0].Name() != "web" {
		t.Fatalf("cmd %v loading %v first %q, want the load applied", cmd != nil, m.loading, m.groups[0].Name())
	}
}

// screen collects the popup's output for a test to wait on.
type screen struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *screen) waitFor(t *testing.T, text string) {
	t.Helper()
	for range 500 {
		s.mu.Lock()
		found := strings.Contains(s.buf.String(), text)
		s.mu.Unlock()
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the popup never showed %q", text)
}

func TestPopupQuitWaitsForSave(t *testing.T) {
	config, fake, _ := syncSetup(t, `[{"name":"app"}]`, spaces(space("w1", "")))
	slow := filepath.Join(fake, "slow")
	wrapHerdr(t, fake, fmt.Sprintf(`[ "$1" = workspace ] && [ -f %q ] && sleep 0.3`, slow))
	in, keys := io.Pipe()
	var out screen
	done := make(chan error, 1)
	go func() { done <- runPopup(config, tea.WithInput(in), tea.WithOutput(&out), tea.WithWindowSize(80, 24)) }()
	out.waitFor(t, "app")
	writeFile(t, slow, "") // from here q arrives before the save
	for _, k := range []string{"j", "j", "m", "k", "\r", "q"} {
		io.WriteString(keys, k)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := saved(t, config); got != "app:w1" {
		t.Fatalf("the move was lost: %q", got)
	}
}

// Through the real input reader: letters read in one go are separate keys,
// and a bracketed paste lands in the name field.
func TestPopupReadsJoinedKeysAndPaste(t *testing.T) {
	config, _, _ := syncSetup(t, `[{"name":"app"},{"name":"web"}]`, spaces(space("w1", "")))
	in, keys := io.Pipe()
	var out screen
	done := make(chan tea.Model, 1)
	go func() {
		final, err := tea.NewProgram(newModel(config), tea.WithInput(in), tea.WithOutput(&out), tea.WithWindowSize(80, 24)).Run()
		if err != nil {
			t.Error(err)
		}
		done <- final
	}()
	out.waitFor(t, "app")
	for _, k := range []string{"jj", "n", "\x1b[200~web 2\x1b[201~", "\x03"} {
		io.WriteString(keys, k)
	}
	m, ok := (<-done).(model)
	if !ok {
		t.Fatal("the popup returned no model")
	}
	if m.selectedKey() != "none" || m.mode != askName || m.input.Value() != "web 2" {
		t.Fatalf("cursor on %q, mode %v, name %q; want No project, askName, \"web 2\"", m.selectedKey(), m.mode, m.input.Value())
	}
}

// A paste goes to the name field only while a name is asked, and clears
// the last refusal as a typed key does.
func TestPopupPasteName(t *testing.T) {
	m := testModel(t)
	next, _ := m.Update(tea.PasteMsg{Content: "x"})
	if m = next.(model); m.mode != browsing || m.input.Value() != "" {
		t.Fatalf("a paste while browsing: mode %v name %q", m.mode, m.input.Value())
	}
	m, _ = press(m, "n", "enter") // refused: empty
	next, _ = m.Update(tea.PasteMsg{Content: "api"})
	if m = next.(model); m.input.Value() != "api" || m.nameErr != "" {
		t.Fatalf("name %q error %q, want the paste and no error", m.input.Value(), m.nameErr)
	}
	if m, _ = press(m, "enter"); m.mode != pickNewColor || m.subject != "api" {
		t.Fatalf("mode %v subject %q, want the color step for api", m.mode, m.subject)
	}
}

func TestPopupQuitWhilePending(t *testing.T) {
	popupHerdr(t)
	for _, k := range []string{"q", "esc", "ctrl+c"} {
		m, save := press(testModel(t), "J") // app down: one action pending
		m, cmd := press(m, k)
		if cmd != nil || !m.quitting || !strings.Contains(plain(m), "Saving...") {
			t.Fatalf("%s: cmd %v quitting %v, want to wait and show Saving...", k, cmd != nil, m.quitting)
		}
		if m, cmd = press(m, "j"); cmd != nil || m.cursor != 0 {
			t.Fatalf("%s: a key was not ignored while quitting", k)
		}
		next, cmd := m.Update(save())
		if cmd == nil || cmd() != tea.Quit() {
			t.Fatalf("%s: no quit after the save", k)
		}
		if got := saved(t, next.(model).dir); got != "web:\napp:w1" {
			t.Fatalf("%s: saved:\n%s", k, got)
		}
	}
}

func TestPopupSecondCtrlCQuitsAtOnce(t *testing.T) {
	m, _ := press(testModel(t), "J")
	m, cmd := press(m, "ctrl+c")
	if cmd != nil {
		t.Fatal("the first ctrl+c should wait for the save")
	}
	if _, cmd = press(m, "ctrl+c"); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("the second ctrl+c should quit")
	}
}

func TestPopupFailureWhileQuittingStaysOpen(t *testing.T) {
	m, _ := press(testModel(t), "J")
	m, _ = press(m, "q")
	next, cmd := m.Update(actionMsg{err: errUsage})
	m = next.(model)
	if cmd != nil && cmd() == tea.Quit() || m.quitting || m.notice != "Error: bad arguments" {
		t.Fatalf("quitting %v notice %q, want open with the error", m.quitting, m.notice)
	}
	if !strings.Contains(plain(m), "Error: bad arguments") {
		t.Fatalf("view:\n%s", plain(m))
	}
	if _, cmd = press(m, "q"); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("q should quit once nothing is pending")
	}
}

// A successful focus closes the popup only after a save still running.
func TestPopupFocusWaitsForSave(t *testing.T) {
	m, _ := press(testModel(t), "J") // the save
	m, cmd := press(m, "j", "enter") // focus w1
	if cmd == nil || m.pending != 2 {
		t.Fatalf("pending %d, want the save and the focus", m.pending)
	}
	next, cmd := m.Update(actionMsg{quit: true}) // the focus ends first
	if m = next.(model); cmd != nil && cmd() == tea.Quit() || !m.quitting {
		t.Fatalf("quit before the save ended: quitting %v", m.quitting)
	}
	if _, cmd = m.Update(actionMsg{notice: "saved"}); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("no quit after the save")
	}
}

func TestPopupEnterFocusesSpace(t *testing.T) {
	fake := fakeHerdr(t)
	calls := filepath.Join(fake, "calls")
	wrapHerdr(t, fake, fmt.Sprintf(`if [ "$1 $2" = "workspace focus" ]; then echo "$@" >> %q; exit; fi`, calls))
	m, cmd := press(testModel(t), "j", "enter") // on w1
	if cmd == nil {
		t.Fatal("enter should focus the space")
	}
	_, quit := m.Update(cmd())
	if got := readFile(t, calls); got != "workspace focus w1\n" {
		t.Fatalf("calls = %q", got)
	}
	if quit == nil || quit() != tea.Quit() {
		t.Fatal("the popup should close")
	}
	// A failed focus keeps the popup open and shows why.
	m, _ = press(testModel(t), "j", "enter")
	next, quit := m.Update(actionMsg{err: errUsage, quit: true})
	if got := next.(model).notice; got != "Error: bad arguments" || quit != nil && quit() == tea.Quit() {
		t.Fatalf("notice = %q", got)
	}
}

func TestPopupQuitKeys(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{key("q"), key("esc"), key("ctrl+c")} {
		if _, cmd := testModel(t).Update(k); cmd == nil || cmd() != tea.Quit() {
			t.Errorf("%s should quit", k)
		}
	}
}

func TestPopupTickAndResize(t *testing.T) {
	m := testModel(t)
	m.loading = false
	next, cmd := m.Update(tickMsg{})
	m = next.(model)
	if batch, ok := cmd().(tea.BatchMsg); !ok || len(batch) != 2 || !m.loading {
		t.Fatal("a tick should start a load and the next tick")
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if got := len(strings.Split(plain(next.(model)), "\n")); got != 10 {
		t.Fatalf("view has %d lines after the resize, want 10", got)
	}
}

func TestPopupCursorStaysInRange(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 40, 4 // 2 rows
	m, _ = press(m, "j", "j", "j", "j")
	next, _ := m.Update(groupsMsg{groups: m.groups[1:2]}) // only web left
	m = next.(model)
	if m.cursor != 0 || m.offset != 0 || !strings.Contains(plain(m), "web") {
		t.Fatalf("cursor %d offset %d", m.cursor, m.offset)
	}
	m = testModel(t)
	m.width, m.height = 40, 4
	m, _ = press(m, "j", "j", "j", "j", "k", "k", "k", "k")
	if m.cursor != 0 || m.offset != 0 {
		t.Fatalf("after going up: cursor %d offset %d", m.cursor, m.offset)
	}
}

func TestPopupRefreshErrorClears(t *testing.T) {
	m := testModel(t)
	next, _ := m.Update(groupsMsg{err: errUsage})
	m = next.(model)
	if !strings.Contains(plain(m), "Refresh failed: bad arguments") {
		t.Fatalf("view:\n%s", plain(m))
	}
	next, _ = m.Update(groupsMsg{groups: m.groups})
	if got := plain(next.(model)); strings.Contains(got, "Refresh failed") {
		t.Fatalf("error kept after a good load:\n%s", got)
	}
}

func TestPopupFooterShowsCause(t *testing.T) {
	fake := fakeHerdr(t)
	writeFile(t, filepath.Join(fake, "fail_meta"), "")
	_, err := runHerdr("workspace", "report-metadata", "w1", "--source", pluginID, "--token", "project=a-long-project-name")
	m := testModel(t)
	m.width, m.height = 77, 12
	next, _ := m.Update(actionMsg{err: err})
	view := plain(next.(model))
	if !strings.Contains(view, "metadata refused") {
		t.Fatalf("the cause is cut off:\n%s", view)
	}
	if got := len(strings.Split(view, "\n")); got != 12 {
		t.Fatalf("view has %d lines, want 12", got)
	}
}

func TestPopupFooterJoinsErrors(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 77, 12
	next, _ := m.Update(actionMsg{err: errors.Join(errors.New("first failed"), errors.New("second failed"))})
	if view := plain(next.(model)); !strings.Contains(view, "Error: first failed; second failed") {
		t.Fatalf("view:\n%s", view)
	}
	next, _ = m.Update(groupsMsg{err: errors.Join(errors.New("one"), errors.New("two"))})
	if view := plain(next.(model)); !strings.Contains(view, "Refresh failed: one; two") {
		t.Fatalf("view:\n%s", view)
	}
}

// A long error in a small popup keeps its end and one tree line, the cursor
// stays visible, and the view is never taller than the popup.
func TestPopupLongErrorInSmallPopup(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 20, 5
	m, _ = press(m, "j", "j", "j", "j") // on w2, the last row
	next, _ := m.Update(actionMsg{err: errors.New(strings.Repeat("word ", 30) + "the cause")})
	m = next.(model)
	lines := trimmed(plain(m))
	if len(lines) != 5 {
		t.Fatalf("view has %d lines, want 5:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if lines[0] != "Projects" || !strings.Contains(lines[1], "two") || lines[4] != "the cause" {
		t.Fatalf("view:\n%s", strings.Join(lines, "\n"))
	}
	for i, l := range strings.Split(plain(m), "\n") {
		if w := lipgloss.Width(l); w > 20 {
			t.Errorf("line %d is %d wide: %q", i, w, l)
		}
	}
	// The next key clears the error: the tree gets its lines back.
	m, _ = press(m, "k")
	if lines := trimmed(plain(m)); len(lines) != 5 || !strings.Contains(lines[3], "two") {
		t.Fatalf("after the next key:\n%s", strings.Join(lines, "\n"))
	}
}

func TestPopupCreateChecksName(t *testing.T) {
	m, _ := press(testModel(t), "n", "enter")
	m.width, m.height = 60, 8
	if m.mode != askName || !strings.Contains(plain(m), "Error: project name is empty") || !strings.Contains(plain(m), "Name: ") {
		t.Fatalf("mode %v, view:\n%s", m.mode, plain(m))
	}
	m, _ = press(m, " ", "w", "e", "b", " ", "enter")
	if m.mode != askName || m.input.Value() != " web " || m.nameErr != `Error: a project named "web" already exists` {
		t.Fatalf("mode %v value %q error %q, want the duplicate refused", m.mode, m.input.Value(), m.nameErr)
	}
	m, _ = press(m, "2")
	if m.nameErr != "" || strings.Contains(plain(m), "already exists") {
		t.Fatalf("error %q not cleared by the next key", m.nameErr)
	}
	m, _ = press(m, "enter")
	if m.mode != pickNewColor || m.subject != "web 2" {
		t.Fatalf("mode %v subject %q, want the color step for the trimmed name", m.mode, m.subject)
	}
}

// Notices and refresh errors can hold herdr's stderr: no escape code may
// reach the terminal.
func TestPopupFooterDropsControlChars(t *testing.T) {
	const evil = "x\x1b[2J\u009by"
	for name, set := range map[string]func(*model){
		"notice":        func(m *model) { m.notice = evil },
		"refresh error": func(m *model) { m.refreshErr = evil },
	} {
		m := testModel(t)
		m.width, m.height = 80, 10
		set(&m)
		if got := m.View().Content; strings.Contains(got, "\x1b[2J") || strings.Contains(got, "\u009b") || !strings.Contains(plain(m), "x[2Jy") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The name field holds at most maxNameLen characters, and after a resize a
// long name scrolls in the field, so the key hints stay visible.
func TestPopupNameFieldLimits(t *testing.T) {
	next, _ := testModel(t).Update(tea.WindowSizeMsg{Width: 50, Height: 8})
	m, _ := press(next.(model), "n")
	next, _ = m.Update(tea.PasteMsg{Content: strings.Repeat("x", 100)})
	m, _ = press(next.(model), "y")
	if got := m.input.Value(); got != strings.Repeat("x", 80) {
		t.Fatalf("name has %d characters, want 80", len(got))
	}
	lines := trimmed(plain(m))
	if footer := lines[len(lines)-1]; !strings.HasSuffix(footer, "enter create  esc cancel") || lipgloss.Width(footer) > 50 {
		t.Fatalf("footer = %q", footer)
	}
}

func TestFit(t *testing.T) {
	for _, tc := range []struct {
		left, right string
		width       int
		want        string
	}{
		{"abc", "xy", 10, "abc     xy"},
		{"abcdef", "xy", 4, "a xy"},
		{"abcdef", "xy", 3, " xy"}, // no room for left at all
	} {
		if got := fit(tc.left, tc.right, tc.width); got != tc.want {
			t.Errorf("fit(%q, %q, %d) = %q, want %q", tc.left, tc.right, tc.width, got, tc.want)
		}
	}
}

// A project named "No project" folds apart from the real "No project".
func TestPopupFoldProjectNamedNoProject(t *testing.T) {
	m := testModel(t)
	m.groups[0].Project.Name = "No project"
	m, _ = press(m, "enter")
	if got := len(m.rows()); got != 4 {
		t.Fatalf("%d rows after folding, want 4", got)
	}
}

func TestPopupLoading(t *testing.T) {
	m := newModel(t.TempDir())
	m.width, m.height = 40, 6
	if !strings.Contains(plain(m), "Loading...") {
		t.Fatalf("view:\n%s", plain(m))
	}
	next, _ := m.Update(groupsMsg{})
	if view := plain(next.(model)); strings.Contains(view, "Loading...") || !strings.Contains(view, "No projects yet") {
		t.Fatalf("view after the load:\n%s", view)
	}
}

// r opens the name field with the project's name, the cursor at its end,
// and enter saves the new name.
func TestPopupRename(t *testing.T) {
	popupHerdr(t)
	next, _ := testModel(t).Update(tea.WindowSizeMsg{Width: 60, Height: 8})
	m, _ := press(next.(model), "r") // on app
	if m.mode != askName || m.input.Value() != "app" || m.input.Position() != 3 {
		t.Fatalf("mode %v name %q cursor %d, want the field with app, cursor at the end", m.mode, m.input.Value(), m.input.Position())
	}
	if lines := trimmed(plain(m)); !strings.HasSuffix(lines[len(lines)-1], "enter save  esc cancel") {
		t.Fatalf("footer = %q", lines[len(lines)-1])
	}
	m, cmd := press(m, "2", "enter")
	if m.mode != browsing || cmd == nil {
		t.Fatal("enter should start the rename")
	}
	if msg := cmd().(actionMsg); msg.err != nil || msg.notice != `Renamed project "app" to "app2".` {
		t.Fatalf("notice %q, err %v", msg.notice, msg.err)
	}
	if got := saved(t, m.dir); got != "app2:w1\nweb:" {
		t.Fatalf("saved:\n%s", got)
	}
}

// A taken name is refused in the field, with the reason above it; the
// project's own name is not taken, and esc cancels.
func TestPopupRenameChecksName(t *testing.T) {
	m, _ := press(testModel(t), "r", "backspace", "backspace", "backspace", "w", "e", "b", "enter")
	m.width, m.height = 60, 8
	if m.mode != askName || m.input.Value() != "web" || !strings.Contains(plain(m), `Error: a project named "web" already exists`) {
		t.Fatalf("mode %v name %q, view:\n%s", m.mode, m.input.Value(), plain(m))
	}
	if m, cmd := press(m, "esc"); m.mode != browsing || cmd != nil || saved(t, m.dir) != "app:w1\nweb:" {
		t.Fatalf("esc: mode %v cmd %v", m.mode, cmd != nil)
	}
	m, cmd := press(testModel(t), "enter", "r", "enter") // fold app, keep its name
	if m.mode != browsing || cmd == nil {
		t.Fatalf("own name: mode %v, want the action, which says so", m.mode)
	}
	msg := cmd().(actionMsg)
	if msg.err != nil || msg.notice != `Project "app" already has that name.` {
		t.Fatalf("notice %q, err %v", msg.notice, msg.err)
	}
	if next, _ := m.Update(msg); !next.(model).folded["project:app"] {
		t.Fatal("keeping the name lost the fold")
	}
}

func TestPopupRenameOffProjects(t *testing.T) {
	for name, moves := range map[string][]string{
		"space":      {"j"},
		"no project": {"j", "j", "j"},
	} {
		m, _ := press(testModel(t), append(moves, "r")...)
		if m.mode != browsing || m.notice != `Select a project line first; "No project" cannot be renamed` {
			t.Errorf("%s: r gave mode %v notice %q", name, m.mode, m.notice)
		}
	}
}

// renamedGroups are testModel's groups after app is renamed to app2.
func renamedGroups(m model) []Group {
	p := *m.groups[0].Project
	p.Name = "app2"
	return []Group{{Project: &p, Workspaces: m.groups[0].Workspaces}, m.groups[1], m.groups[2]}
}

// A folded project stays folded with the cursor on it, whether a load shows
// the new name before the rename ends or after; then the old name's fold
// is gone, so a new project of that name starts unfolded.
func TestPopupRenameKeepsFoldAndCursor(t *testing.T) {
	popupHerdr(t)
	for _, loadFirst := range []bool{true, false} {
		m := testModel(t)
		m.loading = false                              // else the first load after the rename is dropped as stale
		m, cmd := press(m, "enter", "r", "2", "enter") // fold app, rename it
		msg, renamed := cmd(), renamedGroups(m)
		rows := 4
		if loadFirst {
			// Another project comes first meanwhile, so the cursor's row moves.
			next, _ := m.Update(groupsMsg{groups: append([]Group{{Project: &Project{Name: "zz"}}}, renamed...)})
			m, rows = next.(model), 5
			if m.selectedKey() != "project:app2" || len(m.rows()) != rows {
				t.Fatalf("load first: cursor on %q, %d rows; want app2, folded", m.selectedKey(), len(m.rows()))
			}
		}
		next, _ := m.Update(msg)
		m = next.(model)
		if m.selectedKey() != "project:app2" || len(m.rows()) != rows || m.folded["project:app"] || len(m.renames) != 0 {
			t.Fatalf("load first %v: cursor on %q, %d rows, folds %v, renames %v", loadFirst, m.selectedKey(), len(m.rows()), m.folded, m.renames)
		}
		next, _ = m.Update(groupsMsg{groups: append(renamed, Group{Project: &Project{Name: "app"}})})
		if m = next.(model); m.selectedKey() != "project:app2" || len(m.rows()) != 5 {
			t.Fatalf("load first %v: cursor on %q, %d rows; want app2, a new app unfolded", loadFirst, m.selectedKey(), len(m.rows()))
		}
	}
}

// A failed rename keeps the fold of the old name and drops the new one.
func TestPopupFailedRenameKeepsFold(t *testing.T) {
	m, _ := press(testModel(t), "enter", "r", "2", "enter")
	next, _ := m.Update(actionMsg{err: errUsage, renamed: [2]string{"app", "app2"}})
	m = next.(model)
	if !m.folded["project:app"] || m.folded["project:app2"] || len(m.renames) != 0 || len(m.rows()) != 4 {
		t.Fatalf("folds %v renames %v rows %d", m.folded, m.renames, len(m.rows()))
	}
}

// The field gets the rest of the line, whichever hints follow it.
func TestPopupNameFieldFillsLine(t *testing.T) {
	for _, k := range []string{"n", "r"} {
		next, _ := testModel(t).Update(tea.WindowSizeMsg{Width: 50, Height: 8})
		m, _ := press(next.(model), k)
		next, _ = m.Update(tea.PasteMsg{Content: strings.Repeat("x", 70)})
		lines := strings.Split(plain(next.(model)), "\n")
		if w := lipgloss.Width(lines[len(lines)-1]); w != 50 {
			t.Errorf("%s: footer is %d wide, want 50: %q", k, w, lines[len(lines)-1])
		}
	}
}
