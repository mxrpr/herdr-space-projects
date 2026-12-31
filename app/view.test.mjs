// Tests of the mod's sidebar and menus with stubs for the app's modules: node --test app/view.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { cpSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// An element keeps its children and the arguments of every other call: el.calls.on_click[0].
const el = () => {
  const node = { calls: {}, kids: [] };
  const self = new Proxy(node, { get: (_, key) => key in node ? node[key] : (...args) => {
    if (key === "when") { if (args[0]) args[1](self); }
    else if (key === "child") node.kids.push(args[0]);
    else if (key === "children") node.kids.push(...args[0]);
    else node.calls[key + (typeof args[0] === "string" && key.startsWith("on_") ? ":" + args[0] : "")] = args;
    return self;
  } });
  return self;
};
const app = globalThis.app = { el };
const dir = mkdtempSync(join(tmpdir(), "projects-"));
process.on("exit", () => rmSync(dir, { recursive: true, force: true }));
cpSync(new URL("./mods/projects", import.meta.url), dir, { recursive: true });
writeFileSync(join(dir, "package.json"), '{ "type": "module" }');
for (const [name, code] of Object.entries({
  "gpui-kit": "export class View {} export const { el: div, el: svg } = app;",
  // An input keeps its text and handlers: app.input.text = "x"; app.input.handlers.submit().
  "gpui-base": `export const { el: h_flex, el: v_flex } = app; export const Input = { new: app.el };
    export const InputState = { new: ({ value }) => app.input = { text: value, handlers: {}, on(e, f) { this.handlers[e] = f; },
      value() { return this.text; }, focus() {} } };
    export const ScrollHandle = { new: () => ({ scroll_to_item: i => app.scrolls.push(i) }) };`,
  herdr: `function slot(k) {
      const name = { "projects.list": "list", "projects.labels": "labels" }[k];
      if (!name) throw new Error("unknown shared key " + k);
      return name;
    }
    export const agents = () => app.agents, terminals = () => app.terminals, spaces = () => app.spaces, shared = k => app[slot(k)], setShared = (k, v) => { app[slot(k)] = v; },
    run = (...c) => app.runs.push(c), notify = n => app.notes.push(n.body), openOverlay = o => app.opened.push(o), closeOverlay = () => app.closed++,
    props = () => app.props, layout = () => app.layout, checking = () => app.checking, theme = () => ({ working: "W", blocked: "B", ansi1: "RED", ansi4: "BLUE", border: "BORDER", muted: "MUTED", dim: "DIM", foreground: "FG" });`,
})) {
  const at = join(dir, "node_modules", name);
  mkdirSync(at, { recursive: true });
  writeFileSync(join(at, "package.json"), '{ "type": "module", "exports": "./index.js" }');
  writeFileSync(join(at, "index.js"), code);
}
const { default: Projects } = await import(pathToFileURL(join(dir, "main.js")));

const cx = { notify() {}, stop_propagation() {}, focus_handle: () => ({ focus() {} }) };
const sp = (id, more = {}) => ({ id, name: id, machine: null, branch: null, active: false, ...more });
const start = (list, spaces, props = {}, labels = undefined) => {
  const store = {};
  globalThis.localStorage = { getItem: k => store[k] ?? null, setItem: (k, v) => { store[k] = v; app.saves++; } };
  Object.assign(app, { list, labels, spaces, props, agents: [], terminals: [], runs: [], notes: [], opened: [], scrolls: [], saves: 0, closed: 0,
    layout: null, checking: false, input: null });
  const view = new Projects();
  view.init({}, cx);
  return view;
};
const walk = node => typeof node === "string" ? [] : [node, ...node.kids.flatMap(walk)];
const find = (view, id) => walk(view.render()).find(n => n.calls.id?.[0] === id);
// Everything drawn or announced: text children, tooltips and accessibility labels.
const texts = view => walk(view.render())
  .flatMap(n => [...n.kids.filter(k => typeof k === "string"), ...(n.calls.tooltip ?? []), ...(n.calls.accessibility_label ?? [])]);
const narrow = { id: "root", children: [{ id: "sidebar", size: { px: 100 } }] };
const click = (view, id) => find(view, id).calls.on_click[0]({}, cx);
const drag = (view, from, to) => {
  find(view, from).calls["on_mouse_down:left"][1]({}, cx);
  find(view, to).calls["on_mouse_up:left"][1]({}, cx);
};

