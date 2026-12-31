// Saving the list, the space and project menus, and the new project and label dialogs.
import { div, svg } from "gpui-kit";
import { h_flex, v_flex, ScrollHandle, InputState, Input } from "gpui-base";
import { closeOverlay, notify, openOverlay, props, run, setShared, shared, spaces } from "herdr";
import {
  PALETTE, addProject, apply, clean, colorOf, labelOf, moveSpace, moves, readList, removeProject, renameProject, setColor, setLabel, shiftProject,
  targetOrder,
} from "./model.js";

export const KEY = "projects.list";
// Labels are a value of their own: they need no project, and an invalid list doesn't block them.
export const LABELS = "projects.labels";
export const icon = (name, size) => svg(`mods/workspace-chrome/${name}.svg`).size(size).flex_none();

// Applies `edit` to the list as stored now (an overlay copy may be older than the sidebar),
// saves it and puts the app's spaces in the sidebar's order. Returns why nothing was saved, or null.
export function commit(edit, { reorder = true, drop } = {}) {
  const { list, error } = apply(shared(KEY), edit);
  if (error) return error;
  setShared(KEY, list);
  if (reorder) sortSpaces(list, drop);
  return null;
}

// Only after our own edits, never on render: a move re-renders every mod, so sorting there could loop.
function sortSpaces(list, drop) {
  const sp = spaces();
  // shortcut: a move that loses to a simultaneous layout change on another screen isn't retried; the next edit
  // repairs it, retry if users see spaces left out of order.
  // A failed move doesn't throw: the app reports it itself, and the saved list stays.
  for (const move of moves(sp.map(s => s.id), targetOrder(list, sp, drop))) run("space.move", move);
}

export function warn(error) {
  if (error) notify({ title: "Projects", body: error, level: "error" });
}

// Rows of 31 px, 5 px padding and a 1 px border around, a 24 px title and a 9 px separator; long menus scroll.
const menuHeight = (rows, extra) => Math.min(12 + 31 * rows + extra, 340);

export function openSpaceMenu(space, projects) {
  // An invalid list leaves two items, under its error: up to 8 lines of 12 px text, 20 px each, and 10 px padding.
  const height = readList(shared(KEY)).error ? menuHeight(2, 9 + 170) : menuHeight(projects + 4, 24 + 9);
  openOverlay({ mod: "projects", kind: "popup", width: 216, height, props: { menu: "space", space } });
}

export function openProjectMenu(project, index, count) {
  const shifts = (index > 0 ? 1 : 0) + (index < count - 1 ? 1 : 0);
  openOverlay({ mod: "projects", kind: "popup", width: 216, height: menuHeight(shifts + 2, 33 + 9), props: { menu: "project", project } });
}

function openRename(project) {
  openOverlay({ mod: "projects", kind: "dialog", width: 380, height: 230, props: { dialog: "rename", project } });
}

export function openNewProject(space) {
  openOverlay({ mod: "projects", kind: "dialog", width: 380, height: 230, props: { dialog: "new", space } });
}

function openLabel(space) {
  // The new project dialog's height plus the color row: 14 px above it and 33 px of swatches.
  openOverlay({ mod: "projects", kind: "dialog", width: 380, height: 230 + 14 + 33, props: { dialog: "label", space } });
}

// The row of color swatches, in the project menu and the label dialog. `checked` gets the check mark; with `on`,
// the row is the menu's selected item and swatch `outlined` has the keyboard outline. A click calls pick(index).
function swatches(t, { on, outlined, checked, pick }) {
  return h_flex().id("projects-swatches").h(33).px(6).flex_none().items_center().rounded(7)
    .when(on, el => el.bg(t.selected))
    .children(PALETTE.map((name, j) => h_flex().id(`swatch-${name}`).size(20).items_center().justify_center().rounded(5)
      .accessibility_label(name).tooltip(name).cursor_pointer().hover(s => s.bg(t.hover))
      .when(on && j === outlined, el => el.border_1().border_color(t.foreground))
      .on_click((_e, cx) => {
        pick(j);
        cx.notify();
      })
      .child(h_flex().size(14).items_center().justify_center().rounded(4).bg(colorOf(t, name))
        .when(name === checked, el => el.child(icon("check", 10).text_color(t.popover))))));
}

export class Menu {
  constructor(options, cx) {
    this.options = options;
    this.at = 0;
    this.colorAt = -1;
    this.confirm = false;
    this.scroll = ScrollHandle.new();
    this.focus = cx.focus_handle();
    this.focus.focus();
  }

  close() {
    closeOverlay(props().overlay);
  }

  act(edit, options) {
    this.close();
    warn(commit(edit, options));
  }

