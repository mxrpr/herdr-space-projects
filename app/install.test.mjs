// Tests of the mod's install script: node --test app/install.test.mjs. No network and no real app: herdr-app and
// curl are fakes, and HOME and HERDR_APP_HOME are temp folders.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  cpSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, readlinkSync, rmSync, symlinkSync, writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const app = fileURLToPath(new URL(".", import.meta.url));
const script = readFileSync(join(app, "install.sh"), "utf8");
const modMain = readFileSync(join(app, "mods/projects/main.js"), "utf8");
const tarball = "https://codeload.github.com/mxrpr/herdr-mxr-project-plugin/tar.gz/refs/heads/main";

const mainJSON = `{
  "sidebar": [
    { "content": {
        "mod": "sheet-side",
        "props": {
          "part": "spaces"
        }
      } },
    { "content": { "mod": "sheet-side", "props": { "part": "agents" } } }
  ]
}
`;
const projectsJSON = `{
  "sidebar": [
    { "content": {
        "mod": "projects"
      } },
    { "content": { "mod": "sheet-side", "props": { "part": "agents" } } }
  ]
}
`;

// The fakes log their calls. FAKE_CHECK=fail breaks the check, FAKE_CLOSED=1 closes the window, FAKE_CLONE=fail
// fails the clone, FAKE_CLONE=other writes a layout without the Spaces block and FAKE_CLONE=late writes the layout a second after the command returns.
const fakeApp = `#!/bin/sh
echo "herdr-app $*" >> "$CALLS"
case $1 in
check)
	touch "$2/gpui-kit.d.ts" "$2/jsconfig.json"
	[ "\${FAKE_CHECK-}" != fail ] || { echo "SyntaxError in main.js"; exit 1; }
	;;
status) [ -z "\${FAKE_CLOSED-}" ] || exit 2 ;;
do)
	[ "$2 $3" = 'layout.clone {"name":"main","as":"projects"}' ] || exit 9
	[ "\${FAKE_CLONE-}" != fail ] || { echo '{"error":"no layout main"}'; exit 1; }
	l=$HERDR_APP_HOME/layouts
	[ "\${FAKE_CLONE-}" != other ] || { echo '{}' > "$l/projects.json"; exit 0; }
	if [ "\${FAKE_CLONE-}" = late ]; then
		(sleep 1; cp "$l/main.json" "$l/projects.json") >/dev/null 2>&1 &
	else
		cp "$l/main.json" "$l/projects.json"
	fi
	;;
esac
`;
const fakeCurl = `#!/bin/sh
for a; do url=$a; done
while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
echo "curl $url" >> "$CALLS"
[ "$url" = ${tarball} ] && [ -f "$SRV/main.tar.gz" ] || { echo "curl: (22) 404" >&2; exit 22; }
cp "$SRV/main.tar.gz" "$out"
`;

// setup makes a temp root with home (HOME), app (HERDR_APP_HOME, with main.json and shared.json), srv (a tarball
// of mods/projects as GitHub makes it), bin (real tools and the fakes) and cwd (with a decoy mods/projects).
function setup({ tools = ["perl"] } = {}) {
  const root = mkdtempSync(join(tmpdir(), "install-test-"));
  const d = name => join(root, name);
  for (const dir of ["home", "app/layouts", "srv/x/herdr-mxr-project-plugin-main/app", "bin", "cwd/mods/projects"]) {
    mkdirSync(d(dir), { recursive: true });
  }
  writeFileSync(d("app/layouts/main.json"), mainJSON);
  writeFileSync(d("app/shared.json"), "{}\n");
  writeFileSync(d("cwd/mods/projects/main.js"), "// decoy\n");
  writeFileSync(d("cwd/mods/projects/mod.json"), "{}\n");
  cpSync(join(app, "mods"), d("srv/x/herdr-mxr-project-plugin-main/app/mods"), { recursive: true });
  for (const tool of ["sh", "dirname", "mkdir", "mktemp", "tar", "gzip", "cp", "head", "grep", "mv", "rm", "sleep", "touch", ...tools]) {
    const real = spawnSync("/bin/sh", ["-c", `command -v ${tool}`], { encoding: "utf8" }).stdout.trim();
    assert.ok(real, `no ${tool}`);
    symlinkSync(real, d(`bin/${tool}`));
  }
  spawnSync("tar", ["-czf", d("srv/main.tar.gz"), "-C", d("srv/x"), "."]);
  writeFileSync(d("bin/herdr-app"), fakeApp, { mode: 0o755 });
  writeFileSync(d("bin/curl"), fakeCurl, { mode: 0o755 });
  return { root, d };
}