test("a drop puts the space in the project and on the side it was dragged to", () => {
  const view = start([{ name: "a", spaces: ["w1", "w2"] }, { name: "b", spaces: ["w3", "w4"] }], ["w1", "w2", "w3", "w4"].map(id => sp(id)));
  drag(view, "space-w1", "space-w3"); // down: after w3
  assert.deepEqual(app.list.map(p => p.spaces), [["w2"], ["w3", "w4", "w1"]]);
  assert.deepEqual(app.runs, [["space.move", { id: "w1", index: 3 }]]);
  app.runs = [];
  app.spaces = ["w2", "w3", "w1", "w4"].map(id => sp(id));
  drag(view, "space-w4", "space-w3"); // up: before w3
  assert.deepEqual(app.runs, [["space.move", { id: "w4", index: 2 }]]);
  drag(view, "space-w2", "space-w2"); // no drag: select
  assert.deepEqual(app.runs[1], ["space.select", { id: "w2" }]);
});

test("a drop on a space of another machine only joins its project", () => {
  const view = start([{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["v1"] }], [sp("w1"), sp("v1", { machine: "vps" })]);
  drag(view, "space-w1", "space-v1");
  assert.deepEqual(app.list.map(p => p.spaces), [[], ["v1", "w1"]]);
  assert.deepEqual(app.runs, []);
});

test("an edit on an invalid saved list keeps it and says why", () => {
  const bad = { not: "a list" };
  const view = start(bad, [sp("w1"), sp("w2")]);
  drag(view, "space-w1", "space-w2");
  assert.equal(app.list, bad);
  assert.match(app.notes[0], /not valid/);
});

test("delete asks first, and keeps the other projects", () => {
  const menu = start([{ name: "a" }, { name: "b" }], [], { menu: "project", project: "a" });
  click(menu, "projects-item-3");
  assert.equal(app.list.length, 2);
  click(menu, "projects-item-3");
  assert.deepEqual(app.list, [{ name: "b" }]);
});

test("the list scrolls when the active space changes or shows again, not when a fold moves it", () => {
  const list = [{ name: "a", spaces: ["w1", "w2"] }, { name: "b", spaces: ["w3", "w4"] }];
  const spaces = active => ["w1", "w2", "w3", "w4"].map(id => sp(id, { active: id === active }));
  const view = start(list, spaces("w4"));
  view.render();
  assert.deepEqual(app.scrolls, [5]);
  click(view, "project-0"); // fold the project above
  view.render();
  assert.deepEqual(app.scrolls, [5]);
  click(view, "project-1"); // hide the active space, then show it again
  view.render();
  assert.deepEqual(app.scrolls, [5]);
  click(view, "project-1");
  view.render();
  assert.deepEqual(app.scrolls, [5, 3]);
  app.spaces = spaces("w3");
  view.render();
  assert.deepEqual(app.scrolls, [5, 3, 1]); // the first of its project: scrolls to the heading's child
});

test("a space's sign: blocked wins, in its color; with none the tree line runs on to the name", () => {
  const view = start([{ name: "a", spaces: ["w1", "w2", "w3"] }], [sp("w1"), sp("w2"), sp("w3")]);
  app.agents = [{ space: "w1", status: "working" }, { space: "w1", status: "blocked" }, { space: "w2", status: "working" }];
  const sign = id => walk(find(view, `space-${id}`)).filter(n => n.kids.some(k => k === "!" || k === "●"))
    .map(n => [n.kids[0], n.calls.text_color[0]]);
  const line = id => walk(find(view, `space-${id}`)).find(n => n.calls.w).calls.w[0];
  assert.deepEqual(sign("w1"), [["!", "B"]]);
  assert.deepEqual(sign("w2"), [["●", "W"]]);
  assert.deepEqual(sign("w3"), []);
  assert.deepEqual([line("w1"), line("w2"), line("w3")], [14, 14, 30]);
});

