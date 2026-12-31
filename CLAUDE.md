# CLAUDE.md

A Herdr plugin in Go: it groups spaces (Herdr workspaces) into named projects in the sidebar and shows
which projects have working agents. `plan.md` is the spec, `README.md` the user guide. A change in
behaviour updates both.

## Commands

```sh
./check.sh                                           # before reporting done and before installing: gofmt, vet, tests (also the app mod's, with node, and the hook's, with python3)
go test -run TestStatusSign ./...                    # one test
go build -o /dev/null .                              # compile check only
```

**`herdr-projects` in this folder is the live binary**: a linked Herdr runs it on every event. Build over it
only to install a tested change, and swap it in one step, as it may be running:

```sh
./check.sh && go build -trimpath -ldflags="-s -w" -o herdr-projects.new . && cp -p herdr-projects herdr-projects.prev && mv herdr-projects.new herdr-projects
herdr plugin link "$PWD"    # only after herdr-plugin.toml changed; doesn't build or run the startup sync
env -u XDG_CONFIG_HOME -u HERDR_SOCKET_PATH -u HERDR_SESSION -u HERDR_BIN_PATH \
  HERDR_PLUGIN_CONFIG_DIR="$HOME/.config/herdr/plugins/config/mxrpr.projects" ./herdr-projects sync
```

Build with the same flags as `build.sh`, which the `[[build]]` in `herdr-plugin.toml` runs. Without Go, or if
`go build` fails, it downloads `herdr-projects_<os>_<arch>` of the manifest's version from GitHub Releases and
checks it against `checksums.txt`. `.github/workflows/release.yml` makes those files when a tag `v<version>` is
pushed. Push the tag first and `main` only after the release exists (README.md, "Release"). Do not run
`build.sh` in this folder: its `go build` writes over the live binary in place. Once there is a commit,
`go version -m herdr-projects | grep vcs` tells which commit the live binary was built from.

Keep the `env -u` part: with a test Herdr's variables still set, the sync would compare the live list with
the test Herdr's spaces and drop every live id. To go back, swap in `herdr-projects.prev` the same way.

Try changes in a separate Herdr first: its own `XDG_CONFIG_HOME` and `XDG_STATE_HOME`, in tmux, with no
`HERDR_*` variables inherited from the live one. Build and link a **copy** of this folder there: linking this
folder would run the live binary.

## Words

| Word | Meaning |
|---|---|
| space | A Herdr workspace. Herdr's API says `workspace`, the user sees "space". Its id looks like `w1M`. |
| project | A saved name with an optional color and the ids of its spaces |
| group | A project with its open spaces, as shown now. `Project == nil` is "No project", always last |
| heading | The first space of a group. It carries the project's name and sign as metadata tokens |
| token | A key and value a plugin sets on a space. The user's config decides if and how it is shown |

## How it works

The program is no daemon. Herdr starts it for one command and it exits, except `popup`, which runs while
it is open. All state is in `projects.json` and in Herdr itself.

```
Herdr event or startup --> sync -----------------------------+
CLI command -----+                                           v
popup key -------+--> projects.go action --> updateProjects --> syncSidebar --> Herdr
                                             (projects.json)    (order, tokens)
Claude Code hook --> hooks/claude-steps.py --> Herdr (project_steps) and the app (terminal label projects.steps)
```

`herdr-plugin.toml` is the contract with Herdr: the popup pane, the `open` and `next` actions (which the user binds to
keys), and the startup and events that run `sync`. `open` only asks Herdr to open the popup pane.

### Files

- **`main.go`**: `run` checks the arguments, calls one function per command and prints the message it returns.
  Bad usage exits with 2, any other error with 1. `printGroups` is `list`. `clean` drops control characters,
  bidi controls and line separators; `oneLine` is `clean` for messages and errors, with lines joined by "; ".
- **`store.go`**: `Project`, `palette` and everything that touches `projects.json`.
- **`herdr.go`**: `runHerdr`/`herdrResult` (CLI, JSON), `callSocket` (socket), `fetchSnapshot` (spaces and
  agents, both asked at once).
- **`projects.go`**: `Workspace`, `Group`, `groupWorkspaces`, `summary`, `loadGroups`, and the actions:
  `createProject`, `colorProject`, `renameProjectAndSync`, `shiftProjectAndSync`, `deleteProject`, `moveSpace`,
  and `focusNextWaiting` (the `next` command), which focuses the agent `nextWaiting` picks. An action returns a
  message for the user.
- **`sync.go`**: `syncSidebar`, `syncCommand` (the `sync` command), `syncLocked` (their shared work), `reorder`, `setHeadings`, `treeSigns`, `statusSign`, `withSync`.
- **`popup.go`**: the Bubble Tea model.