// run runs install.sh from the clone, or through a pipe when pipe is set, from cwd with only bin on PATH.
function run({ d }, { pipe = false, input = script, env = {} } = {}) {
  // Through a pipe $0 is "sh", as in curl ... | sh.
  const r = spawnSync("sh", pipe ? [] : [join(app, "install.sh")], {
    cwd: d("cwd"), input: pipe ? input : "", encoding: "utf8",
    env: { PATH: d("bin"), HOME: d("home"), HERDR_APP_HOME: d("app"), CALLS: d("calls"), SRV: d("srv"), ...env },
  });
  const calls = existsSync(d("calls")) ? readFileSync(d("calls"), "utf8") : "";
  return { ...r, calls };
}

// snapshot maps every file under dir to its content, and every link to its target.
function snapshot(dir) {
  if (!existsSync(dir)) return null;
  const read = path => lstatSync(path).isSymbolicLink() ? `-> ${readlinkSync(path)}` : readFileSync(path, "utf8");
  return Object.fromEntries(readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter(e => !e.isDirectory())
    .map(e => [join(e.parentPath, e.name), read(join(e.parentPath, e.name))]));
}

const installed = d => readdirSync(d("app/mods/projects")).sort();

test("a first install from the clone copies the mod and makes the layout projects", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  const r = run(s, { env: { FAKE_CLONE: "late" } });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /Installed the Projects mod/);
  assert.deepEqual(installed(s.d), ["main.js", "menus.js", "mod.json", "model.js"]);
  assert.equal(readFileSync(s.d("app/mods/projects/main.js"), "utf8"), modMain);
  assert.equal(readFileSync(s.d("app/layouts/projects.json"), "utf8"), projectsJSON);
  assert.equal(readFileSync(s.d("app/layouts/main.json"), "utf8"), mainJSON);
  assert.equal(readFileSync(s.d("app/shared.json"), "utf8"), "{}\n");
  assert.doesNotMatch(r.calls, /curl/);
});

test("through a pipe it downloads the mod and ignores the current folder; herdr-app may be in ~/.local/bin", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  mkdirSync(s.d("home/.local/bin"), { recursive: true });
  cpSync(s.d("bin/herdr-app"), s.d("home/.local/bin/herdr-app"));
  rmSync(s.d("bin/herdr-app"));
  const r = run(s, { pipe: true });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.calls, new RegExp(`^curl ${tarball}$`, "m"));
  assert.equal(readFileSync(s.d("app/mods/projects/main.js"), "utf8"), modMain);
  assert.equal(readFileSync(s.d("app/layouts/projects.json"), "utf8"), projectsJSON);
});

test("a second run updates the mod, keeps the layout and doesn't clone", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  assert.equal(run(s).status, 0);
  writeFileSync(s.d("app/layouts/projects.json"), projectsJSON + " ");
  writeFileSync(s.d("app/mods/projects/model.js"), "old");
  writeFileSync(s.d("app/mods/projects/mine.txt"), "kept");
  rmSync(s.d("calls"));
  const r = run(s);
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /Updated the Projects mod/);
  assert.equal(readFileSync(s.d("app/layouts/projects.json"), "utf8"), projectsJSON + " ");
  assert.equal(readFileSync(s.d("app/mods/projects/model.js"), "utf8"), readFileSync(join(app, "mods/projects/model.js"), "utf8"));
  assert.equal(readFileSync(s.d("app/mods/projects/mine.txt"), "utf8"), "kept");
  assert.doesNotMatch(r.calls, /do |status/);
});

test("an update works with the app closed and finds the mod in any layout", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  mkdirSync(s.d("app/mods/projects"), { recursive: true });
  writeFileSync(s.d("app/mods/projects/main.js"), "// Projects: spaces grouped into named projects, old\n");
  writeFileSync(s.d("app/layouts/mine.json"), '{"mod":  "projects"}');
  const r = run(s, { env: { FAKE_CLOSED: "1" } });
  assert.equal(r.status, 0, r.stderr);
  assert.match(r.stdout, /Updated/);
  assert.equal(readFileSync(s.d("app/mods/projects/main.js"), "utf8"), modMain);
  assert.ok(!existsSync(s.d("app/layouts/projects.json")));
});

