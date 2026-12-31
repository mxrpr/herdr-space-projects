// Tests of the Projects mod's logic: node --test app/model.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  PALETTE, addProject, apply, checkName, checkNewName, clean, colorOf, group, labelOf, moveSpace, moves, projectStatus, readFolded,
  readList, removeProject, renameProject, followRename, setColor, setLabel, shiftProject, spaceStatus, stepsOf, tail, targetOrder,
} from "./mods/projects/model.js";

const sp = (id, machine = null, more = {}) => ({ id, name: id, machine, branch: null, ...more });
const ids = groups => groups.map(g => [g.project?.name ?? null, g.spaces.map(s => s.id)]);
const frozen = () => Object.freeze([
  Object.freeze({ name: "app", color: "blue", spaces: Object.freeze(["w1", "w2"]) }),
  Object.freeze({ name: "web", spaces: Object.freeze(["w3"]) }),
]);

test("group keeps project order and the app's order inside a group", () => {
  const list = [{ name: "b", spaces: ["w3", "w1"] }, { name: "a", spaces: ["w2"] }];
  assert.deepEqual(ids(group(list, [sp("w1"), sp("w2"), sp("w3"), sp("w4")])),
    [["b", ["w1", "w3"]], ["a", ["w2"]], [null, ["w4"]]]);
});

test("group skips unknown ids, shows empty projects and leaves out an empty No project", () => {
  const list = [{ name: "a", spaces: ["gone", "w1"] }, { name: "b" }];
  assert.deepEqual(ids(group(list, [sp("w1")])), [["a", ["w1"]], ["b", []]]);
});

test("a space listed twice belongs to the first project", () => {
  const list = [{ name: "a", spaces: ["w1"] }, { name: "b", spaces: ["w1", "w2"] }];
  assert.deepEqual(ids(group(list, [sp("w1"), sp("w2")])), [["a", ["w1"]], ["b", ["w2"]]]);
});

test("with no projects all spaces are in No project", () => {
  assert.deepEqual(ids(group([], [sp("w1"), sp("w2")])), [[null, ["w1", "w2"]]]);
});

test("project status: working, else blocked, else done; only its own spaces count", () => {
  const set = new Set(["w1", "w2"]);
  const a = (space, status) => ({ space, status });
  assert.equal(projectStatus(set, [a("w1", "blocked"), a("w2", "working")]), "working");
  assert.equal(projectStatus(set, [a("w1", "blocked"), a("w2", "done"), a("w9", "working")]), "blocked");
  assert.equal(projectStatus(set, [a("w1", "idle"), a("w9", "blocked")]), "done");
  assert.equal(projectStatus(set, []), "done");
});

test("space status: blocked wins over working in one space", () => {
  const ag = [{ space: "w1", status: "working" }, { space: "w1", status: "blocked" }, { space: "w2", status: "working" }, { space: "w3", status: "done" }];
  assert.equal(spaceStatus("w1", ag), "blocked");
  assert.equal(spaceStatus("w2", ag), "working");
  assert.equal(spaceStatus("w3", ag), null);
  assert.equal(spaceStatus("w4", ag), null);
});

test("stepsOf adds up the steps of the agents in a space and ignores odd labels and terminals without an agent", () => {
  const ag = [{ space: "w1", address: "t1" }, { space: "w1", address: "t2" }, { space: "w2", address: "t3" }, { space: "w3", address: "t5" },
    { space: "w4", address: "t6" }, { space: "w4", address: "t7" }, { space: "w4", address: "t8" }, { space: "w4", address: "t9" },
    { space: "w4", address: "t10" }];
  const steps = v => ({ "projects.steps": v });
  const terms = [{ address: "t1", labels: steps("3/7") }, { address: "t2", labels: steps("1/2") }, { address: "t3", labels: steps("0/4") },
    { address: "t4", labels: steps("5/5") }, { address: "t5", labels: {} }, { address: "t6", labels: steps("8/7") },
    { address: "t7", labels: steps("0/0") }, { address: "t8", labels: steps("1/1000") }, { address: "t9" }, { address: "t10", labels: steps(" 1/2") }];
  assert.deepEqual(stepsOf("w1", ag, terms), { done: 4, total: 9 });
  assert.deepEqual(stepsOf("w2", ag, terms), { done: 0, total: 4 });
  assert.equal(stepsOf("w3", ag, terms), null); // no label
  assert.equal(stepsOf("w4", ag, terms), null); // done > total, total 0, too long, no labels, a space
  assert.equal(stepsOf("w5", ag, terms), null); // t4 has a label but no agent
  assert.equal(stepsOf("w1", ag, []), null);
});