test("an invalid list still offers the label and the space options, by mouse and by keys, under its error", () => {
  const sidebar = start({}, [sp("w1")]);
  find(sidebar, "space-w1").calls["on_mouse_down:right"][1]();
  assert.ok(app.opened[0].height >= 12 + 2 * 31 + 9 + 7 * 20, `${app.opened[0].height} px leaves no room for the error`);
  const menu = start({}, [sp("w1")], { menu: "space", space: "w1" });
  const shown = texts(menu);
  assert.ok(shown.some(s => /not valid.*projects\.list/.test(s)));
  assert.ok(!shown.includes("No project"));
  assert.deepEqual(["projects-item-0", "projects-item-1"].map(id => walk(find(menu, id)).flatMap(n => n.kids).filter(k => typeof k === "string")),
    [["Label…"], ["Space options…"]]);
  click(menu, "projects-item-0");
  click(menu, "projects-item-1");
  assert.deepEqual(app.opened.map(o => [o.mod, o.props.dialog ?? o.props.menu, o.props.space]),
    [["projects", "label", "w1"], ["sheet-side", "space", "w1"]]);
  const keys = start({}, [sp("w1")], { menu: "space", space: "w1" });
  for (const key of ["down", "enter"]) find(keys, "projects-menu").calls.on_key_down[0]({ key }, cx);
  assert.deepEqual(app.opened.map(o => [o.mod, o.props.dialog ?? o.props.menu, o.props.space]),
    [["sheet-side", "space", "w1"]]);
  assert.deepEqual(app.list, {});
});

test("the space menu offers Label… before Space options…, under one separator, and fits its rows", () => {
  const sidebar = start([{ name: "a", spaces: ["w1"] }, { name: "b" }], [sp("w1")]);
  find(sidebar, "space-w1").calls["on_mouse_down:right"][1]();
  assert.equal(app.opened[0].height, 12 + 31 * 6 + 24 + 9);
  const menu = start([{ name: "a", spaces: ["w1"] }, { name: "b" }], [sp("w1")], { menu: "space", space: "w1" });
  const label = i => walk(find(menu, `projects-item-${i}`)).flatMap(n => n.kids).filter(k => typeof k === "string");
  assert.deepEqual([4, 5].map(label), [["Label…"], ["Space options…"]]);
  const separators = walk(menu.render()).filter(n => n.calls.h?.[0] === 1);
  assert.equal(separators.length, 1);
  click(menu, "projects-item-4");
  assert.deepEqual(app.opened.map(o => [o.mod, o.kind, o.props.dialog, o.props.space]), [["projects", "dialog", "label", "w1"]]);
  assert.equal(app.closed, 1);
});

const dialog = (props, labels, list = [{ name: "a", spaces: ["w1"] }]) => start(list, [sp("w1"), sp("w2")], props, labels);
const save = (view, text) => {
  app.input.text = text;
  click(view, "dialog-save");
};

test("the label dialog starts with the label, saves the trimmed text, removes it when empty and keeps the others", () => {
  const view = dialog({ dialog: "label", space: "w1" }, { w1: "old", w9: "closed" });
  assert.ok(texts(view).includes("Label"));
  assert.equal(app.input.text, "old");
  save(view, "  urgent ");
  assert.deepEqual(app.labels, { w1: "urgent", w9: "closed" });
  assert.equal(app.closed, 1);
  assert.deepEqual(app.list, [{ name: "a", spaces: ["w1"] }]);
  assert.deepEqual(app.runs, []); // a label moves no space
  const empty = dialog({ dialog: "label", space: "w1" }, { w1: "old", w9: "closed" });
  app.input.text = " ";
  app.input.handlers.submit({}, cx);
  assert.deepEqual(app.labels, { w9: "closed" });
  assert.equal(app.closed, 1);
});

test("the label dialog works with an invalid project list and no labels yet", () => {
  const view = dialog({ dialog: "label", space: "w2" }, undefined, { bad: true });
  assert.equal(app.input.text, "");
  save(view, "x");
  assert.deepEqual(app.labels, { w2: "x" });
  assert.deepEqual(app.list, { bad: true });
});

