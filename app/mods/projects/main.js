// Projects: spaces grouped into named projects in the sidebar, the desktop port of the
// herdr-projects plugin. The list is shared("projects.list"), the labels shared("projects.labels"); see model.js.
import { View, div } from "gpui-kit";
import { h_flex, v_flex, ScrollHandle } from "gpui-base";
import { agents, checking, layout, props, run, shared, spaces, terminals, theme } from "herdr";
import { SIGNS, clean, colorOf, followRename, group, labelOf, moveSpace, projectStatus, readFolded, readList, spaceStatus, stepsOf, tail } from "./model.js";
import { KEY, LABELS, Label, Menu, NewProject, RenameProject, commit, icon, openNewProject, openProjectMenu, openSpaceMenu, saveLabel, warn } from "./menus.js";

const FOLDED = "projects.folded";
const DIALOGS = { label: Label, rename: RenameProject };
const RAIL_CELL = 32;
// The shipped sidebar's threshold: narrower, it is a rail of single cells.
const narrowWidth = () => {
  const px = findNode(layout(), "sidebar")?.size?.px;
  return typeof px === "number" && px < 160;
};

function findNode(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = findNode(child, id);
    if (found) return found;
  }
  return null;
}

export default class Projects extends View {
  init(_props, cx) {
    const options = props();
    if (options?.menu) { this.menu = new Menu(options, cx); return; }
    if (options?.dialog) { this.dialog = new (DIALOGS[options.dialog] ?? NewProject)(options, cx); return; }
    this.folded = readFolded(localStorage.getItem(FOLDED));
    this.scroll = ScrollHandle.new();
    this.pressed = null; // the space being dragged
    this.over = null; // where it would land: { space: id } or { project: name, null for No project }
    this.activeAt = -1; // the list child that holds the active space, -1 when not drawn
  }

  button(t, id, glyph, label, action) {
    return h_flex().id(id).size(26).flex_none().items_center().justify_center().rounded(7)
      .text_color(t.dim).hover(s => s.bg(t.hover).text_color(t.foreground)).cursor_pointer().accessibility_label(label).tooltip(label)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_click(action).child(icon(glyph, 15));
  }

  saveFolded() {
    if (!checking()) localStorage.setItem(FOLDED, JSON.stringify([...this.folded]));
  }

  toggle(name, cx) {
    if (this.folded.has(name)) this.folded.delete(name);
    else this.folded.add(name);
    this.saveFolded();
    cx.notify();
  }

  // Moves the fold of a renamed project to its new name, then drops the names of deleted projects, so a new project
  // with one of them starts open. The rename dialog is another copy of the mod and can't reach these folds.
  pruneFolded(list) {
    const names = list.map(p => p.name);
    const moved = followRename(this.folded, this.names, names);
    this.names = names;
    const known = new Set([null, ...names]);
    const kept = [...moved].filter(k => known.has(k));
    if (moved === this.folded && kept.length === this.folded.size) return;
    this.folded = new Set(kept);
    this.saveFolded();
  }

  cancel(cx) {
    if (this.pressed === null) return;
    this.pressed = this.over = null;
    cx.notify();
  }

  dragOver(target, cx) {
    if (this.pressed === null || JSON.stringify(this.over) === JSON.stringify(target)) return;
    this.over = target;
    cx.notify();
  }

  // The dragged space, if any, as the mouse goes up; the drag ends either way.
  endDrag(cx) {
    const from = this.pressed;
    this.pressed = this.over = null;
    cx.notify();
    return from;
  }

  heading(t, list, g, ag) {
    const name = g.project?.name ?? null;
    const index = g.project ? list.indexOf(g.project) : -1;
    const status = projectStatus(new Set(g.spaces.map(s => s.id)), ag);
    const over = this.pressed !== null && this.over && "project" in this.over && this.over.project === name;
    return h_flex().id(`project-${index}`).h(30).flex_none().px(8).gap(7).items_center().rounded(7).cursor_pointer()
      .when(over, el => el.bg(t.hover)).hover(s => s.bg(t.hover))
      .on_click((_e, cx) => this.toggle(name, cx))
      .on_mouse_move((_e, cx) => this.dragOver({ project: name }, cx))
      .on_mouse_up("left", (_e, cx) => {
        const from = this.endDrag(cx);
        if (from !== null) warn(commit(l => moveSpace(l, from, name)));
      })
      .when(index >= 0, el => el.on_mouse_down("right", () => openProjectMenu(name, index, list.length)))
      .child(icon(`chevron-${this.folded.has(name) ? "right" : "down"}`, 11).text_color(t.dim))
      .child(div().flex_1().min_w(0).truncate()
        .when(index >= 0, el => el.font_bold().text_color(colorOf(t, g.project.color)))
        .when(index < 0, el => el.font_medium().text_color(t.dim))
        .child(name === null ? "No project" : clean(name)))
      .child(div().flex_none().text_color(t[status]).child(SIGNS[status]));
  }

