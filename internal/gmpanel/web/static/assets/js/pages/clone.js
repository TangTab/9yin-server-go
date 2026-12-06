// clone.js —— 副本（禁地）：实例操作（gm clone enter/leave/destroy/info）、
// 配置与门槛清单（gm clone list）、实例表（insts）、补位表确认面（gm clone
// anchor …；A19 先上后证：draft 出的行直接生效，confirm 只是标签）。全部走
// world echo 透传（S.gmRaw），应答行原样展示。
//
// 目标与副本都不用填码：目标缺省取 GM 控制台当前选的角色（Pages.gm.getTarget，
// 可改）；副本是下拉——选项来自 world 的配置清单（装配首读的 gm clone list
// 应答，S.parseCloneList），难度档随所选副本只列有关链的档。
(function () {
  "use strict";
  const { h, icon, btn, card } = UI;

  // 清单没取到时难度下拉的回退项（这时基名下拉是空的，进不了本）
  const LEVEL_FALLBACK = [1, 2, 3, 4];
  // 上次选的副本（模块级：切页再回来不丢；清单里没了回落首项）
  let lastBase = "";

  // run 发一条 gm 命令并累计到应答区（错误行红标）。
  function makeRunner(out) {
    return async function run(line) {
      const entry = { stamp: UI.fmtTime(Date.now()), cmd: line, lines: [], err: false };
      out._entries.push(entry);
      if (out._entries.length > 200) out._entries.shift();
      renderOut(out);
      try {
        entry.lines = (await S.gmRaw(line)).slice();
      } catch (err) {
        entry.lines = [String((err && err.message) || err)];
        entry.err = true;
      }
      renderOut(out);
      return entry.lines;
    };
  }

  // renderOut 应答历史全文重绘（与 GM 控制台同一套 log-line 样式；贴底）
  function renderOut(out) {
    out.replaceChildren(...out._entries.flatMap((e) => [
      h("div", { class: "log-line cmd" }, [h("span", { class: "log-t" }, [e.stamp]), h("span", { class: "log-msg" }, ["$ " + e.cmd])]),
      ...e.lines.map((l) => h("div", { class: "log-line" + (e.err ? " err" : "") }, [h("span", { class: "log-t" }), h("span", { class: "log-msg" }, [l])])),
    ]));
    out.scrollTop = out.scrollHeight;
  }

  Pages.clone = {
    title: "副本",
    desc: "禁地实例与补位表（world echo gm clone）",
    icon: "map",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      const out = h("div", { class: "logbox" });
      out._entries = [];
      const run = makeRunner(out);

      /* ---- 副本清单 → 基名下拉（实例操作 / 补位表各一个，同一份选项） ---- */
      let defs = [];
      const defOf = (dir) => defs.find((d) => d.dir === dir) || null;
      // 选项文字：基名＋名称（同名的变体靠基名区分）；没有入口门的标注
      const baseLabel = (d) => d.dir + (d.desc ? " " + d.desc : "") + (d.noEntry ? "（无入口门）" : "");
      const baseSel = h("select", { class: "sel", style: "width:210px", "aria-label": "副本" }, [h("option", { value: "" }, ["加载副本清单…"])]);
      const aBaseSel = h("select", { class: "sel", style: "width:210px", "aria-label": "副本（补位表）" }, [h("option", { value: "" }, ["加载副本清单…"])]);
      const lvSel = h("select", { class: "sel", style: "width:112px", "aria-label": "难度" });
      const gate = h("div", { class: "hint", style: "margin-top:6px", hidden: true });
      let lvBase = ""; // 难度下拉上次是给哪个副本建的

      // fillLevels 难度下拉只列所选副本有关链的档（关着的标注、仍可选：gm clone
      // enter 不查门槛）；缺省首个开放的档，都不开放取首档。gate 一行给该档的
      // 门槛读数。
      function fillLevels() {
        const def = defOf(baseSel.value);
        const levels = def ? def.levels : [];
        const keep = lvBase === baseSel.value ? lvSel.value : ""; // 同一副本重读清单：保持所选档
        lvBase = baseSel.value;
        lvSel.replaceChildren(...(levels.length ? levels : LEVEL_FALLBACK.map((n) => ({ n, open: true }))).map((l) =>
          h("option", { value: String(l.n) }, ["难度" + l.n + (l.open ? "" : "（关）")])));
        lvSel.value = String((levels.find((l) => String(l.n) === keep) || levels.find((l) => l.open) || levels[0] || { n: 1 }).n);
        const lv = levels.find((l) => String(l.n) === lvSel.value);
        const parts = [];
        if (def && def.noEntry) parts.push("没有入口门落点：面板进不了（gm clone enter 须显式坐标）");
        if (lv) parts.push("档" + lv.n + " · 门槛" + lv.power + " · " + lv.cols + " 关 · " + (lv.open ? "开" : "关：" + lv.why));
        gate.textContent = parts.join("；");
        gate.hidden = !def;
      }

      // fillBases 清单落进两个基名下拉：原先选的还在就保持，否则取上次选的，再否则首项
      function fillBases(lines) {
        defs = S.parseCloneList(lines);
        for (const sel of [baseSel, aBaseSel]) {
          const want = [sel.value, lastBase].find((dir) => defOf(dir));
          sel.replaceChildren(...(defs.length
            ? defs.map((d) => h("option", { value: d.dir }, [baseLabel(d)]))
            : [h("option", { value: "", title: (lines && lines[0]) || "" }, ["（未取到副本配置）"])]));
          if (want) sel.value = want;
        }
        fillLevels();
      }

      // 装配首读配置与门槛：应答进输出区，同一份应答填基名下拉
      const loadList = async () => fillBases(await run("gm clone x list"));
      baseSel.addEventListener("change", () => { lastBase = baseSel.value; fillLevels(); });

      const noBase = (title) => UI.toast("副本清单里没有可选项——点「配置与门槛」重读", "warn", title) && "";

      /* ---- 实例操作 ---- */
      const who = h("input", { class: "inp mono", placeholder: "目标角色名（缺省取 GM 控制台的目标）", style: "width:250px", value: Pages.gm.getTarget(), autocomplete: "off" });
      const needWho = () => who.value.trim() || UI.toast("先填目标角色名，或到 GM 控制台选目标", "warn", "副本") && "";
      const needBase = () => baseSel.value || noBase("副本");
      root.appendChild(card({ title: "实例操作", icon: "map", sub: "gm clone <who> enter/leave/destroy/info", body: h("div", {}, [
        h("div", { class: "hint", style: "margin-bottom:10px" }, ["enter 建实例＋完整切图（难度过滤 / 补位 Boss / 检查点续打全套）；leave 回进本前锚点、检查点保留；destroy 只拆实例（紧急）。"]),
        h("div", { class: "toolbar", style: "gap:8px;flex-wrap:wrap" }, [
          who, baseSel, lvSel,
          btn("进入", { icon: "play", sm: true, cls: "btn-primary", onClick: () => {
            const w = needWho(), b = needBase();
            if (!w || !b) return;
            if (defOf(b).noEntry) return UI.toast(b + " 没有入口门落点，面板进不了（gm clone enter 须显式坐标）", "warn", "副本");
            run("gm clone " + w + " enter " + b + " " + lvSel.value);
          } }),
          btn("离开", { icon: "logout", sm: true, onClick: () => { const w = needWho(); if (w) run("gm clone " + w + " leave"); } }),
          btn("销毁", { icon: "trash", sm: true, onClick: () => { const w = needWho(); if (w) run("gm clone " + w + " destroy"); } }),
          btn("info", { icon: "info", sm: true, onClick: () => { const w = needWho(); if (w) run("gm clone " + w + " info"); } }),
        ]),
        gate,
      ]) }).el);

      /* ---- 配置 / 实例表 ---- */
      root.appendChild(card({ title: "配置与实例", icon: "list", sub: "gm clone list / insts", body: h("div", {}, [
        h("div", { class: "hint", style: "margin-bottom:10px" }, ["list＝全部副本配置与各档开放门槛（哪条没过会写原因），同时刷新上面的副本下拉；insts＝当前实例表。"]),
        h("div", { class: "toolbar", style: "gap:8px" }, [
          btn("配置与门槛", { icon: "list", sm: true, onClick: loadList }),
          btn("实例表", { icon: "layers", sm: true, onClick: () => run("gm clone x insts") }),
        ]),
      ]) }).el);

      /* ---- 补位表 ---- */
      const aBoss = h("input", { class: "inp mono", placeholder: "Boss ID", style: "width:150px", autocomplete: "off" });
      const aPos = h("input", { class: "inp mono", placeholder: "x,y,z[,朝向] | anchor=对象 | path=路线", style: "width:260px", autocomplete: "off" });
      const needABase = () => aBaseSel.value || noBase("补位表");
      const needABoss = () => aBoss.value.trim() || UI.toast("先填 Boss ID", "warn", "补位表") && "";
      root.appendChild(card({ title: "补位表", icon: "map", sub: "gm clone anchor …（A19：draft 直接生效，confirm 只是标签）", body: h("div", {}, [
        h("div", { class: "hint", style: "margin-bottom:10px" }, ["无摆放 Boss 的关走补位表：suggest 列候选（同名兄弟 / 锚对象 / 路线首点），draft 落覆盖层立即生效，save 落盘 clone_boss_spawn.xml（重启不丢）。set 不带位置＝站位采样（目标须站在该副本场景里）。"]),
        h("div", { class: "toolbar", style: "gap:8px;flex-wrap:wrap;margin-bottom:8px" }, [
          aBaseSel,
          btn("候选", { icon: "search", sm: true, onClick: () => { const b = needABase(); if (b) run("gm clone x anchor suggest " + b); } }),
          btn("draft", { icon: "zap", sm: true, cls: "btn-primary", onClick: () => { const b = needABase(); if (b) run("gm clone x anchor draft " + b); } }),
        ]),
        h("div", { class: "toolbar", style: "gap:8px;flex-wrap:wrap" }, [
          aBoss, aPos,
          btn("set", { icon: "check", sm: true, onClick: () => {
            const boss = needABoss(); if (!boss) return;
            const pos = aPos.value.trim();
            const line = "gm clone " + (who.value.trim() || "x") + " anchor set " + boss + (pos ? " " + pos : "");
            run(line);
          } }),
          btn("确认", { icon: "check", sm: true, onClick: () => { const boss = needABoss(); if (boss) run("gm clone x anchor confirm " + boss); } }),
          btn("撤确认", { icon: "x", sm: true, onClick: () => { const boss = needABoss(); if (boss) run("gm clone x anchor unconfirm " + boss); } }),
          btn("删行", { icon: "trash", sm: true, onClick: () => { const boss = needABoss(); if (boss) run("gm clone x anchor rm " + boss); } }),
          btn("清单", { icon: "list", sm: true, onClick: () => run("gm clone x anchor list") }),
          btn("落盘", { icon: "save", sm: true, cls: "btn-primary", onClick: () => run("gm clone x anchor save") }),
        ]),
      ]) }).el);

      /* ---- 应答输出 ---- */
      root.appendChild(h("section", { class: "card console", style: "flex:0 0 260px" }, [
        h("div", { class: "card-hd" }, [
          h("h2", {}, [icon("terminal"), "应答输出"]),
          h("div", { class: "hd-r" }, [btn("清空", { icon: "trash", sm: true, cls: "btn-ghost", onClick: () => { out._entries.length = 0; renderOut(out); } })]),
        ]),
        out,
      ]));

      loadList();
      return { refresh() {} };
    },
  };
})();
