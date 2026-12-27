// Tests of the Projects mod's logic: node --test app/model.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  addProject, apply, checkName, checkNewName, colorOf, group, moveSpace, moves, projectStatus, readFolded,
  readList, removeProject, setColor, shiftProject, spaceSign, tail, targetOrder,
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

test("space sign: blocked wins over working in one space", () => {
  const ag = [{ space: "w1", status: "working" }, { space: "w1", status: "blocked" }, { space: "w2", status: "working" }, { space: "w3", status: "done" }];
  assert.equal(spaceSign("w1", ag), "!");
  assert.equal(spaceSign("w2", ag), "●");
  assert.equal(spaceSign("w3", ag), "─");
  assert.equal(spaceSign("w4", ag), "─");
});

test("tail hides main, master and a branch equal to the name, and adds the machine", () => {
  assert.equal(tail(sp("api", null, { branch: "main" })), "");
  assert.equal(tail(sp("api", null, { branch: "Master" })), "");
  assert.equal(tail(sp("api", null, { branch: "API" })), "");
  assert.equal(tail(sp("api", "vps", { branch: "fix-1" })), "fix-1 · vps");
  assert.equal(tail(sp("api", "vps")), "vps");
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
    assert.match(r.error, /not valid/);
  }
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

test("moveSpace takes a duplicated id out of every project and keeps closed ids", () => {
  const list = [{ name: "a", spaces: ["w1", "closed"] }, { name: "b", spaces: ["w1"] }, { name: "c" }];
  assert.deepEqual(moveSpace(list, "w1", "c").map(p => p.spaces), [["closed"], [], ["w1"]]);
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

test("target order keeps each machine's block, local first, in group order", () => {
  const spaces = [sp("l1"), sp("l2"), sp("l3"), sp("v1", "vps"), sp("v2", "vps")];
  const list = [{ name: "a", spaces: ["v2", "l3"] }, { name: "b", spaces: ["l1", "v1"] }];
  assert.deepEqual(targetOrder(list, spaces), ["l3", "l1", "l2", "v2", "v1"]);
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