  // Where a drag over space `s` lands. space.move stays in its machine's block, so a space from
  // another machine can't land at `s`: it joins s's project (null with no projects at all).
  dropTarget(s, project, flat) {
    const dragged = flat.find(f => f.id === this.pressed);
    if (!dragged || (dragged.machine ?? null) === (s.machine ?? null)) return { space: s.id };
    return project === undefined ? null : { project };
  }

  // The tree line left of a space, drawn under the middle of the heading's chevron.
  branch(t, last, width) {
    const line = () => div().absolute().left(5).bg(t.dim).opacity(0.5);
    return div().relative().flex_none().w(5 + width).h(28)
      .child(line().top(0).w(1).h(last ? 14 : 28))
      .child(line().top(14).w(width).h(1));
  }

  // One space under its project: its tree line, sign, name, steps, label and branch. `project` is undefined with no projects at all.
  space(t, s, last, project, flat, ag, terms) {
    const status = spaceStatus(s.id, ag); // with none, the tree line runs on to the name
    const steps = stepsOf(s.id, ag, terms);
    const text = tail(s);
    const label = labelOf(this.labels, s.id);
    const tint = label && label.color !== "default" ? colorOf(t, label.color) : null; // the default stays neutral
    const at = flat.indexOf(s);
    const from = flat.findIndex(f => f.id === this.pressed);
    const over = this.pressed !== null && this.pressed !== s.id && this.over?.space === s.id;
    return v_flex().relative().id(`space-${s.id}`).px(8).h(28).flex_none().justify_center().rounded(7)
      .when(s.active, el => el.bg(t.selected))
      .when(!s.active, el => el.hover(st => st.bg(t.hover)))
      .when(this.pressed === s.id && this.over?.space !== s.id, el => el.opacity(0.5))
      .when(over, el => el.child(div().absolute().left(0).right(0).h(2).bg(t.accent)
        .when(from < at, line => line.bottom(0))
        .when(from > at, line => line.top(0))))
      .on_mouse_down("left", () => {
        this.pressed = s.id;
        this.over = { space: s.id };
      })
      .on_mouse_move((_e, cx) => this.dragOver(this.dropTarget(s, project, flat), cx))
      .on_mouse_up("left", (_e, cx) => {
        const target = this.dropTarget(s, project, flat);
        const dragged = this.endDrag(cx);
        if (dragged === s.id) run("space.select", { id: s.id });
        else if (dragged !== null && target?.space) {
          const drop = { id: dragged, over: s.id, after: flat.findIndex(f => f.id === dragged) < at };
          warn(commit(l => moveSpace(l, dragged, project ?? null), { drop }));
        } else if (dragged !== null && target) warn(commit(l => moveSpace(l, dragged, target.project)));
      })
      .on_mouse_down("right", () => openSpaceMenu(s.id, this.projectCount))
      .child(h_flex().gap(6).items_center()
        .when(project !== undefined, el => el.child(this.branch(t, last, status ? 9 : 25)))
        .when(Boolean(status) || project === undefined, el => el.child(h_flex().w(10).flex_none().justify_center()
          .when(Boolean(status), slot => slot.text_color(t[status]).child(SIGNS[status]))))
        .child(div().flex_initial().min_w(48).truncate().text_color(s.active ? t.foreground : t.muted).child(clean(s.name)))
        .when(Boolean(steps), el => el.child(div().id(`steps-${s.id}`).flex_none().text_size(11.5).text_color(t.dim)
          .tooltip(`${steps.done} of ${steps.total} steps done`).child(`${steps.done}/${steps.total}`)))
        // The branch on the right gives way first, then the label and the name; the × is never cut.
        .when(Boolean(label), el => el.child(h_flex().id(`label-${s.id}`).flex_initial().min_w(40).max_w(96).gap(2).pl(5).pr(1)
          .items_center().rounded(5).border_1().border_color(tint ?? t.border).text_size(11).text_color(tint ?? t.muted)
          .child(div().min_w(0).truncate().tooltip(label.text).child(label.text))
          .child(h_flex().id(`unlabel-${s.id}`).size(14).flex_none().items_center().justify_center().rounded(4).text_color(t.dim)
            .hover(st => st.bg(t.hover).text_color(t.foreground)).cursor_pointer().accessibility_label("Remove label").tooltip("Remove label")
            // Not mouse up: a drag of another space released here is still a drop on the row.
            .on_mouse_down("left", (_e, cx) => cx.stop_propagation()) // no drag or select of the row
            .on_click(() => warn(saveLabel(s.id, "")))
            .child(icon("x", 10)))))
        .child(h_flex().flex_auto().min_w(0).justify_end().text_size(11.5).text_color(t.dim)
          .when(Boolean(label), el => el.flex_1()) // only the room left over: shrinking with the name would cut the name too
          .when(Boolean(text), el => el.child(div().min_w(0).max_w(110).truncate().tooltip(text).child(text)))));
  }

