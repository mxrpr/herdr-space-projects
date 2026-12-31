package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Project is one saved entry in projects.json: a name and the ids of the
// spaces the user put in it. Files from the first version also hold a
// "folder"; it is ignored on load and dropped on the next save.
type Project struct {
	Name       string   `json:"name"`
	Color      string   `json:"color,omitempty"` // a palette name; "" is the default
	Workspaces []string `json:"workspaces,omitempty"`
}

// projectColor is one entry of the palette. Herdr colors a token in the
// user's config, not by its value, so each color has its own token and the
// sidebar config lists all of them, each with its hex color.
type projectColor struct {
	name, hex, token string
}

// palette is the only list of colors: the CLI, the popup and sync all read
// it. The first entry is the default, also used for "No project".
var palette = []projectColor{
	{"default", "#c0caf5", "project"},
	{"red", "#f7768e", "project_red"},
	{"orange", "#ff9e64", "project_orange"},
	{"yellow", "#e0af68", "project_yellow"},
	{"green", "#9ece6a", "project_green"},
	{"teal", "#73daca", "project_teal"},
	{"blue", "#7aa2f7", "project_blue"},
	{"purple", "#bb9af7", "project_purple"},
	{"gray", "#a9b1d6", "project_gray"},
}

// colorIndex returns the palette index of a saved color. An unknown color
// from a hand-edited file counts as the default, so a typo never locks the list.
func colorIndex(name string) int {
	for i, c := range palette {
		if c.name == name {
			return i
		}
	}
	return 0
}

// parseColor checks a color the user typed and returns the value to save:
// "" for the default.
func parseColor(name string) (string, error) {
	names := colorNames()
	switch {
	case name == "" || name == names[0]:
		return "", nil
	case slices.Contains(names, name):
		return name, nil
	}
	return "", fmt.Errorf("unknown color %q (choose one of: %s)", name, strings.Join(names, ", "))
}

// colorNames lists the palette's names in order.
func colorNames() []string {
	var names []string
	for _, c := range palette {
		names = append(names, c.name)
	}
	return names
}

const storeFile = "projects.json"

// maxNameLen is herdr's limit for a metadata token value. A longer name
// would be cut in the sidebar, and sync would then see a changed token on
// every run and send it again.
const maxNameLen = 80

// checkName rejects names that cannot be shown unchanged as a sidebar token.
func checkName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("project name is empty")
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return errors.New("project name has control characters")
	case utf8.RuneCountInString(name) > maxNameLen:
		return fmt.Errorf("project name is longer than %d characters", maxNameLen)
	}
	return nil
}

// configDir returns the folder that holds projects.json and the locks for
// the herdr session in use. Herdr sets the plugin's config folder for plugin
// commands; from a normal shell we ask herdr, so the CLI and the popup
// always share one list.
func configDir() (string, error) {
	dir := os.Getenv("HERDR_PLUGIN_CONFIG_DIR")
	if dir == "" {
		out, err := runHerdr("plugin", "config-dir", pluginID)
		if err != nil {
			return "", fmt.Errorf("HERDR_PLUGIN_CONFIG_DIR is not set and herdr could not tell the config folder: %w", err)
		}
		dir = strings.TrimSpace(string(out))
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("herdr returned an unusable config folder %q", dir)
		}
	}
	return sessionStore(dir)
}

// sessionStore picks the store folder inside the plugin's config folder from
// the socket in use. Named herdr sessions share the plugin's config folder,
// but each has its own server whose space ids start again at w1, so one list
// per server keeps a sync in one session from dropping another's spaces as
// closed. Deriving it from the socket means store and socket always agree.
// The default socket keeps the folder itself, where the first version saved.
func sessionStore(base string) (string, error) {
	sock, err := socketPath()
	if err != nil {
		return "", err
	}
	herdr, err := herdrDir()
	if err != nil {
		return "", err
	}
	sock = filepath.Clean(sock)
	if sock == filepath.Join(herdr, "herdr.sock") {
		return base, nil
	}
	sessionDir := filepath.Dir(sock)
	name := filepath.Base(sessionDir)
	if filepath.Base(sock) == "herdr.sock" && filepath.Dir(sessionDir) == filepath.Join(herdr, "sessions") &&
		name != "default" && validSessionName(name) {
		return filepath.Join(base, "sessions", name), nil
	}
	// Any other socket: a folder named by a hash, as the path itself may hold
	// any character.
	sum := sha256.Sum256([]byte(sock))
	return filepath.Join(base, "sockets", hex.EncodeToString(sum[:8])), nil
}