test("a refused label keeps the dialog open with its reason, and a bad stored value is not overwritten", () => {
  const view = dialog({ dialog: "label", space: "w1" }, { w1: "old" });
  save(view, "x".repeat(21));
  assert.ok(texts(view).includes("The label is longer than 20 characters."));
  assert.deepEqual([app.labels, app.closed], [{ w1: "old" }, 0]);
  app.input.handlers.change({}, cx);
  assert.ok(!texts(view).includes("The label is longer than 20 characters."));
  const bad = ["urgent"];
  const broken = dialog({ dialog: "label", space: "w1" }, bad);
  save(broken, "x");
  assert.equal(app.labels, bad);
  assert.deepEqual(app.labels, ["urgent"]);
  assert.ok(texts(broken).some(s => /not valid.*projects\.labels/.test(s)));
  assert.equal(app.closed, 0);
  find(broken, "projects-dialog").calls.on_key_down[0]({ key: "escape" }, cx);
  assert.equal(app.closed, 1);
});

test("the new project dialog creates the project with its space, and keeps a refused name open", () => {
  const view = dialog({ dialog: "new", space: "w2" }, { w2: "keep" });
  assert.ok(texts(view).includes("New project"));
  save(view, "a");
  assert.ok(texts(view).includes('A project named "a" already exists.'));
  assert.equal(app.closed, 0);
  save(view, " b ");
  assert.deepEqual(app.list, [{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }]);
  assert.deepEqual(app.labels, { w2: "keep" });
  assert.equal(app.closed, 1);
});

test("a label shows as a chip after the space's name, with its full text as tooltip, and only where set", () => {
  const view = start([{ name: "a", spaces: ["w1", "w2"] }], [sp("w1", { branch: "fix" }), sp("w2"), sp("w3")],
    {}, { w1: "urgent", w3: "free", w2: " " });
  const kids = id => find(view, `space-${id}`).kids[0].kids.map(k => k.calls.id?.[0] ?? k.kids.find(c => typeof c === "string") ?? "");
  assert.deepEqual(kids("w1").slice(-3), ["w1", "label-w1", ""]);
  const chip = id => find(view, `label-${id}`).kids.map(k => [k.calls.id?.[0] ?? null, k.kids.filter(c => typeof c === "string")]);
  assert.deepEqual(chip("w1"), [[null, ["urgent"]], ["unlabel-w1", []]]);
  assert.deepEqual(find(view, "label-w1").kids[0].calls.tooltip, ["urgent"]);
  assert.ok(find(view, "unlabel-w1").calls.flex_none); // the × is never cut
  assert.ok(find(view, "label-w1").calls.max_w);
  // It shrinks, or a long one runs out of a narrow sidebar, but only after the branch; rows without one stay as they were.
  assert.ok(find(view, "label-w1").calls.min_w);
  assert.ok(!find(view, "label-w1").calls.flex_none);
  const branchShrinks = id => walk(find(view, `space-${id}`)).some(n => n.calls.flex_1);
  assert.deepEqual([branchShrinks("w1"), branchShrinks("w2")], [true, false]);
  assert.equal(find(view, "label-w2"), undefined);
  assert.equal(find(view, "unlabel-w2"), undefined);
  assert.deepEqual(chip("w3")[0], [null, ["free"]]); // No project
  const none = start([], [sp("w1")], {}, { w1: "solo" });
  assert.deepEqual(find(none, "label-w1").kids[0].kids, ["solo"]); // no projects at all
  const broken = start([{ name: "a", spaces: ["w1"] }], [sp("w1")], {}, ["urgent"]);
  assert.equal(find(broken, "label-w1"), undefined);
  assert.equal(find(broken, "unlabel-w1"), undefined);
});

test("an agent's steps show after the space's name, before its label, and in the rail's tooltip", () => {
  const view = start([{ name: "a", spaces: ["w1", "w2"] }], [sp("w1"), sp("w2"), sp("w3")], {}, { w1: "urgent" });
  app.agents = [{ space: "w1", address: "t1" }, { space: "w3", address: "t3" }];
  app.terminals = [{ address: "t1", labels: { "projects.steps": "3/7" } }, { address: "t2", labels: { "projects.steps": "1/2" } },
    { address: "t3", labels: { "projects.steps": "2/5" } }];
  const kids = id => find(view, `space-${id}`).kids[0].kids.map(k => k.calls.id?.[0] ?? k.kids.find(c => typeof c === "string") ?? "");
  assert.deepEqual(kids("w1").slice(-4), ["w1", "steps-w1", "label-w1", ""]);
  const steps = find(view, "steps-w1");
  assert.deepEqual([steps.kids, steps.calls.tooltip, steps.calls.text_size], [["3/7"], ["3 of 7 steps done"], [11.5]]);
  assert.ok(steps.calls.flex_none);
  assert.equal(find(view, "steps-w2"), undefined); // t2's label has no agent
  assert.deepEqual(find(view, "steps-w3").kids, ["2/5"]); // No project
  app.layout = narrow;
  assert.deepEqual(find(view, "space-w1").calls.tooltip, ["a / w1 · urgent · 3/7 steps"]);
  assert.deepEqual(find(view, "space-w1").calls.accessibility_label, ["a / w1 · urgent · 3/7 steps"]);
  assert.deepEqual(find(view, "space-w2").calls.tooltip, ["a / w2"]);
});

