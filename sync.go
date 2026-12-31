package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// syncSidebar orders herdr's space list by project, puts the project's
// color token and status sign on the first space of each group, and the
// tree tokens on every space. It sends
// only calls that change something, so the sync started by its own workspace.moved events does
// nothing and the chain ends. It never closes, renames, creates or focuses
// a space. Without projects all spaces form one group in their current
// order, so nothing moves and every token is cleared but the name line,
// which keeps the plain label.
func syncSidebar(dir string) error {
	// Syncs overlap (each of our moves fires another one). The lock makes
	// them run one after the other, each reading the state after taking it.
	// It is taken before projects.lock, and the commands release
	// projects.lock before they sync, so the two never wait on each other.
	lock, err := lockFile(dir, "sync.lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()
	return syncLocked(dir)
}

// syncCommand is the sync command, which every herdr event hook runs. A burst
// of events needs only one more sync after the running one, so at most one
// sync waits: it holds sync.wait until it has sync.lock. A sync that finds
// sync.wait taken can stop, as the waiting one reads the state after it.
// Only sync.wait may make it stop: the holder of sync.lock may have read the
// state before this event.
func syncCommand(dir string) error {
	wait, err := lockFile(dir, "sync.wait", false)
	if errors.Is(err, errLockBusy) {
		return nil
	}
	if err != nil {
		return err
	}
	lock, err := lockFile(dir, "sync.lock", true)
	// Released before any state is read, so a sync that stops on it later
	// cannot miss an update.
	wait.Close()
	if err != nil {
		return err
	}
	defer lock.Close()
	return syncLocked(dir)
}

// syncLocked is syncSidebar's work, run while holding sync.lock.
func syncLocked(dir string) error {
	// Projects are read before the space list on purpose: an id the user
	// saves after the list was fetched is then never taken for a closed one.
	projects, err := loadProjects(dir)
	if err != nil {
		return err
	}
	s, err := fetchSnapshot()
	if err != nil {
		return err
	}
	spaces := s.Workspaces
	if len(spaces) == 0 {
		return nil // herdr may not have its spaces yet: drop no saved id
	}

	var errs []error
	if closed := closedIDs(projects, spaces); len(closed) > 0 {
		// Drop them, so an id herdr reuses later does not land in a project.
		if err := updateProjects(dir, dropClosed(dir, closed)); err != nil {
			errs = append(errs, err)
		}
	}
	groups := groupWorkspaces(projects, s)
	errs = append(errs, reorder(spaces, groups))
	errs = append(errs, setHeadings(groups, s.Agents, len(projects) > 0)...)
	return errors.Join(errs...)
}

// closedIDs returns the saved ids that herdr no longer lists.
func closedIDs(projects []Project, spaces []herdrWorkspace) map[string]bool {
	open := map[string]bool{}
	for _, w := range spaces {
		open[w.ID] = true
	}
	closed := map[string]bool{}
	for _, p := range projects {
		for _, id := range p.Workspaces {
			if !open[id] {
				closed[id] = true
			}
		}
	}
	return closed
}

// reorder moves the spaces into group order with the fewest moves: the
// longest run already in the right relative order stays, and each other
// space, in the wanted order, goes directly after the one before it (or to
// the front). As the run is the longest, no move is a no-op. insert_index
// is counted in the list before the space is removed, so it may equal the
// list's length. It stops at the first failure: after that the positions
// herdr has are unknown.
func reorder(spaces []herdrWorkspace, groups []Group) error {
	order := make([]string, len(spaces))
	pos := map[string]int{}
	for i, w := range spaces {
		order[i] = w.ID
		pos[w.ID] = i
	}
	var want []Workspace
	for _, g := range groups {
		want = append(want, g.Workspaces...)
	}
	keep := longestRun(want, pos)
	for k, w := range want {
		if keep[k] {
			continue
		}
		at := 0
		if k > 0 {
			at = slices.Index(order, want[k-1].ID) + 1
		}
		params := map[string]any{"workspace_id": w.ID, "insert_index": at}
		if err := callSocket("workspace.move", params); err != nil {
			return fmt.Errorf("move space %q: %w", clean(w.Label), err)
		}
		from := slices.Index(order, w.ID)
		if from < at {
			at--
		}
		order = slices.Insert(slices.Delete(order, from, from+1), at, w.ID)
	}
	return nil
}

// longestRun marks a longest subsequence of want whose spaces are already in
// that relative order in herdr's list: a longest increasing subsequence of
// their positions. O(n²) is fine for the few dozen spaces of a sidebar.
func longestRun(want []Workspace, pos map[string]int) []bool {
	length, prev := make([]int, len(want)), make([]int, len(want))
	best := -1
	for k, w := range want {
		length[k], prev[k] = 1, -1
		for j := range k {
			if pos[want[j].ID] < pos[w.ID] && length[j]+1 > length[k] {
				length[k], prev[k] = length[j]+1, j
			}
		}
		if best < 0 || length[k] > length[best] {
			best = k
		}
	}
	keep := make([]bool, len(want))
	for k := best; k >= 0; k = prev[k] {
		keep[k] = true
	}
	return keep
}

// statusSigns are the heading's status tokens, in precedence order; the
// last one, with no status, is shown when nothing is working or blocked
// (finished, stopped, unknown or no agent). Unlike statusRank, working beats
// blocked: a working agent means the project is active. treeSigns shows
// the same signs, but for one space's status.
var statusSigns = []struct{ token, sign, status string }{
	{"project_working", "●", "working"},
	{"project_blocked", "!", "blocked"},
	{"project_done", "✓", ""},
}

// treeToken, the space's whole name line, and lineToken, before its
// branch, draw a group's spaces as a tree under the project name.
const treeToken, lineToken = "project_tree", "project_line"

// stepsToken is set by the Claude Code hook (hooks/claude-steps.py), never by
// sync. Sync only clears it on a space without an agent, as nobody else does
// once the pane closes or the agent crashes.
const stepsToken = "project_steps"

// blank is U+2800, the braille blank: herdr trims whitespace from token
// values but not this, so it can keep a column.
const blank = "\u2800"

// treeSigns returns the tree tokens of w, space k of n in a group. The name
// line is drawn in one token, as herdr puts a " · " between tokens: the
// branch, a connector for w's agents (Workspace.Status, so blocked wins over
// working in one space), and the label. Herdr indents every line of a space but
// its first. The first space's first line is the project name, so herdr
// indents its name line; the others start with the name line, so their tree
// brings the indent itself.
func treeSigns(w Workspace, k, n int) (tree, line string) {
	branch, line := "├", "│"
	if k == n-1 {
		branch, line = "└", blank // the branch keeps its column
	}
	connector := "─"
	for _, s := range statusSigns[:len(statusSigns)-1] {
		if w.Status == s.status {
			connector = s.sign
		}
	}
	tree = branch + connector + " " + w.Label
	if k > 0 {
		tree = blank + blank + tree
	}
	return tokenValue(tree), line
}

// tokenValue is s as herdr stores a token value: trimmed, without control
// characters, at most maxNameLen characters, trimmed again. Sync compares
// it with what herdr has, so a long or odd label is not sent on every sync.
func tokenValue(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > maxNameLen {
		s = string(r[:maxNameLen])
	}
	return strings.TrimSpace(s)
}

// pluginTokens are all tokens sync sets or clears; any other token is not ours.
var pluginTokens = func() []string {
	var tokens []string
	for _, c := range palette {
		tokens = append(tokens, c.token)
	}
	for _, s := range statusSigns {
		tokens = append(tokens, s.token)
	}
	return append(tokens, treeToken, lineToken, stepsToken)
}()

// statusSign returns the status token and sign of a group; every group
// has one. It reads every agent, not Workspace.Status, which keeps only the
// most urgent agent of a space.
func statusSign(g Group, agents []herdrAgent) (token, sign string) {
	in := map[string]bool{}
	for _, w := range g.Workspaces {
		in[w.ID] = true
	}
	seen := map[string]bool{}
	for _, a := range agents {
		if in[a.WorkspaceID] {
			seen[a.Status] = true
		}
	}
	last := len(statusSigns) - 1
	for _, s := range statusSigns[:last] {
		if seen[s.status] {
			return s.token, s.sign
		}
	}
	return statusSigns[last].token, statusSigns[last].sign
}

// setHeadings gives the first space of each group the token of the group's
// color, holding the group's name, and the group's status sign, and every
// space the tree tokens; every other plugin token is cleared on a space,
// stepsToken only when no agent runs there. Without projects each space
// keeps only its label in treeToken. Tokens not in pluginTokens are not
// ours and stay. A space gets one call, and only when its tokens differ; a
// failing space does not stop the others, but a timeout does: herdr is
// stuck, and each further call would wait herdrTimeout too.
func setHeadings(groups []Group, agents []herdrAgent, hasProjects bool) []error {
	var errs []error
	for _, g := range groups {
		for k, w := range g.Workspaces {
			want := map[string]string{}
			switch {
			case hasProjects:
				if k == 0 {
					want[g.Color().token] = g.Name()
					token, sign := statusSign(g, agents)
					want[token] = sign
				}
				want[treeToken], want[lineToken] = treeSigns(w, k, len(g.Workspaces))
			case tokenValue(w.Label) != "":
				// The user's row 2 holds only treeToken, so it keeps the name.
				// Herdr clears a token set to "", so an empty label is left out.
				want[treeToken] = tokenValue(w.Label)
			}
			if have, set := w.Tokens[stepsToken]; set && w.Status != noAgent {
				want[stepsToken] = have // the hook's value stays as it is
			}
			var args []string
			for _, token := range pluginTokens {
				have, set := w.Tokens[token]
				value, wanted := want[token]
				switch {
				case wanted && (!set || have != value):
					args = append(args, "--token", token+"="+value)
				case !wanted && set:
					args = append(args, "--clear-token", token)
				}
			}
			if len(args) == 0 {
				continue
			}
			args = append([]string{"workspace", "report-metadata", w.ID, "--source", pluginID}, args...)
			if _, err := runHerdr(args...); err != nil {
				errs = append(errs, err)
				if errors.Is(err, context.DeadlineExceeded) {
					return errs
				}
			}
		}
	}
	return errs
}

// withSync syncs the sidebar after a saved change. The change stays saved
// when the sync fails, so the failure is only a warning in msg.
func withSync(dir, msg string) string {
	if err := syncSidebar(dir); err != nil {
		return fmt.Sprintf("%s Warning: updating the sidebar failed: %v", msg, err)
	}
	return msg
}