// loadProjects reads the list. A missing file is an empty list; a broken
// file is an error, so callers never overwrite data they could not read.
// Readers need no lock: saveProjects replaces the file with one rename.
func loadProjects(dir string) ([]Project, error) {
	path := filepath.Join(dir, storeFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// A dangling symlink is a list we can't read, not an empty one.
		if _, linkErr := os.Readlink(path); linkErr != nil {
			return nil, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var projects []Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return nil, fmt.Errorf("%s is not a valid project list (fix or remove it): %w", path, err)
	}
	for i, p := range projects {
		err := checkName(p.Name)
		if err == nil && strings.TrimSpace(p.Name) != p.Name {
			err = errors.New("project name starts or ends with a space") // sync would resend its token every run
		}
		if err == nil && findProject(projects[:i], p.Name) >= 0 {
			err = errors.New("project name is used twice") // the name is the only key
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %q: %w (fix or remove it)", path, p.Name, err)
		}
	}
	return projects, nil
}

// updateProjects runs change on the current list and saves the result.
// An exclusive flock makes the read-modify-write safe when the popup and
// the CLI write at the same time.
func updateProjects(dir string, change func([]Project) ([]Project, error)) error {
	lock, err := lockFile(dir, "projects.lock", true)
	if err != nil {
		return err
	}
	defer lock.Close()

	projects, err := loadProjects(dir)
	if err != nil {
		return err
	}
	projects, err = change(projects)
	if err != nil {
		return err
	}
	return saveProjects(dir, projects)
}

// errLockBusy is returned by lockFile when another process holds the lock.
var errLockBusy = errors.New("held by another process")

// lockFile takes an exclusive flock on dir/name. With wait it waits for a
// holder up to twice herdrTimeout, so a stuck holder cannot block the popup
// and the queued syncs forever; without, it tries once. Either way a busy
// lock is an errLockBusy error. Closing the returned file releases the lock.
func lockFile(dir, name string, wait bool) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create config folder: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	var limit time.Duration
	if wait {
		limit = 2 * herdrTimeout
	}
	deadline := time.Now().Add(limit)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = fmt.Errorf("%w, gave up after %s", errLockBusy, limit)
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	return f, nil
}

// saveProjects writes the list with replaceFile. If projects.json is a
// symlink, the file it points to is replaced and the link stays; a dangling
// link is an error, not replaced by a file.
func saveProjects(dir string, projects []Project) error {
	if projects == nil {
		projects = []Project{} // write [] rather than null
	}
	data, err := json.MarshalIndent(projects, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, storeFile)
	if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return fmt.Errorf("save project list: %w", err)
		}
	}
	if err := replaceFile(filepath.Dir(path), filepath.Base(path), append(data, '\n')); err != nil {
		return fmt.Errorf("save project list: %w", err)
	}
	return nil
}

// replaceFile writes data to a temp file (mode 0600) in dir and renames it
// over dir/name, so a crash never leaves a half-written file.
func replaceFile(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	return err
}

// addProject returns the change for updateProjects that appends an empty
// project called name, rejecting a bad or duplicate name or a bad color.
func addProject(name, color string) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		if err := checkNewName(name, projects); err != nil {
			return nil, err
		}
		color, err := parseColor(color)
		if err != nil {
			return nil, err
		}
		return append(projects, Project{Name: name, Color: color}), nil
	}
}

// checkNewName is checkName for a new project, which also needs a name no
// project in projects has. It also refuses what clean drops, such as bidi
// controls; loadProjects does not, so a saved name with them still loads.
func checkNewName(name string, projects []Project) error {
	if err := checkName(name); err != nil {
		return err
	}
	if strings.IndexFunc(name, hidden) >= 0 {
		return errors.New("project name has bidi controls or line separators")
	}
	if findProject(projects, name) >= 0 {
		return fmt.Errorf("a project named %q already exists", name)
	}
	return nil
}