test("the × in a chip removes only that label, without selecting or dragging the space", () => {
  const view = start([{ name: "a", spaces: ["w1", "w2"] }], [sp("w1"), sp("w2")], {}, { w1: "urgent", w2: "later", w9: "closed" });
  const x = find(view, "unlabel-w1").calls;
  assert.deepEqual([x.accessibility_label, x.tooltip], [["Remove label"], ["Remove label"]]);
  let stopped = 0;
  x["on_mouse_down:left"][1]({}, { ...cx, stop_propagation: () => stopped++ });
  assert.equal(stopped, 1);
  assert.equal(x["on_mouse_up:left"], undefined); // a drop on the row still works
  x.on_click[0]({}, cx);
  assert.deepEqual(app.labels, { w2: "later", w9: "closed" });
  assert.deepEqual([app.runs, app.notes, app.list], [[], [], [{ name: "a", spaces: ["w1", "w2"] }]]);
  assert.equal(find(view, "label-w1"), undefined);
  assert.ok(find(view, "label-w2"));
});

test("the × doesn't overwrite labels that turned invalid since they were drawn, and says why", () => {
  const view = start([], [sp("w1")], {}, { w1: "urgent" });
  const x = find(view, "unlabel-w1").calls;
  const bad = ["urgent"];
  app.labels = bad;
  x.on_click[0]({}, cx);
  assert.equal(app.labels, bad);
  assert.deepEqual(app.labels, ["urgent"]);
  assert.match(app.notes[0], /not valid.*projects\.labels/);
});


test("a new project with a deleted one's name starts open", () => {
  const view = start([{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }], [sp("w1"), sp("w2"), sp("w3")]);
  click(view, "project-0");
  click(view, "project-1");
  click(view, "project--1"); // No project
  assert.equal(find(view, "space-w1"), undefined);
  const saves = app.saves;
  view.render();
  assert.equal(app.saves, saves); // nothing dropped, nothing saved
  for (const value of [undefined, { bad: true }]) { // not loaded yet, invalid: the folds stay
    app.list = value;
    view.render();
  }
  app.list = [{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }];
  assert.equal(find(view, "space-w1"), undefined);
  app.list = [{ name: "b", spaces: ["w2"] }];
  view.render();
  assert.deepEqual(JSON.parse(localStorage.getItem("projects.folded")), ["b", null]);
  app.list = [{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }];
  assert.ok(find(view, "space-w1"));
  assert.equal(find(view, "space-w2"), undefined);
  assert.equal(find(view, "space-w3"), undefined);
});

test("a check run doesn't save the folds", () => {
  const view = start([{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }], [sp("w1"), sp("w2")]);
  click(view, "project-0");
  app.checking = true;
  app.list = [{ name: "b", spaces: ["w2"] }];
  view.render();
  click(view, "project-0");
  assert.equal(app.saves, 1);
});

test("names, branches and machines are shown without hidden characters", () => {
  const list = [{ name: "a\u202eb", spaces: ["w1"] }];
  const spaces = [sp("w1", { name: "\u202ex\u2028y", branch: "f\u202eg", machine: "v\u2066ps" })];
  const labels = { w1: "u\u202ergent\u0007" };
  const hidden = /[\p{Cc}\p{Bidi_Control}\p{Zl}\p{Zp}]/u;
  const wide = start(list, spaces, {}, labels);
  assert.deepEqual(texts(wide).filter(s => hidden.test(s)), []);
  assert.ok(texts(wide).includes("ab"));
  assert.ok(texts(wide).includes("xy"));
  assert.ok(texts(wide).includes("vps · fg"));
  assert.ok(texts(wide).includes("urgent"));
  const menu = start(list, spaces, { menu: "space", space: "w1" });
  assert.deepEqual(texts(menu).filter(s => hidden.test(s)), []);
  assert.ok(texts(menu).includes("ab"));
  const rail = start(list, spaces, {}, labels);
  app.layout = narrow;
  assert.deepEqual(texts(rail).filter(s => hidden.test(s)), []);
  assert.ok(texts(rail).includes("ab / xy · urgent · vps"));
  assert.ok(texts(rail).includes("X"));
});

