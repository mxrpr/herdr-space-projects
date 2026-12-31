package main

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const refreshEvery = 2 * time.Second

type mode int

const (
	browsing mode = iota
	askName
	confirmDelete
	pickTarget   // where a space moves
	pickNewColor // the color of the project being created
	pickColor    // a new color for a saved project
)

// row is one line of the tree: a project row (ws == -1) or a workspace row.
type row struct {
	group int
	ws    int
}

// Messages sent back to Update by commands that ran in the background.
type (
	tickMsg   struct{}
	groupsMsg struct {
		groups []Group
		err    error
	}
	actionMsg struct {
		notice  string
		err     error
		quit    bool
		renamed [2]string // a rename's old and new name
	}
)

type model struct {
	dir    string
	groups []Group
	folded map[string]bool // by groupKey, survives refreshes
	loaded bool            // a refresh has succeeded at least once
	// renames maps the groupKey of a project whose rename runs to its new
	// one, so a load that already has the new name keeps the cursor on it.
	renames map[string]string

	cursor, offset int
	width, height  int

	mode       mode
	input      textinput.Model
	nameErr    string // why the typed name was refused, cleared on the next key
	deleteName string // project the confirm question is about

	// The pick modes share one list: subject is the space being moved or
	// the project being created or colored; in askName it is the project
	// being renamed, "" for a new one. Targets are project names
	// ("" is "No project") or color names, shown under title.
	subject string
	title   string
	targets []string
	pick    int // index in targets

	loading bool // a refresh is running
	stale   bool // an action saved while loading: that load may hold the old state

	// Bubble Tea does not wait for running commands when it quits, so a quit
	// waits until no action is pending; quitting says one is waiting.
	pending  int
	quitting bool

	notice     string // result of the last action, cleared on the next key
	refreshErr string // last refresh failure; old data stays on screen
}

var (
	selectedStyle = lipgloss.NewStyle().Reverse(true)
	projectStyle  = lipgloss.NewStyle().Bold(true)
	dimStyle      = lipgloss.NewStyle().Faint(true)
)

func runPopup(dir string, opts ...tea.ProgramOption) error {
	_, err := tea.NewProgram(newModel(dir), opts...).Run()
	return err
}

// newModel starts with loading set because Init starts the first load;
// Init has a value receiver, so it cannot set the flag itself.
func newModel(dir string) model {
	input := textinput.New()
	input.CharLimit = maxNameLen
	// Bubbles v2 draws the prompt and cursor in ANSI color 7; keep the
	// terminal's own colors, as before.
	styles := input.Styles()
	styles.Focused.Prompt, styles.Cursor.Color = lipgloss.NewStyle(), nil
	input.SetStyles(styles)
	return model{dir: dir, folded: map[string]bool{}, renames: map[string]string{}, input: input, loading: true}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(load(m.dir), tick())
}

func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

// refresh starts a load unless one is running; the next 2 second tick
// picks up any change made meanwhile.
func (m *model) refresh() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	return load(m.dir)
}