### Store

```json
[{"name": "app", "color": "blue", "workspaces": ["w2", "w5"]}, {"name": "web"}]
```

The array order is the order in the sidebar and popup. A color is left out for the default. An unknown color
loads as the default, but a broken file or a bad name (also one with a space at either end, or used twice) is an
error, so we never overwrite what we couldn't read. A new name is also refused with bidi controls or line
separators (`checkNewName`); a saved one with them still loads.

- `updateProjects(dir, change)` locks, loads, runs `change`, and saves with a temp file and a rename (`replaceFile`). If
  `change` returns an error, nothing is saved. `addProject`, `setColor`, `renameProject`, `shiftProject`, `removeProject`,
  `moveWorkspace`, `dropClosed` and `dropWorkspaces` each return such a `change`; `findProject` finds a project by name.
- If `projects.json` is a symlink, the save replaces the file it points to and the link stays; a dangling link is
  an error. Locks and `projects.json.bak` stay in the store folder.
- `lockFile` gives up after twice `herdrTimeout`, so a stuck process can't block the others forever. It creates
  missing folders with mode 0700.
- `configDir` finds the folder: `HERDR_PLUGIN_CONFIG_DIR`, else it asks Herdr. `sessionStore` then picks a
  subfolder by socket (default: the folder itself; `sessions/<name>`; `sockets/<hash>`). Every Herdr
  server counts its spaces from w1, so one shared list would mix them up. A named session that is deleted and
  made again finds its old list, whose ids now mean new spaces; the remedy is to delete that `projects.json`.

### Sync

`syncSidebar`, in this order:

1. Take `sync.lock`, so overlapping syncs run one after the other and the last one sees the newest state.
   The `sync` command, which the events run, first tries `sync.wait` and stops if another sync already waits there.
   It releases `sync.wait` before it reads any state, or updates would be lost.
2. Load the projects, then the spaces and agents (both lists asked at once). Stop if Herdr lists no spaces: it may still be starting.
   A reply without the lists, or a space without an id, is an error and changes nothing.
3. Remove saved ids whose space is closed, as Herdr may reuse them. `dropClosed` first copies the file to
   `projects.json.bak`; if that fails, nothing is removed.
4. `groupWorkspaces`: project order from the store, order inside a group from Herdr.
5. `reorder`: keep the longest run of spaces already in the right relative order and send one `workspace.move`
   for each other space, to right after the one before it. It stops at the first failure.
6. `setHeadings`: for each space, compare the tokens it has with the ones it should have, and send at most
   one `report-metadata` with the difference. It goes on after a failure, but stops after a timeout. Tokens not in `pluginTokens` belong to others.

A heading has one color token (value: the name) and one sign token. Every space of a group has `project_tree`,
its whole name line (`├`, `└` on the last, then `●`/`!`/`─` from `Workspace.Status`, a space and the label), and
`project_line` (`│`, a U+2800 on the last) before its branch (`treeSigns`). The name line is one token because
Herdr puts ` · ` between tokens; the user's row 2 holds only it. Herdr indents all lines of a space but the first;
only the heading has a line (the name) above its own name, so on every other space the tree starts with two
U+2800, which Herdr does not trim as it does spaces. `tokenValue` makes the value as Herdr stores it (trim, drop
control characters, 80 characters, trim), or every sync would send a long label again. With no projects saved,
nothing moves and all our tokens are cleared but `project_tree`, which holds the plain label (none for an empty
label: Herdr clears a token set to "").

`project_steps` (`stepsToken`) is the hook's: sync only clears it on a space without an agent, with or without projects,
as nobody else would once the pane closes or the agent crashes.

### Step progress hook

`hooks/claude-steps.py` is a Claude Code hook, not a Herdr one: Python 3, stdlib only, no link with the Go program but the
token name and `mxrpr.projects`. It counts the steps (TodoWrite's `todos`, a tool's `steps`, else
`tasks/<session_id>/*.json` of the Claude config folder) and sends `done/total`, or a clear, to `hc label` and
`herdr workspace report-metadata`. It ignores subagents, holds a `flock` on its own file around reading and sending (hooks
of parallel calls run at once), writes nothing to stdout (Claude reads it on `SessionStart`) and exits 1, never 2 (block),
on a failure. `hooks/claude-steps.test.py` runs it with fake `hc` and `herdr` and an environment built from scratch.

This repository is also a Claude Code marketplace with one plugin, `herdr-steps`: `.claude-plugin/` and `hooks/hooks.json`, which
runs the hook. `SessionStart` leaves out `compact` there: the hook would not find a `TodoWrite` list then, and would clear it.
The plugin has no `version`, so each commit on `main` is a new one. Check with `claude plugin validate .`.