test("the rail's tooltip and label name the project and the machine of a remote space", () => {
  const view = start([{ name: "a", spaces: ["w1", "v1"] }], [sp("w1"), sp("v1", { machine: "vps" })]);
  app.layout = narrow;
  const cell = id => find(view, `space-${id}`).calls;
  assert.deepEqual([cell("w1").tooltip, cell("w1").accessibility_label], [["a / w1"], ["a / w1"]]);
  assert.deepEqual([cell("v1").tooltip, cell("v1").accessibility_label], [["a / v1 · vps"], ["a / v1 · vps"]]);
  app.labels = { w1: "urgent", v1: "later" };
  assert.deepEqual([cell("w1").tooltip, cell("w1").accessibility_label], [["a / w1 · urgent"], ["a / w1 · urgent"]]);
  assert.deepEqual([cell("v1").tooltip, cell("v1").accessibility_label], [["a / v1 · later · vps"], ["a / v1 · later · vps"]]);
});

test("icon-only controls have an accessibility label", () => {
  const view = start([{ name: "a" }], []);
  assert.deepEqual(find(view, "projects-new-project").calls.accessibility_label, ["New project"]);
  assert.deepEqual(find(view, "projects-new-space").calls.accessibility_label, ["New space"]);
  const menu = start([{ name: "a" }], [], { menu: "project", project: "a" });
  assert.deepEqual(find(menu, "swatch-red").calls.accessibility_label, ["red"]);
});

const PALETTE = ["default", "red", "orange", "yellow", "green", "teal", "blue", "purple", "gray"];
// The swatches with the check mark: its inner square then has a child.
const checked = view => PALETTE.filter(name => find(view, `swatch-${name}`).kids[0].kids.length === 1);
const keyDown = (view, key) => {
  let stopped = 0;
  find(view, "projects-dialog").calls.on_key_down[0]({ key }, { ...cx, stop_propagation: () => stopped++ });
  return stopped;
};

test("the label dialog starts with the saved color; a swatch only picks it, Save keeps text and color", () => {
  const view = dialog({ dialog: "label", space: "w1" }, { w1: { text: "urgent", color: "blue" }, w2: "later" });
  assert.equal(app.input.text, "urgent");
  assert.deepEqual(checked(view), ["blue"]);
  find(view, "swatch-red").calls.on_click[0]({}, cx);
  assert.deepEqual(checked(view), ["red"]);
  assert.deepEqual([app.labels.w1, app.closed], [{ text: "urgent", color: "blue" }, 0]); // nothing saved yet
  save(view, "now");
  assert.deepEqual(app.labels, { w1: { text: "now", color: "red" }, w2: "later" });
  const plain = dialog({ dialog: "label", space: "w2" }, { w1: { text: "urgent", color: "blue" }, w2: "later" });
  assert.deepEqual(checked(plain), ["default"]);
  find(plain, "swatch-default").calls.on_click[0]({}, cx);
  save(plain, "later");
  assert.deepEqual(app.labels, { w1: { text: "urgent", color: "blue" }, w2: "later" }); // the default stays plain text
  const cancel = dialog({ dialog: "label", space: "w1" }, { w1: "urgent" });
  find(cancel, "swatch-red").calls.on_click[0]({}, cx);
  click(cancel, "dialog-cancel");
  assert.deepEqual([app.labels, app.closed], [{ w1: "urgent" }, 1]);
});

test("the label dialog is taller than the new project dialog, for its color row", () => {
  const menu = start([{ name: "a", spaces: ["w1"] }], [sp("w1")], { menu: "space", space: "w1" });
  click(menu, "projects-item-3"); // Label…
  click(menu, "projects-item-2"); // New project…
  assert.deepEqual(app.opened.map(o => [o.props.dialog, o.height]), [["label", 277], ["new", 230]]);
});

