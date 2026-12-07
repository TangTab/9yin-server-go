// app.js —— 外壳：导航 / hash 路由 / 顶栏状态 / 状态栏 / 主题 / 折叠 / 全局轮询。
// 轮询 = S.refresh()（/api/overview 每拍，名单 / 日志概况分档）→ 顶栏 → 当前页。
(function () {
  "use strict";
  const { h, icon } = UI;
  const TICK_MS = 2500;
  const App = { autoRefresh: true, gmTarget: "" };
  let current = null; // 当前页实例 { page, refresh, destroy }
  let inflight = null; // 进行中的刷新（页面隐藏期间 / 手连点不叠加）

  const store = {
    get(k) {
      try { return localStorage.getItem(k); } catch (e) { return null; }
    },
    set(k, v) {
      try { localStorage.setItem(k, v); } catch (e) { /* 禁用时忽略 */ }
    },
  };

  /* ---- 导航（单一来源：Pages 注册表；GM 子页 = Pages.gm.children） ---- */
  const NAV = [
    { label: "监控", items: ["overview", "server", "alerts"] },
    { label: "运维", items: ["services", "ratio", "logs"] },
    { label: "玩家", items: ["players", "roles"] },
    { label: "GM 工具", items: ["gm", "clone", "ngpoint"] },
  ];

  function buildNav() {
    const nav = document.getElementById("nav");
    const kids = [];
    for (const g of NAV) {
      kids.push(h("div", { class: "nav-label" }, [g.label]));
      for (const id of g.items) {
        const pg = Pages[id];
        kids.push(h("a", { class: "nav-item", href: "#/" + id + (pg.children ? "/" + pg.children[0].id : ""), "data-target": id, title: pg.title }, [
          icon(pg.icon), h("span", { class: "lbl" }, [pg.title]), h("span", { class: "badge-n", style: "display:none" }),
        ]));
        if (pg.children) {
          kids.push(h("div", { class: "nav-sub", style: "display:none" }, pg.children.map((c) => h("a", { class: "nav-item sub", href: "#/" + id + "/" + c.id, "data-target": id + "/" + c.id }, [h("span", { class: "lbl" }, [c.title])]))));
        }
      }
    }
    nav.replaceChildren(...kids);
  }

  function markActive(target) {
    const head = target.split("/")[0];
    document.querySelectorAll("#nav .nav-item").forEach((a) => a.classList.toggle("active", a.dataset.target === target));
    document.querySelectorAll("#nav .nav-sub").forEach((box) => {
      const first = box.querySelector(".nav-item");
      box.style.display = first && first.dataset.target.split("/")[0] === head ? "" : "none";
    });
  }

  /* ---- 路由：#/<page>[/<sub>] ---- */
  function parseHash() {
    const seg = (location.hash.replace(/^#\/?/, "") || "overview").split("/").filter(Boolean);
    return { id: Pages[seg[0]] ? seg[0] : "overview", sub: seg[1] || "" };
  }

  function show() {
    const { id, sub } = parseHash();
    const pg = Pages[id];
    // 子页不在注册表里（#/gm/xxx）时页面自己回落到首个子页，导航高亮也要跟着回落
    const subId = sub && pg.children ? (pg.children.some((c) => c.id === sub) ? sub : pg.children[0].id) : "";
    markActive(id + (subId ? "/" + subId : ""));
    document.getElementById("page-title").textContent = pg.title;
    document.getElementById("page-desc").textContent = pg.desc || "";
    document.title = pg.title + " · 九阴运维面板";
    const view = document.getElementById("view");
    if (current && current.destroy) {
      try {
        current.destroy();
      } catch (err) {
        console.error("page destroy failed:", err);
      }
    }
    current = null;
    UI.closeDrawer();
    view.replaceChildren();
    try {
      const inst = pg.mount(view, sub) || {};
      current = { page: pg, refresh: inst.refresh, destroy: inst.destroy };
      view.scrollTop = 0;
    } catch (err) {
      console.error("page mount failed:", err);
      view.replaceChildren(h("div", { class: "card", style: "padding:20px;color:var(--danger)" }, ["页面加载失败：" + ((err && err.message) || err)]));
    }
    renderBadges();
    refreshPage();
  }

  // refreshPage 当前页刷新；同步抛错也只记日志（路由 / 轮询的调用方都不该被拖垮）
  function refreshPage() {
    if (!current || !current.refresh) return;
    try {
      const p = current.refresh();
      if (p && p.catch) p.catch((e) => console.error("page refresh failed:", e));
      return p;
    } catch (err) {
      console.error("page refresh failed:", err);
    }
  }

  App.go = function (path) {
    const hash = "#/" + path;
    if (location.hash === hash) show();
    else location.hash = hash;
  };

  /* ---- 顶栏 / 状态栏 / 角标 ---- */
  function pill(id, cls, text) {
    const el = document.getElementById(id);
    el.querySelector(".dot").className = "dot " + cls;
    el.querySelector(".v").textContent = text;
  }

  function renderTop() {
    const w = S.world || {};
    const alive = !!w.alive && !S.down;
    pill("pill-world", S.down ? "danger" : alive ? "ok pulse" : "danger", S.down ? "不可达" : alive ? S.worldShort(w.state) : "离线");
    pill("pill-online", S.online > 0 ? "ok" : "idle", S.online >= 0 ? String(S.online) : "-");
    pill("pill-db", S.db.ok ? "ok" : S.db.configured ? "danger" : "idle", S.db.ok ? "正常" : S.db.configured ? "不可用" : "未配置");
    document.querySelector("#pill-mode .v").textContent = S.mode === "single" ? "合一形态" : "集群形态";
    document.getElementById("clock").textContent = UI.fmtTime(Date.now());
    const conn = document.getElementById("conn");
    conn.querySelector(".dot").className = "dot " + (S.down ? "danger pulse" : "ok pulse");
    conn.querySelector(".conn-t").textContent = S.down ? "面板不可达" : "已连接";
    conn.title = S.down ? S.error : "面板进程连接正常";
    const P = S.panel;
    const sbConn = document.getElementById("sb-conn");
    sbConn.replaceChildren(h("span", { class: "dot " + (S.down ? "danger" : "ok") }), S.down ? S.error : (P ? "面板 PID " + P.pid + " · " + P.addr : "已连接") + " · 轮询 " + (App.autoRefresh ? TICK_MS / 1000 + "s" : "关"));
    if (P) document.getElementById("sb-build").textContent = P.goVersion + " · 面板启动于 " + UI.fmtDT(P.startedAt * 1000);
  }

  function renderBadges() {
    document.querySelectorAll("#nav .nav-item").forEach((a) => {
      const pg = Pages[a.dataset.target.split("/")[0]];
      let n = null;
      try {
        n = pg && pg.badge ? pg.badge() : null;
      } catch (e) {
        n = null;
      }
      const b = a.querySelector(".badge-n");
      if (!b) return;
      b.textContent = n || "";
      b.style.display = n ? "" : "none";
    });
  }

  /* ---- 全局轮询 ---- */
  function tick() {
    if (inflight) return inflight;
    inflight = S.refresh()
      .then(() => {
        try {
          renderTop();
          renderBadges();
        } catch (e) {
          console.error("render top failed:", e); // 顶栏画错不该拖垮同拍的抽屉刷新与页面刷新
        }
        Bus.emit("tick"); // 服务 / 玩家详情抽屉的实时值只靠这个事件刷（轮询不经过页面 refresh）
        document.getElementById("sb-refresh").replaceChildren(h("span", { class: "dot " + (S.down ? "danger" : "ok") }), "刷新于 " + UI.fmtTime(Date.now()));
        return refreshPage();
      })
      .catch((e) => console.error("tick failed:", e))
      .finally(() => {
        inflight = null;
      });
    return inflight;
  }
  App.tick = tick;

  // setAutoRefresh 自动刷新开关（总览页）：改完立即补一拍，状态栏的「轮询」字样才会跟着变
  App.setAutoRefresh = function (on) {
    App.autoRefresh = !!on;
    return tick();
  };

  /* ---- 主题 / 导航折叠 ---- */
  function setTheme(t) {
    document.documentElement.dataset.theme = t;
    store.set("panel-theme", t);
    document.getElementById("theme-toggle").replaceChildren(icon(t === "dark" ? "sun" : "moon"));
  }

  function toggleNav() {
    document.body.classList.toggle("collapsed");
    store.set("panel-nav", document.body.classList.contains("collapsed") ? "1" : "0");
    // 折叠后图表宽度由 lineChart 的 ResizeObserver 跟着重算，不用手动派发 resize
  }

  /* ---- 启动 ---- */
  function boot() {
    setTheme(store.get("panel-theme") === "light" ? "light" : "dark");
    if (store.get("panel-nav") === "1") document.body.classList.add("collapsed");
    buildNav();
    document.getElementById("nav-toggle").replaceChildren(icon("panel"));
    document.getElementById("btn-refresh").replaceChildren(icon("refresh"));
    document.getElementById("nav-toggle").addEventListener("click", toggleNav);
    document.getElementById("theme-toggle").addEventListener("click", () => setTheme(document.documentElement.dataset.theme === "dark" ? "light" : "dark"));
    document.getElementById("btn-refresh").addEventListener("click", (e) => {
      const ic = e.currentTarget.querySelector(".ic");
      ic.classList.add("spin");
      setTimeout(() => ic.classList.remove("spin"), 700);
      tick();
    });
    document.getElementById("pill-online").addEventListener("click", () => App.go("players"));
    document.getElementById("pill-world").addEventListener("click", () => Shared.serviceDrawer("world"));

    Bus.on("op", (t) => UI.setOp(t));
    Bus.on("svc", () => { refreshPage(); renderBadges(); }); // 服务状态变化即时回显
    window.addEventListener("hashchange", show);
    show();
    tick(); // 开页即取一拍：顶栏 / 状态栏不用干等第一个 2.5s 间隔
    setInterval(() => { if (App.autoRefresh && !document.hidden) tick(); }, TICK_MS);
    setInterval(() => { document.getElementById("clock").textContent = UI.fmtTime(Date.now()); }, 1000);
    document.addEventListener("visibilitychange", () => { if (!document.hidden) tick(); }); // 回到页签立即补一拍
  }

  window.App = App;
  boot();
})();
