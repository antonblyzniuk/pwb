/** Forms whose fields keep their own text: typing renders nothing, except where something else on
 * the page shows it. Fields have names like "links.0.url": the way to their value. */
import type { TargetedInputEvent } from "preact";
import { useState } from "preact/hooks";

import { clone, equal } from "./equal";

type Field = HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;
type Tree = Record<string, any>;
export type Errors = Partial<Record<string, string>>;

const parts = (name: string) => name.split(".");
const get = (tree: Tree, name: string) => parts(name).reduce<any>((at, part) => at?.[part], tree);
function put(tree: Tree, name: string, value: unknown) {
  const way = parts(name);
  const last = way.pop()!;
  way.reduce<any>((at, part) => (at[part] ??= {}), tree)[last] = value;
}

/** Every row of a list has a number of its own, by which its fields stay with it when others go. */
const numbers = new WeakMap<object, number>();
let rows = 0;
function numberOf(row: object) {
  if (!numbers.has(row)) numbers.set(row, ++rows);
  return numbers.get(row)!;
}

export class Form<T extends Tree> {
  values: T;
  errors: Errors = {};
  submitting = false;
  /** Did somebody change something? */
  dirty = false;
  private saved: T;
  private checked = false; // from the first attempt on, fields are checked while typing
  private fields = new Map<string, Field>();
  private registered = new Map<string, ReturnType<Form<T>["props"]>>();
  private watched = new Set<string>();
  private focus?: string;

  constructor(
    readonly render: () => void,
    values: T,
    private check?: (values: T) => Errors,
  ) {
    this.values = clone(values);
    this.saved = clone(values);
  }

  /** What a field of that name needs. */
  register = (name: string) => {
    let props = this.registered.get(name);
    if (!props) this.registered.set(name, (props = this.props(name)));
    return props;
  };

  private props(name: string) {
    return {
      name,
      ref: (field: Field | null) => {
        if (!field) {
          this.fields.delete(name);
          return;
        }
        this.fields.set(name, field);
        const value = get(this.values, name);
        // Somebody may have typed before the code of the page was there.
        if (value === undefined) put(this.values, name, field.value);
        else this.show(field, value);
        if (this.focus !== undefined && name.startsWith(this.focus)) {
          this.focus = undefined;
          field.focus();
        }
      },
      onInput: (e: TargetedInputEvent<Field>) => {
        put(this.values, name, e.currentTarget.value);
        const { dirty } = this;
        this.dirty = !equal(this.values, this.saved);
        if (this.checked && this.check) {
          const error = this.check(this.values)[name];
          if (error !== this.errors[name]) {
            this.errors = { ...this.errors, [name]: error };
            this.render();
          }
        }
        if (dirty !== this.dirty || this.watched.has(name)) this.render();
      },
    };
  }

  private show(field: Field, value: unknown) {
    const text = String(value ?? "");
    if (field.value !== text) field.value = text;
  }

  /** The value now; when it changes, the form renders again. */
  watch = (name: string) => {
    this.watched.add(name);
    return get(this.values, name);
  };

  set(name: string, value: unknown, { dirty = true } = {}) {
    put(this.values, name, value);
    for (const [at, field] of this.fields) {
      if (at === name || at.startsWith(`${name}.`)) this.show(field, get(this.values, at));
    }
    if (!dirty) put(this.saved, name, clone(value)); // the server has it already
    this.dirty = !equal(this.values, this.saved);
    this.render();
  }

  /** Start again with these values. */
  reset(values: T) {
    // Rows that are the same stay the same rows.
    if (!equal(this.values, values)) this.values = clone(values);
    this.saved = clone(values);
    this.errors = {};
    this.checked = false;
    this.dirty = false;
    for (const [name, field] of this.fields) this.show(field, get(this.values, name));
    this.render();
  }

  /** These are saved now, but somebody has typed something since: that stays. */
  keep(saved: T) {
    this.saved = clone(saved);
    this.dirty = !equal(this.values, this.saved);
    this.render();
  }

  submit = (send: (values: T) => unknown) => async (e: Event) => {
    e.preventDefault();
    // A browser that fills fields in doesn't always say so.
    for (const [name, field] of this.fields) {
      if (String(get(this.values, name) ?? "") !== field.value) put(this.values, name, field.value);
    }
    this.errors = this.check?.(this.values) ?? {};
    this.checked = true;
    const wrong = [...this.fields].find(([name]) => this.errors[name]);
    if (wrong) {
      wrong[1].focus();
      this.render();
      return;
    }
    this.submitting = true;
    this.render();
    try {
      await send(clone(this.values));
    } finally {
      this.submitting = false;
      this.render();
    }
  };

  /** A list in the form. */
  list(name: string) {
    const items = (): object[] => {
      const list = get(this.values, name);
      return Array.isArray(list) ? list : [];
    };
    const change = (list: object[]) => {
      put(this.values, name, list);
      this.dirty = !equal(this.values, this.saved);
      this.render();
    };
    return {
      fields: items().map((row) => ({ id: numberOf(row) })),
      append: (row: object) => {
        const list = [...items(), row];
        this.focus = `${name}.${list.length - 1}.`;
        change(list);
      },
      remove: (index: number) => change(items().filter((_, i) => i !== index)),
    };
  }
}

export function useForm<T extends Tree>(values: T, check?: (values: T) => Errors): Form<T> {
  const [, render] = useState({});
  const [form] = useState(() => new Form<T>(() => render({}), values, check));
  return form;
}

/** The same check as always (zod 3). */
const EMAIL = /^(?!\.)(?!.*\.\.)([A-Z0-9_'+\-\.]*)[A-Z0-9_+-]@([A-Z0-9][A-Z0-9\-]*\.)+[A-Z]{2,}$/i;
export const isEmail = (text: string) => EMAIL.test(text);
export const atMost = (n: number) => `String must contain at most ${n} character(s)`;