// load reads projects and herdr state in the background, so herdr calls
// never block the UI.
func load(dir string) tea.Cmd {
	return func() tea.Msg {
		groups, err := loadGroups(dir)
		return groupsMsg{groups, err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.sizeNameField()
		m.scroll()
	case tickMsg:
		// Call refresh before the return: Go does not fix the order in
		// which "return m, m.refresh()" evaluates m and the call.
		cmd := m.refresh()
		return m, tea.Batch(tick(), cmd)
	case groupsMsg:
		m.loading = false
		if m.stale {
			// Drop it and load again, so the popup shows the action's result now.
			m.stale = false
			cmd := m.refresh()
			return m, cmd
		}
		if msg.err != nil {
			m.refreshErr = msg.err.Error()
		} else {
			key := m.selectedKey()
			m.groups, m.loaded, m.refreshErr = msg.groups, true, ""
			m.selectKey(key, m.renames[key])
		}
	case actionMsg:
		m.pending--
		if r := msg.renamed; r[0] != "" {
			m.endRename(r[0], r[1], msg.err == nil)
		}
		if msg.err != nil {
			m.notice = "Error: " + msg.err.Error()
			m.quitting = false // stay open, so the error is seen
		} else if msg.quit {
			m.quitting = true
		} else {
			m.notice = msg.notice
		}
		if m.quitting && m.pending == 0 {
			return m, tea.Quit
		}
		m.stale = m.loading
		cmd := m.refresh()
		return m, cmd
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	default:
		// Let the text field receive pastes and its cursor blink messages.
		if m.mode == askName {
			if _, ok := msg.(tea.PasteMsg); ok {
				m.nameErr = "" // as a typed key does
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.quitting {
		if key == "ctrl+c" {
			return m, tea.Quit // a second ctrl+c does not wait
		}
		return m, nil
	}
	if key == "ctrl+c" {
		return m.quit()
	}
	switch m.mode {
	case confirmDelete:
		m.mode = browsing
		if key != "y" {
			m.notice = "Delete cancelled"
			return m, nil
		}
		dir, name := m.dir, m.deleteName
		cmd := m.act(func() (string, error) { return deleteProject(dir, name) }, false)
		return m, cmd
	case askName:
		return m.handleInput(msg)
	case pickTarget, pickNewColor, pickColor:
		return m.handlePick(key)
	}

	m.notice = ""
	switch key {
	case "q", "esc":
		return m.quit()
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "enter":
		cmd := m.enter()
		return m, cmd
	case "n":
		cmd := m.startName("")
		return m, cmd
	case "r":
		if p := m.currentProject(); p != nil {
			cmd := m.startName(p.Name)
			return m, cmd
		}
		m.notice = `Select a project line first; "No project" cannot be renamed`
	case "m":
		m.startMove()
	case "c":
		// Only saved projects have a color: not spaces, not "No project".
		if p := m.currentProject(); p != nil {
			m.startPick(pickColor, p.Name, fmt.Sprintf("Color of %q", clean(p.Name)), colorNames(), colorIndex(p.Color))
		} else {
			m.notice = `Select a project line first; "No project" has no color`
		}
	case "shift+up", "K":
		cmd := m.shiftProject(-1)
		return m, cmd
	case "shift+down", "J":
		cmd := m.shiftProject(1)
		return m, cmd
	case "d":
		// Only saved projects can be deleted: not workspaces, not "No project".
		if p := m.currentProject(); p != nil {
			m.mode = confirmDelete
			m.deleteName = p.Name
		} else {
			m.notice = `Select a project line first; "No project" cannot be deleted`
		}
	}
	return m, nil
}

// shiftProject moves the selected project one place up (delta -1) or down
// (+1); "No project" always stays last. The rows can be older than the
// file, so the ends are checked under the lock, by shiftProjectAndSync. The
// cursor follows the project by its key once the refresh shows the new order.
func (m *model) shiftProject(delta int) tea.Cmd {
	p := m.currentProject()
	if p == nil {
		m.notice = `Select a project line first; "No project" stays last`
		return nil
	}
	dir, name := m.dir, p.Name
	return m.act(func() (string, error) { return shiftProjectAndSync(dir, name, delta) }, false)
}

// act runs an action in the background and counts it as pending until its
// actionMsg arrives. With quit, the popup closes once it succeeds.
func (m *model) act(action func() (string, error), quit bool) tea.Cmd {
	m.pending++
	return func() tea.Msg {
		notice, err := action()
		return actionMsg{notice: notice, err: err, quit: quit}
	}
}

// quit closes the popup, or once the pending actions are done.
func (m model) quit() (tea.Model, tea.Cmd) {
	if m.pending == 0 {
		return m, tea.Quit
	}
	m.quitting = true
	return m, nil
}

// startName opens the name field: empty for a new project, or with the
// name of the project subject, to rename it, and the cursor at its end.
func (m *model) startName(subject string) tea.Cmd {
	m.mode, m.subject = askName, subject
	m.input.Reset()
	m.input.SetValue(subject)
	m.input.Placeholder = "project name"
	m.sizeNameField()
	return m.input.Focus()
}

// sizeNameField gives the name field the rest of the line after the prompt
// and the hints; it scrolls a long name, so its end and the hints stay visible.
func (m *model) sizeNameField() {
	m.input.SetWidth(max(1, m.viewWidth()-lipgloss.Width(namePrompt+m.input.Prompt+m.nameHints())-1))
}

// handleInput reads the name of a new project, then asks for its color, or
// the new name of a project, then renames it.
func (m model) handleInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.nameErr = ""
	switch msg.String() {
	case "esc":
		m.mode = browsing
		return m, nil
	case "enter":
		// Checked here too, so a bad name is refused before the color step,
		// with the typed text kept. addProject and renameProject check again
		// under the lock. A rename may keep the project's own name.
		name := strings.TrimSpace(m.input.Value())
		var projects []Project
		for _, g := range m.groups {
			if g.Project != nil && g.Project.Name != m.subject {
				projects = append(projects, *g.Project)
			}
		}
		if err := checkNewName(name, projects); err != nil {
			m.nameErr = "Error: " + err.Error()
			return m, nil
		}
		if m.subject != "" {
			cmd := m.rename(m.subject, name)
			return m, cmd
		}
		m.startPick(pickNewColor, name, fmt.Sprintf("Color of %q", clean(name)), colorNames(), 0)
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// rename renames project old in the background. Folds and the cursor go by
// groupKey, which holds the name, and a load can show either name until the
// rename ends, so both names keep the fold till then (endRename).
func (m *model) rename(old, name string) tea.Cmd {
	m.mode = browsing
	dir := m.dir
	cmd := m.act(func() (string, error) { return renameProjectAndSync(dir, old, name) }, false)
	if name == old {
		return cmd // nothing is saved
	}
	from, to := projectKey(old), projectKey(name)
	m.folded[to] = m.folded[from]
	m.renames[from] = to
	return func() tea.Msg {
		msg := cmd().(actionMsg)
		msg.renamed = [2]string{old, name}
		return msg
	}
}

// endRename keeps only the fold of the name the project has now. After a
// load that still showed the old name, the project gets its new one at
// once, so the cursor and the fold stay on it.
func (m *model) endRename(old, name string, ok bool) {
	from, to := projectKey(old), projectKey(name)
	delete(m.renames, from)
	if !ok {
		delete(m.folded, to)
		return
	}
	for i, g := range m.groups {
		if groupKey(g) == from {
			m.folded[to] = m.folded[from]
			p := *g.Project
			p.Name = name
			m.groups[i].Project = &p
		}
	}
	delete(m.folded, from)
}

// startMove asks where the selected space goes: every project, then
// "No project", starting at the group the space is in now.
func (m *model) startMove() {
	r, ok := m.current()
	if !ok || r.ws < 0 {
		m.notice = "Select a space first, then press m" // only spaces move
		return
	}
	var targets []string
	for _, g := range m.groups {
		if g.Project != nil {
			targets = append(targets, g.Project.Name)
		}
	}
	targets = append(targets, "")
	// Groups are the projects in order, then "No project", like targets.
	w := m.groups[r.group].Workspaces[r.ws]
	m.startPick(pickTarget, w.ID, fmt.Sprintf("Move %q to", clean(w.Label)), targets, r.group)
}

func (m *model) startPick(mode mode, subject, title string, targets []string, pick int) {
	m.mode, m.subject, m.title, m.targets, m.pick = mode, subject, title, targets, pick
}

// handlePick drives the three pick modes: up/down choose, enter saves, esc cancels.
func (m model) handlePick(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "up", "k":
		m.pick = max(0, m.pick-1)
	case "down", "j":
		m.pick = min(len(m.targets)-1, m.pick+1)
	case "esc":
		m.mode = browsing
		m.notice = "Cancelled"
	case "enter":
		dir, subject, choice := m.dir, m.subject, m.targets[m.pick]
		save := moveSpace
		if m.mode == pickNewColor {
			save = createProject
		} else if m.mode == pickColor {
			save = colorProject
		}
		m.mode = browsing
		cmd := m.act(func() (string, error) { return save(dir, subject, choice) }, false)
		return m, cmd
	}
	return m, nil
}

// enter folds a project row, or focuses the workspace and closes the popup.
func (m *model) enter() tea.Cmd {
	r, ok := m.current()
	if !ok {
		return nil
	}
	g := m.groups[r.group]
	if r.ws < 0 {
		m.folded[groupKey(g)] = !m.folded[groupKey(g)]
		m.selectKey(groupKey(g))
		return nil
	}
	id := g.Workspaces[r.ws].ID
	return m.act(func() (string, error) {
		_, err := runHerdr("workspace", "focus", id)
		return "", err
	}, true)
}

func (m model) rows() []row {
	var rows []row
	for gi, g := range m.groups {
		rows = append(rows, row{gi, -1})
		if m.folded[groupKey(g)] {
			continue
		}
		for wi := range g.Workspaces {
			rows = append(rows, row{gi, wi})
		}
	}
	return rows
}

// groupKey names a group; the prefix keeps a project called "No project"
// apart from the real "No project" group.
func groupKey(g Group) string {
	if g.Project == nil {
		return "none"
	}
	return projectKey(g.Project.Name)
}

func projectKey(name string) string { return "project:" + name }

func (m model) rowKey(r row) string {
	g := m.groups[r.group]
	if r.ws < 0 {
		return groupKey(g)
	}
	return "workspace:" + g.Workspaces[r.ws].ID
}

func (m model) current() (row, bool) {
	rows := m.rows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return row{}, false
	}
	return rows[m.cursor], true
}

// currentProject is the saved project on the cursor's row, or nil on a
// space, on "No project" or with no rows.
func (m model) currentProject() *Project {
	if r, ok := m.current(); ok && r.ws < 0 {
		return m.groups[r.group].Project
	}
	return nil
}

func (m model) selectedKey() string {
	if r, ok := m.current(); ok {
		return m.rowKey(r)
	}
	return ""
}

// selectKey puts the cursor back on the same item after the rows changed,
// or on the first of keys found, or keeps it in range when all are gone.
func (m *model) selectKey(keys ...string) {
	rows := m.rows()
	for _, key := range keys {
		for i, r := range rows {
			if m.rowKey(r) == key {
				m.cursor = i
				m.scroll()
				return
			}
		}
	}
	m.cursor = max(0, min(m.cursor, len(rows)-1))
	m.scroll()
}

func (m *model) move(delta int) {
	m.cursor = max(0, min(m.cursor+delta, len(m.rows())-1))
	m.scroll()
}

// listHeight is the number of tree lines that fit between header and footer.
func (m model) listHeight() int {
	return max(1, m.height-1-len(m.footerLines()))
}

func (m model) viewWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

// footerLines is the footer, cut to the width. A long one leaves room for
// the header and one tree line, and keeps its end, where an error's cause is.
func (m model) footerLines() []string {
	width := m.viewWidth()
	lines := strings.Split(lipgloss.NewStyle().MaxWidth(width).Render(m.footer(width)), "\n")
	if keep := max(1, m.height-2); m.height > 0 && len(lines) > keep {
		lines = lines[len(lines)-keep:]
	}
	return lines
}

// scroll moves the window so the cursor stays visible.
func (m *model) scroll() {
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.offset = max(0, min(m.offset, len(m.rows())-h))
}

func (m model) View() tea.View {
	// The footer can grow or shrink without a key (a notice, a refresh
	// error), so the cursor is kept visible here too; m is a copy.
	m.scroll()
	width := m.viewWidth()
	var lines []string
	if m.isPicking() {
		lines = m.menuLines(width)
	} else {
		lines = m.treeLines(width)
	}
	for h := m.listHeight(); len(lines) < h+1 && m.height > 0; {
		lines = append(lines, "")
	}
	v := tea.NewView(strings.Join(append(lines, m.footerLines()...), "\n"))
	v.AltScreen = true
	return v
}

func (m model) isPicking() bool {
	return m.mode == pickTarget || m.mode == pickNewColor || m.mode == pickColor
}

// menuLines is the title of a pick mode and its targets, scrolled so the
// pick stays visible. A color shows a swatch in front, outside the
// highlight, as the color's reset code would end the highlight early.
func (m model) menuLines(width int) []string {
	lines := []string{projectStyle.MaxWidth(width).Render(m.title)}
	start := max(0, m.pick-m.listHeight()+1)
	end := min(len(m.targets), start+m.listHeight())
	for i := start; i < end; i++ {
		swatch, name, style := "  ", m.targets[i], lipgloss.NewStyle()
		if m.mode == pickTarget {
			if name == "" {
				name = "No project"
			}
		} else {
			style = colorStyle(palette[i])
			swatch = style.Render("●") + " "
		}
		name = fit(clean(name), "", width-2)
		if i == m.pick {
			name = selectedStyle.Render(name)
		} else {
			name = style.Render(name)
		}
		lines = append(lines, swatch+name)
	}
	return lines
}

// treeLines is the header and the visible rows of the project tree.
func (m model) treeLines(width int) []string {
	lines := []string{projectStyle.Render("Projects")}
	rows := m.rows()
	switch {
	case !m.loaded:
		if m.refreshErr == "" {
			lines = append(lines, dimStyle.Render("Loading..."))
		}
	case len(rows) == 0:
		lines = append(lines, dimStyle.Render("No projects yet. Press n to add one."))
	}
	end := min(len(rows), m.offset+m.listHeight())
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.rowLine(rows[i], width, i == m.cursor))
	}
	return lines
}

// rowLine renders one tree line. A project name has its color, except on
// the selected line: the color's reset code would end the highlight early.
func (m model) rowLine(r row, width int, selected bool) string {
	g := m.groups[r.group]
	var left, right string
	if r.ws < 0 {
		arrow := "▾ "
		if m.folded[groupKey(g)] {
			arrow = "▸ "
		}
		name := clean(g.Name())
		if !selected {
			name = colorStyle(g.Color()).Render(name)
		}
		left, right = arrow+name, summary(g.Workspaces)
	} else {
		w := g.Workspaces[r.ws]
		left, right = "    "+clean(w.Label), workspaceStatus(w.Status)
	}
	if selected {
		return selectedStyle.Render(fit(left, right, width))
	}
	return fit(left, right, width)
}

func colorStyle(c projectColor) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c.hex))
}

