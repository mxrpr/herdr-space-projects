# Space Projects

A Herdr plugin that groups your spaces into named projects in the sidebar and shows which
projects have working agents.

There are two versions: a **plugin** for Herdr in a terminal and a **mod** for the
[Herdr desktop app](#desktop-app).

Install the plugin:

```sh
herdr plugin install mxrpr/herdr-space-projects
```

Then add the popup key and the project names, see [Installation](#steps). For the desktop app, see
[Install the mod](#install-the-mod).

**In the terminal:**

![The projects popup: each project with its spaces and what their agents do](docs/images/popup.png)

**In the desktop app:**

![The desktop app: the spaces grouped into colored projects in the sidebar](docs/images/app.png)

- [Overview](#overview)
- [Installation](#installation)
- [Desktop app](#desktop-app): [install](#install-the-mod), [use](#use-the-mod), [differences](#what-is-different)
- [How to use](#how-to-use)
- [Keyboard shortcuts](#keyboard-shortcuts)
- [Command line](#command-line)
- [Sidebar](#sidebar)
- [Step progress](#step-progress)
- [Where projects are saved](#where-projects-are-saved)
- [Troubleshooting](#troubleshooting)
- [Limits](#limits)
- [Development](#development)
- [License](#license)

## Overview

With many spaces open, Herdr's sidebar is one long list. The terminal plugin adds:

- **Switch spaces by project, from anywhere**: press `prefix+a` to see every project with its spaces under it, move
  with `↑` and `↓`, and press `enter` to go there. See [Switch between spaces](#switch-between-spaces).
- **Go to the next agent that waits for you**: one key (`prefix+i`, if you bind it) jumps to it, in the sidebar's order.
- **Projects in the sidebar**: spaces are ordered by project and drawn as a tree under the project's name.
- **A status sign per project**: `●` working, `!` waiting for you, `✓` nothing working or waiting.
- **Everything in the same popup**: create, rename, color, reorder and delete projects, and move spaces between them.
- **A command line** for the same work, except switching spaces and reordering projects.
- **The steps of a Claude Code agent**, such as `3/7` done, beside its space, also in the desktop app. It needs a hook:
  see [Step progress](#step-progress).

The desktop app's mod also groups spaces into colored projects with a status sign, in the app's sidebar, where you work
with the mouse. There you can also give a space a colored label, such as "urgent". It keeps its own list of projects.
See [Desktop app](#desktop-app).

### Example

The pictures show a demo with four projects and nine spaces:

| Project | Spaces | In the sidebar |
| --- | --- | --- |
| `web-shop` (blue) | `storefront`, `checkout-api`, `admin-panel` | `●` an agent works in `storefront` |
| `mobile-app` (green) | `ios-app`, `android-app` | `!` the agent in `ios-app` waits for you |
| `data-platform` (purple) | `etl-jobs`, `dashboards` | `●` an agent works in `etl-jobs` |
| `company-site` (orange) | `landing-page` | `✓` nothing working or waiting |
| No project | `scratch` | `✓` no agent |

<img src="docs/images/sidebar.png" width="240" alt="The sidebar: spaces under their projects, with a status sign for each project">

A project is only a name with an optional color. It has no folder, and nothing is guessed from paths or git:
you put each space in a project yourself. A space is in one project or in none. The plugin never closes,
renames or creates a space, and deleting a project leaves its spaces open.

## Installation

There are two versions. Choose by the Herdr you use; if you use both, install both.

| You use | Install |
| --- | --- |
| Herdr in a terminal (`herdr`) | the plugin: the steps below |
| The Herdr desktop app (`herdr-app`) | the mod: see [Desktop app](#desktop-app) |

`herdr plugin install` changes only the terminal Herdr, also when you run it inside the desktop app.
Everything outside the section "Desktop app" is about the terminal version.

### Requirements

- Herdr 0.7.5 or later (tested on 0.7.5)
- Linux or macOS
- Go is optional. With Go 1.25 or later, Herdr builds the plugin (Go downloads Go 1.26.12 by itself for it, as
  `go.mod` asks for it). Without Go, or if the build fails, a ready-built program is downloaded from
  [GitHub Releases](https://github.com/mxrpr/herdr-space-projects/releases) and its checksum is checked.
  That needs a 64-bit Intel, AMD or ARM processor, `curl` or `wget`, and `sha256sum` or `shasum`. Most Linux
  systems and every Mac have these tools. On other processors you need Go.

### Steps

Only step 1 is required. Steps 2 and 3 are recommended: they give you the popup key and the project names in the
sidebar. The plugin cannot set them itself, as they are in your own Herdr config.

1. **Required.** Install the plugin from GitHub. Herdr downloads it and runs `build.sh`:

   ```sh
   herdr plugin install mxrpr/herdr-space-projects
   ```

   **With this command you don't need to do anything else to install the plugin**: no clone, no build, no link.
   You don't need Go: if it is missing, `build.sh` downloads the ready-built program from GitHub Releases and
   installs it only if its SHA-256 checksum matches. The checksum catches a broken download. It comes from the same
   release, so trusting the program means trusting this repository and its releases, as with any download.
   The plugin then works, and steps 2 to 5 only add the popup key and the project names.

   On Herdr 0.7.5 you see the warning `unknown event 'workspace.reordered'`. It is harmless: only Herdr 0.9 sends
   that event.

   **Only if you want to change the code**, build it from a clone instead. Linking does not build it, and Herdr runs the
   program from this folder, so keep it:

   ```sh
   git clone https://github.com/mxrpr/herdr-space-projects.git
   cd herdr-space-projects
   go build -trimpath -ldflags="-s -w" -o herdr-projects .
   herdr plugin link "$PWD"
   ```

2. **Recommended: a key for the popup.** Without it, open the popup with `herdr-projects open`.
   Open Herdr's config, `~/.config/herdr/config.toml` (or `$XDG_CONFIG_HOME/herdr/config.toml`), and bind a
   key to the popup:

   ```toml
   [[keys.command]]
   key = "prefix+a"
   type = "plugin_action"
   command = "mxrpr.projects.open"
   description = "projects"
   ```

   Optional: a second key that goes to the next agent that waits for you, in the sidebar's order. Press it again for
   the one after.

   ```toml
   [[keys.command]]
   key = "prefix+i"
   type = "plugin_action"
   command = "mxrpr.projects.next"
   description = "next waiting agent"
   ```

   If no agent waits, it shows "No agent is waiting for you." as a Herdr notification. Herdr's own notifications are
   off by default (`delivery` under `[ui.toast]`); without them, nothing shows then.

3. **Recommended: project names and signs in the sidebar.** In the same file, add the sidebar rows.
   If you already have a `[ui.sidebar.spaces]` section, change its `rows`: a second section with the same name is
   an error.

   ```toml
   [ui.sidebar.spaces]
   rows = [
     [
       { token = "$project", fg = "#c0caf5" },
       { token = "$project_red", fg = "#f7768e" },
       { token = "$project_orange", fg = "#ff9e64" },
       { token = "$project_yellow", fg = "#e0af68" },
       { token = "$project_green", fg = "#9ece6a" },
       { token = "$project_teal", fg = "#73daca" },
       { token = "$project_blue", fg = "#7aa2f7" },
       { token = "$project_purple", fg = "#bb9af7" },
       { token = "$project_gray", fg = "#a9b1d6" },
       { token = "$project_working", fg = "#e0af68", bold = true },
       { token = "$project_blocked", fg = "#f7768e", bold = true },
       { token = "$project_done", fg = "#9ece6a", bold = true },
     ],
     [{ token = "$project_tree", fg = "#d8dee9" }],
     [{ token = "$project_line", fg = "#d8dee9" }, "branch", "git_status", { token = "$project_steps", fg = "#a9b1d6" }],
   ]
   ```

   Without these rows the sidebar is ordered by project but shows no project names. With them, the plugin draws
   each space's name line itself (see [Sidebar](#sidebar)), so a space shows no name until the plugin has updated
   the sidebar once. If you have the rows of an earlier version (with `$project_item`, or with `state_icon` and
   `workspace` in the second row), replace all three.

4. **Only if you did step 2 or 3.** Load the config:

   ```sh
   herdr server reload-config
   ```

5. **Only if you did step 3.** Create your first project: press `prefix+a`, then `n`, type a name and press `enter`
   twice. This updates the sidebar at once. Herdr does not run the plugin right after the install, so until the first
   update your spaces can show no names. If you already have projects, any change to one of them does the same.

To use the [commands](#command-line) as `herdr-projects`, put the plugin's folder on your `PATH`. The popup and the
sidebar do not need this.

**Upgrading from 0.1.0:** the plugin's id changed from `local.projects` to `mxrpr.projects`, and Herdr sees it as a new
plugin. Copy your projects first, then replace the old one:

```sh
old="$(herdr plugin config-dir local.projects)"
new="$(herdr plugin config-dir mxrpr.projects)"
mkdir -p "$new" && cp -R "$old/." "$new"
herdr plugin uninstall local.projects    # "unlink" for a clone
herdr plugin install mxrpr/herdr-space-projects
```

In Herdr's config, change `local.projects.open` to `mxrpr.projects.open`, then run `herdr server reload-config`.

To remove the plugin, run `herdr plugin uninstall mxrpr.projects` (or `herdr plugin unlink mxrpr.projects` for a
clone), delete the key and the rows from the config, and run `herdr server reload-config`. Without the plugin the
rows show no space names, so do not keep them.

## Desktop app

The desktop app cannot run Herdr plugins, so it has its own version: a mod in JavaScript, in `app/mods/projects`.
It replaces the Spaces list in the sidebar with your projects.

### Install the mod

You need the Herdr desktop app (tested with herdr-app 0.1.21 on Linux), `curl` and `perl`. No Go and no build. Open the
app, then run this in a terminal:

```sh
curl -fsSL https://raw.githubusercontent.com/mxrpr/herdr-space-projects/main/app/install.sh | sh
```

The sidebar now says "Projects" instead of "Spaces". There is no restart.

The script copies the mod to `~/.config/herdr-app/mods/projects`. It then makes a copy of the app's `main` layout, named
`projects`, with the mod in place of the Spaces list, and the app switches to it. The copy is needed because the app
overwrites its own layouts when it starts. Your other layouts and your list of projects are not changed. If something
doesn't fit, the script stops and says why.

A mod runs with all your rights, as any program you start. To read the code first, clone this repository and run
`sh app/install.sh` in it: that installs the version in the clone.

- **Update**: run the same command again. It updates the mod and leaves your layouts alone. The app may be closed.
- **You already have a layout of your own**: to keep using it, put the mod in it yourself, before or after the install.
  In its file in `~/.config/herdr-app/layouts`, change the block `"mod": "sheet-side", "props": { "part": "spaces" }` to
  `"mod": "projects"`. If a layout already has the mod, the script makes no new one.
- **It still says "Spaces"**: press `ctrl+shift+l` until the `projects` layout shows. If that doesn't help, run
  `herdr-app status`, which lists errors (if it is not found, use `~/.local/bin/herdr-app`).
- **It stops working after an app update**: run `herdr-app status` to see the error, then update the mod. If that doesn't
  help, go back to the `main` layout as below.
- **Go back to an older version**: in a clone, check out the older commit and run `sh app/install.sh`.
- **Get the app's newest layout**: the app never updates your copy, so changes that a new app version makes to `main`
  don't show in it. To get them, switch to `main` with `ctrl+shift+l`, delete `~/.config/herdr-app/layouts/projects.json`
  and run the command again. This drops the changes you made to that copy.
- **Remove**: press `ctrl+shift+l` until the `main` layout shows, then delete `~/.config/herdr-app/layouts/projects.json`
  and `~/.config/herdr-app/mods/projects`. Your project list and labels stay in `~/.config/herdr-app/shared.json`, under
  `projects.list` and `projects.labels`, so they are back if you install the mod again.

### Use the mod

![Animation: in the desktop app, the project web-shop is created, two spaces are dragged onto it, it turns blue and is deleted; its spaces stay open](docs/images/app-demo.gif)

To start, click the folder button next to "Projects", type a name and press `enter`. Then drag your spaces onto the
project.

| Drag a space onto a project | Right-click a space to move it | Right-click a project to change it |
| --- | --- | --- |
| ![The space scratch is dragged onto the project data-platform](docs/images/app-drag.png) | ![Menu that moves checkout-api to another project](docs/images/app-move.png) | ![Menu with the colors for web-shop](docs/images/app-color.png) |

To mark a space, right-click it and pick "Label…". Type a text, pick a color and press `enter`. The × in a label removes it.

| Set a label and its color | Labels in the sidebar |
| --- | --- |
| ![Dialog with the label urgent and the color red](docs/images/app-label.png) | ![Sidebar with the labels urgent, review, beta and on hold after the names of four spaces](docs/images/app-labels.png) |

| To | Do |
| --- | --- |
| Create a project | Click the folder button next to "Projects" |
| Go to a space | Click it |
| Put a space in a project | Drag it onto the project or one of its spaces, or right-click it and pick the project |
| Take a space out | Right-click it and pick "No project", or drag it onto "No project" (shown only when a space has no project) |
| Reorder spaces | Drag them; the line shows where the space lands (only among spaces of one machine) |
| Fold a project | Click its name |
| Rename, color, reorder or delete a project | Right-click its name |
| Give a space a label, such as "urgent" | Right-click it and pick "Label…"; up to 20 characters. Pick a color by mouse or with the up and down keys; the first one is gray in the sidebar |
| Remove a label | Click its ×, or save an empty label |
| See how far an agent is | `3/7` after a space's name: its Claude Code agent has done 3 of 7 steps. It needs a hook, see [Step progress](#step-progress) |
| Rename or close a space, or use worktrees | Right-click it and pick "Space options…" |

The signs, the color names and the rules for project names are the same as in the terminal version; the app's theme sets
the exact colors. The menus also take the arrow keys, `enter` and `esc`.

If you make the sidebar narrow, it shows one letter per space, in the color of its project; point at it to see the names,
the label and the steps.
There you can select a space or right-click it, but not drag or fold, and no signs show.

### What is different

- The project list is separate: projects made in one version don't show in the other. The app saves its list under
  `projects.list` in `~/.config/herdr-app/shared.json`.
- There is no popup and no command line.
- Labels exist only in the app. It saves them under `projects.labels` in `~/.config/herdr-app/shared.json`, apart from the
  project list, so a label stays when its space changes project or the project is deleted.
- The app's own keys, such as `alt-1` to `alt-9` for a space, follow the app's order, which can differ from the sidebar.
  The mod matches the two only when you change something in it, and the app always keeps the spaces of one machine
  together. So with spaces on several machines, or after a change made outside the mod, a key can go to another space
  than you expect.
- Projects can be folded in the sidebar, and a project without spaces also shows there.
- Compared with the app's own Spaces list: git worktrees are not nested under their space, and a color set on a space
  (also with "Space options…") is not shown. Repository names and commits ahead or behind are not shown either. Machines
  have no headings, so you don't see their state or get help to log in or reconnect; a space on another machine has the
  machine's name on the right.

## How to use

![Animation: in the popup, the project web-shop is created, gets two spaces, changes from blue to purple and is deleted; the sidebar follows each step](docs/images/demo.gif)

1. Press `prefix+a` to open the popup.
2. Press `n`, type a name, press `enter`, pick a color and press `enter` again.
3. Select a space, press `m`, pick the project and press `enter`.
4. The project's name now shows in the sidebar, with its spaces in a tree under it.

| Move a space (`m`) | Pick a color (`c`) |
| --- | --- |
| ![Menu that moves checkout-api to another project](docs/images/move.png) | ![Menu with the colors for web-shop](docs/images/color.png) |

### Switch between spaces

1. Press `prefix+a`. The popup lists every project with its spaces under it.
2. Move to a space with `↑` and `↓` (or `k` and `j`).
3. Press `enter` to go there; the popup closes. `esc` closes it without switching.

Herdr also has its own keys for this: `prefix+w` opens its space picker and `prefix+g` its "go to" search. To jump
by number, set `switch_workspace = "prefix+shift+1..9"` under `[keys]` in Herdr's config. The numbers follow the
sidebar, so a space's number can change when you move it or reorder the projects.

### More actions

| To... | Do this in the popup |
| --- | --- |
| go to a space | select it and press `enter` |
| take a space out of its project | `m`, then pick "No project" |
| change the order of the projects | `K` or `J` on a project; the sidebar follows |
| rename a project | `r` on it, change the name and press `enter` |
| change a color | `c` on a project |
| hide the spaces of a project | `enter` on the project (only in this popup, until it closes) |
| delete a project | `d` on it, then `y`; its spaces go to "No project" |

The popup refreshes about every 2 seconds. On the right, each project shows how many of its spaces are blocked
or working, or else the most urgent of done, idle, unknown and no agent.

## Keyboard shortcuts

`prefix+a` opens the popup from anywhere in Herdr. It is the key you set during installation; `prefix` is
Herdr's own prefix key. `prefix+i`, if you set it too, goes to the next agent that waits for you.

### In the popup

| Key | Works on | Action |
| --- | --- | --- |
| `↑` / `k` | any line | move the cursor up |
| `↓` / `j` | any line | move the cursor down |
| `enter` | space | jump to the space and close the popup |
| `enter` | project | fold or unfold it |
| `n` | any line | create a project |
| `r` | project | rename it |
| `m` | space | move it to another project |
| `c` | project | change its color |
| `shift+↑` / `K` | project | move it one place up |
| `shift+↓` / `J` | project | move it one place down |
| `d` | project | delete it, after a y/n question |
| `q` / `esc` | any line | close the popup |
| `ctrl+c` | everywhere | close the popup |

"No project" can only be folded: it always stays last and has no color or name of its own. A key pressed on the wrong line shows
a hint that says what to select.

### In a menu or question

| Where | Key | Action |
| --- | --- | --- |
| Color or project menu | `↑`/`k`, `↓`/`j` | choose |
| | `enter` | save |
| | `esc` | cancel |
| Name of a new project | `enter` | continue to the color |
| | `esc` | cancel |
| New name of a project | `enter` | save |
| | `esc` | cancel |
| Delete question | `y` | delete |
| | any other key | cancel |

## Command line

```sh
herdr-projects create <name> [color]       # save a new, empty project
herdr-projects color <name> <color>        # change its color; "default" removes it
herdr-projects rename <name> <new-name>    # give a project a new name; its color, place and spaces stay
herdr-projects list                        # projects, their spaces with ids, agent status
herdr-projects move <space-id> [project]   # put a space in a project; without one, take it out
herdr-projects delete <name>               # remove a project; its spaces stay open
herdr-projects next                        # go to the next agent that waits for you
herdr-projects sync                        # update the sidebar now (also runs automatically)
herdr-projects open                        # open the popup
herdr-projects popup                       # the popup itself; Herdr runs this
```

For example:

```sh
herdr-projects create web-shop blue
herdr-projects list              # shows the space ids, such as w2
herdr-projects move w2 web-shop
```

- **Names** must be unique and not empty, with at most 80 characters, no control characters and no space at
  either end. A new name also may not have bidi controls or line separators. `create`, `rename` and the popup drop spaces
  around a new name; other names are taken exactly as typed.
- **Colors**: `default`, `red`, `orange`, `yellow`, `green`, `teal`, `blue`, `purple`, `gray`.
- **Exit codes**: 2 for bad arguments, 1 for any other error. If a change is saved but the sidebar update
  fails, the command prints a warning and exits with 0.
- **Environment**: Herdr sets `HERDR_PLUGIN_CONFIG_DIR` when it runs the plugin; without it, the plugin asks
  `herdr` for the folder. `HERDR_SESSION` or `HERDR_SOCKET_PATH` pick the session, and `HERDR_BIN_PATH` the
  `herdr` program.

## Sidebar

The spaces of each project come first, in project order, then the spaces in no project. Inside a group the
spaces keep their order. The first space of each group carries the project's name and, after it, one status sign
from all agents in the group:

| Sign | Token | Meaning |
| --- | --- | --- |
| `●` yellow | `project_working` | an agent is working |
| `!` red | `project_blocked` | none is working, and an agent waits for you |
| `✓` green | `project_done` | nothing is working or blocked: finished, stopped or no agent |

Working beats blocked here, but in the popup blocked comes first.

The plugin draws each space's name line itself, in one token (`project_tree`), because Herdr puts a ` · ` between
two tokens. The line is a tree sign (`├`, or `└` on the last space of a group), a sign for the space's agents, and
the space's name:

| Sign | Meaning |
| --- | --- |
| `●` | an agent in this space is working |
| `!` | an agent in this space waits for you (this wins if another one works) |
| `─` | no agent works or waits here |

For example `├● storefront`, then `├! checkout-api`, then `└─ admin-panel`. This sign replaces Herdr's own state
icon for the space, and Herdr shows the active space only by its background color, not in bold. A name line
longer than 80 characters is cut. When you rename a space, the sidebar follows at once. Herdr can also change a name by
itself (a space without a name of its own is named after the folder of its first pane), and tells no plugin;
then the sidebar follows at its next update.

A `│` before the branch (token `project_line`) continues the tree. A space without a branch still shows the `│`;
on the last space of a group that line is empty.

Herdr takes a token's color from your config, not from its value, so each project color has its own token. To
change how a color looks in the sidebar, change its `fg` in the rows; the popup keeps its own colors.

| Color | Token | Color | Token |
| --- | --- | --- | --- |
| default | `project` | teal | `project_teal` |
| red | `project_red` | blue | `project_blue` |
| orange | `project_orange` | purple | `project_purple` |
| yellow | `project_yellow` | gray | `project_gray` |
| green | `project_green` | | |

The sidebar updates when Herdr starts, when spaces, panes or agents change, and after each change you make to a
project. If the update fails after your change, the change is still saved and you see a warning. With no projects
saved, the plugin leaves the order alone and clears its project names, signs and lines, but keeps each space's
plain name, without tree signs.

## Step progress

Beside a space, `3/7` says that its Claude Code agent has done 3 of the 7 steps of its own plan. The desktop app shows it
after the space's name, terminal Herdr after the branch.

<img src="docs/images/app-steps.png" width="268" alt="The desktop app's sidebar: storefront 3/7, checkout-api 1/4 with the label urgent, ios-app 5/6">

- Only for Claude Code, and only when the agent makes a step list. Short tasks have none.
- It goes away when all steps are done (the `✓` says that), when the session ends, and when no agent is left in the
  space.
- A subagent's list is not counted.
- It needs `python3`.

A Claude Code hook, `hooks/claude-steps.py`, reports the steps. To set it up:

1. Download the hook:

   ```sh
   mkdir -p ~/.claude/hooks
   curl -fsSL -o ~/.claude/hooks/claude-steps.py https://raw.githubusercontent.com/mxrpr/herdr-space-projects/main/hooks/claude-steps.py
   ```

2. Merge this into `hooks` in `~/.claude/settings.json`, next to the hooks you already have:

   ```json
   {
     "hooks": {
       "PostToolUse": [{
         "matcher": "TodoWrite|TaskCreate|TaskUpdate",
         "hooks": [{ "type": "command", "command": "python3 ~/.claude/hooks/claude-steps.py", "timeout": 10 }]
       }],
       "SessionStart": [{
         "matcher": "startup|resume|clear",
         "hooks": [{ "type": "command", "command": "python3 ~/.claude/hooks/claude-steps.py", "timeout": 10 }]
       }],
       "SessionEnd": [{
         "hooks": [{ "type": "command", "command": "python3 ~/.claude/hooks/claude-steps.py", "timeout": 10 }]
       }]
     }
   }
   ```

   `SessionStart` leaves out `compact` on purpose: the hook would not find a `TodoWrite` list then, and would clear it.
   Sessions that are already open need a restart.

3. **Only for terminal Herdr:** add `{ token = "$project_steps", fg = "#a9b1d6" }` at the end of the third row in your
   `config.toml`, after `"git_status"` (as in [Installation](#steps)), and run `herdr server reload-config`.

Limits:

- With several agents in one space, the app adds up their steps; terminal Herdr shows the one that reported last.
- Herdr loses the steps when it restarts. They show again at the agent's next step.
- A tool of a Claude Code mod that answers its calls itself runs no hooks. Such a mod can run the script itself, with
  `{"tool_input": {"steps": [{"status": "completed"}, ...]}}` on stdin.

To remove it, delete the three entries from `~/.claude/settings.json`, then `~/.claude/hooks/claude-steps.py`.

## Where projects are saved

In `projects.json`, in the folder that `herdr plugin config-dir mxrpr.projects` prints:

```json
[{"name": "web-shop", "color": "blue", "workspaces": ["w2", "w5"]}, {"name": "mobile-app"}]
```

Each Herdr session has its own list, as every session numbers its spaces from `w1`:

| Session | Folder |
| --- | --- |
| default | the config folder itself |
| named (`HERDR_SESSION`) | `sessions/<name>/` in it |
| any other `HERDR_SOCKET_PATH` | a folder under `sockets/` in it |

If `projects.json` is a symlink, the plugin writes to the file it points to, and the link stays.

A named session that you delete and start again finds its old list, but its new spaces start again at `w1`, so
they can land in the old projects. Then delete that session's `projects.json`.

When a space closes, its id is removed from the list, as Herdr may use the id again. Before
that, the plugin copies the list to `projects.json.bak` in the same folder. The next time ids are removed, that
copy is replaced, so restore it soon if spaces are gone from their projects:

```sh
cd "$(herdr plugin config-dir mxrpr.projects)"    # another session: its folder, see the table
cp projects.json projects.json.broken             # keep the current list too
cp projects.json.bak projects.json
herdr-projects sync
```

There is no copy of your own changes, so copy the file yourself before you edit it by hand.

## Troubleshooting

Updates started by Herdr run in the background, so their errors show only in the plugin log:

```sh
herdr plugin log list --plugin mxrpr.projects --limit 10
```

| Problem | What to do |
| --- | --- |
| The install fails at the build | Without Go, the download needs the network and GitHub. Check the network and try again, or install Go 1.25 or later. A checksum error means the download was broken: install again. |
| `prefix+a` does nothing | Check the key binding, run `herdr server reload-config`, and check that `herdr plugin list` shows `mxrpr.projects` as enabled. |
| Herdr warns `unknown event 'workspace.reordered'` | Nothing: it is expected on Herdr 0.7.5 and harmless. |
| `herdr-projects: command not found` | Put the plugin's folder on your `PATH`, or use the full path. |
| No project names in the sidebar | Add the rows from [Installation](#steps) and reload the config. |
| One project has no name in the sidebar | It has no spaces, or the token of its color is missing in the rows. |
| The sidebar is out of date | Run `herdr-projects sync` in a Herdr pane; it prints the error, if any. |
| The list is empty or a different one | Each session has its own list. Outside Herdr, `HERDR_SESSION` picks the session. |
| Spaces are not indented, or have no tree lines | Use the three rows from [Installation](#steps) and reload the config. |
| Two dots before each space name, or each name twice | You have the rows of an earlier version: use the three rows from [Installation](#steps) and reload the config. |
| A space has no name | Run `herdr-projects sync` and fix the error it prints, if any (such as a broken `projects.json`). A new space gets its name at the plugin's next update; if the plugin is removed, delete the rows. |
| No steps beside a space | The agent has no step list yet, or its session started before the setup: restart it. Check that `python3` runs. In terminal Herdr, add `$project_steps` to the rows. |
| Spaces are gone from their projects | Restore `projects.json.bak`, see [Where projects are saved](#where-projects-are-saved). |
| "not a valid project list" or "fix or remove it" | Fix or remove `projects.json` (the message names the problem, such as a name used twice). The plugin never overwrites a file it cannot read. |

## Limits

- The sidebar cannot fold a project or show an empty one. The popup does both.
- A space you drag out of its group in the sidebar goes back at the next update.
- Projects can be reordered only in the popup.
- Only the colors above, and no nested projects.
- The sidebar draws the spaces of a git worktree group together, under their main checkout. Keep such a group in
  one project, or the project names can look misplaced. Inside such a group the tree lines do not line up, as
  Herdr indents its spaces further, and a space shows its name, not its branch as Herdr would.

## Development

`./check.sh` runs the format check, `go vet` and the tests. The tests never touch a real Herdr. The tests of the desktop
app's mod need node; without it they are skipped, except in CI, where the check fails.

Herdr may be running the program while you update it, so install a change in one step. The old program stays as
`herdr-projects.prev`:

```sh
./check.sh && go build -trimpath -ldflags="-s -w" -o herdr-projects.new . && cp -p herdr-projects herdr-projects.prev && mv herdr-projects.new herdr-projects
```

To go back:

```sh
cp -p herdr-projects.prev herdr-projects.new && mv herdr-projects.new herdr-projects
```

After a change to `herdr-plugin.toml`, run `herdr plugin link "$PWD"` again. `plan.md` is the spec, and
`CLAUDE.md` explains how the code works.

### Release

An install without Go downloads the program of the version in `herdr-plugin.toml` on `main`. So `main` must never
have a version without its release. A change only in `app/` needs no new version or tag, as users install the mod from
`main`. For any other release, push the tag first and `main` last:

1. Raise `version` in `herdr-plugin.toml` and commit.
2. Tag the commit and push only the tag, such as `git tag v0.2.0 && git push origin v0.2.0`. The tag push carries
   the commit and starts `.github/workflows/release.yml` on it.
3. Wait until the workflow has finished and the release is on GitHub, then push `main`.

The workflow stops if the tag is not `v` and the manifest version, runs `./check.sh`, builds the programs for Linux
and macOS on amd64 and arm64, and publishes them with `checksums.txt`. If it fails, fix the problem and do not push
`main` until a release of the new version exists.

## License

Apache License 2.0, see [LICENSE](LICENSE).