test("up and down in the label dialog move the color and wrap; the new project dialog leaves them alone", () => {
  const view = dialog({ dialog: "label", space: "w1" }, { w1: { text: "x", color: "purple" } });
  assert.equal(keyDown(view, "down"), 1);
  assert.deepEqual(checked(view), ["gray"]);
  keyDown(view, "down");
  assert.deepEqual(checked(view), ["default"]);
  assert.equal(keyDown(view, "up"), 1);
  assert.deepEqual(checked(view), ["gray"]);
  assert.equal(keyDown(view, "left"), 0); // left and right stay with the text
  assert.deepEqual(checked(view), ["gray"]);
  app.input.handlers.submit({}, cx);
  assert.deepEqual(app.labels, { w1: { text: "x", color: "gray" } });
  const fresh = dialog({ dialog: "label", space: "w1" }, undefined);
  keyDown(fresh, "up");
  assert.deepEqual(checked(fresh), ["gray"]);
  const project = dialog({ dialog: "new", space: null });
  assert.equal(find(project, "swatch-red"), undefined);
  assert.deepEqual(["up", "down"].map(key => keyDown(project, key)), [0, 0]);
  assert.equal(keyDown(project, "escape"), 1);
  assert.equal(app.closed, 1);
});

test("a colored chip has its text and border in the color, the × stays dim, and the × removes it", () => {
  const view = start([], [sp("w1"), sp("w2")], {}, { w1: { text: "urgent", color: "red" }, w2: "later" });
  const colors = id => [find(view, `label-${id}`).calls.text_color[0], find(view, `label-${id}`).calls.border_color[0]];
  assert.deepEqual([colors("w1"), colors("w2")], [["RED", "RED"], ["MUTED", "BORDER"]]);
  assert.deepEqual(find(view, "unlabel-w1").calls.text_color, ["DIM"]);
  assert.deepEqual(find(view, "label-w1").kids[0].calls.tooltip, ["urgent"]);
  find(view, "unlabel-w1").calls.on_click[0]({}, cx);
  assert.deepEqual(app.labels, { w2: "later" });
  app.layout = narrow;
  assert.deepEqual(find(view, "space-w2").calls.tooltip, ["w2 · later"]);
});

test("the project menu's swatches still set the color, by mouse and by keys, with the saved one checked", () => {
  const list = [{ name: "a", color: "blue" }, { name: "b" }];
  const menu = start(list, [], { menu: "project", project: "a" });
  assert.deepEqual(checked(menu), ["blue"]);
  find(menu, "swatch-red").calls.on_click[0]({}, cx);
  assert.deepEqual(app.list, [{ name: "a", color: "red" }, { name: "b" }]);
  const keys = start(list, [], { menu: "project", project: "a" });
  const key = k => find(keys, "projects-menu").calls.on_key_down[0]({ key: k }, cx);
  key("down"); // Rename…
  key("down"); // the swatches
  key("right");
  assert.ok(find(keys, "swatch-default").calls.border_1);
  assert.equal(find(keys, "swatch-red").calls.border_1, undefined);
  key("up"); // off the row: no outline
  assert.equal(find(keys, "swatch-default").calls.border_1, undefined);
  key("down");
  key("right");
  key("enter");
  assert.deepEqual(app.list, [{ name: "a", color: "red" }, { name: "b" }]);
});

const itemText = (view, i) => walk(find(view, `projects-item-${i}`)).flatMap(n => n.kids).filter(k => typeof k === "string");

test("the project menu offers Rename… after the moves and above the swatches, and fits its rows", () => {
  const list = [{ name: "a" }, { name: "b" }, { name: "c" }];
  const sidebar = start(list, []);
  for (const i of [0, 1]) find(sidebar, `project-${i}`).calls["on_mouse_down:right"][1]();
  assert.deepEqual(app.opened.map(o => o.height), [12 + 31 * 3 + 33 + 9, 12 + 31 * 4 + 33 + 9]);
  const menu = start(list, [], { menu: "project", project: "b" });
  assert.deepEqual([0, 1, 2].map(i => itemText(menu, i)), [["Move up"], ["Move down"], ["Rename…"]]);
  assert.ok(find(menu, "projects-swatches"));
  assert.deepEqual(itemText(menu, 4), ["Delete project"]);
  click(menu, "projects-item-2");
  assert.deepEqual(app.opened.map(o => [o.mod, o.kind, o.props.dialog, o.props.project, o.height]),
    [["projects", "dialog", "rename", "b", 230]]);
  assert.equal(app.closed, 1);
});

