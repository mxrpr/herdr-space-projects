package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const releaseURL = "https://github.com/mxrpr/herdr-mxr-project-plugin/releases/download/v9.8.7/"

// buildSetup copies build.sh and a manifest of version 9.8.7 to a new plugin
// folder, and makes a bin folder with the real tools build.sh needs, plus
// fakes: uname (answers os and arch), curl and wget (serve files from srv and
// log the URLs to calls) and, when goCode is not empty, go (logs to calls, then
// runs goCode). It returns the plugin, srv and bin folders. It skips the test
// if neither sha256sum nor shasum is installed.
func buildSetup(t *testing.T, goos, arch, goCode string) (plugin, srv, bin string) {
	t.Helper()
	plugin, srv, bin = t.TempDir(), t.TempDir(), t.TempDir()
	script, err := os.ReadFile("build.sh")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(plugin, "build.sh"), string(script))
	writeFile(t, filepath.Join(plugin, "herdr-plugin.toml"), "id = \"local.projects\"\nversion = \"9.8.7\"\n")
	link := func(tool string) bool {
		real, err := exec.LookPath(tool)
		if err != nil {
			return false
		}
		if err := os.Symlink(real, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
		return true
	}
	for _, tool := range []string{"sed", "head", "awk", "cut", "chmod", "mv", "rm", "cp", "dirname"} {
		if !link(tool) {
			t.Fatalf("no %s", tool)
		}
	}
	// macOS may have only shasum, which build.sh then uses.
	if !link("sha256sum") && !link("shasum") {
		t.Skip("neither sha256sum nor shasum")
	}
	calls := filepath.Join(bin, "calls")
	fake := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake("uname", fmt.Sprintf("case $1 in -s) echo %s ;; -m) echo %s ;; esac\n", goos, arch))
	serve := func(name, outFlag, check string) {
		fake(name, fmt.Sprintf(`%s
for a; do url=$a; done
while [ $# -gt 0 ]; do [ "$1" = %s ] && out=$2; shift; done
echo "%s $url" >> %q
[ -f %q/"${url##*/}" ] || exit 22
cp %q/"${url##*/}" "$out"
`, check, outFlag, name, calls, srv, srv))
	}
	serve("curl", "-o", `case " $* " in *" --proto =https --proto-redir =https "*) ;; *) echo "not https only" >&2; exit 99 ;; esac`)
	serve("wget", "-O", "")
	if goCode != "" {
		fake("go", fmt.Sprintf("echo \"go $*\" >> %q\n%s\n", calls, goCode))
	}
	return plugin, srv, bin
}

// runBuild runs build.sh with only bin on PATH and returns its stderr, the
// logged calls and its error.
func runBuild(t *testing.T, plugin, bin string) (stderr, calls string, err error) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "build.sh")
	cmd.Dir = plugin
	cmd.Env = []string{"PATH=" + bin}
	var out strings.Builder
	cmd.Stderr = &out
	err = cmd.Run()
	return out.String(), readFile(t, filepath.Join(bin, "calls")), err
}

// serveRelease puts the programs and a checksums.txt with an entry for each
// in srv. A program named in bad gets a wrong checksum.
func serveRelease(t *testing.T, srv string, programs map[string]string, bad string) {
	t.Helper()
	var sums strings.Builder
	for name, content := range programs {
		writeFile(t, filepath.Join(srv, name), content)
		sum := sha256.Sum256([]byte(content))
		if name == bad {
			sum[0]++
		}
		fmt.Fprintf(&sums, "%x  %s\n", sum, name)
	}
	writeFile(t, filepath.Join(srv, "checksums.txt"), sums.String())
}

