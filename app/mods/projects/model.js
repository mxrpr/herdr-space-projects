// The Projects mod's logic, without gpui or herdr, so node can test it (app/model.test.mjs).
// The stored list: [{ name, color?, spaces: [space id] }], in sidebar order.
// The labels: { [space id]: text, or { text, color } for a color other than the default }.

export const PALETTE = ["default", "red", "orange", "yellow", "green", "teal", "blue", "purple", "gray"];
const THEME = { default: "foreground", red: "ansi1", yellow: "ansi3", green: "ansi2", teal: "ansi6", blue: "ansi4", purple: "ansi5", gray: "muted" };
// No theme color is orange: one hue dark enough for light themes and bright enough for dark ones.
const ORANGE = "#d9772b";
const MAX_NAME = 80;
const MAX_LABEL = 20;
const SEPARATORS = /[\p{Bidi_Control}\p{Zl}\p{Zp}]/u;

// A project's color as a theme color; an unknown name is the default.
export function colorOf(t, name) {
  if (name === "orange") return ORANGE;
  return t[Object.hasOwn(THEME, name) ? THEME[name] : THEME.default];
}

export function checkName(name) {
  if (typeof name !== "string" || /^\p{White_Space}*$/u.test(name)) return "The name is empty.";
  if (/\p{Cc}/u.test(name)) return "The name has control characters.";
  if ([...name].length > MAX_NAME) return `The name is longer than ${MAX_NAME} characters.`;
  if (/^\p{White_Space}|\p{White_Space}$/u.test(name)) return "The name starts or ends with a space.";
  return null;
}

// Text as shown: without control characters, bidi controls and line separators, like clean in
// main.go. Other format characters stay: the zero width joiner in a joined emoji is one.
export function clean(text) {
  return text.replace(/[\p{Cc}\p{Bidi_Control}\p{Zl}\p{Zp}]/gu, "");
}

// A saved name with these still loads; a new one is refused.
export function checkNewName(name, list) {
  const error = checkName(name);
  if (error) return error;
  if (SEPARATORS.test(name)) return "The name has bidi controls or line separators.";
  if (list.some(p => p.name === name)) return `A project named "${name}" already exists.`;
  return null;
}

// The stored value as a list. A value that is there but not a valid list is an error,
// and every edit is refused then, so it is never overwritten.
export function readList(value) {
  if (value === undefined || value === null) return { list: [] };
  const bad = why => ({ list: null, error: `The saved project list is not valid (${why}). Edits are off until projects.list in the app's shared.json is fixed.` });
  if (!Array.isArray(value)) return bad("not a list");
  const names = new Set();
  for (const [i, p] of value.entries()) {
    if (!p || typeof p !== "object" || Array.isArray(p)) return bad(`item ${i + 1} is not a project`);
    const error = checkName(p.name);
    if (error) return bad(`project ${i + 1}: ${error}`);
    if (names.has(p.name)) return bad(`project ${i + 1}: the name is used twice`);
    names.add(p.name);
    if (p.color !== undefined && typeof p.color !== "string") return bad(`project ${i + 1}: the color is not text`);
    if (p.spaces !== undefined && !(Array.isArray(p.spaces) && p.spaces.every(id => typeof id === "string")))
      return bad(`project ${i + 1}: the spaces are not a list of ids`);
  }
  return { list: value };
}

// `edit` applied to the stored value: { list } with the new list, or { error }. An invalid value
// is refused without calling `edit`; a throw from `edit` becomes its message.
export function apply(value, edit) {
  const { list, error } = readList(value);
  if (error) return { error };
  try {
    return { list: edit(list) };
  } catch (e) {
    return { error: e.message };
  }
}

const isObject = value => Boolean(value) && typeof value === "object" && !Array.isArray(value);

// A space's label as shown, { text, color } with an unknown color as "default", or null. Labels are hand-editable
// in shared.json, so nothing in them may break the sidebar.
export function labelOf(labels, id) {
  if (!isObject(labels) || !Object.hasOwn(labels, id)) return null;
  const entry = labels[id];
  const { text, color } = isObject(entry) ? entry : { text: entry };
  if (typeof text !== "string") return null;
  const shown = clean(text).trim();
  return shown ? { text: shown, color: PALETTE.includes(color) ? color : "default" } : null;
}