const stops = [
  ["no app home", s => rmSync(s.d("app"), { recursive: true }), {}, /open the Herdr desktop app once first/],
  ["no herdr-app", s => rmSync(s.d("bin/herdr-app")), {}, /herdr-app not found/],
  ["a failed download", s => rmSync(s.d("srv/main.tar.gz")), { pipe: true }, /404.*could not download/s],
  ["a broken download", s => writeFileSync(s.d("srv/main.tar.gz"), "junk"), { pipe: true }, /could not unpack/],
  ["a download without the mod", s => {
    rmSync(s.d("srv/x/herdr-mxr-project-plugin-main/app/mods"), { recursive: true });
    spawnSync("tar", ["-czf", s.d("srv/main.tar.gz"), "-C", s.d("srv/x"), "."]);
  }, { pipe: true }, /has no app\/mods\/projects/],
  ["a failed check", () => {}, { env: { FAKE_CHECK: "fail" } }, /does not load.*SyntaxError in main\.js/],
  ["another mod named projects", s => {
    mkdirSync(s.d("app/mods/projects"), { recursive: true });
    writeFileSync(s.d("app/mods/projects/main.js"), "export {}; // Projects: spaces grouped into named projects\n");
  }, {}, /is another mod/],
  ["an empty folder mods/projects", s => mkdirSync(s.d("app/mods/projects"), { recursive: true }), {}, /is another mod/],
  ["projects.json without the mod", s => writeFileSync(s.d("app/layouts/projects.json"), "{}"), {}, /projects\.json exists without/],
  ["a dangling link projects.json", s => symlinkSync("gone.json", s.d("app/layouts/projects.json")), {}, /projects\.json exists without/],
  ["main.json without the Spaces block", s => writeFileSync(s.d("app/layouts/main.json"), mainJSON.replace('"spaces"', '"tabs"')), {}, /has no Spaces block/],
  ["no main.json", s => rmSync(s.d("app/layouts/main.json")), {}, /has no Spaces block/],
  ["the app closed on the first install", () => {}, { env: { FAKE_CLOSED: "1" } }, /app is closed; open it/],
  ["no perl on the first install", () => {}, { tools: [] }, /perl not found/],
];

for (const [name, change, { tools, ...opts }, message] of stops) {
  test(`it stops and changes nothing on ${name}`, t => {
    const s = setup(tools && { tools });
    t.after(() => rmSync(s.root, { recursive: true }));
    change(s);
    const before = snapshot(s.d("app"));
    const r = run(s, opts);
    assert.equal(r.status, 1);
    assert.match(r.stderr, /^install\.sh: /m);
    assert.match(r.stderr, message);
    assert.deepEqual(snapshot(s.d("app")), before);
  });
}

test("a failed clone gives its error and leaves the layouts alone", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  const r = run(s, { env: { FAKE_CLONE: "fail" } });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /could not copy the layout main: \{"error":"no layout main"\}/);
  assert.deepEqual(readdirSync(s.d("app/layouts")), ["main.json"]);
});

test("a copied layout without the Spaces block is left as the app made it", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  const r = run(s, { env: { FAKE_CLONE: "other" } });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /could not put the mod in .*projects\.json; delete that file/);
  assert.deepEqual(readdirSync(s.d("app/layouts")).sort(), ["main.json", "projects.json"]);
  assert.equal(readFileSync(s.d("app/layouts/projects.json"), "utf8"), "{}\n");
  assert.equal(readFileSync(s.d("app/layouts/main.json"), "utf8"), mainJSON);
});

test("a script cut off before its last line does nothing", t => {
  const s = setup();
  t.after(() => rmSync(s.root, { recursive: true }));
  const r = run(s, { pipe: true, input: script.slice(0, script.lastIndexOf("main \"$@\"")) });
  assert.equal(r.status, 0, r.stderr);
  assert.equal(r.stdout + r.stderr + r.calls, "");
  assert.deepEqual(snapshot(s.d("app")), { [s.d("app/layouts/main.json")]: mainJSON, [s.d("app/shared.json")]: "{}\n" });
});