test("tail hides main, master and a branch equal to the name, and puts the machine first", () => {
  assert.equal(tail(sp("api", null, { branch: "main" })), "");
  assert.equal(tail(sp("api", null, { branch: "Master" })), "");
  assert.equal(tail(sp("api", null, { branch: "API" })), "");
  assert.equal(tail(sp("API", null, { branch: "api" })), "");
  assert.equal(tail(sp("api", "vps", { branch: "fix-1" })), "vps · fix-1");
  assert.equal(tail(sp("api", "vps")), "vps");
  assert.equal(tail(sp("api", "v\u202eps", { branch: "f\u2028ix" })), "vps · fix");
});

test("clean drops control characters, bidi controls and line separators, and keeps other format characters", () => {
  assert.equal(clean("a\tb\u0085c\u202ed\u2066e\u2028f\u2029g"), "abcdefg");
  assert.equal(clean("👩\u200d💻"), "👩\u200d💻");
});

test("name checks", () => {
  assert.equal(checkName("app"), null);
  assert.equal(checkName(""), "The name is empty.");
  assert.equal(checkName(" \u3000"), "The name is empty.");
  assert.equal(checkName(42), "The name is empty.");
  assert.equal(checkName(" app"), "The name starts or ends with a space.");
  assert.equal(checkName("app "), "The name starts or ends with a space.");
  assert.equal(checkName("a\tb"), "The name has control characters.");
  assert.equal(checkName("a\u0085b"), "The name has control characters.");
  assert.equal(checkName("é".repeat(80)), null);
  assert.equal(checkName("é".repeat(81)), "The name is longer than 80 characters.");
  assert.equal(checkName("👍".repeat(80)), null); // counted in code points, not UTF-16 units
  const list = [{ name: "app" }];
  assert.equal(checkNewName("web", list), null);
  assert.equal(checkNewName("app", list), 'A project named "app" already exists.');
  assert.equal(checkNewName("a\u202eb", list), "The name has bidi controls or line separators.");
  assert.equal(checkNewName("a\u2028b", list), "The name has bidi controls or line separators.");
  assert.equal(checkNewName("a\u2029b", list), "The name has bidi controls or line separators.");
  assert.equal(checkNewName("a\u2066b", list), "The name has bidi controls or line separators.");
  assert.equal(checkName("app\u00a0"), "The name starts or ends with a space.");
  assert.equal(checkName("\u3000app"), "The name starts or ends with a space.");
  assert.equal(checkNewName("", list), "The name is empty.");
  // A saved name with a bidi control still loads.
  assert.equal(readList([{ name: "a\u202eb" }]).error, undefined);
});