// The stored labels with space `id`'s set to `text` in `color`, or removed for "". The default or an unknown color
// is saved as the plain text, as labels were before they had colors. Entries of closed spaces stay, as their ids do
// in the list. A value that is there but not an object is refused, so it is never overwritten.
export function setLabel(labels, id, text, color = "default") {
  if (labels !== undefined && labels !== null && !isObject(labels))
    throw new Error("The saved labels are not valid (not an object). Labels can't be changed until projects.labels in the app's shared.json is fixed.");
  if (/\p{Cc}/u.test(text)) throw new Error("The label has control characters.");
  if (SEPARATORS.test(text)) throw new Error("The label has bidi controls or line separators.");
  if ([...text].length > MAX_LABEL) throw new Error(`The label is longer than ${MAX_LABEL} characters.`);
  const { [id]: _old, ...rest } = labels ?? {};
  if (!text) return rest;
  return { ...rest, [id]: color !== "default" && PALETTE.includes(color) ? { text, color } : text };
}

// Every edit returns a new list and leaves its input alone.
export function addProject(list, name) {
  const error = checkNewName(name, list);
  if (error) throw new Error(error);
  return [...list, { name, spaces: [] }];
}

// The index of project `name`; a name not in the list throws.
function indexOf(list, name) {
  const i = list.findIndex(p => p.name === name);
  if (i < 0) throw new Error(`There is no project "${clean(name)}".`);
  return i;
}

export function setColor(list, name, color) {
  indexOf(list, name);
  return list.map(p => {
    if (p.name !== name) return p;
    const { color: _old, ...rest } = p;
    return color === "default" || !PALETTE.includes(color) ? rest : { ...rest, color };
  });
}

export function shiftProject(list, name, delta) {
  const i = indexOf(list, name);
  const j = i + delta;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[i], next[j]] = [next[j], next[i]];
  return next;
}

// Gives project `name` the name `newName`, checked as a new name against the other projects; all else stays.
// The same name again is no change, so a saved name a new one couldn't have (a bidi control) can be saved as is.
export function renameProject(list, name, newName) {
  const i = indexOf(list, name);
  if (newName === name) return list;
  const error = checkNewName(newName, list); // the old name can't clash: the same name returned above
  if (error) throw new Error(error);
  return list.map((p, j) => j === i ? { ...p, name: newName } : p);
}

export function removeProject(list, name) {
  indexOf(list, name);
  return list.filter(p => p.name !== name);
}

// Puts space `id` in `project`, or in none when it is null. The id leaves every project first,
// so it is in one at most; ids of other spaces stay, also of closed ones (they may be on a
// machine that isn't loaded).
export function moveSpace(list, id, project) {
  if (project !== null) indexOf(list, project);
  return list.map(p => {
    const spaces = (p.spaces ?? []).filter(s => s !== id);
    return { ...p, spaces: p.name === project ? [...spaces, id] : spaces };
  });
}

// Groups in list order, each with its open spaces in the app's order. A space listed twice
// belongs to the first project. "No project" (project: null) is last, and only with spaces.
export function group(list, spaces) {
  const owner = new Map();
  list.forEach((p, i) => (p.spaces ?? []).forEach(id => { if (!owner.has(id)) owner.set(id, i); }));
  const groups = list.map(project => ({ project, spaces: [] }));
  const none = { project: null, spaces: [] };
  for (const s of spaces) (owner.has(s.id) ? groups[owner.get(s.id)] : none).spaces.push(s);
  return none.spaces.length ? [...groups, none] : groups;
}

export const SIGNS = { working: "●", blocked: "!", done: "✓" };

// A project's sign reads every agent (a space's own status keeps only its most urgent one):
// any agent working, else any blocked, else done.
export function projectStatus(ids, agents) {
  const seen = new Set(agents.filter(a => ids.has(a.space)).map(a => a.status));
  if (seen.has("working")) return "working";
  if (seen.has("blocked")) return "blocked";
  return "done";
}

// A space's sign in the tree, or null: blocked wins in one space, as in the terminal plugin.
export function spaceStatus(id, agents) {
  const seen = new Set(agents.filter(a => a.space === id).map(a => a.status));
  if (seen.has("blocked")) return "blocked";
  if (seen.has("working")) return "working";
  return null;
}

