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
    export const agents = () => app.agents, spaces = () => app.spaces, shared = k => app[slot(k)], setShared = (k, v) => { app[slot(k)] = v; },
    run = (...c) => app.runs.push(c), notify = n => app.notes.push(n.body), openOverlay = o => app.opened.push(o), closeOverlay = () => app.closed++,
    props = () => app.props, layout = () => app.layout, checking = () => app.checking, theme = () => ({ working: "W", blocked: "B" });`,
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
  Object.assign(app, { list, labels, spaces, props, agents: [], runs: [], notes: [], opened: [], scrolls: [], saves: 0, closed: 0,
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
  click(menu, "projects-item-2");
  assert.equal(app.list.length, 2);
  click(menu, "projects-item-2");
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
  assert.deepEqual(find(view, "label-w1").kids, ["urgent"]);
  assert.deepEqual(find(view, "label-w1").calls.tooltip, ["urgent"]);
  assert.ok(find(view, "label-w1").calls.max_w);
  // It shrinks, or a long one runs out of a narrow sidebar, but only after the branch; rows without one stay as they were.
  assert.ok(find(view, "label-w1").calls.min_w);
  assert.ok(!find(view, "label-w1").calls.flex_none);
  const branchShrinks = id => walk(find(view, `space-${id}`)).some(n => n.calls.flex_shrink);
  assert.deepEqual([branchShrinks("w1"), branchShrinks("w2")], [true, false]);
  assert.equal(find(view, "label-w2"), undefined);
  assert.deepEqual(find(view, "label-w3").kids, ["free"]); // No project
  const none = start([], [sp("w1")], {}, { w1: "solo" });
  assert.deepEqual(find(none, "label-w1").kids, ["solo"]); // no projects at all
  const broken = start([{ name: "a", spaces: ["w1"] }], [sp("w1")], {}, ["urgent"]);
  assert.equal(find(broken, "label-w1"), undefined);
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