There are two status rules, on purpose:

| Where | Function | Order |
|---|---|---|
| Sidebar sign | `statusSign` | working, blocked, else done (also with no agent) |
| Popup, `list` | `statusRank`, `summary` | blocked, working, done, idle, unknown, no agent |

`statusSign` reads the agents themselves, as `Workspace.Status` keeps only the most urgent one of a space.

### Popup

The usual Bubble Tea loop: `Update` changes the model, `View` draws it, and anything slow runs in a `tea.Cmd`
that answers with a message. Never call Herdr or the store directly from `Update` or `View`.

- **Modes**: `browsing`; `askName` (then `pickNewColor`, or the rename when `subject` is set); `pickTarget`;
  `pickColor`; `confirmDelete`. `handleKey` sends the key to the handler of the mode. The three pick modes share
  `startPick`, `handlePick` and `menuLines`; `subject` is the space or project it is about.
- **Rows**: `rows()` builds the visible lines from `groups` and `folded`. `row.ws == -1` is a project line.
  The cursor is an index, so `selectKey(selectedKey())` puts it back on the same item after a refresh.
  Folds and the cursor go by `groupKey`, which holds the name: `rename` and `endRename` carry them over a rename.
- **Actions**: every action runs through `act`, which counts it in `pending`. Bubble Tea doesn't wait for running
  commands, so `quit` waits until `pending` is 0 (`quitting`). A failed action keeps the popup open with the
  error; a second `ctrl+c` closes it at once.
- **Refresh**: every 2 seconds and after each action, one load at a time (`loading`). If an action ends
  during a load, that load may hold old data: `stale` drops it and starts another. After a failed load the
  old data stays, with the error in the footer.
- **Text**: `notice` is the result of the last action, cleared on the next key. A key on the wrong line
  sets a notice that says what to select. A refused project name
  is shown in `nameErr`, above the name field. Notices and errors wrap (`wrap`), and `listHeight` leaves room for
  them; if they don't fit, their end stays, as the cause comes last. `fit` cuts lines; the default footer must fit in 77 columns.

## Desktop app mod

`app/mods/projects` is a second version for the Herdr desktop app (`herdr-app`), which loads JavaScript mods and no
plugins. It shares no code or data with the Go program; a change to names, colors or the sidebar sign goes in both.
The app's API is in `~/.config/herdr-app/AGENTS.md` and `herdr.d.ts`.

- **`model.js`**: all logic, with no app imports, so `app/model.test.mjs` can test it with node. Tests stay outside
  `mods/`, as users get that folder.
- **`menus.js`**: `commit` (the only way to change the list), the menus, and the dialogs for a new project and a label,
  which share `Prompt`. `saveLabel` writes `projects.labels`, the only other value the mod changes; the dialog and the
  chip's × use it. These run in overlay
  copies of the mod, so they read the stored value again when they act.
- **`model.js`** also has `stepsOf`, which sums the `projects.steps` labels of the terminals of a space's agents.
- **`main.js`**: the sidebar. `app/view.test.mjs` tests it and the menus with stubs of the app's modules, which can't find a
  wrong app call, layout or focus.
- **`app/install.sh`**: installs or updates the mod, from the clone it is in or from GitHub's `main` when run through a pipe.
  It checks everything before it changes anything, and never touches a layout that exists. `app/install.test.mjs` runs it
  with a fake app.

`herdr-app check app/mods/projects` loads the mod once and reports errors. It writes `gpui-kit.d.ts` and `jsconfig.json`
there: delete them, or users would copy them. It doesn't test layout or clicks. For that, open a separate app, never
the live one: set `HERDR_APP_HOME`, `HC_SESSION`, `XDG_RUNTIME_DIR` (a short path), `XDG_STATE_HOME` and
`XDG_CONFIG_HOME` to new places, give `WAYLAND_DISPLAY` as a full path, and unset `HC_TERMINAL_ID`, `HC_TERMINAL_SOCKET` and
`HC_SCOPE`. Then `herdr-app shot` takes a picture of that window. Try there: select a space; drag one within a project, to
another project and to "No project"; fold and unfold, also with a list that scrolls; every item of both menus, by mouse
and by keys; a new project from the button and from a space's menu; a rename of a folded project; a label set, changed and removed, also with its ×, and a
drag dropped on a ×; a label's color by mouse and by up and down in its dialog; a long one in a narrow sidebar; the narrow sidebar.

The mod uses parts of the app's own mods, which an app update can change without an error in `herdr-app check`: the icons of
`workspace-chrome`, and the menu `sheet-side` opens for `{ menu: "space" }` ("Space options…").