// pluginFiles lists the plugin folder, to see what build.sh left there.
func pluginFiles(t *testing.T, plugin string) []string {
	t.Helper()
	entries, err := os.ReadDir(plugin)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

var twoPrograms = map[string]string{
	"herdr-projects_linux_amd64":  "linux amd64 program",
	"herdr-projects_darwin_arm64": "darwin arm64 program",
}

func TestBuildWithGo(t *testing.T) {
	plugin, srv, bin := buildSetup(t, "Linux", "x86_64", "printf built > herdr-projects")
	serveRelease(t, srv, twoPrograms, "")
	stderr, calls, err := runBuild(t, plugin, bin)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if calls != "go build -trimpath -ldflags=-s -w -o herdr-projects .\n" {
		t.Errorf("calls %q", calls)
	}
	if got := readFile(t, filepath.Join(plugin, "herdr-projects")); got != "built" {
		t.Errorf("herdr-projects %q", got)
	}
}

// Without Go, or when its build fails, the program for this os and arch is
// downloaded, checked and installed as an executable.
func TestBuildDownloads(t *testing.T) {
	for _, tc := range []struct{ name, os, arch, goCode, asset, want, calls string }{
		{"no go", "Linux", "x86_64", "", "herdr-projects_linux_amd64", "linux amd64 program", ""},
		{"go fails", "Linux", "amd64", "exit 1", "herdr-projects_linux_amd64", "linux amd64 program",
			"go build -trimpath -ldflags=-s -w -o herdr-projects .\n"},
		{"darwin", "Darwin", "arm64", "", "herdr-projects_darwin_arm64", "darwin arm64 program", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plugin, srv, bin := buildSetup(t, tc.os, tc.arch, tc.goCode)
			serveRelease(t, srv, twoPrograms, "")
			stderr, calls, err := runBuild(t, plugin, bin)
			if err != nil {
				t.Fatalf("%v: %s", err, stderr)
			}
			if want := tc.calls + "curl " + releaseURL + tc.asset + "\ncurl " + releaseURL + "checksums.txt\n"; calls != want {
				t.Errorf("calls %q, want %q", calls, want)
			}
			path := filepath.Join(plugin, "herdr-projects")
			if got := readFile(t, path); got != tc.want {
				t.Errorf("herdr-projects %q", got)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o111 != 0o111 {
				t.Errorf("not executable: %v %v", info, err)
			}
			if files := pluginFiles(t, plugin); !slices.Equal(files, []string{"build.sh", "herdr-plugin.toml", "herdr-projects"}) {
				t.Errorf("files %q", files)
			}
		})
	}
}

// macOS has shasum, not sha256sum.
func TestBuildChecksWithShasum(t *testing.T) {
	plugin, srv, bin := buildSetup(t, "Darwin", "arm64", "")
	serveRelease(t, srv, twoPrograms, "")
	shasum, err := exec.LookPath("shasum")
	if err != nil {
		t.Skip("no shasum")
	}
	removeTools(t, bin, "sha256sum", "shasum")
	if err := os.Symlink(shasum, filepath.Join(bin, "shasum")); err != nil {
		t.Fatal(err)
	}
	if stderr, _, err := runBuild(t, plugin, bin); err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if got := readFile(t, filepath.Join(plugin, "herdr-projects")); got != "darwin arm64 program" {
		t.Errorf("herdr-projects %q", got)
	}
}

// A failed download or check installs nothing and leaves no temp files.
func TestBuildRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, arch, bad, stderr string
		noTool, downloads       bool
	}{
		{"wrong checksum", "x86_64", "herdr-projects_linux_amd64", "checksum of herdr-projects_linux_amd64 does not match", false, true},
		{"no entry", "aarch64", "", "checksums.txt has no entry for herdr-projects_linux_arm64", false, true},
		{"no checksum tool", "x86_64", "", "neither sha256sum nor shasum found", true, true},
		{"unsupported arch", "riscv64", "", "no ready-built program for riscv64; install Go 1.25 or later", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plugin, srv, bin := buildSetup(t, "Linux", tc.arch, "")
			serveRelease(t, srv, twoPrograms, tc.bad)
			// Served, but not in checksums.txt.
			writeFile(t, filepath.Join(srv, "herdr-projects_linux_arm64"), "linux arm64 program")
			if tc.noTool {
				removeTools(t, bin, "sha256sum", "shasum")
			}
			stderr, calls, err := runBuild(t, plugin, bin)
			if err == nil || !strings.Contains(stderr, tc.stderr) {
				t.Errorf("err %v, stderr %q", err, stderr)
			}
			if strings.Contains(calls, "curl") != tc.downloads {
				t.Errorf("calls %q", calls)
			}
			if files := pluginFiles(t, plugin); !slices.Equal(files, []string{"build.sh", "herdr-plugin.toml"}) {
				t.Errorf("files %q", files)
			}
		})
	}
}

// removeTools removes the tools from bin, if they are there.
func removeTools(t *testing.T, bin string, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if err := os.Remove(filepath.Join(bin, tool)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// Without curl, wget downloads.
func TestBuildWithWget(t *testing.T) {
	plugin, srv, bin := buildSetup(t, "Linux", "x86_64", "")
	serveRelease(t, srv, twoPrograms, "")
	removeTools(t, bin, "curl")
	stderr, calls, err := runBuild(t, plugin, bin)
	if err != nil {
		t.Fatalf("%v: %s", err, stderr)
	}
	if want := "wget " + releaseURL + "herdr-projects_linux_amd64\nwget " + releaseURL + "checksums.txt\n"; calls != want {
		t.Errorf("calls %q, want %q", calls, want)
	}
	if got := readFile(t, filepath.Join(plugin, "herdr-projects")); got != "linux amd64 program" {
		t.Errorf("herdr-projects %q", got)
	}
}

// A bad manifest version or an unknown os stops before any download.
func TestBuildRefusesEarly(t *testing.T) {
	for _, tc := range []struct{ name, os, manifest, stderr string }{
		{"no version", "Linux", "id = \"local.projects\"\n", "no valid version in herdr-plugin.toml"},
		{"path in version", "Linux", "version = \"1.0/../x\"\n", "no valid version in herdr-plugin.toml"},
		{"unknown os", "FreeBSD", "version = \"9.8.7\"\n", "no ready-built program for FreeBSD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plugin, srv, bin := buildSetup(t, tc.os, "x86_64", "")
			serveRelease(t, srv, twoPrograms, "")
			writeFile(t, filepath.Join(plugin, "herdr-plugin.toml"), tc.manifest)
			stderr, calls, err := runBuild(t, plugin, bin)
			if err == nil || !strings.Contains(stderr, tc.stderr) || calls != "" {
				t.Errorf("err %v, stderr %q, calls %q", err, stderr, calls)
			}
			if files := pluginFiles(t, plugin); !slices.Equal(files, []string{"build.sh", "herdr-plugin.toml"}) {
				t.Errorf("files %q", files)
			}
		})
	}
}

// A release without the program, or no network, fails with advice.
func TestBuildDownloadFails(t *testing.T) {
	plugin, _, bin := buildSetup(t, "Linux", "x86_64", "")
	stderr, _, err := runBuild(t, plugin, bin)
	if err == nil || !strings.Contains(stderr, "could not download "+releaseURL+"herdr-projects_linux_amd64; check the network and that release v9.8.7 exists") {
		t.Errorf("err %v, stderr %q", err, stderr)
	}
	if files := pluginFiles(t, plugin); !slices.Equal(files, []string{"build.sh", "herdr-plugin.toml"}) {
		t.Errorf("files %q", files)
	}
}
