package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHerdr installs a shell script as HERDR_BIN_PATH. It answers the list
// calls from files in the returned folder (empty lists to start with) and
// logs every call to "calls". Like herdr 0.7.5 it rejects "--opt=value".
// A file "fail_meta" in the folder makes report-metadata fail.
func fakeHerdr(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
d=%q
echo "$@" >> "$d/calls"
for a in "$@"; do
  case "$a" in --*=*) echo "unknown option: $a" >&2; exit 2 ;; esac
done
case "$1 $2" in
  "workspace list") cat "$d/workspaces.json" ;;
  "agent list") cat "$d/agents.json" ;;
  "workspace report-metadata")
    if [ -f "$d/fail_meta" ]; then echo "metadata refused" >&2; exit 1; fi
    echo '{}' ;;
  *) echo "unexpected call" >&2; exit 1 ;;
esac
`, dir)
	bin := filepath.Join(dir, "herdr")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", bin)
	writeHerdrState(t, dir, ``, ``)
	return dir
}

// wrapHerdr runs sh before the fake answers; sh may exit to answer itself.
func wrapHerdr(t *testing.T, fake, sh string) {
	t.Helper()
	bin := filepath.Join(fake, "wrapped")
	script := fmt.Sprintf("#!/bin/sh\n%s\nexec %q \"$@\"\n", sh, filepath.Join(fake, "herdr"))
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERDR_BIN_PATH", bin)
}

// setTimeout shortens herdrTimeout, and with it the lock wait, for one test.
func setTimeout(t *testing.T, d time.Duration) {
	old := herdrTimeout
	herdrTimeout = d
	t.Cleanup(func() { herdrTimeout = old })
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readFile returns the file's content, or "" when it does not exist.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// writeHerdrState stores the fake replies of workspace list and agent list.
func writeHerdrState(t *testing.T, fake, workspaces, agents string) {
	writeFile(t, filepath.Join(fake, "workspaces.json"), `{"id":"x","result":{"workspaces":[`+workspaces+`]}}`)
	writeFile(t, filepath.Join(fake, "agents.json"), `{"id":"x","result":{"agents":[`+agents+`]}}`)
}

// metadataCalls returns the report-metadata calls the fake received, in order.
func metadataCalls(t *testing.T, fake string) []string {
	var out []string
	for _, line := range strings.Split(readFile(t, filepath.Join(fake, "calls")), "\n") {
		if strings.HasPrefix(line, "workspace report-metadata") {
			out = append(out, line)
		}
	}
	return out
}

// fakeSocket is a herdr socket that logs each request as
// "method workspace_id insert_index" and answers with reply.
type fakeSocket struct {
	reply string
	mu    sync.Mutex
	calls []string
}

func startSocket(t *testing.T, reply string) *fakeSocket {
	t.Helper()
	// A unix socket path must stay short, which t.TempDir's may not.
	dir, err := os.MkdirTemp("", "hs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	t.Setenv("HERDR_SOCKET_PATH", path)

	f := &fakeSocket{reply: reply}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.serve(conn)
		}
	}()
	return f
}

func (f *fakeSocket) serve(conn net.Conn) {
	defer conn.Close()
	var req struct {
		ID     string `json:"id"`
		Method string `json:"method"`
		Params struct {
			WorkspaceID string `json:"workspace_id"`
			InsertIndex int    `json:"insert_index"`
		} `json:"params"`
	}
	if err := json.NewDecoder(conn).Decode(&req); err != nil || req.ID == "" {
		fmt.Fprintln(conn, `{"error":{"message":"bad request"}}`)
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("%s %s %d", req.Method, req.Params.WorkspaceID, req.Params.InsertIndex))
	f.mu.Unlock()
	fmt.Fprintln(conn, f.reply)
}

func (f *fakeSocket) moves() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

const okReply = `{"id":"mxrpr.projects","result":{}}`

func TestSocketPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	t.Setenv("HOME", "/home/u")
	for _, tc := range []struct{ socket, session, xdg, want string }{
		{"/run/h.sock", "work", "/xdg", "/run/h.sock"}, // the socket variable wins
		{"", "", "/xdg", "/xdg/herdr/herdr.sock"},
		{"", "", "", "/home/u/.config/herdr/herdr.sock"},
		{"", "work", "/xdg", "/xdg/herdr/sessions/work/herdr.sock"},
		{"", "a.b_c-1", "/xdg", "/xdg/herdr/sessions/a.b_c-1/herdr.sock"},
		{"", "default", "/xdg", "/xdg/herdr/herdr.sock"},
		// Invalid names count as the default session and never become a path.
		{"", "../evil", "/xdg", "/xdg/herdr/herdr.sock"},
		{"", "..", "/xdg", "/xdg/herdr/herdr.sock"},
		{"", "a/b", "/xdg", "/xdg/herdr/herdr.sock"},
		{"", "a b", "/xdg", "/xdg/herdr/herdr.sock"},
		{"", strings.Repeat("x", 65), "/xdg", "/xdg/herdr/herdr.sock"},
		{"", strings.Repeat("x", 64), "/xdg", "/xdg/herdr/sessions/" + strings.Repeat("x", 64) + "/herdr.sock"},
	} {
		t.Setenv("HERDR_SOCKET_PATH", tc.socket)
		t.Setenv("HERDR_SESSION", tc.session)
		t.Setenv("XDG_CONFIG_HOME", tc.xdg)
		if got, err := socketPath(); err != nil || got != tc.want {
			t.Errorf("socket %q session %q xdg %q: socketPath = %q, %v; want %q", tc.socket, tc.session, tc.xdg, got, err, tc.want)
		}
	}
}

func TestCallSocket(t *testing.T) {
	for _, tc := range []struct{ name, reply, wantErr string }{
		{"ok", okReply, ""},
		{"null error", `{"id":"x","result":{},"error":null}`, ""},
		{"error reply", `{"id":"x","error":{"code":"not_found","message":"no such workspace"}}`, "no such workspace"},
		{"no reply", ``, "no valid reply"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sock := startSocket(t, tc.reply)
			err := callSocket("workspace.move", map[string]any{"workspace_id": "w2", "insert_index": 0})
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if got := strings.Join(sock.moves(), ","); got != "workspace.move w2 0" {
				t.Fatalf("requests = %q", got)
			}
		})
	}
	t.Run("no server", func(t *testing.T) {
		t.Setenv("HERDR_SOCKET_PATH", filepath.Join(t.TempDir(), "missing.sock"))
		if err := callSocket("workspace.move", nil); err == nil || !strings.Contains(err.Error(), "herdr workspace.move") {
			t.Fatalf("err = %v, want a workspace.move error", err)
		}
	})
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"bogus"}, {"create"}, {"create", "a", "b", "c"}, {"color", "a"}, {"color", "a", "b", "c"}, {"delete"},
		{"move"}, {"move", "w1", "app", "x"}, {"list", "x"}, {"sync", "x"}, {"rename", "a"}, {"rename", "a", "b", "c"}, {"next", "x"}} {
		if err := run(args, &strings.Builder{}); err != errUsage {
			t.Errorf("run(%q) = %v, want usage error", args, err)
		}
	}
}

func TestRunList(t *testing.T) {
	config := usePluginDir(t)
	writeFile(t, filepath.Join(config, storeFile), `[{"name":"app","workspaces":["w2"]}]`)
	fake := fakeHerdr(t)
	writeHerdrState(t, fake, `{"workspace_id":"w1","label":"one\u001b[2J"},{"workspace_id":"w2","label":"two"}`, ``)
	var out strings.Builder
	if err := run([]string{"list"}, &out); err != nil {
		t.Fatal(err)
	}
	want := "app  [no agent]\n  w2  two  [no agent]\nNo project  [no agent]\n  w1  one[2J  [no agent]\n"
	if out.String() != want {
		t.Fatalf("list:\n%q\nwant:\n%q", out.String(), want)
	}
}

func TestClean(t *testing.T) {
	if got := clean("a\x1b[31mb\nc\u009bd"); got != "a[31mbcd" {
		t.Fatalf("clean = %q", got)
	}
	if got := clean("a\u202eb\u2028c\u2066d\u2029e"); got != "abcde" {
		t.Fatalf("clean dropped no bidi or separator: %q", got)
	}
	if got := clean("\U0001F469\u200d\U0001F4BB"); got != "\U0001F469\u200d\U0001F4BB" {
		t.Fatalf("clean broke a joined emoji: %q", got)
	}
}

func TestStuckHerdrTimesOut(t *testing.T) {
	setTimeout(t, 100*time.Millisecond)
	wrapHerdr(t, fakeHerdr(t), "sleep 6; :") // sleep outlives the killed sh and holds stdout
	start := time.Now()
	_, err := runHerdr("workspace", "list")
	if err == nil || !strings.Contains(err.Error(), "timed out after 100ms") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("returned after %s", d)
	}
}

func TestStuckSocketTimesOut(t *testing.T) {
	setTimeout(t, 100*time.Millisecond)
	startSocket(t, okReply)
	path := os.Getenv("HERDR_SOCKET_PATH") + "2"
	ln, err := net.Listen("unix", path) // connects, but never answers
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	t.Setenv("HERDR_SOCKET_PATH", path)
	done := make(chan error, 1)
	go func() { done <- callSocket("workspace.move", nil) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "no valid reply") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("callSocket hangs")
	}
}

func TestConfigDirAsksHerdr(t *testing.T) {
	t.Setenv("HERDR_SOCKET_PATH", "")
	t.Setenv("HERDR_SESSION", "")
	for _, tc := range []struct{ reply, want, wantErr string }{
		{"echo /p", "/p", ""},
		{"echo relative", "", "unusable config folder"},
		{":", "", "unusable config folder"}, // empty reply
		{"echo no such plugin >&2; exit 1", "", "no such plugin"},
	} {
		wrapHerdr(t, fakeHerdr(t), fmt.Sprintf(`if [ "$*" = "plugin config-dir mxrpr.projects" ]; then %s; exit; fi`, tc.reply))
		got, err := configDir()
		if got != tc.want || (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: got %q, %v", tc.reply, got, err)
		}
	}
}

func TestRunOpen(t *testing.T) {
	fake := fakeHerdr(t)
	calls := filepath.Join(fake, "calls")
	wrapHerdr(t, fake, fmt.Sprintf(`echo "$@" >> %q; exit`, calls))
	if err := run([]string{"open"}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, calls); got != "plugin pane open --plugin mxrpr.projects --entrypoint projects\n" {
		t.Fatalf("calls = %q", got)
	}
}

func TestRunListEmpty(t *testing.T) {
	usePluginDir(t)
	fakeHerdr(t)
	var out strings.Builder
	if err := run([]string{"list"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "No projects or spaces yet. Add a project with: herdr-projects create <name>\n"; out.String() != want {
		t.Fatalf("list = %q", out.String())
	}
}

// A message holding herdr's stderr is printed without escape codes, on one line.
func TestMessageHasNoEscapes(t *testing.T) {
	_, fake, _ := syncSetup(t, `[{"name":"app"}]`, spaces(space("w1", "")))
	wrapHerdr(t, fake, `[ "$2" = report-metadata ] && { printf '\033[2Jbad\nsecond' >&2; exit 1; }`)
	var out strings.Builder
	if err := run([]string{"move", "w1", "app"}, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.HasSuffix(got, ": exit status 1: [2Jbad; second\n") || strings.Count(got, "\n") != 1 {
		t.Fatalf("output %q", got)
	}
}

// main exits with 2 on bad arguments, 1 on other errors, 0 on success, and
// writes errors on one line without escape codes.
func TestMainExitCodes(t *testing.T) {
	fake := fakeHerdr(t)
	wrapHerdr(t, fake, `[ "$1" = plugin ] && { printf '\033[2Jboom\nmore' >&2; exit 1; }`)
	for _, tc := range []struct {
		args, stdout, stderr string
		code                 int
	}{
		{"", "", "colors: default, red, orange, yellow, green, teal, blue, purple, gray\n", 2},
		{"bogus", "", "colors: default, red, orange, yellow, green, teal, blue, purple, gray\n", 2},
		{"open", "", ": exit status 1: [2Jboom; more\n", 1},
		{"list", "No projects or spaces yet. Add a project with: herdr-projects create <name>\n", "", 0},
	} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = []string{"HERDR_PROJECTS_TEST_MAIN=" + tc.args, "PATH=" + os.Getenv("PATH"),
			"HERDR_BIN_PATH=" + os.Getenv("HERDR_BIN_PATH"), "HERDR_SOCKET_PATH=/nonexistent/herdr.sock",
			"HERDR_PLUGIN_CONFIG_DIR=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir()}
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if code != tc.code || stdout.String() != tc.stdout || !strings.HasSuffix(stderr.String(), tc.stderr) ||
			strings.Contains(stderr.String(), "\x1b") || tc.code == 1 && strings.Count(stderr.String(), "\n") != 1 {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", tc.args, code, stdout.String(), stderr.String())
		}
	}
}

// Every command herdr-plugin.toml runs is one run accepts, and the plugin
// id and the popup's pane id are the ones the code uses.
func TestManifestMatchesCode(t *testing.T) {
	manifest := readFile(t, "herdr-plugin.toml")
	if !strings.HasPrefix(manifest, fmt.Sprintf("id = %q\n", pluginID)) {
		t.Errorf("manifest id is not %q", pluginID)
	}
	if !strings.Contains(manifest, "[[panes]]\nid = \"projects\"\n") {
		t.Error(`no [[panes]] with id "projects", which open asks for`)
	}
	commands := regexp.MustCompile(`"\./herdr-projects", "(\w+)"`).FindAllStringSubmatch(manifest, -1)
	if len(commands) < 3 {
		t.Fatalf("found %d commands", len(commands))
	}
	for _, c := range commands {
		// Without a config folder or herdr, every accepted command fails later.
		if err := run([]string{c[1]}, &strings.Builder{}); err == nil || errors.Is(err, errUsage) {
			t.Errorf("%s: err = %v", c[1], err)
		}
	}
}

// Both lists are asked for at once: each fake call waits until the other
// has started, so one after the other the first would time out.
func TestFetchSnapshotAsksInParallel(t *testing.T) {
	setTimeout(t, 2*time.Second)
	fake := fakeHerdr(t)
	wrapHerdr(t, fake, fmt.Sprintf(`d=%q
case "$1 $2" in "workspace list"|"agent list")
  touch "$d/started-$1"
  while [ ! -f "$d/started-workspace" ] || [ ! -f "$d/started-agent" ]; do sleep 0.01; done ;;
esac`, fake))
	if _, err := fetchSnapshot(); err != nil {
		t.Fatal(err)
	}
	// Both failures are reported.
	wrapHerdr(t, fake, `echo "$1 failed" >&2; exit 1`)
	_, err := fetchSnapshot()
	if err == nil || !strings.Contains(err.Error(), "workspace failed") || !strings.Contains(err.Error(), "agent failed") {
		t.Fatalf("err = %v", err)
	}
}
