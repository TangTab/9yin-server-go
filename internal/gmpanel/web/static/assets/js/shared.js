// shared.js —— 跨页复用：服务操作封装 / 世界开关服 / 服务详情抽屉 / 角色详情
// 抽屉（在线玩家取 gm state，库里的角色取 /api/role）/ 告警详情抽屉。
(function () {
  "use strict";
  const { h, icon, btn, kv, svcBadge, pstateBadge, setKids } = UI;
  const Shared = {};
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const fail = (e) => UI.toast((e && e.message) || String(e), "error");

  /* ---- 服务操作（S.busy 期间徽标显示过渡态；状态栏 + toast 回显） ---- */
  Shared.svcAction = function (action, name) {
    const label = { start: "启动", stop: "停止", restart: "重启" }[action] + " " + name;
    UI.setOp(label + " …");
    return S.svcAction(action, name)
      .then((msg) => {
        if (msg === null) return; // 该服务已有动作在进行，没发请求
        UI.toast(msg || "完成", action === "stop" ? "warn" : "ok", label);
        UI.setOp("✔ " + label + "：" + (msg || "完成"));
        return App.tick();
      })
      .catch((e) => {
        fail(e);
        UI.setOp("✘ " + label + "：" + ((e && e.message) || e));
      });
  };

  Shared.svcConfirm = async function (action, name) {
    const s = S.svc(name);
    if (!s) return;
    const verb = action === "stop" ? "停止" : "重启";
    const why = action === "stop"
      ? (s.canGrace ? "echo quit 优雅停（3s 超时转强杀）" : "无优雅停面，将强杀") + "；在线玩家会中断。"
      : "停 → 0.5s → 起；在线玩家会中断。";
    if (await UI.confirm({ title: verb + " " + name, message: why, tone: "danger", okText: verb })) Shared.svcAction(action, name);
  };

  Shared.svcAll = function (action) {
    const cfg = {
      start: { title: "启动全部服务", msg: "按依赖序拉起：日志 → 世界 → 存储 → 公共 → 列表 → 网关 → 场景 → 拍卖 → 监控（1s 间隔，约 10s）。", tone: "info", ok: "启动全部", toast: "ok" },
      stop: { title: "停止全部服务", msg: "按逆序停止，在线玩家会全部中断。", tone: "danger", ok: "停止全部", toast: "warn" },
    }[action];
    const targets = S.services.filter((s) => (action === "start" ? s.state === "stopped" : s.state !== "stopped")).map((s) => s.name);
    if (!targets.length) return UI.toast(action === "start" ? "没有已停止的服务" : "没有运行中的服务", "info");
    UI.confirm({ title: cfg.title, message: cfg.msg, tone: cfg.tone, okText: cfg.ok }).then((ok) => {
      if (!ok) return;
      UI.setOp(cfg.title + "中…（" + targets.length + " 项）");
      UI.toast(cfg.title + "中……", "info", cfg.title, 2200);
      return S.svcAll(action)
        .then((msg) => {
          UI.toast(msg.replace(/[✔■] /g, "").replace(/\n/g, "；"), cfg.toast, cfg.title + "完成", 9000);
          UI.setOp("✔ " + cfg.title + "完成");
          return App.tick();
        })
        .catch((e) => {
          fail(e);
          UI.setOp("✘ " + cfg.title + "：" + ((e && e.message) || e));
        });
    });
  };

  // restartAll 按启动序逐服重启（服务端没有批量重启口；全停的跳过）。
  Shared.restartAll = function () {
    const targets = S.services.filter((s) => s.state !== "stopped").map((s) => s.name);
    if (!targets.length) return UI.toast("没有运行中的服务", "info");
    UI.confirm({ title: "全部重启", message: "按启动序逐服重启（停 → 起，每服约 2s），在线玩家会中断。", tone: "danger", okText: "全部重启" }).then(async (ok) => {
      if (!ok) return;
      for (const name of targets) {
        UI.setOp("重启 " + name + " …");
        await S.svcAction("restart", name).catch((e) => UI.toast(((e && e.message) || e), "error", "重启 " + name));
        await sleep(300);
      }
      UI.setOp("✔ 全部重启完成（" + targets.length + " 项）");
      UI.toast("已按序重启 " + targets.length + " 个服务", "warn", "全部重启");
      App.tick();
    });
  };

  /* ---- 世界开关服（world echo open / close） ---- */
  Shared.worldSwitch = function (open) {
    const act = open ? "开服" : "关服";
    UI.confirm({
      title: act,
      message: open ? "开服后放行登录（echo open）。" : "关服后拒绝新登录，存量在线玩家不受影响（echo close）。",
      tone: open ? "info" : "warn",
      okText: act,
    }).then((ok) => ok && S.worldSwitch(open))
      .then((msg) => {
        if (!msg) return;
        UI.toast(msg, open ? "ok" : "warn", act);
        UI.setOp((open ? "✔ " : "■ ") + act + "：" + msg);
        return App.tick();
      })
      .catch(fail);
  };

  /* ---- 实时键值：[{ k, get, mono }] → { el, update }（抽屉每 tick 只刷值不重建） ---- */
  function liveKv(rows) {
    const vals = rows.map((r) => h("dd", { class: r.mono === false ? "" : "mono" }));
    const el = h("dl", { class: "kv" }, rows.flatMap((r, i) => [h("dt", {}, [r.k]), vals[i]]));
    const update = () => rows.forEach((r, i) => {
      const v = r.get();
      vals[i].replaceChildren(v == null || v === "" ? h("span", { class: "dim" }, ["-"]) : v);
    });
    update();
    return { el, update };
  }

  function enterScrolled(box) {
    requestAnimationFrame(() => {
      box.scrollTop = box.scrollHeight;
    });
    return box;
  }

  /* ---- 服务详情抽屉 ---- */
  Shared.serviceDrawer = function (name) {
    const st = h("span");
    const proc = liveKv([
      { k: "状态", get: () => { const s = S.svc(name); return s ? svcBadge(s) : h("span", { class: "dim" }, ["未知服务"]); }, mono: false },
      { k: "PID", get: () => { const s = S.svc(name); return s && S.svcPid(s) ? String(S.svcPid(s)) : null; } },
      { k: "探活口", get: () => { const s = S.svc(name); return s ? "127.0.0.1:" + s.probePort : null; } },
      { k: "监听端口", get: () => { const s = S.svc(name); return s && s.metrics && s.metrics.listen && s.metrics.listen.length ? s.metrics.listen.join(", ") : null; } },
      { k: "CPU / 内存", get: () => { const m = S.svc(name) && S.svc(name).metrics; return m && m.cpu >= 0 ? m.cpu.toFixed(1) + " % · " + UI.fmtBytes(m.workingSet) : null; } },
      { k: "线程", get: () => { const m = S.svc(name) && S.svc(name).metrics; return m && m.threads ? String(m.threads) : null; } },
      { k: "运行时长", get: () => { const s = S.svc(name); return s && s.metrics ? UI.fmtUp(S.svcUpSec(s)) : null; } },
      { k: "启动于", get: () => { const s = S.svc(name); return s && s.metrics && s.metrics.startTime > 0 ? UI.fmtDT(s.metrics.startTime * 1000) : null; } },
    ]);
    const s0 = S.svc(name);
    const logBox = h("div", { class: "logbox bordered nowrap", style: "height:220px;margin-top:8px" }); // 抽屉窄：单行不折，横向滚
    const dr = UI.openDrawer({
      iconEl: h("div", { class: "avatar", style: "background:linear-gradient(135deg,#60a2f6,#3b6fd6);border-radius:10px;font-size:13px" }, [name.slice(0, 2)]),
      title: name,
      sub: s0 ? s0.title : "",
      status: st,
      body: h("div", {}, [
        h("div", { class: "section-title" }, [icon("activity", "sm"), "进程"]),
        h("div", { style: "margin-top:8px" }, [proc.el]),
        h("div", { class: "section-title" }, [icon("file", "sm"), "启动配置"]),
        h("div", { style: "margin-top:8px" }, [kv(s0 ? [
          { k: "说明", v: s0.title, mono: false },
          { k: "可执行", v: s0.exe },
          { k: "参数", v: s0.args },
          { k: "停机方式", v: s0.canGrace ? "echo quit（优雅，3s 超时转强杀）" : "强杀（无优雅停面）", mono: false },
        ] : [{ k: "说明", v: "服务不在清单里", mono: false }])]),
        h("div", { class: "section-title" }, [icon("scroll", "sm"), "最近日志", h("span", { class: "grow" }),
          btn("日志中心", { icon: "external", sm: true, cls: "btn-ghost", onClick: () => { dr.close(); App.go("logs/" + name); } })]),
        logBox,
      ]),
      footer: () => footer(),
      onClose: () => {
        Bus.off("tick", render);
        Bus.off("svc", render); // 漏摘会让关掉的抽屉在每次服务状态变化时继续重取日志
      },
    });
    function footer() {
      const s = S.svc(name) || { state: "stopped" };
      const busy = !!S.busy[name];
      const ops = [];
      if (s.state === "stopped") ops.push(btn("启动", { icon: "play", cls: "btn-info", disabled: busy, onClick: () => Shared.svcAction("start", name) }));
      else {
        ops.push(btn("重启", { icon: "rotate", disabled: busy, onClick: () => Shared.svcConfirm("restart", name) }));
        ops.push(btn("停止", { icon: "square", cls: "btn-danger", disabled: busy, onClick: () => Shared.svcConfirm("stop", name) }));
      }
      return h("div", { class: "toolbar", style: "width:100%;justify-content:flex-end" }, ops);
    }
    let lastSig = null, lastLog = null, loading = false, n = 0;
    function loadLog() {
      if (loading) return;
      loading = true;
      return S.loadLog(name, 60).then((d) => {
        const lines = (d.lines || []).slice(-60).map((l) => S.parseLogLine(l, name));
        const sig = lines.length + ":" + (lines.length ? lines[lines.length - 1].msg : ""); // 尾窗没变不重建（每行都是新对象，不能比对象）
        if (sig !== lastLog) {
          const atBottom = logBox.scrollTop + logBox.clientHeight >= logBox.scrollHeight - 24;
          lastLog = sig;
          logBox.replaceChildren(lines.length ? UI.logLines(lines) : UI.empty(d.file ? "日志文件为空" : "暂无日志——服务由面板托管启动时才落盘", "scroll"));
          if (atBottom) enterScrolled(logBox);
        }
      }, () => logBox.replaceChildren(UI.empty("日志读取失败", "circle-alert"))).finally(() => {
        loading = false;
      });
    }
    function render() {
      const s = S.svc(name);
      if (s) st.replaceChildren(svcBadge(s));
      proc.update();
      const sig = s ? s.state + ":" + (S.busy[name] || "") : "?";
      if (sig !== lastSig) { // 状态 / 过渡态变了才重建按钮
        lastSig = sig;
        dr.setFooter(footer());
      }
      if (n++ % 2 === 0) loadLog(); // 5s 一取
    }
    Bus.on("tick", render);
    Bus.on("svc", render);
    render();
  };

  /* ---- 角色详情抽屉：p.state 有值 = 在线名单行（live）；否则是 nx_roles 查询行 ---- */
  Shared.roleDrawer = function (p) {
    const live = !!p.state;
    const name = p.name || p.account || "-";
    const body = h("div");
    const foot = h("div", { class: "toolbar", style: "width:100%;justify-content:flex-end" });
    const status = live ? pstateBadge(p.state) : h("span", { class: "badge " + (p.deleted ? "idle" : "ok") }, [h("i", { class: "dot" }), p.deleted ? "已删" : "正常"]);
    if (!live) {
      const dr0 = UI.openDrawer({ iconEl: UI.avatar(name), title: name, sub: p.account || "", status, body, footer: foot });
      return roleRecord(p, body, foot, dr0);
    }

    const info = liveKv([
      { k: "状态", get: () => pstateBadge(p.state), mono: false },
      { k: "账号", get: () => p.account },
      { k: "场景", get: () => S.playerScene(p) },
      { k: "登录时间", get: () => (p.loginAt > 0 ? UI.fmtDT(p.loginAt * 1000) : null) },
      { k: "在线时长", get: () => (p.state === "Online" && p.loginAt > 0 ? UI.fmtUp(Date.now() / 1000 - p.loginAt) : null) },
      { k: "最近活跃", get: () => (p.activeAt > 0 ? UI.ago(p.activeAt * 1000) : null) },
    ]);
    const grid = h("div", { class: "state-grid", style: "margin-top:8px" }, [UI.empty(p.name ? "读取 gm state …" : "未建角：没有快照", "zap")]);
    body.append(
      h("div", { class: "section-title" }, [icon("info", "sm"), "基本信息"]),
      h("div", { style: "margin-top:8px" }, [info.el]),
      h("div", { class: "section-title" }, [icon("zap", "sm"), "角色快照", h("span", { class: "hint", style: "margin-left:8px" }, ["gm state（实时）"])]),
      grid,
    );
    const update = () => info.update();
    const dr = UI.openDrawer({ iconEl: UI.avatar(name), title: name, sub: p.account || "", status, body, footer: foot, onClose: () => Bus.off("tick", update) });
    Bus.on("tick", update);
    setKids(foot,
      btn("关闭", { onClick: () => dr.close() }),
      p.name ? btn("GM 控制台", { icon: "terminal", onClick: () => { App.gmTarget = p.name; dr.close(); App.go("gm/role"); } }) : null,
      btn("踢下线", { icon: "logout", cls: "btn-danger", onClick: () => {
        UI.confirm({ title: "踢下线 " + name, message: "走 world → entry 断开帧，存档按正常下线链落库。", tone: "danger", okText: "踢下线" }).then((ok) => ok && S.kick(p.name || p.account))
          .then((msg) => {
            if (!msg) return;
            UI.toast(msg, "warn", "踢下线");
            dr.close();
            S.loadPlayers();
          })
          .catch(fail);
      } }),
    );
    if (!p.name) return;
    S.gmRaw("gm state " + p.name)
      .then((lines) => {
        const g = S.parseState(lines);
        if (g.str === undefined) return grid.replaceChildren(UI.empty(lines[0] || "（无状态数据）", "circle-alert"));
        grid.replaceChildren(...stateCells([
          ["臂力", g.str], ["身法", g.dex], ["内息", g.ing], ["气血", g.spi], ["体魄", g.sta], ["HP", g.hp], ["MP", g.mp], ["招架", g.parry],
          ["碎银", UI.fmtNum(g.money)], ["官银", UI.fmtNum(g.official)], ["黄金", UI.fmtNum(g.gold)], ["技能 / 内功", g.skills + " / " + g.neigong],
          ["当前内功", g.cur], ["修为种子", g.facultySeed], ["场景", g.scene], ["坐标", g.pos],
        ]));
      }, (e) => grid.replaceChildren(UI.empty((e && e.message) || String(e), "circle-alert")));
  };

  // stateCells 角色快照格：[标签, 值] 列表 → 紧凑格（坐标占整行）。
  function stateCells(cells) {
    return cells.map(([k, v]) => h("div", { class: "state-cell", style: k === "坐标" ? "grid-column:1/-1" : "" }, [h("div", { class: "k" }, [k]), h("div", { class: "v" }, [v === undefined ? "-" : String(v)])]));
  }

  // roleRecord nx_roles 查询行：/api/role 的元数据 + 存档快照（role_state_json）。
  function roleRecord(p, body, foot, dr) {
    body.append(h("div", { style: "padding:6px 0" }, [UI.empty("读取角色记录 …", "database")]));
    foot.append(btn("关闭", { onClick: () => dr.close() }));
    S.roleDetail(p).then((m) => {
      const st = m.state;
      body.replaceChildren(
        h("div", { class: "section-title" }, [icon("database", "sm"), "角色记录（nx_roles）"]),
        h("div", { style: "margin-top:8px" }, [kv([
          { k: "账号", v: m.account || p.account },
          { k: "UID", v: m.uid },
          { k: "区服", v: "serverId " + m.serverId },
          { k: "在线", v: p.online ? "● 在线" : "离线", mono: false },
          { k: "累计在线", v: m.totalSec >= 0 ? UI.fmtUp(m.totalSec) : null },
          { k: "场景", v: m.sceneId ? "场景号 " + m.sceneId : null },
          { k: "位置", v: m.location },
          { k: "存档", v: m.roleStateBytes ? "role_state_json " + UI.fmtBytes(m.roleStateBytes) : "无（旧档）", mono: false },
        ])]),
        h("div", { class: "section-title" }, [icon("archive", "sm"), "存档快照", h("span", { class: "hint", style: "margin-left:8px" }, ["role_state_json 解出的角色状态"])]),
        st ? h("div", { class: "state-grid", style: "margin-top:8px" }, stateCells([
          ["臂力", st.str], ["身法", st.dex], ["内息", st.ing], ["气血", st.spi], ["体魄", st.sta], ["HP", st.hp], ["MP", st.mp], ["招架", st.parry],
          ["碎银", UI.fmtNum(st.money)], ["官银", UI.fmtNum(st.official)], ["黄金", UI.fmtNum(st.gold)], ["技能 / 内功", st.skills + " / " + st.neigong],
          ["当前内功", st.cur], ["场景", st.resource || st.scene || "-"], ["坐标", (st.position || []).map((v) => Number(v).toFixed(1)).join(", ")],
        ])) : h("div", { class: "hint", style: "margin-top:8px" }, ["没有可解析的存档快照（旧档或存档为空）"]),
      );
      foot.replaceChildren(
        btn("关闭", { onClick: () => dr.close() }),
        btn("封号", { icon: "lock", cls: "btn-danger", onClick: () => Shared.banConfirm(p.account, true) }),
        btn("解封", { icon: "lock-open", cls: "btn-info", onClick: () => Shared.banConfirm(p.account, false) }),
      );
    }, (e) => body.replaceChildren(UI.empty("角色详情读取失败：" + ((e && e.message) || e), "circle-alert")));
  }

  Shared.banConfirm = function (account, ban) {
    UI.confirm({
      title: (ban ? "封号 " : "解封 ") + account,
      message: ban ? "dc_accounts.status=0 + 清 logged 会话，在线时联动踢下线。" : "恢复登录门（status=1）。",
      tone: ban ? "danger" : "info",
      okText: ban ? "封号" : "解封",
    }).then((ok) => ok && S.setAccountStatus(account, ban))
      .then((msg) => {
        if (!msg) return;
        UI.toast(msg, ban ? "warn" : "ok", ban ? "封号" : "解封");
        UI.setOp((ban ? "■ 封号 " : "✔ 解封 ") + account);
      })
      .catch(fail);
  };

  /* ---- 告警详情抽屉 ---- */
  Shared.alertDrawer = function (a) {
    const sys = a.name === "S";
    UI.openDrawer({
      iconEl: h("div", { class: "avatar", style: sys ? "background:rgba(var(--warn-rgb),.15);color:var(--warn);border-radius:10px" : "background:rgba(var(--accent-rgb),.15);color:var(--accent);border-radius:10px" }, [icon("alert", "lg")]),
      title: S.alertTypeLabel(a),
      sub: "nx_monitor.type #" + a.type + " · " + (a.time || "-"),
      status: h("span", { class: "badge " + (sys ? "warn" : "accent") }, [h("i", { class: "dot" }), sys ? "监控服" : "玩家告警"]),
      body: h("div", {}, [
        h("div", { class: "section-title" }, [icon("info", "sm"), "告警对象"]),
        h("div", { style: "margin-top:8px" }, [kv([
          { k: "对象", v: sys ? "监控服（S）" : a.name || "-", mono: !sys },
          { k: "类型码", v: String(a.type) },
          { k: "时间", v: a.time || "-" },
        ])]),
        h("div", { class: "section-title" }, [icon("file", "sm"), "原因"]),
        h("div", { class: "code", style: "margin-top:8px" }, [a.reason || "-"]),
      ]),
      footer: h("div", { class: "toolbar", style: "width:100%;justify-content:flex-end" }, [btn("关闭", { onClick: () => UI.closeDrawer() })]),
    });
  };

  window.Shared = Shared;
})();