func workspaceStatus(s string) string {
	switch s {
	case "blocked":
		return "! blocked"
	case "working":
		return "● working"
	}
	return s
}

// footer is the bottom text. Notices and errors wrap over several lines;
// footerLines cuts every line to the width, so the key hints stay one line.
func (m model) footer(width int) string {
	if m.quitting {
		return dimStyle.Render("Saving...")
	}
	switch m.mode {
	case pickTarget:
		return dimStyle.Render("↑/↓ choose  enter move  esc cancel")
	case pickNewColor, pickColor:
		return dimStyle.Render("↑/↓ choose  enter save  esc cancel")
	case askName:
		field := namePrompt + m.input.View() + dimStyle.Render(m.nameHints())
		if m.nameErr != "" {
			return wrap(m.nameErr, width) + "\n" + field
		}
		return field
	case confirmDelete:
		// The choice comes first and the name is cut, so y/n stays visible
		// in a narrow popup.
		const prompt = `y/n: delete "%s"? Workspaces stay open`
		name := clean(m.deleteName)
		room := width - lipgloss.Width(fmt.Sprintf(prompt, ""))
		if lipgloss.Width(name) > room {
			name = lipgloss.NewStyle().MaxWidth(max(room-1, 1)).Render(name) + "…"
		}
		return fmt.Sprintf(prompt, name)
	}
	if m.notice != "" {
		return wrap(m.notice, width)
	}
	if m.refreshErr != "" {
		return wrap("Refresh failed: "+m.refreshErr, width)
	}
	return dimStyle.Render("enter open  n new  r rename  m move  K/J up/down  c color  d delete  q close")
}

const namePrompt = "Name: "

// nameHints are the key hints after the name field.
func (m model) nameHints() string {
	if m.subject != "" {
		return "  enter save  esc cancel"
	}
	return "  enter create  esc cancel"
}

// wrap makes text safe to print with oneLine and wraps it to the width.
func wrap(text string, width int) string {
	return lipgloss.NewStyle().Width(width).Render(oneLine(text))
}

// fit puts left and right on one line of the given width, cutting left
// when both do not fit.
func fit(left, right string, width int) string {
	room := width - lipgloss.Width(right) - 1
	if room <= 0 {
		left = "" // MaxWidth(0) would not cut at all
	} else if lipgloss.Width(left) > room {
		left = lipgloss.NewStyle().MaxWidth(room).Render(left)
	}
	gap := max(1, width-lipgloss.Width(left)-lipgloss.Width(right))
	return left + strings.Repeat(" ", gap) + right
}