  // With no list (it is invalid) only the label and the space options, which don't edit it.
  spaceItems(list) {
    const id = this.options.space;
    const label = { label: "Label…", icon: "square-pen", separated: true, action: () => { this.close(); openLabel(id); } };
    const options = { label: "Space options…", icon: "settings", action: () => {
      this.close();
      openOverlay({ mod: "sheet-side", kind: "popup", width: 216, height: 260, props: { menu: "space", space: id } });
    } };
    if (!list) return [label, options];
    const current = list.find(p => (p.spaces ?? []).includes(id))?.name ?? null;
    return [
      ...list.map(p => ({ label: clean(p.name), dot: p.color ?? "default", checked: p.name === current,
        action: () => this.act(l => moveSpace(l, id, p.name)) })),
      { label: "No project", checked: current === null, action: () => this.act(l => moveSpace(l, id, null)) },
      { label: "New project…", icon: "folder-plus", action: () => { this.close(); openNewProject(id); } },
      label,
      options,
    ];
  }

  projectItems(list) {
    const name = this.options.project;
    const i = list.findIndex(p => p.name === name);
    if (i < 0) return [];
    return [
      ...(i > 0 ? [{ label: "Move up", action: () => this.act(l => shiftProject(l, name, -1)) }] : []),
      ...(i < list.length - 1 ? [{ label: "Move down", action: () => this.act(l => shiftProject(l, name, 1)) }] : []),
      { label: "Rename…", icon: "square-pen", action: () => { this.close(); openRename(name); } },
      { swatches: true, action: () => {
        if (this.colorAt >= 0) this.act(l => setColor(l, name, PALETTE[this.colorAt]), { reorder: false });
      } },
      { label: this.confirm ? "Delete: its spaces stay open" : "Delete project", icon: "x", separated: true, action: () => {
        if (this.confirm) this.act(l => removeProject(l, name));
        else this.confirm = true;
      } },
    ];
  }

  key(e, menu, cx) {
    if (e.key === "escape") {
      this.close();
    } else if ((e.key === "up" || e.key === "down") && menu.length) {
      this.confirm = false;
      this.at = (this.at + (e.key === "down" ? 1 : menu.length - 1)) % menu.length;
      this.scroll.scroll_to_item(this.at);
    } else if (menu[this.at]?.swatches && (e.key === "left" || e.key === "right")) {
      const n = PALETTE.length;
      const step = e.key === "right" ? 1 : -1;
      this.colorAt = this.colorAt < 0 && step < 0 ? n - 1 : (this.colorAt + step + n) % n;
    } else if (e.key === "enter") {
      menu[this.at]?.action();
    } else return;
    cx.stop_propagation();
    cx.notify();
  }

  mark(t, item) {
    if (item.icon) return icon(item.icon, 14).text_color(t.muted);
    const box = h_flex().size(14).flex_none().items_center().justify_center();
    return item.dot ? box.child(div().size(8).rounded(3).bg(colorOf(t, item.dot))) : box;
  }

  row(t, item, i, selected) {
    const on = i === this.at;
    if (item.swatches) return swatches(t, { on, outlined: this.colorAt, checked: selected, pick: j => { this.colorAt = j; item.action(); } });
    const row = h_flex().id(`projects-item-${i}`).h(31).px(8).gap(9).rounded(7).items_center().flex_none()
      .text_color(t.foreground).when(on, el => el.bg(t.selected)).hover(s => s.bg(t.hover)).cursor_pointer()
      .on_click((_e, cx) => {
        this.at = i;
        item.action();
        cx.notify();
      })
      .child(this.mark(t, item))
      .child(div().flex_1().truncate().child(item.label))
      .when(Boolean(item.checked), el => el.child(icon("check", 14)));
    if (!item.separated) return row;
    return v_flex().flex_none().child(div().mx(7).my(4).h(1).bg(t.border)).child(row);
  }

  render(t) {
    const { list, error } = readList(shared(KEY));
    const space = this.options.menu === "space";
    if (error && !space) return div().size_full().p(10).bg(t.popover).text_size(12).text_color(t.blocked).child(error);
    const menu = space ? this.spaceItems(list) : this.projectItems(list);
    const color = list?.find(p => p.name === this.options.project)?.color;
    const selected = PALETTE.includes(color) ? color : "default";
    return v_flex().id("projects-menu").track_focus(this.focus).size_full().p(5).bg(t.popover).text_size(12.8)
      .on_key_down((e, cx) => this.key(e, menu, cx))
      .when(Boolean(error), el => el.child(div().flex_none().p(5).text_size(12).text_color(t.blocked).child(error)))
      .when(space && !error, el => el.child(h_flex().h(24).px(8).flex_none().items_center().text_size(11.5).text_color(t.dim).child("Move to")))
      .child(v_flex().id("projects-menu-items").flex_1().min_h(0).overflow_y_scrollbar().mode("hover").track_scroll(this.scroll)
        .children(menu.map((item, i) => this.row(t, item, i, selected))));
  }
}