test("readList takes a missing value as empty and refuses anything else that isn't a list", () => {
  assert.deepEqual(readList(undefined), { list: [] });
  assert.deepEqual(readList(null), { list: [] });
  const good = [{ name: "a", color: "nope", spaces: ["w1"] }, { name: "b" }];
  assert.equal(readList(good).list, good);
  for (const bad of [{}, "x", [null], [[]], [{ name: "" }], [{ name: " a" }], [{ name: "a" }, { name: "a" }],
    [{ name: "a", color: 3 }], [{ name: "a", spaces: "w1" }], [{ name: "a", spaces: [1] }]]) {
    const r = readList(bad);
    assert.equal(r.list, null, JSON.stringify(bad));
    assert.match(r.error, /not valid.*projects\.list in the app's shared\.json/);
  }
  assert.match(readList([{ name: "a" }, { name: "" }]).error, /\(project 2: The name is empty\.\)/);
});

test("edits return new lists and leave their input alone", () => {
  const list = frozen();
  assert.deepEqual(addProject(list, "new").map(p => p.name), ["app", "web", "new"]);
  assert.throws(() => addProject(list, "app"), /already exists/);
  assert.deepEqual(setColor(list, "web", "red")[1], { name: "web", color: "red", spaces: ["w3"] });
  assert.deepEqual(setColor(list, "app", "default")[0], { name: "app", spaces: ["w1", "w2"] });
  assert.deepEqual(setColor(list, "app", "pink")[0], { name: "app", spaces: ["w1", "w2"] });
  assert.deepEqual(shiftProject(list, "web", -1).map(p => p.name), ["web", "app"]);
  assert.deepEqual(shiftProject(list, "app", 1).map(p => p.name), ["web", "app"]);
  assert.deepEqual(shiftProject(list, "app", -1).map(p => p.name), ["app", "web"]);
  assert.deepEqual(shiftProject(list, "web", 1).map(p => p.name), ["app", "web"]);
  assert.deepEqual(removeProject(list, "app").map(p => p.name), ["web"]);
  assert.deepEqual(moveSpace(list, "w1", "web").map(p => p.spaces), [["w2"], ["w3", "w1"]]);
  assert.deepEqual(moveSpace(list, "w1", null).map(p => p.spaces), [["w2"], ["w3"]]);
  assert.throws(() => moveSpace(list, "w1", "nope"), /no project/);
  assert.deepEqual(list, frozen());
});

test("edits on a project that isn't in the list are refused", () => {
  for (const edit of [l => setColor(l, "gone", "red"), l => shiftProject(l, "gone", 1), l => removeProject(l, "gone"),
    l => moveSpace(l, "w1", "gone")])
    assert.deepEqual(apply([{ name: "a" }, { name: "b" }], edit), { error: 'There is no project "gone".' });
  assert.deepEqual(apply([{ name: "a" }], l => moveSpace(l, "w1", "x\u202ey")), { error: 'There is no project "xy".' });
});

test("edits keep fields they don't know", () => {
  const list = [{ name: "a", icon: "x", spaces: [] }, { name: "b", icon: "y" }];
  assert.deepEqual(setColor(list, "a", "red"), [{ name: "a", icon: "x", color: "red", spaces: [] }, { name: "b", icon: "y" }]);
  assert.deepEqual(moveSpace(list, "w1", "a"), [{ name: "a", icon: "x", spaces: ["w1"] }, { name: "b", icon: "y", spaces: [] }]);
});

test("moveSpace takes a duplicated id out of every project and keeps closed ids", () => {
  const list = [{ name: "a", spaces: ["w1", "closed"] }, { name: "b", spaces: ["w1"] }, { name: "c" }];
  assert.deepEqual(moveSpace(list, "w1", "c").map(p => p.spaces), [["closed"], [], ["w1"]]);
});

test("colors: every palette name has its own theme color", () => {
  const t = { foreground: "FG", ansi1: "RED", ansi2: "GREEN", ansi3: "YELLOW", ansi4: "BLUE", ansi5: "PURPLE", ansi6: "TEAL", muted: "GRAY" };
  assert.deepEqual(PALETTE.map(name => [name, colorOf(t, name)]), [["default", "FG"], ["red", "RED"], ["orange", "#d9772b"],
    ["yellow", "YELLOW"], ["green", "GREEN"], ["teal", "TEAL"], ["blue", "BLUE"], ["purple", "PURPLE"], ["gray", "GRAY"]]);
});

test("colorOf maps names to theme colors; unknown is the default", () => {
  const t = { foreground: "FG", ansi1: "RED", ansi4: "BLUE", muted: "GRAY" };
  assert.equal(colorOf(t, "red"), "RED");
  assert.equal(colorOf(t, "blue"), "BLUE");
  assert.equal(colorOf(t, "gray"), "GRAY");
  assert.equal(colorOf(t, undefined), "FG");
  assert.equal(colorOf(t, "constructor"), "FG");
  assert.match(colorOf(t, "orange"), /^#[0-9a-f]{6}$/);
});

test("target order keeps each machine's block, in group order", () => {
  const spaces = [sp("l1"), sp("l2"), sp("l3"), sp("v1", "vps"), sp("v2", "vps")];
  const list = [{ name: "a", spaces: ["v2", "l3"] }, { name: "b", spaces: ["l1", "v1"] }];
  assert.deepEqual(targetOrder(list, spaces), ["l3", "l1", "l2", "v2", "v1"]);
});

test("target order keeps the local block first when the first project is remote", () => {
  const spaces = [sp("l1"), sp("l2"), sp("v1", "vps")];
  const list = [{ name: "a", spaces: ["v1"] }, { name: "b", spaces: ["l2"] }];
  assert.deepEqual(targetOrder(list, spaces), ["l2", "l1", "v1"]);
});

test("target order places a dropped space before or after the one it was dropped on", () => {
  const spaces = [sp("w1"), sp("w2"), sp("w3"), sp("w4")];
  const list = [{ name: "a", spaces: ["w1", "w2", "w3"] }];
  assert.deepEqual(targetOrder(list, spaces, { id: "w3", over: "w1", after: false }), ["w3", "w1", "w2", "w4"]);
  assert.deepEqual(targetOrder(list, spaces, { id: "w1", over: "w3", after: true }), ["w2", "w3", "w1", "w4"]);
  assert.deepEqual(targetOrder(list, spaces, { id: "w9", over: "w1" }), ["w1", "w2", "w3", "w4"]);
  assert.deepEqual(targetOrder(list, spaces, { id: "w2", over: "w9" }), ["w1", "w2", "w3", "w4"]);
});

const replay = (order, list) => {
  const now = [...order];
  for (const { id, index } of list) {
    now.splice(now.indexOf(id), 1);
    now.splice(index - 1, 0, id);
  }
  return now;
};

test("moves replayed give the target, and none when already in order", () => {
  const order = ["l1", "l2", "l3", "v1", "v2"];
  const target = ["l3", "l1", "l2", "v2", "v1"];
  const list = moves(order, target);
  assert.deepEqual(replay(order, list), target);
  assert.deepEqual(list, [{ id: "l3", index: 1 }, { id: "v1", index: 5 }]);
  assert.deepEqual(moves(order, order), []);
  assert.deepEqual(order, ["l1", "l2", "l3", "v1", "v2"]);
});

test("moves sends one move for one space out of place and skips ids missing from the order", () => {
  const order = Array.from({ length: 20 }, (_, i) => `w${i}`);
  assert.deepEqual(moves(order, [...order.slice(1), "w0"]), [{ id: "w0", index: 20 }]);
  assert.deepEqual(moves(order, ["w19", ...order.slice(0, 19)]), [{ id: "w19", index: 1 }]);
  assert.deepEqual(moves(["a", "b"], ["gone", "b", "a"]), [{ id: "a", index: 2 }]);
});

test("moves over every order of 5: replay gives the target, with 5 minus the longest run moves", () => {
  const permutations = list => list.length <= 1 ? [list]
    : list.flatMap((x, i) => permutations([...list.slice(0, i), ...list.slice(i + 1)]).map(rest => [x, ...rest]));
  // The longest run, by trying every subset of the target for one in the original order.
  const longest = (order, target) => {
    let best = 0;
    for (let mask = 0; mask < 1 << target.length; mask++) {
      const picked = target.filter((_, i) => mask & (1 << i)).map(id => order.indexOf(id));
      if (picked.every((p, i) => i === 0 || picked[i - 1] < p)) best = Math.max(best, picked.length);
    }
    return best;
  };
  const order = ["a", "b", "c", "d", "e"];
  const all = permutations(order);
  assert.equal(all.length, 120);
  for (const target of all) {
    const list = moves(order, target);
    assert.deepEqual(replay(order, list), target, target.join(""));
    assert.equal(list.length, 5 - longest(order, target), target.join(""));
  }
});

test("apply refuses an invalid value without calling the edit and reports a throw", () => {
  let called = false;
  assert.match(apply({}, () => { called = true; return []; }).error, /not valid/);
  assert.equal(called, false);
  assert.deepEqual(apply([], () => { throw new Error("no"); }), { error: "no" });
  assert.deepEqual(apply(undefined, l => addProject(l, "a")), { list: [{ name: "a", spaces: [] }] });
});

test("readFolded keeps names and null, and survives bad text", () => {
  assert.deepEqual([...readFolded('["a", null, 3, {}]')], ["a", null]);
  assert.deepEqual([...readFolded("{")], []);
  assert.deepEqual([...readFolded('{"a": 1}')], []);
  assert.deepEqual([...readFolded(null)], []);
});

test("labelOf shows a space's label cleaned, and null for none or anything hand-edited wrong", () => {
  const labels = { w1: "urgent", w2: "a\u202eb\u2028", w3: " \u3000", w4: 7, w5: "", w6: { text: "x" }, w7: { text: 3, color: "red" },
    w8: [], w10: null, w11: { color: "red" }, w12: { text: " ", color: "red" } };
  const label = (text, color = "default") => ({ text, color });
  assert.deepEqual(labelOf(labels, "w1"), label("urgent"));
  assert.deepEqual(labelOf(labels, "w2"), label("ab"));
  assert.deepEqual(labelOf(labels, "w6"), label("x"));
  for (const id of ["w3", "w4", "w5", "w7", "w8", "w9", "w10", "w11", "w12", "constructor", "toString"])
    assert.equal(labelOf(labels, id), null, id);
  for (const bad of [undefined, null, "w1", ["urgent"], 3]) assert.equal(labelOf(bad, "w1"), null, JSON.stringify(bad));
  assert.equal(labelOf(["urgent"], "0"), null);
  assert.equal(labelOf(Object.create({ w1: "inherited" }), "w1"), null); // only its own entries
  // A known color is kept; an unknown or non-text one is the default, so a hand edit can't break the render.
  const colored = { a: { text: "u\u202e1", color: "red" }, b: { text: "2", color: "pink" }, c: { text: "3", color: 4 },
    d: { text: "4", color: "constructor" }, e: { text: "5", color: "default" } };
  assert.deepEqual(["a", "b", "c", "d", "e"].map(id => labelOf(colored, id)),
    [label("u1", "red"), label("2"), label("3"), label("4"), label("5")]);
});

test("setLabel sets, changes and removes one label, keeps the others and leaves its input alone", () => {
  const labels = Object.freeze({ w1: "urgent", w2: "later" });
  assert.deepEqual(setLabel(labels, "w3", "new"), { w1: "urgent", w2: "later", w3: "new" });
  assert.deepEqual(setLabel(labels, "w1", "now"), { w1: "now", w2: "later" });
  assert.deepEqual(setLabel(labels, "w1", ""), { w2: "later" });
  assert.deepEqual(setLabel(labels, "w9", ""), { w1: "urgent", w2: "later" });
  assert.deepEqual(labels, { w1: "urgent", w2: "later" });
  assert.deepEqual(setLabel(undefined, "w1", "a"), { w1: "a" });
  assert.deepEqual(setLabel(null, "w1", "a"), { w1: "a" });
});

test("setLabel saves a color other than the default as an object, and the default or an unknown one as the text", () => {
  const labels = Object.freeze({ w1: Object.freeze({ text: "urgent", color: "red" }), w2: "later", w3: { text: "x", color: "pink" } });
  assert.deepEqual(setLabel(labels, "w2", "later", "blue"),
    { w1: { text: "urgent", color: "red" }, w2: { text: "later", color: "blue" }, w3: { text: "x", color: "pink" } });
  assert.deepEqual(setLabel(labels, "w1", "urgent", "default"), { w1: "urgent", w2: "later", w3: { text: "x", color: "pink" } });
  assert.deepEqual(setLabel(labels, "w1", "urgent"), { w1: "urgent", w2: "later", w3: { text: "x", color: "pink" } });
  for (const unknown of ["pink", "constructor", undefined, null, 3])
    assert.deepEqual(setLabel({}, "w1", "a", unknown), { w1: "a" }, String(unknown));
  assert.deepEqual(setLabel(labels, "w1", "", "red"), { w2: "later", w3: { text: "x", color: "pink" } });
  assert.deepEqual(labels, { w1: { text: "urgent", color: "red" }, w2: "later", w3: { text: "x", color: "pink" } });
});

test("setLabel refuses hidden characters, more than 20 code points and a stored value that isn't an object", () => {
  assert.deepEqual(setLabel({}, "w1", "👍".repeat(20)), { w1: "👍".repeat(20) }); // code points, not UTF-16 units
  assert.throws(() => setLabel({}, "w1", "é".repeat(21)), { message: "The label is longer than 20 characters." });
  assert.throws(() => setLabel({}, "w1", "a\tb"), { message: "The label has control characters." });
  assert.throws(() => setLabel({}, "w1", "a\u0085b"), { message: "The label has control characters." });
  for (const hidden of ["\u202e", "\u2066", "\u2028", "\u2029"])
    assert.throws(() => setLabel({}, "w1", `a${hidden}b`), { message: "The label has bidi controls or line separators." });
  for (const bad of [[], ["a"], "x", 3, false])
    assert.throws(() => setLabel(bad, "w1", "a"), /not valid.*projects\.labels in the app's shared\.json/, JSON.stringify(bad));
});

test("renameProject checks the new name against the other projects and keeps everything else", () => {
  const list = frozen();
  assert.deepEqual(renameProject(list, "web", "shop"), [list[0], { name: "shop", spaces: ["w3"] }]);
  assert.deepEqual(renameProject(list, "app", "api"), [{ name: "api", color: "blue", spaces: ["w1", "w2"] }, list[1]]);
  assert.equal(renameProject(list, "app", "app"), list); // no change, no error
  assert.equal(renameProject([{ name: "a\u202eb" }], "a\u202eb", "a\u202eb")[0].name, "a\u202eb");
  assert.throws(() => renameProject(list, "app", "web"), { message: 'A project named "web" already exists.' });
  assert.throws(() => renameProject(list, "app", " x"), { message: "The name starts or ends with a space." });
  assert.throws(() => renameProject(list, "app", "x\u2066y"), { message: "The name has bidi controls or line separators." });
  assert.throws(() => renameProject(list, "gone", "x"), { message: 'There is no project "gone".' });
  assert.deepEqual(renameProject([{ name: "a", icon: "i" }, { name: "b" }], "a", "c"), [{ name: "c", icon: "i" }, { name: "b" }]);
  assert.deepEqual(list, frozen());
});

test("followRename moves a fold only for one name changed in place", () => {
  const folded = new Set(["a", null, "c"]);
  const moved = followRename(folded, ["a", "b", "c"], ["x", "b", "c"]);
  assert.deepEqual([...moved].sort(), ["c", "x", null].sort());
  assert.deepEqual([...folded], ["a", null, "c"]);
  for (const [before, after] of [
    [null, ["x", "b", "c"]], [undefined, ["x"]],
    [["a", "b", "c"], ["b", "c"]], // delete
    [["a", "b"], ["a", "b", "x"]], // add
    [["a", "b", "c"], ["b", "a", "c"]], // reorder
    [["a", "b", "c"], ["x", "y", "c"]], // two names
    [["a", "b", "c"], ["a", "b", "c"]], // nothing
    [["a", "b", "c"], ["a", "x", "c"]], // b isn't folded
  ]) assert.equal(followRename(folded, before, after), folded, JSON.stringify([before, after]));
});