// findProject returns the index of the project called name, or -1.
func findProject(projects []Project, name string) int {
	return slices.IndexFunc(projects, func(p Project) bool { return p.Name == name })
}

func errNoProject(name string) error { return fmt.Errorf("no project named %q", name) }

// setColor returns the change for updateProjects that gives the project
// called name a new color. Its spaces and the project order stay as they are.
func setColor(name, color string) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		color, err := parseColor(color)
		if err != nil {
			return nil, err
		}
		i := findProject(projects, name)
		if i < 0 {
			return nil, errNoProject(name)
		}
		projects[i].Color = color
		return projects, nil
	}
}

// errAtEnd is returned by shiftProject's change when the project is already
// first or last, so nothing is saved.
var errAtEnd = errors.New("project is already at the end")

// shiftProject returns the change for updateProjects that moves the project
// called name one place up (delta -1) or down (+1), by the order in the
// file at that moment. At either end it fails with errAtEnd.
func shiftProject(name string, delta int) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		i := findProject(projects, name)
		if i < 0 {
			return nil, errNoProject(name)
		}
		j := i + delta
		if j < 0 || j >= len(projects) {
			return nil, errAtEnd
		}
		projects[i], projects[j] = projects[j], projects[i]
		return projects, nil
	}
}

// errSameName is returned by renameProject's change when the new name is
// the old one, so nothing is saved.
var errSameName = errors.New("the new name is the old one")

// renameProject returns the change for updateProjects that gives the
// project called name the new name, which must pass checkNewName. Its
// color, place and spaces stay.
func renameProject(name, newName string) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		i := findProject(projects, name)
		if i < 0 {
			return nil, errNoProject(name)
		}
		if newName == name {
			return nil, errSameName
		}
		// The names differ, so a project checkNewName finds is another one.
		if err := checkNewName(newName, projects); err != nil {
			return nil, err
		}
		projects[i].Name = newName
		return projects, nil
	}
}

// removeProject returns the change for updateProjects that drops the
// project called name. Its spaces stay open and fall back to "No project".
func removeProject(name string) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		i := findProject(projects, name)
		if i < 0 {
			return nil, errNoProject(name)
		}
		return slices.Delete(projects, i, i+1), nil
	}
}

// moveWorkspace returns the change for updateProjects that puts space id in
// project, or in no project when project is "". The id is first taken out
// of every project, so a space is never in two.
func moveWorkspace(id, project string) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		projects, _ = dropWorkspaces(map[string]bool{id: true})(projects)
		if project == "" {
			return projects, nil
		}
		i := findProject(projects, project)
		if i < 0 {
			return nil, errNoProject(project)
		}
		projects[i].Workspaces = append(projects[i].Workspaces, id)
		return projects, nil
	}
}

// backupFile holds projects.json as it was before sync last dropped ids.
const backupFile = storeFile + ".bak"

// dropClosed returns the change for updateProjects that takes the ids of
// closed spaces out of every project. Sync does that without the user
// asking, so it first copies the file as it is to backupFile, from where a
// wrong drop can be undone by hand. If the copy fails, nothing is dropped.
func dropClosed(dir string, ids map[string]bool) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		data, err := os.ReadFile(filepath.Join(dir, storeFile))
		if err == nil {
			err = replaceFile(dir, backupFile, data)
		}
		if err != nil {
			return nil, fmt.Errorf("back up the project list before dropping closed spaces: %w", err)
		}
		return dropWorkspaces(ids)(projects)
	}
}

// dropWorkspaces returns the change for updateProjects that takes the given
// space ids out of every project.
func dropWorkspaces(ids map[string]bool) func([]Project) ([]Project, error) {
	return func(projects []Project) ([]Project, error) {
		for i := range projects {
			projects[i].Workspaces = slices.DeleteFunc(projects[i].Workspaces, func(id string) bool { return ids[id] })
		}
		return projects, nil
	}
}
