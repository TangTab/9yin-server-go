// overview.js —— 总览：快捷操作 + KPI 条 + 在线趋势 + 集群概况 + 服务健康 /
// 近期异常 + 最近告警。数据全部来自 /api/overview、/api/onlinehist、
// /api/logs/summary、/api/alerts（S.refresh 分档轮询）。
(function () {
  "use strict";
  const { h, icon, btn, seg, card, chip, barRow, spark, svcBadge, svcDot, setKids } = UI;

  const nOrDash = (n) => (n >= 0 ? String(n) : "-");
  const isToday = (time) => String(time || "").slice(0, 10) === UI.fmtDate(Date.now());

  function worldSwitch(open) {
    Shared.worldSwitch(open);
  }

  Pages.overview = {
    title: "总览",
    desc: "集群健康度、在线趋势与近期告警",
    icon: "dashboard",
    badge: () => {
      const n = S.alerts.filter((a) => isToday(a.time)).length;
      return n ? String(n) : null;
    },
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      /* ---- 快捷操作条 ---- */
      const autoSw = h("span", { class: "switch" + (App.autoRefresh ? " on" : "") });
      const autoRow = h("span", { class: "switch-row", onClick: () => {
        App.setAutoRefresh(!App.autoRefresh);
        autoSw.classList.toggle("on", App.autoRefresh);
      } }, [autoSw, "自动刷新 2.5s"]);
      root.appendChild(h("div", { class: "toolbar" }, [
        h("span", { class: "dim", style: "font-size:12px" }, ["快捷操作"]),
        btn("启动全部（依赖序）", { icon: "play", cls: "btn-info", onClick: () => Shared.svcAll("start") }),
        btn("停止全部（逆序）", { icon: "square", cls: "btn-danger", onClick: () => Shared.svcAll("stop") }),
        h("span", { class: "sep" }),
        btn("开服", { icon: "power", cls: "btn-ghost", onClick: () => worldSwitch(true) }),
        btn("关服（拒新登录）", { icon: "lock", cls: "btn-warn", onClick: () => worldSwitch(false) }),
        h("span", { class: "grow" }),
        autoRow,
      ]));

      /* ---- KPI 条 ---- */
      const kpis = h("div", { class: "card kpis" });
      const K = {};
      const kpi = (key, ic, label) => {
        const v = h("div", { class: "kpi-value" });
        const s = h("div", { class: "kpi-sub" });
        const x = h("span", { class: "kpi-extra" });
        K[key] = { v, s, x };
        kpis.appendChild(h("div", { class: "kpi" }, [h("div", { class: "kpi-label" }, [icon(ic), label]), v, s, x]));
      };
      kpi("world", "globe", "世界状态");
      kpi("online", "users", "在线玩家");
      kpi("svc", "layers", "服务");
      kpi("mem", "cpu", "内存负载");
      kpi("db", "database", "数据库");
      kpi("alert", "alert", "今日告警");
      root.appendChild(kpis);

      /* ---- 在线趋势 + 集群概况 ---- */
      let range = "6h";
      const note = h("span", { class: "dim", style: "font-size:12px" });
      const rangeSeg = seg([{ id: "1h", label: "1 小时" }, { id: "6h", label: "6 小时" }, { id: "24h", label: "24 小时" }], range, (id) => {
        range = id;
        refresh();
      });
      const chartHost = h("div", { style: "padding:6px 6px 2px" });
      const chartCard = card({ title: "在线趋势", icon: "activity", sub: "在线玩家 · 面板定时采样", actions: [note, rangeSeg.el], body: chartHost });
      const chart = UI.lineChart(chartHost, { data: [], height: 196, unit: "人" });
      const wRow = h("div", { class: "toolbar", style: "cursor:pointer", onClick: () => Shared.serviceDrawer("world") });
      const chips = h("div", { class: "chips" });
      const bars = h("div");
      const sideCard = card({ title: "集群概况", icon: "activity", sub: "world echo / 主机", body: h("div", {}, [
        h("div", { class: "section-title" }, [icon("globe", "sm"), "世界服"]),
        h("div", { style: "margin:6px 0 12px" }, [wRow]),
        h("div", { class: "section-title", onClick: () => App.go("players"), style: "cursor:pointer" }, [icon("users", "sm"), "玩家"]),
        h("div", { style: "margin:6px 0 12px" }, [chips]),
        h("div", { class: "section-title", onClick: () => App.go("server"), style: "cursor:pointer" }, [icon("cpu", "sm"), "主机资源"]),
        h("div", { style: "margin-top:6px" }, [bars]),
      ]) });
      root.appendChild(h("div", { class: "grid g-21" }, [chartCard.el, sideCard.el]));

      /* ---- 服务健康 + 最近告警 ---- */
      const svcGrid = h("div", { class: "svc-grid" });
      const excList = h("div", { class: "exc-list" });
      const svcCard = card({ title: "服务健康", icon: "layers", sub: "点击查看详情", flush: true, actions: [
        btn("服务管理", { icon: "chevron-right", sm: true, cls: "btn-ghost", onClick: () => App.go("services") }),
      ], body: h("div", {}, [
        h("div", { style: "padding:10px" }, [svcGrid]),
        h("div", { class: "exc-hd" }, [icon("warn", "sm"), "近期异常", h("span", { class: "dim", style: "font-weight:400" }, ["日志尾部 WARN / ERROR 行，跨服务"])]),
        excList,
      ]) });
      const alList = h("div", { class: "al-list" });
      const alCard = card({ title: "最近告警", icon: "alert", sub: "nx_monitor 流水", flush: true, actions: [
        btn("告警中心", { icon: "chevron-right", sm: true, cls: "btn-ghost", onClick: () => App.go("alerts") }),
      ], body: alList });
      root.appendChild(h("div", { class: "grid g-21" }, [svcCard.el, alCard.el]));

      /* ---- 刷新 ---- */
      function series() {
        const now = Date.now() / 1000;
        const span = range === "1h" ? 3600 : range === "6h" ? 6 * 3600 : 24 * 3600;
        return S.hist.filter((p) => p.t >= now - span).map((p) => ({ t: p.t, v: p.v < 0 ? null : p.v }));
      }

      function refresh() {
        const c = S.counts();
        const svcs = S.services;
        const running = svcs.filter((s) => s.state === "running").length;
        const ext = svcs.filter((s) => s.state === "external").length;
        const stopped = svcs.filter((s) => s.state === "stopped").length;
        const w = S.world || {};
        const short = w.alive ? S.worldShort(w.state) : "离线";

        K.world.v.replaceChildren(h("span", { class: w.alive ? (short === "Opened" ? "ok" : "warn") : "dim" }, [short]), h("span", { class: "unit" }, [S.mode === "single" ? "合一服" : "集群"]));
        K.world.s.textContent = S.down ? "面板不可达" : w.alive ? "在册 " + nOrDash(c.player) + " · 活跃 " + nOrDash(c.active) : "world echo 不可达";
        K.online.v.replaceChildren(nOrDash(S.online), h("span", { class: "unit" }, [S.online >= 0 ? "在线" : "未知"]));
        K.online.s.textContent = "排队 " + nOrDash(c.queuing) + " · 离线 " + nOrDash(c.offline);
        K.online.x.replaceChildren(h("span", { class: "spark" }, [spark(S.liveHist)]));
        K.svc.v.replaceChildren(String(running + ext), h("span", { class: "unit" }, ["/ " + svcs.length]));
        setKids(K.svc.s, "托管 " + running + " · 外部 " + ext, stopped ? h("span", { style: "color: var(--warn)" }, [" · 停止 " + stopped]) : "");
        const H = S.host;
        if (H && H.memTotal > 0) {
          const used = H.memTotal - H.memAvail;
          const ratio = used / H.memTotal;
          K.mem.v.replaceChildren(Math.round(ratio * 100) + "", h("span", { class: "unit" }, ["%"]));
          K.mem.s.replaceChildren(
            h("div", { class: "bar", style: "display:inline-block;width:64px;vertical-align:middle;margin-right:6px" }, [h("i", { style: { width: Math.round(ratio * 100) + "%" } })]),
            UI.fmtCap(used) + " / " + UI.fmtCap(H.memTotal),
          );
        } else {
          K.mem.v.replaceChildren("-");
          K.mem.s.textContent = "主机内存读不到";
        }
        K.db.v.replaceChildren(h("span", { class: S.db.ok ? "ok" : S.db.configured ? "danger" : "dim" }, [S.db.ok ? "正常" : S.db.configured ? "不可用" : "未配置"]));
        K.db.s.textContent = S.db.ok ? "MySQL · " + S.db.ms + " ms" : S.db.configured ? "面板连库失败" : "未设 NINEYIN_MYSQL_DSN";
        const today = S.alerts.filter((a) => isToday(a.time)).length;
        K.alert.v.replaceChildren(S.alertsError ? "-" : String(today), h("span", { class: "unit" }, ["条"]));
        K.alert.s.textContent = S.alertsError ? (S.db.configured ? "告警表不可用" : "未配置 MySQL") : "共 " + S.alerts.length + " 条在册";

        // 在线趋势
        const pts = series();
        chart.setData(pts);
        note.textContent = S.hist.length < 2
          ? "采样中（面板每 " + S.histInterval + "s 记一点，已有 " + S.hist.length + " 点）"
          : S.hist.filter((p) => p.v < 0).length ? "断开处 = 当时 world 不可达" : "";

        // 集群概况
        const wsv = S.svc("world");
        const wUp = S.svcUpSec(wsv);
        wRow.replaceChildren(
          h("span", { class: svcDot(wsv) }),
          h("b", { style: "font-size:14px;color:" + (w.alive ? (short === "Opened" ? "var(--ok)" : "var(--warn)") : "var(--text-3)") }, [short]),
          h("span", { class: "dim", style: "font-size:12px" }, [w.alive ? (wsv ? wsv.title : "世界服") : "echo 不可达"]),
          h("span", { class: "grow" }),
          h("span", { class: "mono dim", style: "font-size:12px" }, ["运行 " + UI.fmtUp(wUp)]),
        );
        chips.replaceChildren(chip("在册", nOrDash(c.player)), chip("在线", nOrDash(c.online)), chip("活跃", nOrDash(c.active)), chip("排队", nOrDash(c.queuing)), chip("离线", nOrDash(c.offline)));
        if (H) {
          const cpu = H.cpuPercent;
          const used = H.memTotal - H.memAvail;
          const big = (H.disks || []).slice().sort((a, b) => b.total - a.total)[0];
          setKids(bars,
            barRow("CPU", cpu / 100, cpu >= 0 ? cpu.toFixed(0) + " %" : "-", "info"),
            barRow("内存", used / H.memTotal, UI.fmtCap(used) + " / " + UI.fmtCap(H.memTotal)),
            big ? barRow("磁盘 " + big.drive, big.used / big.total, UI.fmtCap(big.used) + " / " + UI.fmtCap(big.total)) : null,
            S.panel ? h("div", { class: "dim mono", style: "font-size:11.5px;margin-top:4px" }, ["面板 PID " + S.panel.pid + " · 启动于 " + UI.fmtDT(S.panel.startedAt * 1000)]) : null,
          );
        } else {
          bars.replaceChildren(h("div", { class: "hint" }, ["主机资源读不到"]));
        }

        // 服务健康
        svcGrid.replaceChildren(...svcs.map((s) => h("div", {
          class: "svc-tile" + (s.state === "stopped" && !S.busy[s.name] ? " stopped" : ""),
          title: s.title + " · :" + s.probePort,
          onClick: () => Shared.serviceDrawer(s.name),
        }, [
          h("span", { class: svcDot(s) }),
          h("span", { class: "nm" }, [s.name]),
          h("span", { class: "meta" }, [S.busy[s.name] ? SVC_BUSY_TEXT[S.busy[s.name]] : s.state === "stopped" ? "已停止" : ":" + s.probePort]),
        ])));
        svcCard.hd.querySelector(".sub").textContent = "托管 " + running + " · 外部 " + ext + " · 停止 " + stopped + " · 点击查看详情";

        // 近期异常：各服日志尾部的 WARN / ERROR 行，新的在前
        const exc = [];
        for (const row of S.logSummary || []) {
          for (const line of row.recent || []) exc.push(S.parseLogLine(line, row.name));
        }
        exc.sort((a, b) => (b.t || 0) - (a.t || 0));
        let excItems;
        if (S.logSummaryError) {
          excItems = [h("div", { class: "exc-item", style: "color:var(--danger)" }, [S.logSummaryError])];
        } else if (!exc.length) {
          excItems = [h("div", { class: "exc-item", style: "color:var(--text-3)" }, [icon("circle-check", "sm"), "各服日志尾部没有 WARN / ERROR 行"])];
        } else {
          excItems = exc.slice(0, 6).map((l) => h("div", { class: "exc-item", onClick: () => App.go("logs/" + l.svc) }, [
            h("span", { class: "exc-t" }, [l.t ? UI.fmtTime(l.t) : "-"]),
            h("span", { class: "exc-svc" }, [l.svc]),
            h("span", { class: "exc-lv " + l.lv }, [l.lv === "err" ? "ERROR" : "WARN"]),
            h("span", { class: "exc-msg" }, [l.msg]),
          ]));
        }
        excList.replaceChildren(...excItems);

        // 最近告警
        const list = S.alerts.slice(0, 6);
        alList.replaceChildren(...(S.alertsError ? [UI.empty(S.db.configured ? S.alertsError : "未配置 MySQL，告警流水不可用", "database")]
          : list.length ? list.map((a) => h("div", { class: "al-item", onClick: () => Shared.alertDrawer(a) }, [
            h("div", { class: "al-top" }, [h("span", { class: "badge " + (a.name === "S" ? "warn" : "accent") }, [h("i", { class: "dot" }), S.alertTypeLabel(a)]), h("span", { class: "al-name" }, [a.name || "-"])]),
            h("span", { class: "al-t" }, [String(a.time || "").slice(11)]),
            h("div", { class: "al-reason" }, [a.reason || "-"]),
          ])) : [UI.empty("暂无告警", "circle-check")]));
      }

      refresh();
      // 告警 / 在线历史 / 日志概况不在每拍的轮询里：挂载即取，之后分档续取
      let lastHist = 0;
      S.loadAlerts(60).then(refresh);
      S.loadHist().then(refresh);
      S.loadLogSummary().then(refresh);
      const iv = setInterval(() => {
        S.loadAlerts(60).then(refresh);
        if (Date.now() - lastHist > 30000) {
          lastHist = Date.now();
          S.loadHist().then(refresh);
        }
      }, 10000);
      return { refresh, destroy: () => { chart.destroy(); clearInterval(iv); } };
    },
  };

  const SVC_BUSY_TEXT = { start: "启动中", stop: "停止中", restart: "重启中" };
})();
