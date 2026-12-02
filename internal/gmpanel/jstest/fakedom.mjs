// fakedom.mjs —— 前端逻辑回归共用的最小假 DOM（jstest/*.mjs 由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 新前端是传统脚本（非 ESM，挂 window.UI / S / Pages）：installContext() 把
// 嵌入资源里的 api.js / ui.js / data.js / shared.js / pages/gm.js 跑进一个 vm
// 上下文（每次调用 = 一份全新的模块级状态），并挂上 document / Node /
// KeyboardEvent 等依赖。El 只实现这些脚本用到的面（属性 / 类名 / 子树 /
// 事件 / 取值 / 极简 querySelector），不带样式与布局。
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";

export class Node {
  constructor() {
    this.parent = null;
  }
}

export class Text extends Node {
  constructor(text) {
    super();
    this.nodeType = 3;
    this.text = String(text);
  }
}

export class El extends Node {
  constructor(tag) {
    super();
    this.nodeType = 1;
    this.tagName = tag.toUpperCase();
    this.children = [];
    this.attrs = {};
    this.listeners = {};
    this.style = {};
    this.scrollTop = 0;
    this.scrollHeight = 0;
    this.clientHeight = 0;
    this._text = "";
    this._class = "";
    this._props = {};
    this._forcedValue = undefined;
  }
  // dataset 与 data-* 属性同源（data-target → target；真 DOM 里两者是同一个东西）
  get dataset() {
    const out = {};
    for (const k of Object.keys(this.attrs)) {
      if (!k.startsWith("data-")) continue;
      out[k.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase())] = this.attrs[k];
    }
    return out;
  }
  get className() {
    return this._class;
  }
  set className(v) {
    this._class = String(v);
  }
  get classList() {
    const self = this;
    const list = () => self._class.split(/\s+/).filter(Boolean);
    return {
      add(...cs) {
        const l = list();
        for (const c of cs) if (!l.includes(c)) l.push(c);
        self._class = l.join(" ");
      },
      remove(...cs) {
        self._class = list().filter((c) => !cs.includes(c)).join(" ");
      },
      toggle(c, force) {
        const l = list();
        const on = force === undefined ? !l.includes(c) : !!force;
        self._class = (on ? (l.includes(c) ? l : l.concat(c)) : l.filter((x) => x !== c)).join(" ");
        return on;
      },
      contains(c) {
        return list().includes(c);
      },
    };
  }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "hidden") this.hidden = true; // 真实 DOM 里 hidden 属性与 .hidden 属性同源
    if (k === "class") this._class = String(v); // class 属性与 .className / classList 同源
  }
  getAttribute(k) {
    return k in this.attrs ? this.attrs[k] : null;
  }
  appendChild(child) {
    if (child.nodeType === 11) {
      // DocumentFragment：子节点搬进目标，片段清空
      for (const c of child.children.slice()) this.appendChild(c);
      child.children = [];
      return child;
    }
    if (child.parent) child.parent.children.splice(child.parent.children.indexOf(child), 1);
    child.parent = this;
    this.children.push(child);
    return child;
  }
  append(...nodes) {
    for (const n of nodes) this.appendChild(n instanceof Node ? n : new Text(n));
  }
  prepend(...nodes) {
    const keep = this.children;
    this.children = [];
    this.append(...nodes);
    for (const c of keep) this.appendChild(c);
  }
  click() {
    this.fire("click");
  }
  replaceChildren(...nodes) {
    for (const c of this.children) c.parent = null;
    this.children = [];
    this._text = "";
    this._forcedValue = undefined;
    this.append(...nodes);
  }
  remove() {
    if (this.parent) this.parent.children.splice(this.parent.children.indexOf(this), 1);
    this.parent = null;
  }
  get textContent() {
    return this._text + this.children.map((c) => (c.nodeType === 3 ? c.text : c.textContent)).join("");
  }
  set textContent(v) {
    this.replaceChildren(new Text(String(v)));
  }
  set innerHTML(v) {
    this.textContent = v;
  }
  get content() {
    return { firstChild: new El("svg") }; // <template>：只服务于 ui.js 的 svgEl()
  }
  get firstChild() {
    return this.children[0] || null;
  }
  get options() {
    return this.collect("OPTION");
  }
  // <select>：显式设值则选中匹配 option（无匹配清空），否则跟随首个 option。
  get value() {
    if (this.tagName !== "SELECT") return this._props.value ?? this.attrs.value ?? "";
    if (this._forcedValue !== undefined) return this._forcedValue;
    const first = this.options[0];
    return first ? first.value : "";
  }
  set value(v) {
    if (this.tagName === "SELECT") {
      const has = this.options.some((o) => o.value === String(v));
      this._forcedValue = has ? String(v) : "";
      return;
    }
    this._props.value = String(v);
  }
  find(pred) {
    let hit = null;
    const walk = (n) => {
      for (const c of n.children) {
        if (c.nodeType === 3 || hit) continue;
        if (pred(c)) hit = c;
        walk(c);
      }
    };
    walk(this);
    return hit;
  }
  collect(tag, out = []) {
    const walk = (n) => {
      for (const c of n.children) {
        if (c.nodeType === 3) continue;
        if (c.tagName === tag) out.push(c);
        walk(c);
      }
    };
    walk(this);
    return out;
  }
  // 极简选择器：".cls" / "tag" / "tag.cls"（逗号分隔多选）；不认识的写法回空
  querySelectorAll(sel) {
    const out = [];
    for (const one of sel.split(",")) {
      const m = /^([a-zA-Z]*)(?:\.([\w-]+))?$/.exec(one.trim());
      if (!m) continue;
      const tag = m[1].toUpperCase();
      const cls = m[2] || "";
      const walk = (n) => {
        for (const c of n.children) {
          if (c.nodeType === 3) continue;
          if ((!tag || c.tagName === tag) && (!cls || c.classList.contains(cls))) out.push(c);
          walk(c);
        }
      };
      walk(this);
    }
    return out;
  }
  querySelector(sel) {
    return this.querySelectorAll(sel)[0] || null;
  }
  contains(n) {
    let p = n;
    while (p) {
      if (p === this) return true;
      p = p.parent;
    }
    return false;
  }
  addEventListener(type, fn) {
    (this.listeners[type] ||= []).push(fn);
  }
  fire(type, extra = {}) {
    const ev = { target: this, preventDefault() {}, ...extra };
    for (const fn of this.listeners[type] || []) fn(ev);
  }
  dispatchEvent(ev) {
    if (!ev.target) ev.target = this;
    for (const fn of this.listeners[ev.type] || []) fn(ev);
  }
  getBoundingClientRect() {
    return { left: 0, top: 0, width: 300, height: 100 };
  }
  focus() {}
  select() {}
}

