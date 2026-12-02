// services.js —— 服务管理：批量操作条 + 启动依赖序流水线 + 服务清单表（单服
// 启停 / 重启 / 日志 / 详情抽屉）。数据来自 /api/overview 的 services[]。
(function () {
  "use strict";
  const { h, icon, btn, card, table, svcBadge, svcDot } = UI;

  Pages.services = {
    title: "服务管理",
    desc: "九服拓扑启停 · 托管与观察双模式",
    icon: "layers",
    badge: () => {
      const n = S.services.filter((s) => s.state === "stopped").length;
      return n ? String(n) : null;
    },
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      /* ---- 批量操作条 ---- */
      const modeBadge = h("span", { class: "badge accent" }, [h("i", { class: "dot" }), "集群形态"]);
      const summary = h("span", { class: "mono dim", style: "font-size:12px" });
      const startAllBtn = btn("启动全部（依赖序）", { icon: "play", cls: "btn-info", onClick: () => Shared.svcAll("start") });
      const stopAllBtn = btn("停止全部（逆序）", { icon: "square", cls: "btn-danger", onClick: () => Shared.svcAll("stop") });
      const restartAllBtn = btn("全部重启", { icon: "rotate", cls: "btn-warn", onClick: () => Shared.restartAll() });
      root.appendChild(h("div", { class: "toolbar" }, [
        modeBadge,
        h("span", { class: "dim ellipsis", style: "font-size:12px;max-width:430px", title: "托管 = 面板拉起的子进程（日志落 logs/<name>-日期.log）；外部 = bat / 手工启动（观察模式，停止走 taskkill）" }, ["托管 = 面板子进程 · 外部 = bat / 手工启动（观察模式，停止走 taskkill）"]),
        h("span", { class: "grow" }),
        summary,
        h("span", { class: "sep" }),
        startAllBtn, stopAllBtn, restartAllBtn,
      ]));

      /* ---- 启动依赖序 ---- */
      const pipe = h("div", { class: "pipeline" });
      root.appendChild(card({ title: "启动依赖序", icon: "network", sub: "1s 间隔拉起保证依赖；停止按逆序", flush: true, body: pipe }).el);

      /* ---- 服务清单 ---- */
      const t = table([
        { title: "服务" }, { title: "说明" }, { title: "可执行" }, { title: "探活口", cls: "num" },
        { title: "状态" }, { title: "PID", cls: "num" }, { title: "运行时长" }, { title: "内存", cls: "num" }, { title: "停机方式" }, { title: "操作" },
      ]);
      t.el.style.maxHeight = "calc(100vh - 440px)";
      t.el.style.minHeight = "220px";
      root.appendChild(card({ title: "服务清单", icon: "layers", sub: "点击行查看详情", flush: true, body: t.el }).el);

      const stop = (e) => e.stopPropagation();

      function row(s) {
        const ops = h("div", { class: "ops" });
        const busy = !!S.busy[s.name];
        if (s.state === "stopped") {
          ops.appendChild(btn("启动", { icon: "play", sm: true, cls: "btn-info", disabled: busy, onClick: (e) => { stop(e); Shared.svcAction("start", s.name); } }));
        } else {
          ops.appendChild(btn("停止", { icon: "square", sm: true, cls: "btn-danger", disabled: busy, onClick: (e) => { stop(e); Shared.svcConfirm("stop", s.name); } }));
          ops.appendChild(btn("重启", { icon: "rotate", sm: true, disabled: busy, onClick: (e) => { stop(e); Shared.svcConfirm("restart", s.name); } }));
        }
        ops.appendChild(btn("日志", { icon: "scroll", sm: true, cls: "btn-ghost", onClick: (e) => { stop(e); App.go("logs/" + s.name); } }));
        const m = s.metrics;
        return h("tr", { class: "clickable", onClick: () => Shared.serviceDrawer(s.name) }, [
          h("td", {}, [h("span", { class: svcDot(s), style: "margin-right:8px" }), h("b", {}, [s.name]), s.args ? h("span", { class: "tag", style: "margin-left:6px", title: "启动参数 " + s.args }, [s.args]) : null]),
          h("td", { class: "ellipsis dim", style: "max-width:230px", title: s.title }, [s.title]),
          h("td", { class: "mono" }, [s.exe]),
          h("td", { class: "num" }, [":" + s.probePort]),
          h("td", {}, [svcBadge(s)]),
          h("td", { class: "num" }, [S.svcPid(s) ? String(S.svcPid(s)) : "-"]),
          h("td", {}, [m ? UI.fmtUp(S.svcUpSec(s)) : "-"]),
          h("td", { class: "num" }, [m && m.workingSet ? UI.fmtMB(m.workingSet / 1048576) : "-"]),
          h("td", { class: "dim" }, [s.canGrace ? "echo quit" : "强杀"]),
          h("td", {}, [ops]),
        ]);
      }

      function refresh() {
        const svcs = S.services;
        const running = svcs.filter((s) => s.state === "running").length;
        const ext = svcs.filter((s) => s.state === "external").length;
        const stopped = svcs.filter((s) => s.state === "stopped").length;
        const busy = svcs.some((s) => S.busy[s.name]);
        modeBadge.replaceChildren(h("i", { class: "dot" }), S.mode === "single" ? "合一形态" : "集群形态");
        summary.textContent = "托管 " + running + " · 外部 " + ext + " · 停止 " + stopped + " / " + svcs.length;
        for (const b of [startAllBtn, stopAllBtn, restartAllBtn]) b.disabled = busy;

        const live = (s) => s.state !== "stopped" || S.busy[s.name] === "stop";
        pipe.replaceChildren(...svcs.flatMap((s, i) => {
          const nodes = [
            h("div", { class: "pipe-node " + (s.state === "stopped" && !S.busy[s.name] ? "stopped" : ""), title: s.title, onClick: () => Shared.serviceDrawer(s.name) }, [
              h("div", { class: "nm" }, [h("span", { class: svcDot(s) }), s.name]),
              h("div", { class: "ttl" }, [s.state === "stopped" ? (S.busy[s.name] ? "启动中" : "已停止") : ":" + s.probePort]),
            ]),
          ];
          if (i < svcs.length - 1) nodes.push(h("div", { class: "pipe-link" + (live(s) && live(svcs[i + 1]) ? " on" : "") }));
          return nodes;
        }));

        t.setRows(svcs.map(row));
      }

      refresh();
      return { refresh };
    },
  };
})();
