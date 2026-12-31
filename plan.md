# Projects plugin for Herdr

A Herdr plugin, written in Go, that adds projects above workspaces (spaces).
Target: Herdr 0.7.5 or later (tested on 0.7.5), Linux and macOS.

## Rules

- A project is only a name. It has no folder. Names are unique and not empty, with no space at either end. A new
  name also has no bidi controls or line separators (a saved one with them still loads).
- The user puts a space in a project. A space is in one project or in none. Nothing is guessed from folders or git.
- `projects.json` in `HERDR_PLUGIN_CONFIG_DIR` holds an ordered list of `{"name", "color", "workspaces": [workspace ids]}`.
  One list per herdr session, as each session numbers its spaces from w1: chosen from the socket in use
  (`HERDR_SOCKET_PATH`, else `HERDR_SESSION`, by herdr's rule). The default socket keeps the folder itself,
  a named session uses `sessions/<name>/`, any other socket `sockets/<hash>/`.
  Files from the first version (`{"name","folder"}`) still load; `folder` is ignored and dropped on the next save.
  A symlinked `projects.json` is written through: the file it points to is replaced, the link stays.
- Spaces in no project are listed last, under "No project".
- Project status in the popup: the counts of blocked and working spaces, else the most urgent of done, idle,
  unknown (a status Herdr adds later) and "no agent".
  The sidebar's status sign ranks working above blocked (see Status sign).
- Delete removes only the project. Its spaces stay open and go to "No project".
- Rename gives a project a new name, checked as a new one against the other projects. Its color, place and spaces stay.
  The same name saves nothing and is no error.
- The plugin never closes, renames, creates or focuses a space on its own (only `enter` in the popup and `next`
  focus one).

## Commands

- `create <name> [color]`, `color <name> <color>`, `rename <name> <new-name>`, `list`, `delete <name>`
- `move <workspace-id> [project]`: put a space in a project; without a project, take it out. `list` shows the ids.
- `sync`: update the sidebar. `popup`: the interactive tree (Herdr runs it). `open`: ask Herdr to open the popup.
- `next` (also the action `next`, for a key): focus the next agent whose status is `blocked`, with `herdr agent focus
  <pane_id>`. The order is the sidebar's: groups, their spaces, then Herdr's agent order in a space. It starts after
  the focused agent, else at the focused space (its own waiting agents come first), else at the top, and wraps
  around, so a focused agent that is the only one waiting stays focused. Agents of unlisted spaces or without a pane
  id are skipped. With none waiting it focuses nothing, prints "No agent is waiting for you." and shows it with
  `herdr notification show`, as a key's output is not seen; a failed notification is only a warning. Exit 0.
- Bad arguments exit with 2 and print the usage, with the color names; other errors exit with 1. A failed sync
  after a saved change is a warning and exits with 0.

## Popup

Tree of projects and spaces, refreshed about every 2 seconds. `enter` jumps to a space and closes the popup, or
folds a project. `q`, `esc` or `ctrl+c` close it.
`n` asks for a name, then a color (see Colors); a bad or duplicate name is refused on `enter`, with the typed text kept; the field takes at most 80 characters and scrolls a long one. `d` deletes after a question: `y` deletes, any other key cancels.
`r` on a project opens the same field with its name, the cursor at the end; `enter` saves (hint "enter save", "enter create"
for a new project), `esc` cancels, and a refused name stays with the reason above the field. Folds and the cursor go by
name: until the rename ends, a load with either name keeps them on the project; then only the new name's fold stays, or
only the old one's after a failure.
`m` on a space starts a move: pick the target project with up/down or `k`/`j` ("No project" is always offered), `enter` moves, `esc` cancels.
While picking (move target or color) the body shows a menu instead of the tree: a title (`Move "<space>" to`,
`Color of "<project>"`), then one line per choice, the pick highlighted, scrolled to keep it visible; the footer
keeps only the key hints. `c`, `r` or `d` on a space or "No project", and `m` on a project, show a notice saying what
to select, instead of doing nothing.
`shift+up`/`K` and `shift+down`/`J` on a project move it one place up or down in the saved list (also projects
without spaces, which have no heading in the sidebar), then sync, so the sidebar groups follow. The swap is by name
against the file at that moment, under the store lock, so quick presses and other processes lose nothing.
The ends are checked against the file under the lock, not against the rows on screen, which can be older: at the
top or bottom nothing is saved or synced and a notice says `Project "x" is already first.`/`last.`; "No project" always stays last; on a space or "No project" a notice says
what to select. No CLI command. A load that was running when an action finished is dropped and loaded again,
so the popup never shows the order from before the action.
Closing the popup waits for running actions ("Saving..."); if one fails, the popup stays open and shows the error.
A second `ctrl+c` closes at once. Notices and errors wrap over several lines.

## Sidebar (sync)

- Order the spaces by project, in saved project order, then "No project". Keep the current relative order inside a group.
- The first space of each group carries the token of its color (the group's name, see Colors) and its status sign
  (see Status sign). Every space of a group (also "No project") carries two tree tokens:
  - `project_tree`, the whole name line: `├`, or `└` on the last space, then a connector, a space and the space's
    label: `├● storefront`, `└─ admin-panel`. The connector is `●` when the space's agent works, `!` when it waits for
    the user, else `─`; it follows `Workspace.Status`, so in one space blocked wins over working (as in the popup).
    It is one token because Herdr puts ` · ` between tokens. It replaces Herdr's `workspace` and `state_icon`, so
    the space's own state icon is not shown, and the active space is shown only by Herdr's background, not bold.
    On every space but the first it starts with two U+2800 (braille blank). Herdr indents every line of a space but
    the first; the first space's first line is the project name, the others start with their name, so their tree
    brings the indent itself. Herdr trims whitespace from token values, but U+2800 is not whitespace.
    The value is made as Herdr stores it (trimmed, no control characters, at most 80 characters, trimmed again),
    so a long label is not sent again on every sync. Herdr changes an automatic name (from the folder of the first
    pane) without an event; the sidebar then follows at the next sync.
  - `project_line`, before the branch: `│`, or one U+2800 on the last space, so its branch keeps its column. A space
    without a branch still shows it. Herdr indents the spaces of a git worktree group further, so their tree lines
    do not line up, and Herdr would name such a space by its branch, but the token holds its label.

  A group with one space gets `└` and U+2800. With no projects saved, do not reorder, clear all tokens but
  `project_tree`, and set that to the plain label, so the name still shows (an empty label gets no token, as Herdr
  clears a token set to an empty value). Before the first sync, on a new space until its sync, and after the
  plugin is removed, a space has no `project_tree` and so no name line. The same goes for a new space, or every
  space after a Herdr restart, while sync fails (such as on a broken `projects.json`).
- The user's config shows them under `[ui.sidebar.spaces]` (README has the example): row 1 holds the nine color
  tokens, then the three sign tokens; row 2 holds only `project_tree`, row 3 starts with `project_line` and ends with
  `project_steps` (see Step progress). Rows from
  an earlier version (with `project_item`, or `state_icon` and `workspace` in row 2) must be replaced.
- Moving has no CLI command in 0.7.5, so it uses the socket method `workspace.move` (`workspace_id`, `insert_index`).
  Tokens use `herdr workspace report-metadata`.
- Move as few spaces as possible: the longest run already in order stays.
- Of the syncs started by events, at most one waits; the others stop, as the waiting one reads the newest state.
  Waiting for a lock ends with an error after 10 seconds.
- An odd reply from Herdr (no list, a space without an id) is an error and changes nothing.
- Send only calls that change something, so a sync caused by our own events ends the chain.
- Drop saved ids whose space is closed, so an id Herdr reuses later does not land in a project.
  An empty space list from Herdr drops nothing. Before ids are dropped, the file is copied to `projects.json.bak`.
- Runs at startup (tokens are lost on restart), on `workspace.created`, `workspace.closed`, `workspace.moved`,
  `workspace.renamed` (the name line is ours),
  `workspace.reordered` (Herdr 0.9 sends it; 0.7.5 only warns about it when linking),
  `pane.exited` (a space whose last shell exits sends no `workspace.closed`), the agent events of Status sign,
  and after create, rename, color, delete, move and reordering projects. After those a sync failure is only a warning: the change is already saved.

## Colors

- A project has an optional color from a fixed palette. No color means the default heading style.

  | Color | Hex | Token |
  | --- | --- | --- |
  | default | `#c0caf5` | `project` |
  | red | `#f7768e` | `project_red` |
  | orange | `#ff9e64` | `project_orange` |
  | yellow | `#e0af68` | `project_yellow` |
  | green | `#9ece6a` | `project_green` |
  | teal | `#73daca` | `project_teal` |
  | blue | `#7aa2f7` | `project_blue` |
  | purple | `#bb9af7` | `project_purple` |
  | gray | `#a9b1d6` | `project_gray` |

- Why one token per color: Herdr sets a token's color in the user's config, not in its value. The first sidebar row
  lists all nine tokens, each with its `fg`; a heading space carries exactly one of them, so only that one shows.
- "No project" always uses the default token.
- Saved as `"color"` in `projects.json`, left out for default. An unknown color in the file is shown as default,
  not refused, so a typo never locks the list.
- Commands: `create <name> [color]`, `color <name> <color>` (`default` removes it). An unknown color is an error that lists the palette.
- Popup: `n` asks for the name, then the color. `c` on a project changes its color.
  Both pick with up/down in the menu (see Popup): each color has a `●` swatch and its name in that color; on the
  highlighted line the swatch stays colored outside the reversed name. `enter` saves, `esc` cancels.
  `c` starts on the current color. Project names in the tree use their color.
- Coloring a project without open spaces says so in the message: it has no heading, so the sidebar shows no change.
- Sync sets the right token and clears the plugin's other tokens on the same space in one call, only when something differs.
  With `project_steps` that is at most 15 tokens, within Herdr's 16 per call.

## Status sign

- The heading space of each group (also "No project") carries exactly one status token, from the agents in all the
  group's spaces. With no projects saved, all are cleared like the other tokens:

  | Token | Sign | Color | Meaning |
  | --- | --- | --- | --- |
  | `project_working` | `●` | yellow `#e0af68` | an agent is working |
  | `project_blocked` | `!` | red `#f7768e` | an agent waits for the user |
  | `project_done` | `✓` | green `#9ece6a` | nothing is working or blocked: finished, stopped or no agent |

- Precedence: any working, else any blocked, else done (also no agent, or only unknown statuses).
  Working beats blocked here (an active project shows as active), unlike the popup's status. It counts every agent,
  also when one space runs a blocked and a working agent.
- Sync sets the sign with the color token in the same call, only when something differs; signs move with the heading.
- Sync also runs on `pane.agent_status_changed`, `pane.agent_detected`, `pane.closed`, `tab.closed` and `pane.moved`,
  so the sign follows agents that start, stop, close or move. Sync reads both `workspace list` and `agent list`.

## Step progress

- `hooks/claude-steps.py`, a Claude Code hook (not a Herdr one), reports how many steps of the agent's own plan are
  done as `<done>/<total>`: to the desktop app as the terminal label `projects.steps` (`hc label`), and to terminal Herdr
  as the token `project_steps` (`report-metadata`), whichever it runs in (`HC_TERMINAL_ID`; `HERDR_ENV=1` with
  `HERDR_WORKSPACE_ID`). Python 3 with only its standard library.
- Users install it as the Claude Code plugin `herdr-steps` from this repository, with one command and no edit of a config file.
- The steps: none on `SessionEnd`; the `todos` or `steps` list in the tool's input; else the task files of the session
  in `tasks/<session_id>/` of the Claude config folder, also on `SessionStart` (a new or cleared session has none). No
  steps, or all done, clears the value: the `✓` sign says done. A subagent's call (with `agent_id`) changes nothing.
  `session_id` must be a plain name, as it is part of a path.
- Hooks of parallel calls run at once, so the script holds a lock on its own file while it reads and sends: the last
  one sends the newest state. A failure prints one line on stderr and exits with 1, which never blocks Claude; nothing
  goes to stdout, which Claude reads on `SessionStart`. Each call has a 2 second timeout.
- Sync never sets or changes `project_steps`, also with no projects saved, but clears it on a space without an agent
  (its pane closed or the agent crashed), in the same call as the other tokens.
- The app shows the steps after a space's name, summed over the agents of the space whose terminal has a valid label
  (`/^\d{1,3}\/\d{1,3}$/`, total above 0, done at most total). It goes through the agents, as a crashed agent's
  shell keeps its label. The narrow sidebar has them in the tooltip.

## Install

- `herdr plugin install mxrpr/herdr-space-projects` runs `build.sh`. With Go it builds the program. Without Go,
  or if the build fails, it downloads `herdr-projects_<os>_<arch>` (linux or darwin, amd64 or arm64) of the
  manifest's version from GitHub Releases, and installs it only if its SHA-256 matches `checksums.txt` there.
  Any other failure installs nothing and says to install Go or check the network. The checksum catches a broken
  download; it comes from the same release, so trusting the program means trusting this repository and its releases.
- A pushed tag `v<version>` builds those four programs and `checksums.txt` and publishes them as a release. The tag
  must match the manifest version. The tag is pushed first and `main` only after the release exists, so `main` never
  has a version without its release.

## Desktop app mod

The Herdr desktop app loads no Herdr plugins, so `app/mods/projects` is a second version, in JavaScript, for its
sidebar. It shares no code or saved list with the Go program, but follows the same rules: project names, the nine
colors, one project per space, "No project" last, the sidebar's status sign, and never closing, renaming or creating
a space on its own. It differs in this:

- The list is the app's shared value `projects.list`: `[{"name", "color", "spaces": [space ids]}]`, in sidebar order.
  A value that is not a valid list is shown as an error, and every edit is refused until it is fixed; "Label…" and "Space
  options…" still work.
- A space can have a label, set with "Label…" in its menu and shown after its name (in the narrow sidebar, in its
  tooltip). A × in the label removes it with one click; the narrow sidebar has none. The label dialog also picks one of the
  nine colors (up and down keys, or a click); Save keeps text and color together. The labels are the shared value
  `projects.labels`: `{"<space id>": "text"}`, or `{"<space id>": {"text", "color"}}` for a color other than the default,
  apart from the list, so they work without projects and with an invalid list, and stay when a space moves or its project
  is deleted. A label has
  at most 20 characters and no control characters, bidi controls or line separators; an empty one is removed. A value
  that is not an object is shown as no labels, and a label edit is refused until it is fixed. An entry that is neither
  text nor an object with text is no label; an unknown color is the default, which is saved as the plain text.
- Ids of closed spaces are kept, also in the labels: the mod can't tell a closed space from one whose machine isn't connected. The app's ids are
  long and random, so an old one doesn't match a new space.
- Empty projects show, projects fold (saved per project name), and with no projects the list is plain.
- Editing is by drag and by right-click menus. Deleting a project needs a second click. "Rename…" checks the new name as
  a new one against the other projects, keeps the project's place, color and spaces, and keeps it folded; an unchanged name
  is no error, also a saved one a new name couldn't have.
- Spaces are put in the sidebar's order with the app's `space.move`, only after an edit made in the mod, never when it
  draws: a move draws again, so that could loop. The app keeps each machine's spaces together, so the order is per
  machine, and a drop onto a space of another machine only joins its project. If a move fails, the saved change
  stays and the app itself says so. The app's keys (`alt-1` to `alt-9`, next and previous) follow the app's order, so they
  can differ from the sidebar after a change made elsewhere and with spaces of several machines.
- The list scrolls to the active space when another space becomes active, when it shows again after a fold, or when the
  sidebar gets narrow or wide, but not when only its line moves.
- The user installs it with `app/install.sh`, which copies the folder and changes one block of a copy of the app's `main` layout.

Left out of the mod: a popup, a command line, nested git worktrees, a space's own color, reconnecting machines.

## Left out

Folders, git worktree nesting, folding projects in the sidebar (Herdr cannot), empty projects in the sidebar
(a heading needs a space), free hex colors (Herdr needs each one in the config), nested projects.