// SCRIPTS 回归涉及的前端脚本（按 index.html 的加载序；app.js 启动壳只在
// installContext(..., { shell: true }) 时最后加载——它要 index.html 的外壳骨架）。
const SCRIPTS = ["api.js", "ui.js", "data.js", "gmcomplete.js", "shared.js", "pages/*.js"];

// shellIds() index.html 外壳里 app.js 会碰到的元素（顶栏 pill / 连接灯按真实
// 内部结构给子节点：.dot 与 .v，app.js 直接改它们的类名与文字）。
function shellIds() {
  const el = (tag, cls, text) => {
    const e = new El(tag);
    if (cls) e.setAttribute("class", cls);
    if (text !== undefined) e.append(text);
    return e;
  };
  const pill = () => {
    const p = new El("div");
    p.append(el("span", "dot"), el("b", "", "x"), el("span", "v", "-"));
    return p;
  };
  const ids = {};
  for (const id of ["nav", "view", "page-title", "page-desc", "theme-toggle", "nav-toggle", "btn-refresh", "clock", "sb-conn", "sb-refresh", "sb-op", "sb-build", "drawer", "scrim", "dlg-root", "toasts"]) ids[id] = new El("div");
  for (const id of ["pill-world", "pill-online", "pill-db"]) ids[id] = pill();
  ids["pill-mode"] = el("div");
  ids["pill-mode"].append(el("span", "v", "-"));
  ids.conn = el("div");
  ids.conn.append(el("span", "dot"), el("span", "conn-t"));
  return ids;
}