## How to add something

- **An action**: a `change` function in `store.go`; a wrapper in `projects.go` that runs it with
  `updateProjects` and returns `withSync(dir, msg)`; a key in `handleKey` that runs the wrapper through `act`; if wanted, a command in `run` and `usage`. Add it to the footer and both docs.
- **A color**: a line in `palette`, the token in the config example in `README.md`, the color tables and the color
  list under "Command line" in `README.md`, the color table in `plan.md`, the token counts ("nine" in `plan.md`,
  "12 are used" and "ours are 15" below), the list in `TestStoreColors` and `TestMainExitCodes`, and the user's own `config.toml`.
  The usage text reads `palette` itself. `TestPaletteTokens` checks herdr's limit of 16. For the desktop mod: `PALETTE` and
  `THEME` in `app/mods/projects/model.js` (project and label colors both use them), its color test, and the `PALETTE`
  copy in `app/view.test.mjs`.
- **A sign**: a line in `statusSigns`, before the last one, which is the fallback; `treeSigns` then uses it as a
  connector too. Same docs and config. For the desktop mod: `SIGNS`, `projectStatus` and `spaceStatus` in `model.js`.
- **An event**: an `[[events]]` entry in `herdr-plugin.toml`, then link again. Herdr accepts only some event
  names, and `workspace.metadata_updated` is not one of them.

## Rules

- A project is only a name with an optional color. No folders, no guessing from paths or git.
- Never close, rename or create a space. Only `enter` in the popup and the `next` command focus one.
- Change `projects.json` only through `updateProjects`. It works on the file as it is under the lock.
- Lock order: `sync.wait`, `sync.lock`, then `projects.lock`. Release `projects.lock` before syncing.
- In a sync, read the projects before Herdr's spaces, and drop no saved id when Herdr lists no spaces.
- A sync sends only calls that change something. Its own moves fire `workspace.moved`, which starts another
  sync, so a needless move loops forever.
- A failed sync after a saved change is a warning, not an error.
- Pass labels and names from Herdr or the user through `clean` before printing them, and messages and errors
  through `oneLine`.

## Herdr 0.7.5 facts

Tested on 0.7.5. The `workspace.reordered` hook is for Herdr 0.9, which sends it; 0.7.5 only warns about an
unknown event when the plugin is linked.

- The CLI rejects `--opt=value`: pass two arguments. Positional ids go before options.
- Moving a space exists only on the socket: `workspace.move` with `workspace_id` and `insert_index`.
- A token's color comes from the user's `config.toml`, never from its value. So each color and each sign
  is its own token; a new one needs a line in the user's config too (see README.md). Max 16 tokens
  per row, and colors and signs share one row: 12 are used. One `report-metadata` call takes at most 16
  tokens; ours are 15, of which sync only clears `project_steps`. `TestPaletteTokens` checks the limit.
- Tokens are lost when Herdr restarts; the startup sync restores them.
- A space whose last shell exits sends `pane.exited` but no `workspace.closed`.
- `workspace.renamed` comes from a rename (Herdr's own UI, CLI or socket), not from `report-metadata`, whose
  `workspace.metadata_updated` reaches no plugin, so the hook cannot loop. An automatic name (from the first pane's
  folder) changes with no event at all.

## Tests

Tests never touch a real Herdr. Every guard needs a test that fails without it.

- `fakeHerdr` (`herdr_test.go`): a script used as `HERDR_BIN_PATH`. It logs its calls and rejects `--opt=value`.
  `writeHerdrState` sets the spaces and agents it lists, `metadataCalls` returns the token calls.
- `wrapHerdr` runs shell code before the fake answers (slow, odd or failing replies); `setTimeout` shortens the timeouts.
- `startSocket`: a fake socket; `moves()` returns the `workspace.move` calls.
- `syncSetup` (`sync_test.go`): both of these with a saved store. `space`, `sp` build spaces, `md`, `meta` the
  expected token calls.
- `buildSetup`, `runBuild` (`build_test.go`): run a copy of `build.sh` in a temp folder, with only real tools and
  fakes of `go`, `uname` and `curl` on `PATH`. No network, no real build.
- `testModel`, `press` (`popup_test.go`): a filled popup model and key presses, without a terminal.
- `screen`: collects the output of the real popup program (`TestPopupQuitWaitsForSave`).
- `TestMainExitCodes` runs the test binary again with `HERDR_PROJECTS_TEST_MAIN` set: `TestMain` then runs `main`
  with those arguments, before it sets its own safe environment.

The tests can't show how the sidebar looks. For that, run it in the separate Herdr and read the screen with
`tmux capture-pane -e -p`.
