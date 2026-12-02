// alerts.js —— 告警中心：nx_monitor 流水（监控服 OnReportWarning 落库）。行只有
// 时间 / 类型码 / 对象 / 原因四个字段——没有级别与处理状态，界面不编这两项；
// 类型按 internal/fssolomonitor 的 16 型码表显示中文名，可按类型过滤。
(function () {
  "use strict";
  const { h, icon, btn, card, table, chip } = UI;

  const isToday = (time) => String(time || "").slice(0, 10) === UI.fmtDate(Date.now());

  Pages.alerts = {
    title: "告警中心",
    desc: "监控服告警流水（nx_monitor）",
    icon: "alert",
    badge: () => {
      const n = S.alerts.filter((a) => isToday(a.time)).length;
      return n ? String(n) : null;
    },
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);
      let fType = "all", fToday = false, limit = 100;
      let typeSig = null;

      const chips = h("div", { class: "chips" });
      const typeSel = h("select", { class: "sel", style: "max-width:260px", onchange: () => { fType = typeSel.value; render(); } });
      const limitSel = h("select", { class: "sel", onchange: () => { limit = +limitSel.value; load(); } }, [50, 100, 200, 500].map((n) => h("option", { value: String(n) }, ["最近 " + n + " 条"])));
      limitSel.value = "100";
      const countTxt = h("span", { class: "dim ellipsis", style: "font-size:12px;max-width:420px" });
      const todaySw = h("span", { class: "switch" });
      root.appendChild(h("div", { class: "toolbar" }, [typeSel, h("span", { class: "switch-row", onClick: () => { fToday = !fToday; todaySw.classList.toggle("on", fToday); render(); } }, [todaySw, "只看今日"]), limitSel, countTxt, h("span", { class: "grow" }), chips]));

      const t = table([{ title: "时间", cls: "num" }, { title: "类型" }, { title: "对象" }, { title: "原因", cls: "wrap" }]);
      root.appendChild(card({ title: "告警流水", icon: "alert", sub: "nx_monitor 倒序 · 点击行查看详情", flush: true, actions: [
        btn("刷新", { icon: "refresh", sm: true, onClick: () => load() }),
      ], body: t.el }).el);

      function row(a) {
        const sys = a.name === "S";
        return h("tr", { class: "clickable", onClick: () => Shared.alertDrawer(a) }, [
          h("td", { class: "num" }, [a.time || "-"]),
          h("td", {}, [h("span", { class: "badge " + (sys ? "warn" : "accent") }, [h("i", { class: "dot" }), S.alertTypeLabel(a)]), h("span", { class: "tag", style: "margin-left:6px", title: "nx_monitor.type" }, ["#" + a.type])]),
          h("td", {}, [sys ? h("span", { class: "dim" }, ["监控服"]) : h("span", { class: "mono" }, [a.name || "-"])]),
          h("td", { class: "wrap dim", style: "max-width:520px" }, [a.reason || "-"]),
        ]);
      }

      function render() {
        const today = S.alerts.filter((a) => isToday(a.time)).length;
        const sysN = S.alerts.filter((a) => a.name === "S").length;
        chips.replaceChildren(chip("在册", S.alerts.length), chip("今日", today), chip("系统告警", sysN));
        const present = new Map(); // 类型码 → 名称（只列数据里出现过的类型）
        for (const a of S.alerts) if (!present.has(a.type)) present.set(a.type, S.alertTypeLabel(a));
        const sig = [...present.keys()].sort((x, y) => x - y).join();
        if (sig !== typeSig) {
          typeSig = sig;
          typeSel.replaceChildren(h("option", { value: "all" }, ["全部类型"]), ...[...present.keys()].sort((x, y) => x - y).map((k) => h("option", { value: String(k) }, [present.get(k)])));
        }
        typeSel.value = fType === "all" || present.has(+fType) ? fType : "all";
        if (typeSel.value === "all") fType = "all";
        let list = S.alerts;
        if (fType !== "all") list = list.filter((a) => a.type === +fType);
        if (fToday) list = list.filter((a) => isToday(a.time));
        countTxt.textContent = S.alertsError ? (S.db.configured ? S.alertsError : "未配置 MySQL，告警流水不可用") : "显示 " + list.length + " 条" + (S.db.configured && !S.db.ok ? "（面板连库失败）" : "");
        countTxt.style.color = S.alertsError && S.db.configured ? "var(--danger)" : "";
        countTxt.title = countTxt.textContent;
        t.setRows(!S.db.configured ? [UI.emptyRow(4, "面板未配置 MySQL（env.server 的 NINEYIN_MYSQL_DSN），告警流水不可用", "database")]
          : !S.alerts.length && S.alertsError ? [UI.emptyRow(4, S.alertsError, "circle-alert")]
            : list.length ? list.map(row) : [UI.emptyRow(4, S.alerts.length ? "没有匹配的告警" : "（暂无告警）", "circle-check")]);
      }

      function load() {
        return S.loadAlerts(limit).then(render);
      }
      load();
      return { refresh: () => { if (S.tick % 2 === 1) return load(); } }; // 5s 一查，不每拍打库
    },
  };
})();
