// server.js —— 服务器信息：主机规格条 + 资源用量 + 进程表 + 部署 / 数据连接 /
// 网络监听 + 运行开关。数据来自 /api/overview（host / panel / services[].metrics）
// 与 /api/env；读不到的项显示「-」。
(function () {
  "use strict";
  const { h, icon, btn, card, table, kv, chip, barRow, spark, svcBadge, svcDot, setKids } = UI;


  // ENV_DESC 运行开关的用途词表（键 → 说明）；表外的键只显示键值。
  const ENV_DESC = {
    NINEYIN_SERVER_ROOT: "部署根目录（deploy.bat 的目标）",
    NINEYIN_MYSQL_DSN: "MySQL 连接串（store / 面板）",
    NINEYIN_DATA_ROOT: "数据根目录（Res 层根）",
    NINEYIN_DATA_SOURCE: "NPC / 任务 / 文案装载来源 share | xml | auto",
    MEMBERS: "场景服（member）实例数",
    NINEYIN_COMBAT: "战斗结算开关 off | on（off = 只物化不掉血）",
    NINEYIN_ACT_RATIO: "演武收益倍率缺省值（gm ratio act 可热改）",
    NINEYIN_LIVEPOINT_RATIO: "历练转化速度倍率缺省值（gm ratio livepoint 可热改）",
    NINEYIN_FACULTY_RATIO: "内修转化倍率缺省值（gm ratio faculty 可热改）",
    NINEYIN_ZHENQI_RATIO: "真气获取倍率缺省值（gm ratio zhenqi 可热改）",
    NINEYIN_RESPAWN_RATIO: "怪物重生间隔倍率缺省值（gm ratio respawn 可热改）",
    NINEYIN_DROP_RATIO: "怪物掉落倍率缺省值（gm ratio drop 可热改）",
    NINEYIN_LOOT_MODE: "怪物掉落策略缺省值 normal | always | off（gm loot 可热改）",
    NINEYIN_FACULTY_SEED: "建号初始修为种子",
    NINEYIN_LIVEPOINT_PRICE: "历练→修为 转化速度档（10..200）",
    NINEYIN_NPC_PATROL: "NPC 巡逻（share/creator/mappath 路线）",
    NINEYIN_NPC_POSE: "NPC 出生姿态 / 状态",
    NINEYIN_NPC_PUSH: "NPC 下发",
    NINEYIN_NPC_FORM: "NPC 物化帧形态",
    NINEYIN_NPC_AI: "NPC AI",
    NINEYIN_SWITCH_SYNC: "开关树同步（S2C m414）",
    NINEYIN_TASK_HINTS: "新手引导提示窗（m371）",
    NINEYIN_TASK_MOVIE: "任务影像",
    NINEYIN_TASK_STUB: "任务占位影像",
    NINEYIN_DUMMY_CONFIG: "训练木桩模板（缺省 funnpcborn003043）",
    NINEYIN_LUA_DIR: "Lua 脚本目录",
    NINEYIN_ITEM_XML: "物品 XML 目录（ini/Item）",
    NINEYIN_ITEM_DIR: "物品数据目录",
    NINEYIN_MAPPATH_DIR: "巡逻路线数据目录",
    NINEYIN_SHOP_INI: "商店表",
    NINEYIN_TREASURE_ROOT: "异宝（宝物）数据根",
    NINEYIN_CLIENT_RES: "客户端资源根",
    NINEYIN_ENTER_MODE: "进场模式",
    NINEYIN_CAPTURE_DIR: "线路抓取落盘目录",
  };

  Pages.server = {
    title: "服务器信息",
    desc: "主机资源、进程、部署路径与运行开关",
    icon: "server",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      /* ---- 主机规格条 ---- */
      const strip = h("div", { class: "card kpis" });
      const C = {};
      const cell = (key, ic, label) => {
        const v = h("div", { class: "kpi-value" });
        const s = h("div", { class: "kpi-sub" });
        C[key] = { v, s };
        strip.appendChild(h("div", { class: "kpi" }, [h("div", { class: "kpi-label" }, [icon(ic), label]), v, s]));
      };
      cell("host", "server", "主机名");
      cell("os", "panel", "操作系统");
      cell("cpu", "cpu", "处理器");
      cell("mem", "activity", "物理内存");
      cell("disk", "hdd", "磁盘");
      cell("go", "zap", "面板进程");
      root.appendChild(strip);

      /* ---- 资源用量 + 进程 ---- */
      const cpuSpark = h("span", { class: "spark" });
      const cpuBar = h("div");
      const memBar = h("div");
      const diskBars = h("div");
      const procMem = h("div");
      const res = card({ title: "资源用量", icon: "gauge", sub: "整机口径（主机采样）", body: h("div", {}, [
        h("div", { class: "toolbar", style: "margin-bottom:6px" }, [h("span", { class: "dim", style: "font-size:12px" }, ["CPU 负载"]), h("span", { class: "grow" }), cpuSpark]),
        cpuBar,
        h("div", { style: "height:8px" }),
        memBar,
        h("div", { class: "section-title", style: "margin-top:10px" }, [icon("hdd", "sm"), "磁盘卷"]),
        diskBars,
        h("div", { class: "section-title", style: "margin-top:10px" }, [icon("layers", "sm"), "服务进程内存"]),
        procMem,
      ]) });
      const pt = table([{ title: "服务" }, { title: "PID", cls: "num" }, { title: "监听端口" }, { title: "CPU", cls: "num" }, { title: "内存", cls: "num" }, { title: "线程", cls: "num" }, { title: "运行时长" }, { title: "启动时间", cls: "num" }]);
      const proc = card({ title: "进程", icon: "layers", sub: "按启动序 · 点击行查看详情", flush: true, actions: [
        btn("刷新", { icon: "refresh", sm: true, onClick: () => App.tick() }),
      ], body: pt.el });
      root.appendChild(h("div", { class: "grid g-12" }, [res.el, proc.el]));

      /* ---- 部署 / 数据连接 / 网络监听 ---- */
      const deployKv = h("div");
      const dbKv = h("div");
      const nt = table([{ title: "服务" }, { title: "端口", cls: "num" }, { title: "用途" }, { title: "状态" }]);
      const c1 = card({ title: "部署与面板", icon: "package", body: deployKv });
      const c2 = card({ title: "数据连接", icon: "database", body: dbKv });
      const c3 = card({ title: "网络监听", icon: "network", sub: "各服进程的 TCP 监听口", flush: true, body: nt.el });
      root.appendChild(h("div", { class: "grid g-3" }, [c1.el, c2.el, c3.el]));

      /* ---- 运行开关（env.server） ---- */
      const q = h("input", { class: "inp mono", placeholder: "筛选键名 / 说明…", style: "width:220px" });
      const envT = table([{ title: "键" }, { title: "值" }, { title: "说明" }]);
      const envCard = card({ title: "运行开关", icon: "wrench", sub: "env.server · 面板托管与 bat 启动共用同一份", actions: [q, btn("刷新", { icon: "refresh", sm: true, cls: "btn-ghost", onClick: () => S.loadEnv().then(renderEnv, (e) => UI.toast("env.server 读取失败：" + e.message, "error", "运行开关")) })], flush: true, body: envT.el });
      root.appendChild(envCard.el);

      function renderEnv() {
        if (!S.env) return envT.setRows([UI.emptyRow(3, "读取中…", "wrench")]);
        envCard.hd.querySelector(".sub").textContent = (S.env.file || "未找到 env.server") + " · 托管与 bat 启动共用同一份";
        const f = q.value.trim().toLowerCase();
        const vars = (S.env.vars || []).filter((e) => !f || e.key.toLowerCase().includes(f) || (ENV_DESC[e.key] || "").includes(f));
        envT.setRows(vars.length ? vars.map((e) => h("tr", {}, [
          h("td", {}, [h("span", { class: "env-key" }, [e.key])]),
          h("td", { class: "wrap" }, [e.secret ? h("span", { class: "env-val", title: "口令已在服务端打码" }, [icon("lock", "xs"), " " + e.value]) : e.value ? h("span", { class: "env-val" }, [e.value]) : h("span", { class: "dim" }, ["（空值）"])]),
          h("td", { class: "wrap dim" }, [ENV_DESC[e.key] || ""]),
        ])) : [UI.emptyRow(3, "没有匹配的开关", "search")]);
      }
      q.addEventListener("input", renderEnv);
      S.loadEnv().then(() => { renderEnv(); refresh(); }, () => envT.setRows([UI.emptyRow(3, "env.server 读取失败", "circle-alert")]));

      // 规格条格子窄：值放短名（溢出省略），全名进 title，细节放副行
      const ell = (text) => h("span", { class: "ell" }, [text == null || text === "" ? "-" : text]);
      function refresh() {
        const H = S.host;
        const P = S.panel;
        if (H) {
          const used = H.memTotal - H.memAvail;
          const ratio = H.memTotal > 0 ? used / H.memTotal : 0;
          const dUsed = (H.disks || []).reduce((a, d) => a + d.used, 0);
          const dTotal = (H.disks || []).reduce((a, d) => a + d.total, 0);
          const build = (/\(build (\d+)\)/.exec(H.os) || [])[1];
          C.host.v.replaceChildren(ell(H.hostname));
          C.host.v.title = H.hostname;
          C.host.s.textContent = H.cores + " 逻辑处理器 · " + (P ? P.goVersion : H.goVersion);
          // "Windows 11 Pro for Workstations" + "26H2"：主干进值格，edition（Pro for
          // Workstations）进副行；非 Windows（osName = "linux/amd64"）整串作主干
          const osMain = (/^(Windows \d+)/.exec(H.osName || "") || [])[1] || H.osName || H.os || "-";
          const osEdition = osMain === H.osName ? "" : (H.osName || "").replace(osMain, "").trim();
          setKids(C.os.v, ell(osMain), H.osDisplay ? h("span", { class: "unit" }, [H.osDisplay]) : null);
          C.os.v.title = H.os;
          C.os.s.textContent = [osEdition, build ? "build " + build : ""].filter(Boolean).join(" · ");
          C.cpu.v.replaceChildren(ell(UI.shortCPU(H.cpuModel)));
          C.cpu.v.title = H.cpuModel || "";
          C.cpu.s.textContent = H.cores + " 逻辑处理器 · 负载 " + (H.cpuPercent >= 0 ? H.cpuPercent.toFixed(0) + " %" : "-");
          C.mem.v.replaceChildren(Math.round(ratio * 100) + "", h("span", { class: "unit" }, ["% 已用"]));
          C.mem.s.textContent = "可用 " + UI.fmtCap(H.memAvail) + " / " + UI.fmtCap(H.memTotal);
          C.disk.v.textContent = (H.disks || []).length + " 个卷";
          C.disk.s.textContent = "已用 " + UI.fmtCap(dUsed) + " / " + UI.fmtCap(dTotal);
          C.go.v.textContent = P ? "PID " + P.pid : "-";
          C.go.v.title = P ? P.exe : "";
          C.go.s.textContent = P && P.exeMtime ? "构建于 " + UI.fmtDT(P.exeMtime) : "-";

          cpuSpark.replaceChildren(spark(S.cpuHist, "var(--info)"));
          cpuBar.replaceChildren(barRow("CPU", H.cpuPercent / 100, H.cpuPercent >= 0 ? H.cpuPercent.toFixed(0) + " %" : "采样中", "info"));
          memBar.replaceChildren(barRow("内存", ratio, UI.fmtCap(used) + " / " + UI.fmtCap(H.memTotal)));
          diskBars.replaceChildren(...(H.disks || []).map((d) => barRow(d.drive, d.used / d.total, UI.fmtCap(d.used) + " / " + UI.fmtCap(d.total))));
        } else {
          for (const k of Object.keys(C)) {
            C[k].v.textContent = "-";
            C[k].s.textContent = "主机采样不可用";
          }
        }
        const procs = S.services.filter((s) => s.metrics && s.metrics.workingSet > 0).sort((a, b) => b.metrics.workingSet - a.metrics.workingSet);
        const maxMem = procs.length ? procs[0].metrics.workingSet : 1;
        procMem.replaceChildren(...(procs.length ? procs.map((s) => barRow(s.name, s.metrics.workingSet / maxMem, UI.fmtBytes(s.metrics.workingSet), "")) : [h("div", { class: "hint" }, ["没有运行中的服务进程"])]));

        pt.setRows(S.services.map((s) => {
          const m = s.metrics;
          return h("tr", { class: "clickable", onClick: () => Shared.serviceDrawer(s.name) }, [
            h("td", {}, [h("span", { class: svcDot(s), style: "margin-right:8px" }), s.name]),
            h("td", { class: "num" }, [S.svcPid(s) ? String(S.svcPid(s)) : (m && m.pid ? String(m.pid) : "-")]),
            h("td", { class: "num" }, [m && m.listen && m.listen.length ? m.listen.join(", ") : "-"]),
            h("td", { class: "num" }, [m && m.cpu >= 0 ? m.cpu.toFixed(1) + " %" : "-"]),
            h("td", { class: "num" }, [m && m.workingSet ? UI.fmtBytes(m.workingSet) : "-"]),
            h("td", { class: "num" }, [m && m.threads ? String(m.threads) : "-"]),
            h("td", {}, [m ? UI.fmtUp(S.svcUpSec(s)) : "-"]),
            h("td", { class: "num" }, [m && m.startTime > 0 ? UI.fmtDT(m.startTime * 1000) : "-"]),
          ]);
        }));

        deployKv.replaceChildren(kv(P ? [
          { k: "面板形态", v: S.mode === "single" ? "single（solounite 合一）" : "cluster（九服拓扑）", mono: false },
          { k: "bin 目录", v: P.binDir },
          { k: "日志目录", v: P.logDir },
          { k: "面板 exe", v: P.exe },
          { k: "exe 修改时间", v: P.exeMtime ? UI.fmtDT(P.exeMtime) : "-" },
          { k: "面板启动于", v: UI.fmtDT(P.startedAt * 1000) },
          { k: "HTTP 受面", v: P.addr },
        ] : [{ k: "面板", v: "面板不可达", mono: false }]));
        // DSN 两处口径：面板进程自己带没带（-mysql-dsn / 环境变量，决定能不能查库），
        // 与部署根 env.server 里写没写（bat 启动会自动注入；服务端已打码）。
        const dsn = ((S.env && S.env.vars) || []).find((e) => e.key === "NINEYIN_MYSQL_DSN");
        const dbRows = [
          { k: "MySQL", v: h("span", { class: "badge " + (S.db.ok ? "ok" : S.db.configured ? "danger" : "idle") }, [h("i", { class: "dot" }), S.db.ok ? "正常" : S.db.configured ? "不可用" : "未配置"]), mono: false },
          { k: "延迟", v: S.db.ok ? S.db.ms + " ms" : "-" },
        ];
        if (!S.db.configured && dsn) {
          dbRows.push({ k: "面板连库", v: "未带 -mysql-dsn（bat 启动会自动注入 env.server；go run 直跑需手动给）", mono: false });
        }
        dbRows.push(
          { k: "DSN（env.server）", v: dsn ? dsn.value : "未设" },
          { k: "面板查询的表", v: "nx_roles · dc_accounts · nx_monitor", mono: false },
        );
        dbKv.replaceChildren(
          kv(dbRows),
          h("div", { class: "section-title" }, [icon("wifi", "sm"), "echo 维护口"]),
          h("div", { class: "chips", style: "margin-top:6px" }, S.services.map((s) => chip(s.name, ":" + s.probePort, () => Shared.serviceDrawer(s.name)))),
        );

        const rows = [];
        for (const s of S.services) {
          for (const port of (s.metrics && s.metrics.listen) || []) {
            rows.push(h("tr", { class: "clickable", onClick: () => Shared.serviceDrawer(s.name) }, [
              h("td", {}, [s.name]),
              h("td", { class: "num" }, [String(port)]),
              h("td", { class: "dim" }, [port === s.probePort ? "echo 维护口（探活口）" : "业务口"]),
              h("td", {}, [svcBadge(s)]),
            ]));
          }
        }
        nt.setRows(rows.length ? rows : [UI.emptyRow(4, "没有运行中的服务进程（或采样尚未就绪，5s 一拍）", "network")]);
      }

      refresh();
      return { refresh };
    },
  };
})();
