package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Workspace is one open herdr workspace with its agent status and the
// metadata tokens it carries in the sidebar.
type Workspace struct {
	ID     string
	Label  string
	Status string
	Tokens map[string]string
}

// Group is a project with its workspaces. Project is nil for "No project".
type Group struct {
	Project    *Project
	Workspaces []Workspace
}

// Color is the group's palette entry; "No project" has the default.
func (g Group) Color() projectColor {
	if g.Project == nil {
		return palette[0]
	}
	return palette[colorIndex(g.Project.Color)]
}

// Name is the label shown for the group.
func (g Group) Name() string {
	if g.Project == nil {
		return "No project"
	}
	return g.Project.Name
}

// statusRank orders agent statuses, most urgent first. Any status herdr
// may add later counts as "unknown".
var statusRank = map[string]int{"blocked": 0, "working": 1, "done": 2, "idle": 3, "unknown": 4, noAgent: 5}

const noAgent = "no agent"

func moreUrgent(a, b string) bool { return statusRank[a] < statusRank[b] }

// knownStatus maps a status from herdr to one of statusRank's keys.
func knownStatus(s string) string {
	if _, ok := statusRank[s]; ok && s != noAgent {
		return s
	}
	return "unknown"
}

// groupWorkspaces puts each workspace under the project that holds its id,
// keeping the saved project order and herdr's list order inside a group.
// The rest go to a last "No project" group, which is left out when empty.
func groupWorkspaces(projects []Project, s snapshot) []Group {
	// A workspace may run several agents; the most urgent status wins.
	statuses := map[string]string{}
	for _, a := range s.Agents {
		status := knownStatus(a.Status)
		if old, seen := statuses[a.WorkspaceID]; !seen || moreUrgent(status, old) {
			statuses[a.WorkspaceID] = status
		}
	}
	// The store keeps an id in one project; should a hand-edited file list
	// it twice, the first project wins, so a space is never shown twice.
	owner := map[string]int{}
	for i, p := range projects {
		for _, id := range p.Workspaces {
			if _, seen := owner[id]; !seen {
				owner[id] = i
			}
		}
	}

	groups := make([]Group, len(projects)+1)
	for i := range projects {
		groups[i].Project = &projects[i]
	}
	for _, w := range s.Workspaces {
		ws := Workspace{ID: w.ID, Label: w.Label, Status: noAgent, Tokens: w.Tokens}
		if status, ok := statuses[w.ID]; ok {
			ws.Status = status
		}
		i, ok := owner[w.ID]
		if !ok {
			i = len(projects) // the "No project" group
		}
		groups[i].Workspaces = append(groups[i].Workspaces, ws)
	}
	if len(groups[len(projects)].Workspaces) == 0 {
		groups = groups[:len(projects)]
	}
	return groups
}

// summary is the status shown on a project row: counts of blocked and
// working workspaces, otherwise the most urgent calmer status.
func summary(ws []Workspace) string {
	counts := map[string]int{}
	best := noAgent
	for _, w := range ws {
		counts[w.Status]++
		if moreUrgent(w.Status, best) {
			best = w.Status
		}
	}
	var parts []string
	if n := counts["blocked"]; n > 0 {
		parts = append(parts, fmt.Sprintf("! %d blocked", n))
	}
	if n := counts["working"]; n > 0 {
		parts = append(parts, fmt.Sprintf("● %d working", n))
	}
	if len(parts) == 0 {
		return best
	}
	return strings.Join(parts, "  ")
}

// loadGroups reads the saved projects and herdr's state and groups them.
func loadGroups(dir string) ([]Group, error) {
	projects, err := loadProjects(dir)
	if err != nil {
		return nil, err
	}
	s, err := fetchSnapshot()
	if err != nil {
		return nil, err
	}
	return groupWorkspaces(projects, s), nil
}

// createProject saves a new, empty project with a palette color ("" for the
// default) and returns a message for the user.
func createProject(dir, name, color string) (string, error) {
	name = strings.TrimSpace(name)
	if err := updateProjects(dir, addProject(name, color)); err != nil {
		return "", err
	}
	return withSync(dir, fmt.Sprintf("Created project %q. Add spaces with move.", name)), nil
}

// colorProject changes a project's color and returns a message for the user.
func colorProject(dir, name, color string) (string, error) {
	if err := updateProjects(dir, setColor(name, color)); err != nil {
		return "", err
	}
	msg := withSync(dir, fmt.Sprintf("Project %q is now %s.", name, palette[colorIndex(color)].name))
	// Sync has dropped the ids of closed spaces, so an empty list means no
	// open space and no heading that could show the color.
	projects, err := loadProjects(dir)
	if err != nil {
		return msg + fmt.Sprintf(" Warning: reading the projects failed: %v", err), nil
	}
	if i := findProject(projects, name); i >= 0 && len(projects[i].Workspaces) == 0 {
		msg += " It has no spaces yet, so the sidebar does not show it."
	}
	return msg, nil
}

// shiftProjectAndSync moves a project one place up (delta -1) or down (+1)
// in the saved order and returns a message for the user.
func shiftProjectAndSync(dir, name string, delta int) (string, error) {
	where, end := "down", "last"
	if delta < 0 {
		where, end = "up", "first"
	}
	// The popup's rows can be older than the file (a second quick press):
	// then nothing moved and there is nothing to sync.
	err := updateProjects(dir, shiftProject(name, delta))
	if errors.Is(err, errAtEnd) {
		return fmt.Sprintf("Project %q is already %s.", name, end), nil
	}
	if err != nil {
		return "", err
	}
	return withSync(dir, fmt.Sprintf("Moved project %q %s.", name, where)), nil
}

// deleteProject removes a project and returns a message for the user. Its
// spaces stay open and go to "No project".
func deleteProject(dir, name string) (string, error) {
	if err := updateProjects(dir, removeProject(name)); err != nil {
		return "", err
	}
	return withSync(dir, fmt.Sprintf("Deleted project %q. Its spaces stay open.", name)), nil
}

// moveSpace puts the open space id in project, or in no project when
// project is "", and returns a message for the user.
func moveSpace(dir, id, project string) (string, error) {
	spaces, err := listSpaces()
	if err != nil {
		return "", err
	}
	// A typo or a closed space would only be saved to be dropped by sync.
	if !slices.ContainsFunc(spaces, func(w herdrWorkspace) bool { return w.ID == id }) {
		return "", fmt.Errorf("no open space with id %q (see list)", id)
	}
	if err := updateProjects(dir, moveWorkspace(id, project)); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("Moved space %s to project %q.", id, project)
	if project == "" {
		msg = fmt.Sprintf("Moved space %s out of its project.", id)
	}
	return withSync(dir, msg), nil
}
