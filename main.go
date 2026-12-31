// Command herdr-projects is a herdr plugin that groups workspaces into projects.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

var usage = `usage:
  herdr-projects create <name> [color]       save a new, empty project
  herdr-projects color <name> <color>        change a project's color ("default" removes it)
  herdr-projects rename <name> <new-name>    give a project a new name
  herdr-projects list                        show projects, spaces with their ids, agent status
  herdr-projects delete <name>               remove a project (its spaces stay open)
  herdr-projects move <space-id> [project]   put a space in a project; without one, take it out
  herdr-projects next                        go to the next agent that waits for you
  herdr-projects sync                        order the sidebar by project
  herdr-projects popup                       interactive tree (run by herdr)
  herdr-projects open                        open the popup in herdr
colors: ` + strings.Join(colorNames(), ", ")

// errUsage marks bad arguments, which exit with code 2.
var errUsage = errors.New("bad arguments")

func main() {
	err := run(os.Args[1:], os.Stdout)
	if errors.Is(err, errUsage) {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "herdr-projects:", oneLine(err.Error()))
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	cmd, args := args[0], args[1:]
	n := len(args)
	valid := (cmd == "delete" && n == 1) || ((cmd == "color" || cmd == "rename") && n == 2) ||
		((cmd == "create" || cmd == "move") && (n == 1 || n == 2)) ||
		((cmd == "list" || cmd == "sync" || cmd == "popup" || cmd == "open" || cmd == "next") && n == 0)
	if !valid {
		return errUsage
	}

	if cmd == "open" {
		_, err := runHerdr("plugin", "pane", "open", "--plugin", pluginID, "--entrypoint", "projects")
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	optional := ""
	if n == 2 {
		optional = args[1]
	}
	var msg string
	switch cmd {
	case "create":
		msg, err = createProject(dir, args[0], optional)
	case "color":
		msg, err = colorProject(dir, args[0], args[1])
	case "rename":
		msg, err = renameProjectAndSync(dir, args[0], args[1])
	case "next":
		msg, err = focusNextWaiting(dir)
	case "move":
		msg, err = moveSpace(dir, args[0], optional)
	case "delete":
		msg, err = deleteProject(dir, args[0])
	case "list":
		var groups []Group
		if groups, err = loadGroups(dir); err == nil {
			printGroups(out, groups)
		}
	case "sync":
		err = syncCommand(dir)
	case "popup":
		err = runPopup(dir)
	default:
		err = fmt.Errorf("command %q is accepted but not handled", cmd)
	}
	if err != nil {
		return err
	}
	if msg != "" {
		fmt.Fprintln(out, oneLine(msg))
	}
	return nil
}

// printGroups writes the tree as plain text, one line per project or space.
// Each space line shows the id that move takes.
func printGroups(out io.Writer, groups []Group) {
	if len(groups) == 0 {
		fmt.Fprintln(out, "No projects or spaces yet. Add a project with: herdr-projects create <name>")
		return
	}
	for _, g := range groups {
		fmt.Fprintf(out, "%s  [%s]\n", clean(g.Name()), summary(g.Workspaces))
		for _, w := range g.Workspaces {
			fmt.Fprintf(out, "  %s  %s  [%s]\n", clean(w.ID), clean(w.Label), w.Status)
		}
	}
}

// clean drops control characters, so a label or title from herdr cannot
// inject terminal escape sequences when printed, and bidi controls and line
// separators, which could make it look like other text.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if hidden(r) {
			return -1
		}
		return r
	}, s)
}

// hidden tells if clean drops r. Other format characters stay: the zero
// width joiner in a joined emoji is one.
func hidden(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp)
}

// oneLine is clean for a message or error, whose lines (as from
// errors.Join) it joins with "; " instead of running them together.
func oneLine(s string) string {
	return clean(strings.ReplaceAll(s, "\n", "; "))
}
