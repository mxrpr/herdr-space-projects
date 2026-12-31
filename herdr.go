package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const pluginID = "mxrpr.projects"

// herdrTimeout bounds every herdr call and socket request. Herdr answers
// locally in milliseconds, so a call that takes this long is stuck; we fail
// instead of retrying and let the caller (or the next sync or popup
// refresh) try again. A var only so tests can shorten it.
var herdrTimeout = 5 * time.Second

// runHerdr runs one herdr CLI call with a timeout and returns its stdout.
// Errors start with the arguments and end with what herdr wrote to stderr.
// Herdr 0.7.5 rejects "--opt=value": always pass an option and its value as
// two arguments.
func runHerdr(args ...string) ([]byte, error) {
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	ctx, cancel := context.WithTimeout(context.Background(), herdrTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second // don't hang on a child that keeps stdout open after the kill
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("timed out after %s: %w", herdrTimeout, ctx.Err())
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
		return nil, fmt.Errorf("herdr %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

// herdrResult runs a herdr call and decodes the "result" part of its JSON
// reply. A reply with an error fails, also when the exit code was 0.
func herdrResult[T any](args ...string) (T, error) {
	var reply struct {
		Result T               `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	out, err := runHerdr(args...)
	if err != nil {
		return reply.Result, err
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return reply.Result, fmt.Errorf("herdr %s: unexpected reply: %w", strings.Join(args, " "), err)
	}
	if hasError(reply.Error) {
		return reply.Result, fmt.Errorf("herdr %s: %s", strings.Join(args, " "), reply.Error)
	}
	return reply.Result, nil
}

// hasError tells if the "error" part of a herdr reply holds one.
func hasError(e json.RawMessage) bool { return len(e) > 0 && string(e) != "null" }

type herdrWorkspace struct {
	ID      string            `json:"workspace_id"`
	Label   string            `json:"label"`
	Tokens  map[string]string `json:"tokens"`
	Focused bool              `json:"focused"`
}

type herdrAgent struct {
	WorkspaceID string `json:"workspace_id"`
	Status      string `json:"agent_status"`
	PaneID      string `json:"pane_id"`
	Focused     bool   `json:"focused"`
}

// snapshot is what herdr reports about open workspaces and agents.
type snapshot struct {
	Workspaces []herdrWorkspace // in herdr's list order
	Agents     []herdrAgent
}

// listSpaces returns the open spaces in herdr's list order. The sidebar
// shows them in that order, except that it draws a git worktree group
// together under its main checkout.
// A missing or null list, or a space without an id, is an error: read as
// "no space open", it would make sync drop every saved id. An empty list
// decodes as a non-nil slice and stays valid.
func listSpaces() ([]herdrWorkspace, error) {
	ws, err := herdrResult[struct {
		Workspaces []herdrWorkspace `json:"workspaces"`
	}]("workspace", "list")
	if err != nil {
		return nil, err
	}
	if ws.Workspaces == nil {
		return nil, errors.New("herdr workspace list: unexpected reply: no workspaces")
	}
	if slices.ContainsFunc(ws.Workspaces, func(w herdrWorkspace) bool { return w.ID == "" }) {
		return nil, errors.New("herdr workspace list: unexpected reply: a space has no id")
	}
	return ws.Workspaces, nil
}

// fetchSnapshot asks herdr for both lists at once, so a stuck herdr costs
// one timeout, not two.
func fetchSnapshot() (snapshot, error) {
	type agentList struct {
		Agents []herdrAgent `json:"agents"`
	}
	var agents agentList
	var agentsErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		agents, agentsErr = herdrResult[agentList]("agent", "list")
	}()
	ws, err := listSpaces()
	<-done // agents and agentsErr are set from here on
	if err := errors.Join(err, agentsErr); err != nil {
		return snapshot{}, err
	}
	if agents.Agents == nil {
		return snapshot{}, errors.New("herdr agent list: unexpected reply: no agents") // else every sign would show done
	}
	return snapshot{ws, agents.Agents}, nil
}

// herdrDir is herdr's config folder, which holds the default socket.
func herdrDir() (string, error) {
	if config := os.Getenv("XDG_CONFIG_HOME"); config != "" {
		return filepath.Join(config, "herdr"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find herdr's config folder: %w", err)
	}
	return filepath.Join(home, ".config", "herdr"), nil
}

// sessionName is the named herdr session from HERDR_SESSION, or "" for the
// default one. Like herdr, it treats an invalid name as the default, so an
// invalid name never becomes part of a path.
func sessionName() string {
	name := os.Getenv("HERDR_SESSION")
	if name == "default" || !validSessionName(name) {
		return ""
	}
	return name
}

// validSessionName follows herdr's rule: 1 to 64 ASCII letters, digits,
// '.', '_' or '-', and not "." or "..".
func validSessionName(name string) bool {
	if name == "" || len(name) > 64 || name == "." || name == ".." {
		return false
	}
	for _, c := range []byte(name) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// socketPath is where herdr listens, by herdr's rule: HERDR_SOCKET_PATH,
// else herdr.sock in the folder of the named session, else in herdr's
// config folder.
func socketPath() (string, error) {
	if path := os.Getenv("HERDR_SOCKET_PATH"); path != "" {
		return path, nil
	}
	dir, err := herdrDir()
	if err != nil {
		return "", err
	}
	if name := sessionName(); name != "" {
		dir = filepath.Join(dir, "sessions", name)
	}
	return filepath.Join(dir, "herdr.sock"), nil
}

// callSocket sends one request to herdr's socket for a method the 0.7.5 CLI
// lacks. Herdr answers one JSON line per connection; herdrTimeout bounds the
// whole exchange, with no retry, like the CLI calls.
func callSocket(method string, params any) error {
	path, err := socketPath()
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", path, herdrTimeout)
	if err != nil {
		return fmt.Errorf("herdr %s: %w", method, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(herdrTimeout)); err != nil {
		return fmt.Errorf("herdr %s: %w", method, err)
	}
	req, err := json.Marshal(map[string]any{"id": pluginID, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("herdr %s: %w", method, err)
	}
	var reply struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(conn, 1<<20)).Decode(&reply); err != nil {
		return fmt.Errorf("herdr %s: no valid reply: %w", method, err)
	}
	if hasError(reply.Error) {
		return fmt.Errorf("herdr %s: %s", method, reply.Error)
	}
	return nil
}