// The steps done of the agents in space `id`, { done, total }, or null: the sum of the "projects.steps" labels
// (hooks/claude-steps.py) of their terminals. Only through an agent: a crashed agent's shell keeps its label.
// Labels are hand-editable, so an odd one is ignored.
export function stepsOf(id, agents, terminals) {
  const at = new Set(agents.filter(a => a.space === id).map(a => a.address));
  let done = 0, total = 0;
  for (const term of terminals) {
    const m = at.has(term.address) && /^(\d{1,3})\/(\d{1,3})$/.exec(term.labels?.["projects.steps"]);
    if (!m || +m[2] === 0 || +m[1] > +m[2]) continue;
    done += +m[1];
    total += +m[2];
  }
  return total ? { done, total } : null;
}

// The dim text after a space's name: the machine of a remote space first, so a long branch
// can't truncate it away, then the branch unless usual (main, master) or its name.
export function tail(space) {
  const branch = space.branch ?? "";
  const usual = ["main", "master", space.name.toLowerCase()].includes(branch.toLowerCase());
  return clean([space.machine ?? "", usual ? "" : branch].filter(Boolean).join(" · "));
}

// The app's space order that matches the sidebar for `list`. The app keeps each machine's
// spaces in one block and space.move stays inside it, so per block: its spaces in group order.
// With `drop`, space drop.id goes right before (or with drop.after, after) space drop.over.
export function targetOrder(list, spaces, drop) {
  const flat = group(list, spaces).flatMap(g => g.spaces);
  const from = drop ? flat.findIndex(s => s.id === drop.id) : -1;
  if (from >= 0 && drop.id !== drop.over) {
    const [moved] = flat.splice(from, 1);
    const to = flat.findIndex(s => s.id === drop.over);
    flat.splice(to < 0 ? from : to + (drop.after ? 1 : 0), 0, moved);
  }
  const blocks = [...new Set(spaces.map(s => s.machine ?? null))];
  return blocks.flatMap(m => flat.filter(s => (s.machine ?? null) === m).map(s => s.id));
}

// The fewest space.move calls ({id, index}, 1-based) that turn `order` into `target`: the longest
// run already in order stays, each other space goes right after the one before it in `target`.
// Each index counts the earlier moves in. Ids missing from `order` are skipped. Empty when in order.
export function moves(order, target) {
  const pos = new Map(order.map((id, i) => [id, i]));
  const ids = target.filter(id => pos.has(id));
  // len[i]: the longest run ending at ids[i] whose positions in `order` increase; prev[i]: the one before.
  const len = [];
  const prev = [];
  ids.forEach((id, i) => {
    len[i] = 1;
    prev[i] = -1;
    for (let j = 0; j < i; j++) {
      if (pos.get(ids[j]) < pos.get(id) && len[j] + 1 > len[i]) {
        len[i] = len[j] + 1;
        prev[i] = j;
      }
    }
  });
  const keep = new Set();
  for (let i = len.indexOf(Math.max(0, ...len)); i >= 0; i = prev[i]) keep.add(ids[i]);
  const now = [...order];
  const out = [];
  ids.forEach((id, i) => {
    if (keep.has(id)) return;
    now.splice(now.indexOf(id), 1);
    const index = i === 0 ? 0 : now.indexOf(ids[i - 1]) + 1;
    now.splice(index, 0, id);
    out.push({ id, index: index + 1 });
  });
  return out;
}

// The folds after the project names went from `before` (null: not known) to `after`. A rename keeps its fold: the same
// number of names with exactly one different, at the same index. Any other change, also a delete and an add, returns
// `folded` as it is; a dropped name then leaves it when pruned, so a new project with that name starts open.
export function followRename(folded, before, after) {
  if (!before || before.length !== after.length) return folded;
  const changed = after.flatMap((name, i) => name === before[i] ? [] : [i]);
  if (changed.length !== 1 || !folded.has(before[changed[0]])) return folded;
  const [i] = changed;
  return new Set([...folded].map(k => k === before[i] ? after[i] : k));
}

// Folded headings from localStorage: project names, null for "No project".
export function readFolded(text) {
  try {
    const value = JSON.parse(text ?? "[]");
    return new Set(Array.isArray(value) ? value.filter(v => v === null || typeof v === "string") : []);
  } catch {
    return new Set();
  }
}