// A one-field dialog, after the shipped prompt. `save(text)` gets the trimmed text and returns why it was
// refused, or null; a refused text stays, with the reason under it. A subclass may add `more(t)`, drawn above
// the buttons, and `key(e)`, which returns true for a key it used.
class Prompt {
  constructor(cx, { title, caption, button, value }) {
    Object.assign(this, { title, caption, button });
    this.error = null;
    this.input = InputState.new({ value });
    this.input.on("change", (_e, cx) => { this.error = null; cx.notify(); });
    this.input.on("submit", (_e, cx) => { this.submit(); cx?.notify(); });
    this.inputFocused = true;
    this.input.on("focus", (_e, cx) => { this.inputFocused = true; cx.notify(); });
    this.input.on("blur", (_e, cx) => { this.inputFocused = false; cx.notify(); });
    this.input.focus();
    this.handle = cx.focus_handle();
  }

  submit() {
    this.error = this.save(this.input.value().trim());
    if (!this.error) closeOverlay(props().overlay);
  }

  render(t) {
    const button = (id, text, primary, action) => h_flex().id(id).h(32).px(14).items_center().rounded(8)
      .border_1().border_color(primary ? t.solid : t.input).bg(primary ? t.solid : t.raised)
      .text_color(primary ? t.solid_foreground : t.foreground).text_size(12.5).font_medium().cursor_pointer()
      .hover(s => s.opacity(0.88)).on_click(action).child(text);
    return v_flex().id("projects-dialog").track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") closeOverlay(props().overlay);
        else if (!this.key?.(e)) return;
        cx.stop_propagation();
        cx.notify();
      })
      .w_full().min_h(0).p(18).bg(t.popover).text_color(t.foreground)
      .child(h_flex().items_center().child(div().flex_1().text_size(15).font_semibold().child(this.title))
        .child(div().text_size(11).text_color(t.dim).child("Esc")))
      .child(div().pt(16).pb(7).text_size(11.5).text_color(t.dim).child(this.caption))
      .child(Input.new(this.input).h(36).px(10).rounded(9).border_1().border_color(this.inputFocused ? t.accent : t.input)
        .bg(t.background).text_size(12.8).text_color(t.foreground))
      .when(Boolean(this.error), el => el.child(div().pt(6).text_size(11.5).text_color(t.blocked).child(this.error)))
      .when(Boolean(this.more), el => el.child(this.more(t)))
      .child(h_flex().pt(20).gap(8).justify_end()
        .child(button("dialog-cancel", "Cancel", false, () => closeOverlay(props().overlay)))
        .child(button("dialog-save", this.button, true, (_e, cx) => { this.submit(); cx.notify(); })));
  }
}

export class NewProject extends Prompt {
  constructor(options, cx) {
    super(cx, { title: "New project", caption: "Name", button: "Create", value: "" });
    this.space = options.space ?? null;
  }

  save(name) {
    const space = this.space;
    return commit(list => {
      const next = addProject(list, name);
      return space ? moveSpace(next, space, name) : next;
    }, { reorder: Boolean(space) });
  }
}

// Starts with the saved name as it is, also with characters a new name can't have.
export class RenameProject extends Prompt {
  constructor(options, cx) {
    super(cx, { title: "Rename project", caption: "Name", button: "Save", value: options.project });
    this.name = options.project;
  }

  save(text) {
    // An untouched field is no rename, also when trim would change the saved name.
    const name = this.input.value() === this.name ? this.name : text;
    return commit(list => renameProject(list, this.name, name), { reorder: false });
  }
}

// Sets space `id`'s label and color in the labels as stored now ("" removes it), as `commit` does the list.
// Returns why nothing was saved, or null.
export function saveLabel(id, text, color) {
  try {
    setShared(LABELS, setLabel(shared(LABELS), id, text, color));
    return null;
  } catch (e) {
    return e.message;
  }
}

// A space's label and its color. A swatch only picks the color; Save keeps text and color together.
export class Label extends Prompt {
  constructor(options, cx) {
    const label = labelOf(shared(LABELS), options.space);
    super(cx, { title: "Label", caption: "Up to 20 characters; empty removes the label", button: "Save", value: label?.text ?? "" });
    this.space = options.space;
    this.colorAt = PALETTE.indexOf(label?.color ?? "default");
  }

  save(text) {
    return saveLabel(this.space, text, PALETTE[this.colorAt]);
  }

  more(t) {
    return div().pt(14).child(swatches(t, { on: false, outlined: -1, checked: PALETTE[this.colorAt], pick: j => { this.colorAt = j; } }));
  }

  // Up and down pick the color, wrapping as the menu does: the one-line field has no use for them.
  key(e) {
    if (e.key !== "up" && e.key !== "down") return false;
    const n = PALETTE.length;
    this.colorAt = (this.colorAt + (e.key === "down" ? 1 : n - 1)) % n;
    return true;
  }
}
