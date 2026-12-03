// ratio.js —— 全局参数：全服倍率的读 / 设 / 回缺省（world echo `gm ratio`）与
// 怪物掉落策略热切（world echo `gm loot`）；进程级热值、全服即时生效、不落盘，
// world 重启回各自 env。
(function () {
  "use strict";
  const { h, icon, btn, card, table, setKids } = UI;

  const LOOT_MODES = [
    ["normal", "适中偏保守 (normal)"],
    ["always", "必掉 (always)"],
    ["off", "关闭 (off)"],
  ];
  const LOOT_LABELS = { normal: "适中偏保守 (normal)", always: "必掉 (always)", off: "关闭 (off)" };

  Pages.ratio = {
    title: "全局参数",
    desc: "全服倍率与怪物掉落策略（world echo 热值，重启回 env）",
    icon: "gauge",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      const banner = h("div");
      const t = table([{ title: "参数" }, { title: "当前值" }, { title: "env 缺省" }, { title: "说明" }, { title: "设置" }]);
      root.appendChild(card({ title: "全服倍率", icon: "gauge", sub: "gm ratio", actions: [
        btn("刷新", { icon: "refresh", sm: true, onClick: () => load() }),
      ], flush: true, body: h("div", {}, [banner, t.el]) }).el);

      /* ---- 怪物掉落策略卡片（gm loot） ---- */
      const lootCur = h("div", { class: "ratio-cur" });
      const lootEnv = h("div", { class: "ratio-env" });
      const lootErr = h("div");
      const lootBtns = {}; // mode → 按钮（base = 建按钮时的 class，高亮只在其后加减 btn-primary）
      const lootBtnBase = {};
      const applyLoot = (mode) => S.setLootMode(mode)
        .then((lines) => {
          UI.toast(lines[0] || "已设置", "ok", "怪物掉落策略");
          UI.setOp("✔ " + (lines[0] || ""));
          return load();
        }, (e) => {
          UI.toast(e.message, "error", "怪物掉落策略");
        });
      const lootOps = h("div", { class: "ops" }, [
        ...LOOT_MODES.map(([k, label]) => {
          const b = btn(label, { sm: true, onClick: () => applyLoot(k) });
          lootBtns[k] = b;
          lootBtnBase[k] = b.className;
          return b;
        }),
        btn("回缺省", { icon: "rotate", sm: true, onClick: () => applyLoot("reset") }),
      ]);
      const lootBody = h("div", {}, [
        lootErr,
        h("div", { class: "hint", style: "margin-bottom:10px" }, ["掉落业务规则由 Lua 脚本（lua/drop/monster_drop.lua）驱动：有真实掉落表按数据掉，无数据走装备＋药品兜底，叠加「怪物掉落倍率」drop。"]),
        h("div", { class: "toolbar", style: "gap:16px;flex-wrap:wrap" }, [
          h("div", {}, [h("span", { class: "dim" }, ["当前策略："]), lootCur]),
          h("div", {}, [h("span", { class: "dim" }, ["env 缺省："]), lootEnv]),
          h("span", { class: "grow" }),
          lootOps,
        ]),
      ]);
      root.appendChild(card({ title: "怪物掉落策略", icon: "package", sub: "gm loot", body: lootBody }).el);

      const rowEls = {}; // key → { tr, cur, env, inp }（行节点复用：刷新不冲掉正在输入的值）

      // apply 发设置 / 回缺省并回显应答；失败只提示。resolve true = 成功（调用方据此清输入框）
      const apply = (r, value) => S.setRatio(r.key, value)
        .then((lines) => {
          UI.toast(lines[0] || "已设置", "ok", "全局参数");
          UI.setOp("✔ " + (lines[0] || ""));
          return load().then(() => true);
        }, (e) => {
          UI.toast(e.message, "error", "全局参数");
          return false;
        });

      function buildRow(r) {
        const cur = h("div", { class: "ratio-cur" });
        const env = h("div", { class: "ratio-env" });
        const inp = h("input", { class: "inp mono", placeholder: "倍率 0.001–1000", style: "width:130px", autocomplete: "off" });
        inp.addEventListener("keydown", (e) => {
          if (e.key === "Enter") set();
        });
        const set = () => {
          const v = inp.value.trim();
          if (!/^\d+(\.\d+)?$/.test(v) || +v < 0.001 || +v > 1000) return UI.toast("倍率须是 0.001–1000 之间的数", "warn", "全局参数");
          apply(r, v).then((done) => { // 失败保留输入，改了再发
            if (done) inp.value = "";
          });
        };
        const tr = h("tr", {}, [
          h("td", {}, [h("b", {}, [r.label.replace(/倍率$/, "") + "倍率"]), h("span", { class: "tag", style: "margin-left:6px", title: "gm ratio 的 key" }, [r.key])]),
          h("td", {}, [cur]),
          h("td", {}, [env]),
          h("td", { class: "wrap dim" }, [r.note || ""]),
          h("td", {}, [h("div", { class: "ops" }, [inp, btn("设置", { icon: "check", sm: true, cls: "btn-primary", onClick: set }), btn("回缺省", { icon: "rotate", sm: true, onClick: () => apply(r, "reset") })])]),
        ]);
        return { tr, cur, env, inp };
      }

      function renderLoot() {
        const info = S.lootMode;
        lootErr.replaceChildren(S.lootError
          ? h("div", { class: "ratio-err", style: "margin-bottom:8px" }, [icon("circle-alert", "sm"), "world echo 不可达：" + S.lootError])
          : "");
        if (!info) {
          lootCur.replaceChildren(S.lootError ? "-" : "读取中…");
          lootEnv.replaceChildren("-");
          return;
        }
        const hot = info.mode !== info.envDefault;
        setKids(lootCur,
          h("span", { class: "ratio-v" + (hot ? " hot" : "") }, [LOOT_LABELS[info.mode] || info.mode]),
          hot ? h("span", { class: "badge accent", style: "margin-left:6px" }, [h("i", { class: "dot" }), "热值"]) : null);
        lootEnv.replaceChildren(info.env + " = " + info.envDefault);
        for (const [k] of LOOT_MODES) {
          lootBtns[k].className = lootBtnBase[k] + (info.mode === k ? " btn-primary" : "");
        }
      }

      function render() {
        const list = S.ratios;
        banner.replaceChildren(S.ratiosError
          ? h("div", { class: "ratio-err" }, [icon("circle-alert", "sm"), "world echo 不可达：" + S.ratiosError, " ", h("span", { class: "link", onClick: () => load() }, ["重试"])])
          : h("div", { class: "hint ratio-banner" }, ["倍率 0.001–1000；全服即时生效、不落盘——world 重启回各自 env 缺省。改动对在线玩家的下一拍结算生效（内修整分钟 / 历练每 100s / 真气每秒）；怪物重生间隔与掉落倍率对之后死亡的怪生效。"]));
        renderLoot();
        if (!list.length) return t.setRows([UI.emptyRow(5, S.ratiosError ? "没有取到倍率" : "读取中…", "gauge")]);
        const known = new Set(list.map((r) => r.key));
        for (const k of Object.keys(rowEls)) if (!known.has(k)) delete rowEls[k];
        for (const r of list) {
          const els = rowEls[r.key] || (rowEls[r.key] = buildRow(r));
          const hot = r.value !== r.envDefault;
          setKids(els.cur, h("span", { class: "ratio-v" + (hot ? " hot" : "") }, ["×" + r.value]), hot ? h("span", { class: "badge accent", style: "margin-left:6px" }, [h("i", { class: "dot" }), "热值"]) : null);
          els.env.replaceChildren(r.env + " = " + r.envDefault);
          if (!els.inp.value) els.inp.placeholder = r.value;
        }
        t.setRows(list.map((r) => rowEls[r.key].tr));
      }

      function load() {
        return Promise.all([S.loadRatios(), S.loadLootMode()]).then(render);
      }
      load();
      return { refresh: () => { if (S.tick % 2 === 0) load(); } }; // 5s 一读
    },
  };
})();