  rows(t, list, groups, ag, terms) {
    const flat = groups.flatMap(g => g.spaces);
    const out = [];
    this.activeAt = -1;
    for (const g of groups) {
      const name = g.project?.name ?? null;
      if (list.length) out.push(this.heading(t, list, g, ag));
      if (list.length && this.folded.has(name)) continue;
      g.spaces.forEach((s, k) => {
        let row = this.space(t, s, k === g.spaces.length - 1, list.length ? name : undefined, flat, ag, terms);
        // One child, so that scrolling to the space shows its project's name too.
        if (s.active && k === 0 && list.length) row = v_flex().flex_none().child(out.pop()).child(row);
        out.push(row);
        if (s.active) this.activeAt = out.length - 1;
      });
    }
    return out;
  }

  rail(t, list, groups, ag, terms) {
    const out = [];
    this.activeAt = -1;
    for (const g of groups) for (const s of g.spaces) {
      if (s.active) this.activeAt = out.length;
      const name = list.length ? `${g.project?.name ?? "No project"} / ${s.name}` : s.name;
      const steps = stepsOf(s.id, ag, terms);
      const where = clean([name, labelOf(this.labels, s.id)?.text, steps && `${steps.done}/${steps.total} steps`, s.machine]
        .filter(Boolean).join(" · "));
      out.push(h_flex().flex_none().justify_center().child(h_flex().id(`space-${s.id}`).w(RAIL_CELL).h(26).rounded(6)
        .justify_center().items_center()
        .when(s.active, el => el.bg(t.selected))
        .when(!s.active, el => el.hover(st => st.bg(t.hover)))
        .on_click(() => run("space.select", { id: s.id }))
        .on_mouse_down("right", () => openSpaceMenu(s.id, this.projectCount))
        .accessibility_label(where).tooltip(where)
        .child(div().font_bold().text_color(g.project ? colorOf(t, g.project.color) : t.muted)
          .child([...clean(s.name)][0]?.toUpperCase() ?? "?"))));
    }
    return out;
  }

  reveal() {
    if (this.activeAt >= 0) this.scroll.scroll_to_item(this.activeAt);
  }

  render() {
    const t = theme();
    if (this.menu) return this.menu.render(t);
    if (this.dialog) return this.dialog.render(t);
    const value = shared(KEY);
    const { list, error } = readList(value);
    // Not while the list is missing or invalid: either would drop every fold.
    if (value !== undefined && list) this.pruneFolded(list);
    else this.names = null; // so the next valid list isn't taken for a rename
    const projects = list ?? [];
    this.projectCount = projects.length;
    this.labels = shared(LABELS);
    const sp = spaces();
    const groups = group(projects, sp);
    const narrow = narrowWidth();
    const ag = agents(), terms = terminals();
    const rows = narrow ? this.rail(t, projects, groups, ag, terms) : this.rows(t, projects, groups, ag, terms);
    const active = sp.find(s => s.active)?.id;
    const drawn = this.activeAt >= 0;
    // Not when only its line moves: folding a project would scroll the list away from the mouse.
    if (active !== this.revealed || drawn !== this.wasDrawn || this.narrow !== narrow) {
      this.revealed = active;
      this.wasDrawn = drawn;
      this.narrow = narrow;
      this.reveal();
    }
    const newSpace = this.button(t, "projects-new-space", "plus", "New space", () => run("space.new"));
    return v_flex().size_full().min_h(0).text_size(13)
      .on_window_mouse_move((e, cx) => {
        if (e.pressed_button !== "left") this.cancel(cx);
      })
      .child(h_flex().h(30).flex_none().mt(1).items_center().text_size(11.5).font_medium().text_color(t.dim)
        .when(narrow, el => el.justify_center().child(newSpace))
        .when(!narrow, el => el.mx(8).px(8).justify_between().child("Projects")
          .child(h_flex().gap(2)
            .child(this.button(t, "projects-new-project", "folder-plus", "New project", () => openNewProject(null)))
            .child(newSpace))))
      .when(Boolean(error) && !narrow, el => el.child(div().flex_none().mx(16).my(4).text_size(12).text_color(t.blocked).child(error)))
      .child(v_flex().id("projects-list").flex_1().min_h(0).px(narrow ? 0 : 8)
        .overflow_y_scrollbar().mode("hover").track_scroll(this.scroll)
        .on_size_change((_size, cx) => {
          if (this.activeAt < 0) return;
          this.reveal();
          cx.notify();
        })
        .on_mouse_up("left", (_e, cx) => this.cancel(cx))
        .children(rows));
  }
}