// installContext(appDir, globals) → vm 沙箱（即 window）：globals.fetch 是 fetch 桩；
// globals.shell = true 时按 index.html 外壳搭骨架、在页面脚本之后加载 app.js
// （启动壳自己的回归用，见 shell_test.mjs），定时器改成可手动触发的假表。
export function installContext(appDir, globals = {}) {
  const shell = !!globals.shell;
  const ids = shell ? shellIds() : {};
  for (const id of ["toasts", "sb-op", "drawer", "scrim", "dlg-root", "view"]) if (!ids[id]) ids[id] = new El("div");
  const documentElement = new El("html");
  documentElement.setAttribute("data-theme", "dark");
  // document.querySelector("#id sel")：按 id 找到容器再在容器里找 sel
  const scope = (sel, all) => {
    const m = /^#([\w-]+)\s+(.*)$/.exec(sel.trim());
    if (!m || !ids[m[1]]) return all ? [] : null;
    return all ? ids[m[1]].querySelectorAll(m[2]) : ids[m[1]].querySelector(m[2]);
  };
  const document = {
    hidden: false,
    title: "",
    documentElement,
    body: new El("body"),
    createElement: (tag) => new El(tag),
    createTextNode: (t) => new Text(t),
    createElementNS: (ns, tag) => new El(tag),
    createDocumentFragment: () => {
      const f = new El("#fragment");
      f.nodeType = 11;
      return f;
    },
    getElementById: (id) => ids[id] || null,
    addEventListener() {},
    removeEventListener() {},
    querySelector: (sel) => scope(sel, false),
    querySelectorAll: (sel) => scope(sel, true),
    contains: () => true,
  };
  const timers = { intervals: [], timeouts: [] };
  const sandbox = {
    console,
    setTimeout: (fn, ms) => {
      timers.timeouts.push(fn);
      return setTimeout(fn, shell ? 0 : ms);
    },
    clearTimeout,
    // 假 setInterval：不自动触发（shell_test 按需手动跑第 n 个），进程不被拖着不退
    setInterval: (fn, ms) => {
      timers.intervals.push({ fn, ms });
      return timers.intervals.length;
    },
    clearInterval: () => {},
    document,
    Node,
    Text,
    El,
    KeyboardEvent: class {
      constructor(type, init) {
        this.type = type;
        Object.assign(this, init);
      }
    },
    Event: class {
      constructor(type) {
        this.type = type;
      }
    },
    localStorage: { getItem: () => null, setItem() {} },
    location: { hash: "" },
    requestAnimationFrame: (fn) => setTimeout(fn, 0),
    ResizeObserver: class {
      observe() {}
      disconnect() {}
    },
    addEventListener(type, fn) {
      (this._winListeners ||= {})[type] ||= [];
      this._winListeners[type].push(fn);
    },
    removeEventListener() {},
    dispatchEvent(ev) {
      for (const fn of (this._winListeners || {})[ev.type] || []) fn(ev);
    },
    App: { autoRefresh: true, gmTarget: "", go() {}, tick: async () => {} },
    fetch: globals.fetch,
    ...globals,
  };
  sandbox.window = sandbox;
  sandbox.__timers = timers;
  vm.createContext(sandbox);
  const scripts = expandScripts(appDir);
  if (shell) scripts.push("app.js");
  for (const rel of scripts) {
    vm.runInContext(fs.readFileSync(path.join(appDir, rel), "utf8"), sandbox, { filename: rel });
  }
  return sandbox;
}

// expandScripts 把 SCRIPTS 里的 "pages/*.js" 展开成目录下的全部页面脚本（字典序）。
function expandScripts(appDir) {
  const out = [];
  for (const rel of SCRIPTS) {
    if (!rel.endsWith("/*.js")) {
      out.push(rel);
      continue;
    }
    const dir = path.dirname(rel);
    for (const f of fs.readdirSync(path.join(appDir, dir)).filter((x) => x.endsWith(".js")).sort()) {
      out.push(dir + "/" + f);
    }
  }
  return out;
}