const renameDialog = (list, project, labels) => start(list, [sp("w1"), sp("w2")], { dialog: "rename", project }, labels);

test("rename keeps the project's place, color, spaces and other fields, and the labels", () => {
  // w2 before w1 in the sidebar, the other way round in the app: a reorder would move one.
  const list = [{ name: "a", spaces: ["w2"] }, { name: "b", color: "red", spaces: ["w1"], icon: "x" }, { name: "c" }];
  const view = renameDialog(list, "b", { w2: "keep" });
  assert.ok(texts(view).includes("Rename project"));
  assert.equal(app.input.text, "b");
  save(view, " d ");
  assert.deepEqual(app.list, [{ name: "a", spaces: ["w2"] }, { name: "d", color: "red", spaces: ["w1"], icon: "x" }, { name: "c" }]);
  assert.deepEqual([app.labels, app.runs, app.closed], [{ w2: "keep" }, [], 1]);
});

test("a refused new name keeps the rename dialog open with its reason; an unchanged one is no error", () => {
  const list = [{ name: "a" }, { name: "b" }];
  const view = renameDialog(list, "a");
  for (const [text, error] of [["b", 'A project named "b" already exists.'], ["", "The name is empty."],
    ["x\u202ey", "The name has bidi controls or line separators."]]) {
    save(view, text);
    assert.ok(texts(view).includes(error), error);
    assert.deepEqual([app.list, app.closed], [list, 0]);
  }
  save(view, "a");
  assert.deepEqual([app.list, app.closed], [list, 1]);
  // A saved name with characters a new one can't have is prefilled as it is, and saves unchanged.
  for (const name of ["x\u202ey", "x\ufeff"]) {
    const odd = [{ name }, { name: "x" }];
    const dialog = renameDialog(odd, name);
    assert.equal(app.input.text, name);
    click(dialog, "dialog-save");
    assert.deepEqual([app.list, app.closed, app.input.text], [odd, 1, name], JSON.stringify(name));
  }
});

test("a folded project stays folded after a rename, and its old name starts open when made again", () => {
  const view = start([{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }], [sp("w1"), sp("w2")]);
  click(view, "project-0"); // fold a
  app.list = [{ name: "c", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }];
  assert.equal(find(view, "space-w1"), undefined);
  assert.deepEqual(JSON.parse(localStorage.getItem("projects.folded")), ["c"]);
  app.list = [...app.list, { name: "a", spaces: [] }];
  view.render();
  app.list = [{ name: "c", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }, { name: "a", spaces: ["w3"] }];
  app.spaces = [sp("w1"), sp("w2"), sp("w3")];
  assert.ok(find(view, "space-w3"));
  assert.equal(find(view, "space-w1"), undefined);
});

test("a delete, an add, a reorder or a missing or invalid list in between is not taken for a rename", () => {
  const two = [{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w2"] }];
  const folds = (steps, check) => {
    const view = start(two, [sp("w1"), sp("w2"), sp("w3")]);
    click(view, "project-0"); // fold a
    for (const step of steps) { app.list = step; view.render(); }
    check();
  };
  const stored = () => JSON.parse(localStorage.getItem("projects.folded"));
  folds([[{ name: "b" }], [{ name: "b" }, { name: "c" }]], () => assert.deepEqual(stored(), [])); // delete a, add c
  folds([[{ name: "b" }, { name: "a" }]], () => assert.deepEqual(stored(), ["a"])); // reorder
  for (const gap of [undefined, { bad: true }])
    folds([gap, [{ name: "c" }, { name: "b" }]], () => assert.deepEqual(stored(), []));
});

test("a rename during a check run doesn't save the folds", () => {
  const view = start([{ name: "a", spaces: ["w1"] }, { name: "b" }], [sp("w1")]);
  click(view, "project-0");
  app.checking = true;
  app.list = [{ name: "c", spaces: ["w1"] }, { name: "b" }];
  assert.equal(find(view, "space-w1"), undefined); // still folded, in memory
  assert.deepEqual([app.saves, JSON.parse(localStorage.getItem("projects.folded"))], [1, ["a"]]);
});
