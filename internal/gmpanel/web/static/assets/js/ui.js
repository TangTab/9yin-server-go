// ui.js —— 轻量 DOM 工具 + 通用组件（无框架）：h()、图标、格式化、
// 卡片/表格/键值、toast、对话框、抽屉、折线图/迷你图、日志行渲染。
(function () {
  "use strict";
  const UI = {};
  const pad = (n, w) => String(n).padStart(w || 2, "0");
  const SVG_NS = "http://www.w3.org/2000/svg";

  /* ---- DOM 构建：h("div", { class, onClick, … }, [子节点]) ----
   * attrs：class / style(对象或串) / value / on*事件 / 其它原样 setAttribute；
   * children：节点 | 字符串 | 数组（null/false 跳过）。 */
  function append(el, c) {
    if (c == null || c === false) return;
    if (Array.isArray(c)) {
      for (const x of c) append(el, x);
      return;
    }
    el.appendChild(c instanceof Node ? c : document.createTextNode(String(c)));
  }

  function h(tag, attrs, children) {
    const el = document.createElement(tag);
    let value;
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        if (v == null || v === false) continue;
        if (k === "class") el.className = v;
        else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
        else if (k === "value") value = v;
        else if (k.slice(0, 2) === "on" && typeof v === "function") el.addEventListener(k.slice(2).toLowerCase(), v);
        else if (v === true) el.setAttribute(k, "");
        else el.setAttribute(k, String(v));
      }
    }
    append(el, children);
    if (value != null) el.value = String(value); // select 须在 option 装好后设
    return el;
  }

  // setKids(el, ...nodes) 替换全部子节点，跳过 null / false（原生 replaceChildren /
  // append 会把 null 渲染成文字 "null"——条件子节点一律走这里）。
  function setKids(el, ...nodes) {
    el.replaceChildren();
    append(el, nodes);
  }

  function icon(name, cls) {
    const svg = document.createElementNS(SVG_NS, "svg");
    svg.setAttribute("class", "ic" + (cls ? " " + cls : ""));
    const use = document.createElementNS(SVG_NS, "use");
    use.setAttribute("href", "#i-" + name);
    svg.appendChild(use);
    return svg;
  }

  function svgEl(html) {
    const t = document.createElement("template");
    t.innerHTML = html.trim();
    return t.content.firstChild;
  }

  /* ---- 格式化 ---- */
  function fmtTime(ts) {
    const d = new Date(ts);
    return pad(d.getHours()) + ":" + pad(d.getMinutes()) + ":" + pad(d.getSeconds());
  }

  function fmtDate(ts) {
    const d = new Date(ts);
    return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  }

  function fmtDT(ts) {
    return fmtDate(ts) + " " + fmtTime(ts);
  }

  function fmtBytes(n) {
    if (!n) return "0 B";
    const u = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    while (n >= 1024 && i < u.length - 1) {
      n /= 1024;
      i++;
    }
    return (i ? n.toFixed(n < 10 ? 2 : n < 100 ? 1 : 0) : n) + " " + u[i];
  }

  function fmtMB(mb) {
    return mb >= 1024 ? (mb / 1024).toFixed(2) + " GB" : Math.round(mb) + " MB";
  }

  // fmtCap 字节 → 容量读数：< 1TB 记 GB（一位小数），否则记 TB（两位小数）。
  const GB = 1073741824;
  function fmtCap(b) {
    if (!(b >= 0)) return "-";
    return b >= GB * 1024 ? (b / (GB * 1024)).toFixed(2) + " TB" : (b / GB).toFixed(1) + " GB";
  }

  // shortCPU 注册表处理器名缩写："13th Gen Intel(R) Core(TM) i7-13700K" →
  // "Intel i7-13700K"（规格条格子窄；全名放 title）。
  function shortCPU(model) {
    return String(model || "")
      .replace(/^\d+(?:st|nd|rd|th) Gen\s+/i, "")
      .replace(/\((?:R|TM|C)\)/g, "")
      .replace(/\s+/g, " ")
      .replace(/\bIntel Core\b/i, "Intel")
      .trim();
  }

  // fmtUp 秒 → "3d 4h" / "2h 05m" / "4m 08s" / "12s"；负数 = 未知 → "-"。
  function fmtUp(sec) {
    if (!(sec >= 0)) return "-";
    sec = Math.floor(sec); // 调用方可能给带小数的秒（Date.now() / 1000 - t）
    const d = Math.floor(sec / 86400);
    if (d >= 1) return d + "d " + Math.floor((sec % 86400) / 3600) + "h";
    const hh = Math.floor(sec / 3600);
    if (hh >= 1) return hh + "h " + pad(Math.floor((sec % 3600) / 60)) + "m";
    const m = Math.floor(sec / 60);
    if (m >= 1) return m + "m " + pad(sec % 60) + "s";
    return sec + "s";
  }

  function fmtDur(ms) {
    return fmtUp(Math.floor(ms / 1000));
  }

  function fmtNum(n) {
    return Number(n).toLocaleString("en-US");
  }

  function ago(ts) {
    const s = Math.floor((Date.now() - ts) / 1000);
    if (s < 5) return "刚刚";
    if (s < 60) return s + " 秒前";
    if (s < 3600) return Math.floor(s / 60) + " 分钟前";
    if (s < 86400) return Math.floor(s / 3600) + " 小时前";
    return Math.floor(s / 86400) + " 天前";
  }

  /* ---- 状态徽标 ---- */
  // 服务：running 托管 / external 外部（bat、手工启动）/ stopped；进行中的动作
  //（S.busy）显示过渡态。
  const SVC_BADGE = { running: ["ok", "托管"], external: ["info", "外部"], stopped: ["idle", "已停止"], start: ["info", "启动中"], stop: ["warn", "停止中"], restart: ["warn", "重启中"] };
  const SVC_DOT = { running: "ok", external: "info", stopped: "idle", start: "info pulse", stop: "warn pulse", restart: "warn pulse" };
  // 玩家：world PlayerState 14 态（fssoloworld/player.go）。
  const PSTATE = {
    Online: ["ok", "在线"], Queuing: ["warn", "排队中"], Logging: ["info", "登录中"], Getting: ["info", "读取角色"],
    Logged: ["info", "已登录"], Choosing: ["info", "选角中"], Creating: ["info", "建角中"], Deleting: ["info", "删角中"],
    Reviving: ["info", "复活中"], Saving: ["idle", "存档中"], Leaving: ["idle", "离开中"], WaitBreak: ["idle", "待断开"],
    Offline: ["idle", "离线"], Unknown: ["idle", "未知"],
  };

  function badge(pair, pulse) {
    return h("span", { class: "badge " + pair[0] }, [h("i", { class: "dot" + (pulse ? " pulse" : "") }), pair[1]]);
  }

  // svcKey 服务的显示态：进行中的动作优先于探活态。
  const svcKey = (svc) => (svc && S.busy[svc.name]) || (svc && svc.state) || "stopped";

  function svcBadge(stateOrSvc) {
    const key = typeof stateOrSvc === "string" ? stateOrSvc : svcKey(stateOrSvc);
    return badge(SVC_BADGE[key] || ["idle", key], key !== "running" && key !== "external" && key !== "stopped");
  }

  // svcDot(stateOrSvc) → 圆点 class（表格行 / 小格 / 流水线共用一套状态色）
  const svcDot = (stateOrSvc) => "dot " + (SVC_DOT[typeof stateOrSvc === "string" ? stateOrSvc : svcKey(stateOrSvc)] || "idle");

  function pstateBadge(state) {
    return badge(PSTATE[state] || ["idle", state || "-"], state === "Logging");
  }

  /* ---- 卡片 / 表格 / 键值 ---- */
  // card({ title, icon, sub, actions:[Node], body, flush, tight, noHead, footer, cls }) → { el, hd, bd }
  function card(o) {
    const hd = h("div", { class: "card-hd" }, [
      o.title ? h("h2", {}, [o.icon ? icon(o.icon) : null, o.title]) : null,
      o.sub ? h("span", { class: "sub" }, [o.sub]) : null,
      o.actions && o.actions.length ? h("div", { class: "hd-r" }, o.actions) : null,
    ]);
    const bd = h("div", { class: "card-bd" + (o.flush ? " flush" : o.tight ? " tight" : "") }, [o.body || null]);
    const el = h("section", { class: "card" + (o.cls ? " " + o.cls : "") }, [o.noHead ? null : hd, bd]);
    if (o.footer) el.appendChild(h("div", { class: "card-ft" }, [o.footer]));
    return { el, hd, bd };
  }

  // table(cols:[{title, cls}]) → { el, tb, setRows(rows) }。
  function table(cols) {
    const tb = h("tbody");
    const tbl = h("table", { class: "tbl" }, [
      h("thead", {}, [h("tr", {}, cols.map((c) => h("th", { class: c.cls || "" }, [c.title])))]),
      tb,
    ]);
    return {
      el: h("div", { class: "tbl-wrap" }, [tbl]),
      tbl,
      tb,
      cols: cols.length,
      setRows(rows) {
        tb.replaceChildren(...rows);
      },
    };
  }

  function emptyRow(colspan, text, iconName) {
    return h("tr", {}, [h("td", { class: "empty-cell", colspan: String(colspan) }, [
      h("div", { class: "empty" }, [icon(iconName || "info", "lg"), text]),
    ])]);
  }

  function empty(text, iconName) {
    return h("div", { class: "empty" }, [icon(iconName || "info", "lg"), text]);
  }

  // kv(pairs:[{k, v, mono}]) → <dl class="kv">；v 为空串 / null 显示「-」。
  function kv(pairs) {
    return h("dl", { class: "kv" }, pairs.map((p) => [
      h("dt", {}, [p.k]),
      h("dd", { class: p.mono === false ? "" : "mono" }, [p.v == null || p.v === "" ? h("span", { class: "dim" }, ["-"]) : p.v]),
    ]));
  }

  function chip(label, value, onClick, on) {
    const c = h("span", { class: "chip" + (onClick ? " clickable" : "") + (on ? " on" : "") }, [label, h("b", {}, [String(value)])]);
    if (onClick) c.addEventListener("click", onClick);
    return c;
  }

  // barRow(label, ratio(0..1，<0 = 未知), text, tone) 一行进度读数。
  // tone 省略 = 按占比自动取色（>85% 红 / >65% 黄）；给 "" = 中性色（相对占比的
  // 条——如进程内存互比——不该被占比阈值染成告警色）；其它 = bar 的修饰类。
  function barRow(label, ratio, text, tone) {
    const pct = ratio >= 0 ? Math.min(1, ratio) : 0;
    const cls = tone === undefined ? (pct > 0.85 ? "danger" : pct > 0.65 ? "warn" : "") : tone;
    return h("div", { class: "bar-row" }, [
      h("span", { class: "k" }, [label]),
      h("div", { class: "bar " + cls }, [h("i", { style: { width: (pct * 100).toFixed(1) + "%" } })]),
      h("span", { class: "v" }, [text]),
    ]);
  }

  function avatar(name) {
    let sum = 0;
    for (const ch of name || "?") sum += ch.charCodeAt(0);
    const hue = (sum * 47) % 360;
    return h("div", { class: "avatar", style: { background: "hsl(" + hue + " 55% 45%)" } }, [(name || "?").slice(0, 1)]);
  }

  // btn(label, { icon, cls, sm, title, onClick, disabled }) → <button class="btn …">
  function btn(label, o) {
    o = o || {};
    return h("button", {
      class: "btn" + (o.sm ? " btn-sm" : "") + (o.cls ? " " + o.cls : ""),
      title: o.title || "",
      onClick: o.onClick,
      disabled: o.disabled,
    }, [o.icon ? icon(o.icon) : null, label]);
  }

  // seg(items:[{id,label}], value, onChange) → { el, set(id) } 分段控件
  function seg(items, value, onChange) {
    const el = h("div", { class: "seg" });
    const set = (id) => {
      for (const b of el.children) b.classList.toggle("on", b.dataset.id === id);
    };
    for (const it of items) {
      el.appendChild(h("button", { type: "button", "data-id": it.id, onClick: () => { set(it.id); onChange(it.id); } }, [it.label]));
    }
    set(value);
    return { el, set };
  }

  /* ---- 可过滤下拉（combobox）：选项懒加载 + 输入过滤 ----
   * combo({ value, placeholder, title, onLoad(force) → Promise<选项[]>, onChange(value), where(item) })
   *   选项：{ value, label, sub, state, search, group }。打开下拉才取名单（onLoad；onLoad
   *   自己决定缓存），输入即过滤，↑↓ 选、Enter / 点击定、Esc 收起。返回
   *   { el, value, set(value, label), open(force), reload, refresh }。
   *   缺省措辞是目标角色名单；别的清单给 unit（「共 N <unit>」）、kind（「没有匹配的
   *   <kind>」）、empty、loading 换掉；选项上的 aux=true 不计进「共 N」。onToggle(open)
   *   在弹层开 / 收时各调一次——弹层是绝对定位的，装在会裁剪溢出的容器里时，容器据它
   *   临时放开裁剪。
   *   where(item)＝文本过滤之外的外部筛选（武器类型下拉这类）：只列它成立的选项，提示行的
   *   计数跟着变（「共 12 / 295 个套路」）；筛选条件变了由调用方调 refresh()，不重取名单。
   *   group＝选项的分组名：连着同名的选项前插一行不可点的分组头（组名＋本组当前列出几项）；
   *   输入过滤时不分组头。 */
  function combo(o) {
    const input = h("input", { class: "inp combo-in", type: "text", placeholder: o.placeholder || "", title: o.title || "", autocomplete: "off", spellcheck: "false", role: "combobox", "aria-autocomplete": "list" });
    const meta = h("div", { class: "combo-meta" });
    const list = h("div", { class: "combo-list", role: "listbox" });
    const pop = h("div", { class: "combo-pop", hidden: true }, [meta, list]);
    const el = h("div", { class: "combo" }, [
      input,
      h("button", { class: "combo-btn", type: "button", tabindex: "-1", title: "展开名单（再点刷新）", onClick: () => { input.focus(); api.open(true); } }, [icon("chevron-down", "sm")]),
      pop,
    ]);
    let value = o.value || "";
    let label = o.value || "";
    let items = [];
    let loadedAt = 0;
    let opened = false;
    let active = -1;
    let seq = 0; // 最新一次加载序：迟到的旧结果丢弃
    let filter = ""; // 过滤词与输入框文本分离：打开时输入框里是已选目标的名字，不算过滤
    let countEl = null; // 提示行的计数文字（加载成功后才有；render 按外部筛选的结果写）
    const pass = (it) => !o.where || o.where(it); // 外部筛选
    const matches = () => items.filter((it) => pass(it) && (!filter || String(it.search || it.label).toLowerCase().includes(filter)));
    // 高亮项对齐当前选中：pick 不改 active，再打开时若沿用旧索引，高亮会落在别的项上（Enter 就选错）；
    // 选中项被筛掉时没有高亮项（Enter 只收起，不换成别的）
    const syncActive = () => {
      const rows = matches();
      active = value ? rows.findIndex((it) => it.value === value) : rows.length ? 0 : -1;
    };
    const showLabel = () => {
      input.value = value ? label : "";
      input.title = label;
      el.classList.toggle("has-value", !!value);
    };
    const setOpened = (on) => {
      if (opened === on) return;
      opened = on;
      pop.hidden = !on;
      el.classList.toggle("open", on);
      if (o.onToggle) o.onToggle(on);
    };
    const close = () => {
      setOpened(false);
      filter = ""; // 收起＝清过滤词：之后的外部筛选重列（refresh）不被收起前输入的词带着走
      showLabel();
    };
    const pick = (it) => {
      value = it ? it.value : "";
      label = it ? it.label : value;
      close();
      if (o.onChange) o.onChange(value);
    };
    function render() {
      const rows = matches();
      if (active >= rows.length) active = rows.length - 1;
      const kids = [];
      let group = null;
      rows.forEach((it, i) => {
        // 分组头：没有文本过滤、这一项带分组名且和上一项不同组时插一行；几项＝当前列出的同组项数
        if (it.group && !filter && it.group !== group) {
          group = it.group;
          kids.push(h("div", { class: "combo-head", onPointerdown: (e) => e.preventDefault() }, [
            h("span", {}, [group]),
            h("span", { class: "combo-head-n" }, [rows.filter((r) => r.group === group).length + " 项"]),
          ]));
        }
        kids.push(h("div", {
          // 选中态叫 cur 不叫 sel：裸 .sel / .frow .sel 是原生 <select> 的规则（132px 定宽、
          // 边框＋箭头背景），combo 装在 .frow 里会被后代选择器命中，选中行被钉成窄条
          class: "combo-opt" + (i === active ? " on" : "") + (it.value === value ? " cur" : ""),
          role: "option",
          title: it.label,
          onPointerdown: (e) => e.preventDefault(), // 不抢输入框焦点（blur 会收起下拉）
          onClick: () => pick(it),
        }, [h("span", { class: "combo-lbl" }, [it.label]), it.sub ? h("span", { class: "combo-sub" }, [it.sub]) : null, it.state ? pstateBadge(it.state) : null]));
      });
      list.replaceChildren(...(rows.length ? kids : [h("div", { class: "combo-empty" }, [filter ? "没有匹配的" + (o.kind || "人") : o.empty || "（名单为空）"])]));
      if (countEl) {
        // 提示行的计数不含 aux 项；外部筛选筛掉一部分时写「共 几 / 共几」
        const total = items.filter((it) => !it.aux).length;
        const shown = o.where ? items.filter((it) => !it.aux && o.where(it)).length : total;
        countEl.textContent = "共 " + (shown === total ? total : shown + " / " + total) + " " + (o.unit || "人") + " · 输入即过滤";
      }
      el.setAttribute("aria-expanded", opened ? "true" : "false");
      const on = list.querySelector(".combo-opt.on");
      if (on && opened) { // 高亮行滚进可视区：长名单里选中项常在 260px 视口外
        const lr = list.getBoundingClientRect(), or = on.getBoundingClientRect();
        if (or.top < lr.top) list.scrollTop -= lr.top - or.top;
        else if (or.bottom > lr.bottom) list.scrollTop += or.bottom - lr.bottom;
      }
    }
    // metaLink 弹层提示行里的文字链。pointerdown 必须 preventDefault：否则按下就把
    // 焦点从输入框拿走 → blur 收起弹层 → click 落空（真浏览器里「刷新 / 重试」点不动）。
    const metaLink = (text, onClick) => h("span", { class: "link", onPointerdown: (e) => e.preventDefault(), onClick }, [text]);
    async function load(force) {
      const my = ++seq;
      meta.replaceChildren(h("span", { class: "dim" }, [o.loading || "加载名单…"]));
      countEl = null;
      try {
        items = (await o.onLoad(force)) || [];
      } catch (e) {
        if (my !== seq) return; // 已被更新的一次加载盖过：迟到的失败不作数
        // 失败保留手里的名单（同 S.loadPlayers），只换提示行；loadedAt 不动，下次打开会重试
        meta.replaceChildren(h("span", { class: "combo-err" }, [(e && e.message) || String(e), " ", metaLink("重试", () => load(true))]));
        render();
        return;
      }
      if (my !== seq) return;
      loadedAt = Date.now();
      // 提示行的计数不含 aux 项（「不配 / 随机」这类挂在清单头上的固定选项）；文字由 render 写
      //（外部筛选筛掉一部分时是「共 几 / 共几」）
      countEl = h("span", {});
      meta.replaceChildren(countEl, metaLink("刷新", () => load(true)));
      syncActive();
      render();
    }
    const open = (force) => {
      setOpened(true);
      filter = ""; // 打开 = 看全量；输入框文本选中，直接打字才成为过滤词
      input.select();
      // 懒加载：没取过、或上次取已超过 10s 才请求；否则直接用手里的名单
      if (force || !items.length || Date.now() - loadedAt > 10000) load(force);
      else { syncActive(); render(); }
    };
    const api = {
      el,
      input,
      get value() { return value; },
      set(v, l) { value = v || ""; label = l || value; showLabel(); },
      open,
      reload() { return load(true); },
      refresh() { syncActive(); render(); }, // 外部筛选（where）的条件变了：重列，不重取名单
    };
    input.addEventListener("focus", () => open(false));
    input.addEventListener("input", () => {
      setOpened(true);
      filter = input.value.trim().toLowerCase();
      active = 0;
      render();
    });
    input.addEventListener("blur", () => close());
    input.addEventListener("keydown", (e) => {
      const rows = matches();
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (!opened) return open(false);
        if (!rows.length) return;
        active = e.key === "ArrowDown" ? (active + 1) % rows.length : (active - 1 + rows.length) % rows.length;
        render();
      } else if (e.key === "Enter") {
        if (!opened) return;
        e.preventDefault();
        // 没有高亮项（当前目标不在名单里：已下线 / 名单过期）时只收起，不能悄悄换成名单第一人
        if (active >= 0 && active < rows.length) pick(rows[active]);
        else close();
      } else if (e.key === "Escape") {
        if (opened) {
          e.preventDefault();
          close();
        }
      } else if (e.key === "Tab") {
        if (!opened) return;
        const hit = rows.length === 1 ? rows[0] : rows.find((it) => it.label === input.value || it.value === input.value);
        if (hit) pick(hit);
        else close();
      }
    });
    showLabel();
    return api;
  }

  /* ---- toast ---- */
  const TOAST_ICON = { ok: "circle-check", info: "info", warn: "warn", error: "circle-alert" };

  function toast(msg, type, title, ms) {
    type = TOAST_ICON[type] ? type : "info";
    const box = document.getElementById("toasts");
    const dismiss = () => {
      clearTimeout(timer);
      el.classList.add("out");
      setTimeout(() => el.remove(), 220);
    };
    const el = h("div", { class: "toast " + type, role: "status" }, [
      icon(TOAST_ICON[type]),
      h("div", { class: "grow" }, [title ? h("div", { class: "t" }, [title]) : null, h("div", { class: "m" }, [msg])]),
      h("span", { class: "x", onClick: dismiss }, [icon("x", "xs")]),
    ]);
    const timer = setTimeout(dismiss, ms || 3800);
    box.appendChild(el);
    while (box.children.length > 5) box.firstChild.remove();
    return dismiss;
  }

  /* ---- 状态栏操作回显 ---- */
  function setOp(text) {
    const el = document.getElementById("sb-op");
    if (el) el.textContent = text ? fmtTime(Date.now()) + "  " + text : "";
  }

  /* ---- 对话框 ---- */
  // dialog({ title, message, tone: warn|danger|info|primary, icon, okText, cancelText,
  //          fields:[{name,label,value,placeholder,type,options}] }) → Promise<values|null>
  function dialog(o) {
    return new Promise((resolve) => {
      const root = document.getElementById("dlg-root");
      const tone = o.tone || "warn";
      const inputs = {};
      const close = (val) => {
        wrap.remove();
        document.removeEventListener("keydown", onKey);
        resolve(val);
      };
      const submit = () => {
        const out = {};
        for (const [k, el] of Object.entries(inputs)) {
          out[k] = el.value.trim();
          if (!out[k]) {
            el.focus();
            return;
          }
        }
        close(Object.keys(inputs).length ? out : true);
      };
      const onKey = (e) => {
        if (e.key === "Escape") close(null);
      };
      const body = [];
      if (o.message) body.push(h("div", { class: "dlg-msg" }, [o.message]));
      for (const f of o.fields || []) {
        const el = f.type === "select"
          ? h("select", { class: "sel" }, (f.options || []).map((op) => h("option", { value: op[0] }, [op[1]])))
          : h("input", { class: "inp" + (f.mono ? " mono" : ""), placeholder: f.placeholder || "", value: f.value || "", autocomplete: "off" });
        el.addEventListener("keydown", (e) => {
          if (e.key === "Enter") submit();
        });
        inputs[f.name] = el;
        body.push(h("div", { class: "dlg-field" }, [
          f.label ? h("div", { class: "dim", style: "font-size:12px;margin-bottom:4px" }, [f.label]) : null,
          el,
        ]));
      }
      const okBtn = h("button", { class: "btn " + (tone === "danger" ? "btn-danger" : tone === "primary" ? "btn-primary" : tone === "info" ? "btn-info" : "btn-warn"), onClick: submit }, [o.okText || "确定"]);
      const cancelBtn = h("button", { class: "btn", onClick: () => close(null) }, [o.cancelText || "取消"]);
      const wrap = h("div", {
        class: "dlg-wrap",
        onClick: (e) => {
          if (e.target === wrap) close(null);
        },
      }, [
        h("div", { class: "dlg", role: "dialog", "aria-modal": "true" }, [
          h("div", { class: "dlg-title " + tone }, [icon(o.icon || (tone === "danger" ? "circle-alert" : tone === "info" ? "info" : "warn")), o.title]),
          body,
          h("div", { class: "dlg-ft" }, [cancelBtn, okBtn]),
        ]),
      ]);
      document.addEventListener("keydown", onKey);
      root.appendChild(wrap);
      const first = Object.values(inputs)[0];
      (first || (tone === "danger" ? cancelBtn : okBtn)).focus();
    });
  }

  const confirm = (o) => dialog(o).then((r) => r !== null);
  const prompt = (o) => dialog(o).then((r) => (r && r !== true ? r : null));

  /* ---- 抽屉 ---- */
  let drawerClose = null;

  // openDrawer({ title, sub, status, iconEl, body, footer, onClose }) → { el, body, foot, setBody, setFooter, close }
  function openDrawer(o) {
    const dr = document.getElementById("drawer");
    const scrim = document.getElementById("scrim");
    if (drawerClose) drawerClose(); // 换内容也要走旧抽屉的 onClose，否则它挂的 Bus 订阅永远摘不掉
    dr.innerHTML = "";
    const bd = h("div", { class: "drawer-bd" });
    const ft = h("div", { class: "drawer-ft" });
    dr.append(
      h("div", { class: "drawer-hd" }, [
        o.iconEl || null,
        h("div", { class: "grow", style: "min-width:0" }, [
          h("div", { class: "dr-name" }, [o.title, o.status ? h("span", { style: "margin-left:8px" }, [o.status]) : null]),
          o.sub ? h("div", { class: "dr-sub ellipsis" }, [o.sub]) : null,
        ]),
        h("button", { class: "btn btn-ghost btn-icon x", title: "关闭", onClick: () => close() }, [icon("x")]),
      ]),
      bd,
      ft,
    );
    const onKey = (e) => {
      if (e.key === "Escape") close();
    };
    const hide = () => {
      dr.classList.remove("open");
      scrim.classList.remove("show");
      dr.setAttribute("aria-hidden", "true");
      document.removeEventListener("keydown", onKey);
      drawerClose = null;
    };
    const close = () => {
      hide();
      if (o.onClose) o.onClose();
    };
    const api = {
      el: dr,
      body: bd,
      foot: ft,
      setBody(node) {
        bd.replaceChildren(node || "");
        bd.scrollTop = 0;
      },
      setFooter(node) {
        ft.replaceChildren(node || "");
        ft.style.display = node ? "" : "none";
      },
      close,
    };
    api.setBody(typeof o.body === "function" ? o.body(api) : o.body);
    api.setFooter(typeof o.footer === "function" ? o.footer(api) : o.footer);
    dr.classList.add("open");
    scrim.classList.add("show");
    dr.setAttribute("aria-hidden", "false");
    document.addEventListener("keydown", onKey);
    scrim.onclick = close;
    drawerClose = close;
    return api;
  }

  function closeDrawer() {
    if (drawerClose) drawerClose();
  }

  /* ---- 折线图 ---- */
  let chartSeq = 0;
  const r1 = (v) => Math.round(v * 10) / 10;

  // Catmull-Rom → 三次贝塞尔（平滑曲线）
  function smoothPath(pts) {
    if (!pts.length) return "";
    if (pts.length === 1) return `M${r1(pts[0][0])},${r1(pts[0][1])}`;
    let d = `M${r1(pts[0][0])},${r1(pts[0][1])}`;
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[i - 1] || pts[i];
      const p1 = pts[i];
      const p2 = pts[i + 1];
      const p3 = pts[i + 2] || p2;
      d += ` C${r1(p1[0] + (p2[0] - p0[0]) / 6)},${r1(p1[1] + (p2[1] - p0[1]) / 6)} ${r1(p2[0] - (p3[0] - p1[0]) / 6)},${r1(p2[1] - (p3[1] - p1[1]) / 6)} ${r1(p2[0])},${r1(p2[1])}`;
    }
    return d;
  }

  // lineChart(host, { data:[{t,v}], height, color, yFmt, xFmt, tipFmt, unit }) → { setData, destroy }
  // v < 0 / null = 当时不可达：曲线在该处断开，不连线。
  function lineChart(host, o) {
    o = Object.assign({ height: 190, color: "var(--accent)", yFmt: (v) => v, xFmt: (t) => fmtTime(t * 1000), padL: 34 }, o);
    const box = h("div", { class: "chart" });
    const tip = h("div", { class: "chart-tip" });
    const id = "cg" + ++chartSeq;
    let pts = []; // 每个点在图上的 [x, y]（无效点为 null）
    host.replaceChildren(box);

    function render() {
      const data = o.data || [];
      const W = Math.max(host.clientWidth || 300, 240);
      const H = o.height;
      const padL = o.padL, padR = 12, padT = 10, padB = 22;
      const ok = (d) => d.v !== null && d.v !== undefined && d.v >= 0;
      let max = 0;
      for (const d of data) if (ok(d) && d.v > max) max = d.v;
      max = Math.max(4, Math.ceil(max / 4) * 4);
      const x = (i) => padL + (data.length > 1 ? (i / (data.length - 1)) * (W - padL - padR) : 0);
      const y = (v) => padT + (1 - v / max) * (H - padT - padB);
      pts = data.map((d, i) => (ok(d) ? [x(i), y(d.v)] : null));
      const parts = [];
      for (let k = 0; k <= 4; k++) {
        const v = (max / 4) * k;
        const yy = y(v);
        parts.push(`<line class="grid-line" x1="${padL}" x2="${W - padR}" y1="${r1(yy)}" y2="${r1(yy)}"/>`);
        parts.push(`<text class="axis-text" x="${padL - 8}" y="${r1(yy + 4)}" text-anchor="end">${o.yFmt(v)}</text>`);
      }
      const n = data.length;
      const ticks = n ? Math.min(6, Math.max(2, n)) : 0;
      for (let k = 0; k < ticks; k++) {
        const i = Math.round((k / (ticks - 1)) * (n - 1));
        parts.push(`<text class="axis-text" x="${r1(x(i))}" y="${H - 6}" text-anchor="${k === 0 ? "start" : k === ticks - 1 ? "end" : "middle"}">${o.xFmt(data[i].t)}</text>`);
      }
      // 有效点连成段；每段一条线 + 一块面积
      const segs = [];
      let cur = [];
      pts.forEach((p, i) => {
        if (p) cur.push(i);
        else if (cur.length) {
          segs.push(cur);
          cur = [];
        }
      });
      if (cur.length) segs.push(cur);
      const shapes = segs.map((idx) => {
        const pp = idx.map((i) => pts[i]);
        const line = smoothPath(pp);
        const area = `${line} L${r1(pp[pp.length - 1][0])},${H - padB} L${r1(pp[0][0])},${H - padB} Z`;
        return `<path d="${area}" fill="url(#${id})"/><path class="line" d="${line}" style="stroke:${o.color}"/>`;
      });
      const last = pts.filter(Boolean).pop();
      box.firstChild && box.firstChild.remove();
      box.prepend(svgEl(`<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}">
        <defs><linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style="stop-color:${o.color};stop-opacity:.26"/>
          <stop offset="1" style="stop-color:${o.color};stop-opacity:0"/>
        </linearGradient></defs>
        ${parts.join("")}
        ${shapes.join("")}
        ${last ? `<circle cx="${r1(last[0])}" cy="${r1(last[1])}" r="3.5" style="fill:${o.color}" stroke="var(--surface)" stroke-width="2"/>` : ""}
        <line class="crosshair" x1="0" x2="0" y1="${padT}" y2="${H - padB}" style="opacity:0"/>
        <circle class="hdot" r="4" style="fill:${o.color};opacity:0" stroke="var(--surface)" stroke-width="2"/>
      </svg>`));
      if (!box.contains(tip)) box.appendChild(tip);
    }

    function onMove(e) {
      if (!pts.length) return;
      const rect = box.getBoundingClientRect();
      const px = e.clientX - rect.left;
      let best = -1, dist = Infinity;
      pts.forEach((p, i) => {
        if (!p) return;
        const d = Math.abs(p[0] - px);
        if (d < dist) {
          dist = d;
          best = i;
        }
      });
      if (best < 0) return;
      const d = o.data[best];
      const p = pts[best];
      const svg = box.querySelector("svg");
      if (!svg) return;
      const ch = svg.querySelector(".crosshair");
      const dot = svg.querySelector(".hdot");
      ch.setAttribute("x1", p[0]);
      ch.setAttribute("x2", p[0]);
      ch.style.opacity = 1;
      dot.setAttribute("cx", p[0]);
      dot.setAttribute("cy", p[1]);
      dot.style.opacity = 1;
      tip.innerHTML = `<span class="dim">${o.tipFmt ? o.tipFmt(d.t) : fmtDT(d.t)}</span><br><b>${d.v}</b> ${o.unit || ""}`;
      tip.style.opacity = 1;
      tip.style.left = Math.min(Math.max(p[0] - tip.offsetWidth / 2, 0), rect.width - tip.offsetWidth) + "px";
      tip.style.top = Math.max(p[1] - tip.offsetHeight - 12, 0) + "px";
    }

    function onLeave() {
      tip.style.opacity = 0;
      const svg = box.querySelector("svg");
      if (!svg) return;
      svg.querySelector(".crosshair").style.opacity = 0;
      svg.querySelector(".hdot").style.opacity = 0;
    }

    box.addEventListener("pointermove", onMove);
    box.addEventListener("pointerleave", onLeave);
    render();
    const ro = new ResizeObserver(render);
    ro.observe(host);
    return {
      setData(d) {
        o.data = d;
        render();
      },
      destroy() {
        ro.disconnect();
      },
    };
  }

  // spark(values, color) → 小 svg（KPI 角标曲线；值 < 0 的点跳过）
  function spark(values, color) {
    const W = 72, H = 24;
    const vals = (values || []).map((p) => (typeof p === "number" ? p : p.v)).filter((v) => v >= 0);
    if (vals.length < 2) return document.createDocumentFragment();
    let max = -Infinity, min = Infinity;
    for (const v of vals) {
      if (v > max) max = v;
      if (v < min) min = v;
    }
    if (max === min) max = min + 1;
    const pts = vals.map((v, i) => [1 + (i / (vals.length - 1)) * (W - 2), 2 + (1 - (v - min) / (max - min)) * (H - 4)]);
    return svgEl(`<svg class="spark" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}"><path d="${smoothPath(pts)}" fill="none" style="stroke:${color || "var(--accent)"}" stroke-width="1.5" stroke-linejoin="round"/></svg>`);
  }

  /* ---- 日志行渲染（日志中心 / 抽屉 / 控制台共用） ---- */
  // logLines(lines:[{t, svc, msg, lv}], { showSvc }) → DocumentFragment
  // 没有时间戳的行（观察模式下的旧日志、面板标记行）时间列留空对齐。
  const LV_TEXT = { info: "INFO", warn: "WARN", err: "ERROR", sys: "SYS", cmd: "CMD" };
  function logLines(lines, o) {
    o = o || {};
    const frag = document.createDocumentFragment();
    for (const l of lines) {
      let t = "";
      if (l.t) {
        const d = new Date(l.t);
        t = fmtTime(l.t) + "." + pad(d.getMilliseconds(), 3);
      }
      frag.appendChild(h("div", { class: "log-line " + (l.lv === "err" ? "err" : l.lv === "warn" ? "warn" : l.lv === "sys" || l.lv === "cmd" ? "cmd" : "") }, [
        h("span", { class: "log-t" }, [t]),
        o.showSvc === false ? null : h("span", { class: "log-svc-tag" }, [l.svc]),
        o.showLv === false ? null : h("span", { class: "log-lv" }, [LV_TEXT[l.lv] || "INFO"]),
        h("span", { class: "log-msg" }, [l.msg]),
      ]));
    }
    return frag;
  }

  Object.assign(UI, {
    h, setKids, icon, svgEl, btn, seg,
    fmtTime, fmtDate, fmtDT, fmtBytes, fmtMB, fmtCap, shortCPU, fmtUp, fmtDur, fmtNum, ago,
    svcBadge, svcDot, svcKey, pstateBadge, PSTATE,
    card, table, emptyRow, empty, kv, chip, barRow, avatar, combo,
    toast, setOp, dialog, confirm, prompt,
    openDrawer, closeDrawer, isDrawerOpen: () => !!drawerClose,
    lineChart, spark, logLines,
  });
  window.UI = UI;
  window.Pages = window.Pages || {}; // 页面注册表（各 pages/*.js 往里挂；app.js 据此建导航）
})();
