// gm.js —— GM 控制台：目标 / 快捷操作条 + 测试台子页（侧栏切换）+ 应答输出
// 控制台（带命令补全）。子页分组沿用 2433 gm-panel 的 GROUPS 语义并按本仓功能
// 扩了「定制装备」「火浣台」「经脉」三页。命令经 POST /api/gm/raw 透传 world echo gm 族
//（应答行原样进控制台）；目标下拉的名单按需取（打开才加载，输入即过滤）。
(function () {
  "use strict";
  const { h, icon, btn, card, setKids } = UI;
  const GMC = window.GMComplete;

  const SUBS = [
    { id: "role", title: "角色状态", icon: "user", desc: "gm state 实际值快照 + 五维 / 资源热更（0x10）" },
    { id: "item", title: "货币与物品", icon: "coins", desc: "三币设置 + 物品目录检索发放（gm items / gm item）" },
    { id: "bag", title: "背包", icon: "bag", desc: "查看目标角色的背包（四个分类页 + 扩容包），可删物品（gm bag）" },
    { id: "equip", title: "定制装备", icon: "package", desc: "60501 家族金装模板生成（gm equiptmpl：武器 / 防具 / 护腕）" },
    { id: "treasure", title: "火浣台", icon: "layers", desc: "宝物发放（gm treasure give）+ 免格位开窗（window：精炼 / 属性值重制 / 洗炼 / 兑换）" },
    { id: "card", title: "风物志 / 身份装", icon: "sword", desc: "风物志卡牌收集与穿戴（gm card）+ 身份装 / 时装激活与穿脱（gm fashion）" },
    { id: "qinggong", title: "大轻功", icon: "zap", desc: "大轻功学会 / 激活 / 读数（gm qinggong）＋ 御风两段流（gm yufeng）" },
    { id: "mount", title: "坐骑", icon: "flag", desc: "新坐骑拥有行 / 勾选 / 上下马 / 删行（gm mount；上马走坐骑键同一条链）" },
    { id: "jingmai", title: "经脉", icon: "activity", desc: "经脉读数（gm jingmai info / list）与重置经脉数据（reset）" },
    { id: "mail", title: "邮件", icon: "mail", desc: "GM 系统邮件（文本 + 物品附件）" },
    { id: "skill", title: "武学与修炼", icon: "grad", desc: "重发武学 View40 / 内功 View43 / 轻功 View46 + 学习套路 / 赋予内功 + 增加历练 / 修为 / 真气 + 演武倍率 + 名俊 / 精修" },
    { id: "dummy", title: "训练木桩", icon: "target", desc: "面前生成不还手的木桩（新手村官方练习木桩）" },
    { id: "bot", title: "AI 玩家", icon: "users", desc: "按目标档案克隆机器人：套路 / 招式 / 内功 / 层数 / 血量 / 每击伤害（gm bot）" },
    { id: "scene", title: "传送与场景", icon: "map", desc: "场景内瞬移（0x1F）+ 跨场景切换（0x0C→0x0B→0x0D→0x09）" },
    { id: "debug", title: "调试工具", icon: "bug", desc: "mXXX 自定义帧探针 + ReadyFrames 重放 + 怒气 / 移动参数" },
    { id: "archive", title: "存档管理", icon: "archive", desc: "0x04 存档回写（role_state_json 落 nx_roles）" },
  ];
  const PSTATE_CN = { Online: "在线", Queuing: "排队中", Logging: "登录中", Getting: "读取角色", Logged: "已登录", Choosing: "选角中", Creating: "建角中", Deleting: "删角中", Reviving: "复活中", Saving: "存档中", Leaving: "离开中", WaitBreak: "待断开", Offline: "离线", Unknown: "未知" };
  const pstateCN = (s) => PSTATE_CN[s] || s || "-";

  // 模块级状态：切子页 / 切页不丢
  const history = []; // 应答历史 {stamp, cmd, lines, err}
  const cmdHistory = [];
  let targetName = ""; // 已选目标角色名（切子页保持）
  let posRefresh = null; // 「传送与场景」子页挂的坐标静默重读
  let botRefresh = null; // 「AI 玩家」子页挂的机器人清单静默重读
  let bagRefresh = null; // 「背包」子页挂的背包清单静默重读
  let panelOpen = false; // 「角色状态」的战斗面板表是否展开（默认收起；切子页 / 切页不丢）
  // 应答输出控制台的当前节点与贴底开关：切页再回来会重建，迟到的应答要写进新节点
  //（不能闭包在挂载时的旧节点上——那已脱离 DOM，看起来像没回包）
  let consoleBox = null, consoleCount = null, stick = true;

  const num = (v) => v !== "" && !isNaN(Number(v)); // 合法数值（含 0）

  // renderOut 应答历史全文重绘（最多 200 条；贴底时跟着滚到底）
  function renderOut() {
    const out = consoleBox;
    if (!out) return;
    const frag = document.createDocumentFragment();
    for (const e of history) {
      frag.appendChild(h("div", { class: "log-line cmd" }, [h("span", { class: "log-t" }, [e.stamp]), h("span", { class: "log-msg" }, ["$ " + e.cmd])]));
      for (const ln of e.lines) frag.appendChild(h("div", { class: "log-line" + (e.err ? " err" : "") }, [h("span", { class: "log-t" }), h("span", { class: "log-msg" }, [ln])]));
    }
    out.replaceChildren(frag);
    if (consoleCount) consoleCount.textContent = history.length + " 条";
    if (stick) out.scrollTop = out.scrollHeight;
  }

  Pages.gm = {
    title: "GM 控制台",
    desc: "world echo gm 命令族透传 · 角色测试台",
    icon: "terminal",
    children: SUBS.map((s) => ({ id: s.id, title: s.title })),
    // 当前目标角色名（只读）：GM 工具组里别的页面（副本）的目标缺省取这里
    getTarget: () => targetName,
    mount(view, sub) {
      sub = SUBS.some((s) => s.id === sub) ? sub : "role";
      const meta = SUBS.find((s) => s.id === sub);
      const root = h("div", { class: "page fill" });
      view.appendChild(root);
      posRefresh = null;
      botRefresh = null;
      bagRefresh = null;

      /* ---- 目标（懒加载 + 可过滤下拉）+ 快捷操作 ---- */
      if (App.gmTarget) {
        targetName = App.gmTarget; // 从在线角色页「GM 控制台」带过来的目标
        App.gmTarget = "";
      }
      const who = () => targetName;
      const needsState = ["role", "archive"].includes(sub); // 这些子页有角色状态快照
      let loadedWho = null; // 选定目标后自动读一次状态与坐标
      const onTargetChanged = () => {
        if (targetName === loadedWho) return;
        loadedWho = targetName;
        if (!targetName) return;
        if (needsState) refreshState();
        if (posRefresh) posRefresh();
        if (botRefresh) botRefresh();
        if (bagRefresh) bagRefresh();
      };
      // 名单按需取：打开下拉才加载（S.loadPlayers 自带 10s 缓存与并发合并），
      // 不再每拍重建整个下拉。
      const target = UI.combo({
        value: targetName,
        placeholder: "选择目标角色…（输入名字 / 账号过滤）",
        title: "打开才加载名单；输入即过滤",
        onLoad: async (force) => {
          await S.loadPlayers(!!force, 10000); // 箭头按钮「再点刷新」/ 提示行「刷新」要真重取
          if (S.playersError && !S.players.length) throw new Error(S.playersError);
          return S.players.filter((p) => p.name || p.account).map((p) => {
            const name = p.name || p.account;
            return { value: name, label: name + "（" + pstateCN(p.state) + "）", sub: p.account && p.account !== name ? p.account : "", search: name + " " + (p.account || ""), state: p.state };
          });
        },
        onChange: (name) => {
          targetName = name;
          onTargetChanged();
        },
      });
      const errLbl = h("span", { class: "dim ellipsis", style: "font-size:12px;max-width:360px;color:var(--danger)", title: S.playersError }, [S.playersError || ""]);

      function kickTarget() {
        if (!who()) return UI.toast("先选择目标角色", "warn");
        UI.confirm({ title: "踢下线 " + who(), message: "走 world → entry 断开帧，存档按正常下线链落库。", tone: "danger", okText: "踢下线" }).then((ok) => {
          if (!ok) return;
          S.kick(who()).then((msg) => {
            UI.toast(msg || "已发送下线", "warn", "踢下线");
            UI.setOp("■ 踢下线 " + who());
            return S.loadPlayers(true).then(() => target.reload());
          }, (e) => UI.toast(e.message, "error", "踢下线"));
        });
      }

      function banDialog(ban) {
        const acc = (S.players.find((p) => p.name === who()) || {}).account || "";
        UI.dialog({
          title: ban ? "封号" : "解封",
          message: ban ? "dc_accounts.status=0 + 清 logged 会话，在线时联动踢下线。" : "恢复登录门（status=1）。",
          tone: ban ? "danger" : "info",
          okText: ban ? "封号" : "解封",
          fields: [{ name: "account", label: "账号", placeholder: "账号名", value: acc, mono: true }],
        }).then((r) => {
          if (!r) return;
          S.setAccountStatus(r.account, ban).then((msg) => {
            UI.toast(msg, ban ? "warn" : "ok", ban ? "封号" : "解封");
            UI.setOp((ban ? "■ 封号 " : "✔ 解封 ") + r.account + "：" + msg);
          }, (e) => UI.toast(e.message, "error", ban ? "封号" : "解封"));
        });
      }

      // 目标条这张卡不裁剪：目标下拉要伸到卡片外（.card 默认 overflow hidden）
      root.appendChild(card({ noHead: true, cls: "pop-out", body: h("div", { class: "toolbar" }, [
        h("span", { class: "dim", style: "font-size:12px" }, ["目标"]),
        target.el,
        btn("刷新名单", { icon: "refresh", sm: true, onClick: () => { S.loadPlayers(true).then(() => target.reload()); } }),
        errLbl,
        h("span", { class: "sep" }),
        btn("开服", { icon: "power", sm: true, cls: "btn-info", onClick: () => Shared.worldSwitch(true) }),
        btn("关服", { icon: "lock", sm: true, cls: "btn-warn", onClick: () => Shared.worldSwitch(false) }),
        h("span", { class: "sep" }),
        btn("踢下线", { icon: "logout", sm: true, cls: "btn-danger", onClick: kickTarget }),
        btn("封号…", { icon: "lock", sm: true, onClick: () => banDialog(true) }),
        btn("解封…", { icon: "lock-open", sm: true, onClick: () => banDialog(false) }),
        h("span", { class: "grow" }),
        h("span", { class: "dim mono", style: "font-size:11px" }, ["world echo · 仅放行 gm 前缀"]),
      ]) }).el);

      /* ---- 侧栏 + 内容 ---- */
      const tabs = h("div", { class: "gm-side card" }, SUBS.map((s) => h("div", { class: "gm-tab" + (s.id === sub ? " on" : ""), onClick: () => App.go("gm/" + s.id) }, [icon(s.icon), s.title])));
      const content = h("div", { class: "card col", style: "min-height:0" });
      const cHd = h("div", { class: "card-hd" }, [h("h2", {}, [icon(meta.icon), meta.title]), h("span", { class: "sub" }, [meta.desc])]);
      const cBd = h("div", { class: "card-bd", style: "flex:1;min-height:0;overflow:auto" });
      content.append(cHd, cBd);
      root.appendChild(h("div", { class: "gm", style: "flex:1 1 0;min-height:280px" }, [tabs, content]));

      /* ---- 应答输出控制台 ---- */
      const out = (consoleBox = h("div", { class: "logbox", style: "flex:1" }));
      const countLbl = (consoleCount = h("span", { class: "dim mono", style: "font-size:11px" }));
      stick = true;
      const stickSw = h("span", { class: "switch" + (stick ? " on" : "") });
      const input = h("input", { class: "inp", placeholder: "输入 gm 命令…（Tab 补全、↑↓ 选候选、Esc 关补全；无候选时 ↑↓ 翻历史）", autocomplete: "off", spellcheck: "false", "aria-label": "gm 命令" });
      let histIdx = -1;
      let draft = ""; // 翻历史前正在输入的半行（翻回末尾时还原）

      /* ---- 命令补全：候选来自 GMComplete.suggest（纯逻辑，只看行尾）----
       * 输入即算；Tab 补全；↑↓ 在候选间移动（没有候选时才是翻历史）；Enter 在
       * 半个词上先补全、恰好是完整词才发送；Esc 收起。目标角色位的候选要名单，
       * 场景位要场景表——没取过就顺手取一次（懒加载），回来重算；一次弹层会话
       * 里每种只发起一次（取失败不重试，否则「加载完成 → 重算 → 又加载」成了
       * 自激励环，world 不可达时每拍一趟 echo 超时）。 */
      const AC_MAX = 60; // 候选最多列这么多：↑↓ / Tab 只在这之内转，再多的继续输入过滤
      const acList = h("div", { class: "ac-list" });
      const acUsage = h("div", { class: "ac-usage" });
      const acPop = h("div", { class: "ac-pop", hidden: true }, [acUsage, acList]);
      let ac = null;
      let acActive = 0;
      let acTried = {}; // 本次弹层会话已发起过的懒加载：need → true
      const acClose = () => { ac = null; acPop.hidden = true; acTried = {}; };
      const acCtx = () => ({ players: S.players, scenes: S.sceneKeys(), sceneName: (k) => S.sceneName(k) });
      function acUpdate() {
        const r = GMC.suggest(input.value, acCtx());
        if (!r.open || (!r.items.length && !r.usage)) return acClose();
        if (r.need && !acTried[r.need]) {
          acTried[r.need] = true;
          const p = r.need === "players" ? (S.playersAt || S.playersLoading ? null : S.loadPlayers(false, 10000)) : (S.sceneSource === "api" ? null : S.loadScenes());
          if (p) p.then(() => { if (ac) acUpdate(); }, () => {});
        }
        if (r.items.length > AC_MAX) { // 只列前 AC_MAX 项：导航与点击都只在这之内
          r.hint = (r.hint ? r.hint + "；" : "") + "候选 " + r.items.length + " 项只列前 " + AC_MAX + " 项，继续输入以过滤";
          r.items = r.items.slice(0, AC_MAX);
        }
        ac = r;
        if (acActive >= r.items.length) acActive = Math.max(0, r.items.length - 1); // 候选变少（懒加载回来重算）时高亮不悬空
        setKids(acUsage, 
          h("span", { class: "ac-cmd" }, [r.usage]),
          r.desc ? h("span", { class: "ac-desc" }, [r.desc]) : null,
          r.hint ? h("span", { class: "ac-hint" }, ["参数：" + r.hint]) : null,
          h("span", { class: "ac-keys" }, ["Tab 补全 · ↑↓ 选 · Esc 关"]),
        );
        acList.replaceChildren(...r.items.map((it, i) => h("div", {
          class: "ac-item" + (i === acActive ? " on" : ""),
          onPointerdown: (e) => e.preventDefault(),
          onClick: () => acAccept(it.value),
        }, [h("span", { class: "ac-v" }, [it.value]), it.desc ? h("span", { class: "ac-d" }, [it.desc]) : null, it.usage ? h("span", { class: "ac-d mono" }, [it.usage]) : null, it.sub ? h("span", { class: "ac-d mono" }, [it.sub]) : null])));
        acPop.hidden = false;
      }
      const acAccept = (value) => { input.value = GMC.replaceTail(input.value, value); acActive = 0; acUpdate(); };
      const acMove = (dir) => {
        if (!ac || !ac.items.length) return false;
        acActive = (acActive + dir + ac.items.length) % ac.items.length;
        acUpdate();
        return true;
      };
      const submit = () => {
        const v = input.value.trim();
        if (!v) return;
        if (!v.startsWith("gm ")) return UI.toast("仅允许 gm 前缀命令（面板透传时同样校验）", "warn");
        cmdHistory.push(v);
        histIdx = cmdHistory.length;
        draft = "";
        input.value = "";
        acClose();
        send(v);
      };
      input.addEventListener("input", () => { histIdx = cmdHistory.length; draft = input.value; acActive = 0; acUpdate(); });
      input.addEventListener("focus", () => { if (input.value.trim()) acUpdate(); }); // 回到输入框：接着上次的位补全
      input.addEventListener("keydown", (e) => {
        if (e.key === "Tab") {
          if (!ac) {
            acUpdate();
            if (!ac) return; // 没有可补的：不拦 Tab，焦点照常移走（否则输入框成了焦点陷阱）
          }
          e.preventDefault();
          if (ac.items.length) acAccept(ac.items[acActive].value);
          return;
        }
        if (e.key === "Escape") {
          if (ac) e.preventDefault();
          return acClose();
        }
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          const dir = e.key === "ArrowDown" ? 1 : -1;
          e.preventDefault();
          if (acMove(dir)) return; // 候选里移动
          if (histIdx === cmdHistory.length && dir === -1) draft = input.value;
          if (!cmdHistory.length) return;
          histIdx = e.key === "ArrowUp" ? Math.max(0, histIdx - 1) : Math.min(cmdHistory.length, histIdx + 1);
          input.value = histIdx === cmdHistory.length ? draft : cmdHistory[histIdx];
          acClose();
          return;
        }
        if (e.key === "Enter") {
          if (ac && ac.items.length) {
            const cur = (input.value.trim().split(/\s+/).pop() || "");
            const it = ac.items[acActive];
            if (cur !== it.value) { // 半个词：先补全，不发送
              e.preventDefault();
              return acAccept(it.value);
            }
          }
          submit();
        }
      });
      input.addEventListener("blur", () => setTimeout(() => { if (!acPop.contains(document.activeElement)) acClose(); }, 150));
      out.addEventListener("scroll", () => {
        stick = out.scrollTop + out.clientHeight >= out.scrollHeight - 20;
      });

      async function send(line) {
        const entry = { stamp: UI.fmtTime(Date.now()), cmd: line, lines: [] };
        history.push(entry);
        if (history.length > 200) history.shift();
        renderOut();
        try {
          entry.lines = (await S.gmRaw(line)).slice();
        } catch (err) {
          entry.lines = [String((err && err.message) || err)];
          entry.err = true;
        }
        renderOut();
        return entry.lines;
      }

      root.appendChild(h("section", { class: "card console", style: "flex:0 0 300px" }, [
        h("div", { class: "card-hd" }, [
          h("h2", {}, [icon("terminal"), "应答输出"]), countLbl,
          h("div", { class: "hd-r" }, [
            h("span", { class: "switch-row", onClick: () => { stick = !stick; stickSw.classList.toggle("on", stick); if (stick) out.scrollTop = out.scrollHeight; } }, [stickSw, "自动滚底"]),
            btn("清空", { icon: "trash", sm: true, cls: "btn-ghost", onClick: () => { history.length = 0; renderOut(); } }),
          ]),
        ]),
        out,
        h("div", { class: "console-in" }, [h("span", { class: "ps" }, ["gm ›"]), input, acPop, btn("发送", { icon: "send", cls: "btn-primary", title: "发送（不补全）", onClick: submit })]),
      ]));

      /* ---- 状态快照（role / archive 共用）：读的是 world 内存里此刻生效的值（data.js
       * stateCells；world gmstate.go）——五维带加成位拆分、血蓝 / 内力 / 招架 / 怒气是
       * 「当前 / 上限」。 ---- */
      const stateBox = h("div", { class: "state-grid" });
      /* ---- 战斗面板位（role 子页）：基础 / 加成 / 总量 三列，分「五维与资源 / 攻击 / 防御」
       * 三张表并排（窄屏折行）。行跟着 world 的 panel 段走（gmstate.go gmStatePanelNames
       * 的序），这里只认属性名、给中文名（属性名在悬浮提示里）；world 以后加的位排在
       * 最后一组的末尾。默认收起——状态快照才是常看的，这组表要跟客户端人物面板逐位
       * 对时再展开（展开状态记在模块级，切子页不丢）。 */
      const panelCols = [{ title: "属性" }, { title: "基础", cls: "num" }, { title: "加成", cls: "num" }, { title: "总量", cls: "num" }];
      const PANEL_TABLES = [
        { title: "五维与资源", names: ["Str", "Ing", "Dex", "Spi", "Sta", "MaxHP", "MaxMP", "MaxParry"] },
        { title: "攻击", names: ["MeleePower", "ShotPower", "MagicPower", "MinMeleeDamage", "MaxMeleeDamage", "MinShotDamage", "MaxShotDamage", "PhyHit", "MagicHit", "Dodge", "PhyVa", "MagicVa"] },
        { title: "防御", names: ["PhyDef", "MinMagicDef", "VaDef", "StiDef", "JujDef", "NegDef", "MasDef"] },
      ].map((g) => Object.assign({}, g, { table: UI.table(panelCols) }));
      const panelNote = h("span", { class: "hint" });
      const panelBox = h("div", { class: "panel-cols" }, PANEL_TABLES.map((g) => h("div", { class: "panel-col" }, [h("div", { class: "hint", style: "margin-bottom:4px" }, [g.title]), g.table.el])));
      const panelToggle = btn(panelOpen ? "收起" : "展开", { sm: true, cls: "btn-ghost", title: "展开 / 收起战斗面板", onClick: () => {
        panelOpen = !panelOpen;
        panelBox.hidden = !panelOpen;
        panelToggle.textContent = panelOpen ? "收起" : "展开";
      } });
      panelBox.hidden = !panelOpen;
      const panelCell = (v, signed) => (v === undefined ? h("span", { class: "dim" }, ["-"]) : (signed && v > 0 ? "+" : "") + String(v));
      const panelKnown = PANEL_TABLES.flatMap((g) => g.names);
      function renderPanel(kv) {
        const rows = S.statePanelRows(kv);
        panelNote.textContent = !kv || kv.panel === undefined ? "world 没给面板读数（旧版 world 只回存档白板）" : "";
        PANEL_TABLES.forEach((g, i) => {
          const list = rows.filter((r) => g.names.includes(r.name)).concat(i === PANEL_TABLES.length - 1 ? rows.filter((r) => !panelKnown.includes(r.name)) : []);
          g.table.setRows(list.map((r) => h("tr", { title: r.name }, [ // 属性名在悬浮提示里：列里只放中文名，表才不横向出滚条
            h("td", {}, [S.PROP_CN[r.name] || r.name]),
            h("td", { class: "num" }, [panelCell(r.base)]),
            h("td", { class: "num" }, [panelCell(r.add, true)]),
            h("td", { class: "num" }, [String(r.total)]),
          ])));
        });
      }
      function renderState(kv, lines) {
        if (!kv || kv.str === undefined) {
          stateBox.replaceChildren(h("div", { class: "hint" }, [(lines && lines[0]) || "（无状态数据——world 不可达或玩家未进场）"]));
          renderPanel(null);
          return;
        }
        stateBox.replaceChildren(...S.stateCells(kv).map(([k, v, wide]) =>
          h("div", { class: "state-cell", style: wide ? "grid-column:1/-1" : "" }, [h("div", { class: "k" }, [k]), h("div", { class: "v" }, [String(v)])])));
        renderPanel(kv);
      }
      let stateSeq = 0; // 最新一次状态请求序：换目标后迟到的旧应答丢弃（同坐标读数的 posSeq）
      async function refreshState() {
        if (!who()) return;
        const seq = ++stateSeq;
        let lines;
        try {
          lines = await S.gmRaw("gm state " + who());
        } catch (err) {
          lines = [String((err && err.message) || err)];
        }
        if (seq !== stateSeq) return; // 已又发过一次（换了目标 / 又点了读状态）：旧的不作数
        renderState(S.parseState(lines), lines);
      }

      /* ---- 表单小件 ---- */
      const field = (placeholder, value, w) => h("input", { class: "inp mono" + (w ? " " + w : ""), placeholder, value: value || "" });
      const act = (label, fn, cls) => btn(label, { cls: cls || "", onClick: fn });
      const need = () => {
        if (who()) return true;
        UI.toast("先选择目标角色", "warn");
        return false;
      };
      const title = (ic, text, ...extra) => h("div", { class: "section-title" }, [icon(ic, "sm"), text, ...extra]);
      const hint = (text) => h("span", { class: "hint" }, [text]);
      // 数值框的提示语当标签用：宽度按提示语给（.frow 的缺省 132px 装不下）
      const numInp = (placeholder, width) => h("input", { class: "inp mono", style: "width:" + width + "px", placeholder, "aria-label": placeholder });
      // 下拉（UI.combo）的弹层是绝对定位的：开着的时候放开内容卡的裁剪（.card 默认
      // overflow hidden、卡身 auto 会把伸到卡外的弹层切掉）。
      const popOut = (on) => {
        content.classList.toggle("pop-out", on);
        cBd.style.overflow = on ? "visible" : "auto";
      };
      // 套路预设清单（S.loadBotTaolus）的下拉选项文字：显示名（键）；名字回落成键的只写键
      // （「AI 玩家」状态表里另有按键取名的局部 taoluLabel，别重名）
      const taoluOptLabel = (t) => (t.name && t.name !== t.key ? t.name + "（" + t.key + "）" : t.key);

      /* ---- 物品检索分页表（「货币与物品」发放与「邮件」附件共用） ----
       * 数据 = gm items <关键字|-> <页> 300（静默 S.gmRaw，不进应答输出——检索只是
       * 挑物品的手段，发放 / 发信才进控制台；`-` = 全量首屏）。行协议
       * configID|name|view|equipType|maxAmount；点一行选中（高亮）→ onPick(行)。
       * 分页纯前端：一次最多取 300 行，再多的靠关键字收窄。 */
      function itemPicker(onPick) {
        const keyword = field("关键字（名称 / ID 子串，回车搜索；空 = 全量）", "", "w-lg");
        const viewSel = h("select", { class: "sel" }, [["0", "全部页"], ["1", "道具 1"], ["2", "装备 2"], ["3", "材料 3"], ["4", "任务 4"]].map(([v, l]) => h("option", { value: v }, [l])));
        const sizeSel = h("select", { class: "sel", style: "width:96px", title: "每页行数" }, [10, 20, 50].map((n) => h("option", { value: String(n) }, [n + " 行/页"])));
        const t = UI.table([{ title: "名称" }, { title: "configID" }, { title: "页" }, { title: "类型" }, { title: "叠上限" }]);
        const note = h("span", { class: "hint" }, ["加载中…"]);
        const countLbl = h("span", { class: "dim mono", style: "font-size:11px" });
        const pageLbl = h("span", { class: "dim mono", style: "font-size:11px" }, ["-"]);
        const prevB = btn("‹ 上一页", { sm: true, cls: "btn-ghost", onClick: () => { if (page > 0) { page--; render(); } } });
        const nextB = btn("下一页 ›", { sm: true, cls: "btn-ghost", onClick: () => { if (page < pages() - 1) { page++; render(); } } });
        let rows = [], page = 0, picked = null, seq = 0; // seq：迟到的旧检索结果不作数
        const pages = () => Math.max(1, Math.ceil(rows.length / Number(sizeSel.value || 10)));
        keyword.addEventListener("keydown", (e) => { if (e.key === "Enter") search(); });
        sizeSel.addEventListener("change", () => { page = 0; render(); });
        async function search() {
          const my = ++seq;
          note.textContent = "检索中…";
          let lines;
          try {
            lines = await S.gmRaw("gm items " + (keyword.value.trim() || "-") + " " + viewSel.value + " 300");
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (my !== seq) return;
          rows = lines.filter((l) => l.split("|").length >= 5).map((l) => {
            const [id, name, view, equipType, maxAmount] = l.split("|");
            return { id, name, view, equipType, maxAmount };
          });
          page = 0;
          render();
          countLbl.textContent = "命中 " + rows.length + (rows.length >= 300 ? "+（只取前 300，输关键字收窄）" : "");
          note.textContent = rows.length ? "点一行选中。" : "没有匹配项。" + (lines[0] && !rows.length ? " " + lines[0] : "");
        }
        function render() {
          const size = Number(sizeSel.value || 10);
          const total = pages();
          if (page >= total) page = total - 1;
          const slice = rows.slice(page * size, page * size + size);
          t.setRows(slice.length ? slice.map((r) => h("tr", {
            class: "clickable" + (picked && picked.id === r.id ? " picked" : ""),
            onClick: () => { picked = r; onPick(r); render(); },
          }, [
            h("td", {}, [h("b", {}, [r.name || r.id])]),
            h("td", { class: "mono" }, [r.id]),
            h("td", { class: "num" }, [String(r.view)]),
            h("td", {}, [r.equipType || "-"]),
            h("td", { class: "num" }, [r.maxAmount ? String(r.maxAmount) : "-"]),
          ])) : [UI.emptyRow(5, rows.length ? "（本页空）" : "（先搜索）", "search")]);
          pageLbl.textContent = "第 " + (page + 1) + " / " + total + " 页";
          prevB.disabled = page <= 0;
          nextB.disabled = page >= total - 1;
        }
        const el = h("div", {}, [
          h("div", { class: "frow" }, [h("label", {}, ["检索"]), keyword, viewSel, act("搜索", search), h("span", { class: "grow" }), countLbl]),
          t.el,
          h("div", { class: "pager" }, [prevB, pageLbl, nextB, h("span", { class: "grow" }), sizeSel, note]),
        ]);
        render();
        return {
          el,
          search,
          picked: () => picked,
          clearPick() { picked = null; render(); },
        };
      }

      /* ---- 子页 ---- */
      function subRole(box) {
        // 属性白名单与命令补全同一份词表（gmcomplete.js PROPS）
        const propSel = h("select", { class: "sel" }, GMC.PROPS.map(([v, l]) => h("option", { value: v }, [l.split("（")[0] + "（" + v + "）"])));
        const val = field("数值（≥0）", "", "w-xs");
        box.append(
          title("zap", "属性热更", h("span", { class: "hint", style: "margin-left:8px" }, ["0x10 单属性帧即时生效；货币三币各一帧 CapitalTypeN"])),
          h("div", { class: "frow" }, [h("label", {}, ["属性"]), propSel, val, act("设置", async () => {
            if (!need() || !val.value) return;
            await send("gm set " + who() + " " + propSel.value + " " + val.value);
            refreshState();
          }, "btn-primary"), hint("白名单属性；五维 / hp / mp / parry 设的是存档基础位（实际值＝基础位＋加成位，见下方读数）；设置后 gm save / 下线自动存。")]),
          title("user", "状态快照", h("span", { class: "hint", style: "margin-left:8px" }, ["world 内存里此刻生效的值（gm state）"]), h("span", { class: "grow" }), act("读状态", refreshState)),
          stateBox,
          title("shield", "战斗面板", h("span", { class: "hint", style: "margin-left:8px" }, ["基础＋加成＝总量，同客户端人物面板的黄字 / 绿字"]), panelNote, h("span", { class: "grow" }), panelToggle),
          panelBox,
        );
        refreshState();
      }

      function subItem(box) {
        const money = field("数额", "", "w-xs"), official = field("数额", "", "w-xs"), gold = field("数额", "", "w-xs");
        const setMoney = (prop, inp) => async () => {
          if (!need() || !inp.value) return;
          await send(prop === "money" ? "gm money " + who() + " " + inp.value : "gm set " + who() + " " + prop + " " + inp.value);
        };
        const amount = field("数量", "1", "w-xs");
        const pickedLbl = h("span", { class: "dim" }, ["（未选——在下方表格点一行）"]);
        const picker = itemPicker((r) => {
          pickedLbl.textContent = (r.name || r.id) + "（" + r.id + "）· 页" + r.view;
          pickedLbl.classList.remove("dim");
        });
        box.append(
          title("coins", "货币"),
          h("div", { class: "frow" }, [h("label", {}, ["碎银 C1"]), money, act("设置", setMoney("money", money), "btn-primary")]),
          h("div", { class: "frow" }, [h("label", {}, ["官银 C2"]), official, act("设置", setMoney("official", official), "btn-primary")]),
          h("div", { class: "frow" }, [h("label", {}, ["黄金 C0"]), gold, act("设置", setMoney("gold", gold), "btn-primary"), hint("三币各一帧 0x10 Int64；设置后 gm save / 下线自动存。")]),
          title("package", "发放物品", h("span", { class: "hint", style: "margin-left:8px" }, ["gm items 检索静默进行（不进下方控制台），发放才进"])),
          h("div", { class: "frow" }, [h("label", {}, ["发放"]), h("span", { style: "flex:1;min-width:200px" }, [pickedLbl]), amount, act("发放", async () => {
            if (!need()) return;
            const r = picker.picked();
            if (!r) return UI.toast("先在下方表格里点一行选中物品", "warn");
            await send("gm item " + who() + " " + r.id + " " + (amount.value || "1"));
          }, "btn-primary")]),
          picker.el,
        );
        picker.search(); // 初始装载：全量首屏（gm items - 0 300）
      }

      /* ---- 背包（world gmbag.go）：目标角色的背包清单 + 删物品 ----
       * 清单 = gm bag <who>（静默 S.gmRaw，不进应答输出；删除才进）。行协议见 data.js
       * parseBagLines：格位地址是线缆视图号（2/121/123/125 背包行，3/122/124/126 扩容包），
       * 删除 gm bag <who> del <view> <slot> [count]——count 不带＝整组；GM 不受「不可丢弃」拦；
       * 扩容包扩出的格子里还有物品时 world 拒收。筛选纯前端（一次就是整个背包）。 */
      function subBag(box) {
        const PAGE_CN = S.BAG_PAGE_CN, QUALITY_CN = S.BAG_QUALITY_CN;
        const name_ = (r) => (r.name && r.name !== r.configID ? r.name + "（" + r.configID + "）" : r.configID);
        const pageSel = h("select", { class: "sel", "aria-label": "分类页" }, ["全部页"].concat(PAGE_CN.slice(1)).map((label, value) => h("option", { value: String(value) }, [label])));
        const keyword = field("关键字（名称 / configID 子串）", "", "w-lg");
        const stat = h("span", { class: "dim mono", style: "font-size:11px" });
        const note = h("span", { class: "hint" });
        const t = UI.table([{ title: "页" }, { title: "格" }, { title: "名称" }, { title: "configID" }, { title: "数量" }, { title: "品质" }, { title: "绑定" }, { title: "耐久 / 剩余" }, { title: "操作" }]);
        let bag = null, bagSeq = 0; // bagSeq：迟到的旧清单不作数
        pageSel.addEventListener("change", render);
        keyword.addEventListener("input", render);
        function render() {
          const kw = keyword.value.trim().toLowerCase();
          const page = Number(pageSel.value);
          const list = (bag ? bag.rows : []).filter((r) => (!page || r.page === page) && (!kw || r.name.toLowerCase().includes(kw) || r.configID.toLowerCase().includes(kw)));
          const empty = !bag ? (who() ? "（没取到背包）" : "（先选择目标角色）") : !bag.rows.length ? "（背包是空的）" : "（没有匹配的物品）";
          t.setRows(list.length ? list.map((r) => h("tr", {
            title: "视图 " + r.view + " 格 " + r.slot + (r.equipType ? " · " + r.equipType : "") + (r.level ? " · L" + r.level : "") + (r.uid ? " · UID " + r.uid : "") + (r.seq ? " · Seq " + r.seq : ""),
          }, [
            h("td", {}, [PAGE_CN[r.page] + (r.anchor ? "·扩容" : "")]),
            h("td", { class: "num" }, [String(r.slot)]),
            h("td", {}, [h("b", {}, [r.name || r.configID]), r.cantDelete ? h("span", { class: "dim", style: "font-size:11px;margin-left:6px" }, ["不可丢弃"]) : null]),
            h("td", { class: "mono wrap" }, [r.configID]), // 可折行：窄窗口下别把「操作」列挤出视野
            h("td", { class: "num" }, [String(r.amount) + (r.maxAmount > 1 ? " / " + r.maxAmount : "")]),
            h("td", {}, [QUALITY_CN[r.colorLevel] || "-"]),
            h("td", {}, [r.bind ? "绑定" : "-"]),
            h("td", { class: "num" }, [S.bagDurability(r) || "-"]),
            h("td", {}, [h("div", { class: "ops" }, [btn("删除", { sm: true, cls: "btn-danger", title: "从 " + who() + " 的背包删掉这一格", onClick: () => removeOne(r) })])]),
          ])) : [UI.emptyRow(9, empty, "bag")]);
        }
        async function readBag() {
          const seq = ++bagSeq;
          const name = who();
          if (!name) {
            bag = null;
            stat.textContent = "";
            note.textContent = "";
            render();
            return;
          }
          let lines;
          try {
            lines = await S.gmRaw("gm bag " + name);
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (seq !== bagSeq || name !== who()) return; // 已换目标 / 又读过：旧的不作数
          bag = S.parseBagLines(lines);
          render();
          if (bag) {
            stat.textContent = "道具 " + bag.pages[0] + " · 装备 " + bag.pages[1] + " · 材料 " + bag.pages[2] + " · 任务 " + bag.pages[3] + " · 扩容包 " + bag.anchors;
            note.textContent = "";
          } else {
            stat.textContent = "";
            const first = (lines && lines[0]) || "";
            note.textContent = /unknown subcommand/.test(first) ? "world 不认 gm bag（旧版 world，需重编 world）" : first || "（无应答）";
          }
        }
        // 删一格：确认框（不可撤销）。成组的件能改件数（缺省整组）；扩容包单独措辞。
        async function removeOne(r) {
          if (!need()) return;
          const name = who(); // 确认框里说的是谁，命令就打谁：弹窗开着时目标被换掉也不跟着变
          const where = PAGE_CN[r.page] + "页 格 " + r.slot + (r.anchor ? "（扩展格）" : "");
          const keep = r.cantDelete ? "；玩家自己删不掉的件" : "";
          const ask = (message, fields) => UI.dialog({ title: "删除 " + name_(r), message, tone: "danger", okText: "删除", fields });
          let count = 0; // 0＝整组（命令不带数量位）
          if (r.anchor) {
            if (!(await ask("从 " + name + " 的扩展格里删掉扩容包 " + name_(r) + "（" + where + "），收回它扩出的格子；它扩出的格子里还有物品时 world 会拒绝。不可撤销。"))) return;
          } else if (r.amount > 1) {
            const v = await ask("从 " + name + " 的背包删 " + name_(r) + "（" + where + "，现有 " + r.amount + " 件" + keep + "）。不可撤销。", [{ name: "count", label: "删除件数（1–" + r.amount + "）", value: String(r.amount), mono: true }]);
            if (!v) return;
            if (!/^\d+$/.test(v.count) || Number(v.count) < 1 || Number(v.count) > r.amount) return UI.toast("件数要填 1–" + r.amount + " 的整数", "warn");
            if (Number(v.count) < r.amount) count = Number(v.count);
          } else if (!(await ask("从 " + name + " 的背包删 " + name_(r) + "（" + where + keep + "）。不可撤销。"))) return;
          const parts = ["gm bag", name, "del", r.view, r.slot];
          if (count) parts.push(count);
          const lines = await send(parts.join(" "));
          const done = /^gm bag .*: 已删/.test((lines && lines[0]) || "");
          UI.toast((lines && lines[0]) || "已删除", done ? "ok" : "warn", done ? "删除物品" : "没有删成");
          return readBag();
        }
        bagRefresh = readBag;
        box.append(
          title("bag", "目标背包", h("span", { class: "grow" }), act("刷新", readBag)),
          h("div", { class: "frow" }, [h("label", {}, ["筛选"]), pageSel, keyword, h("span", { class: "grow" }), stat]),
          t.el,
          note,
          hint("清单每 5 秒静默重读；删除即时同步到客户端并存档。GM 删除不受「不可丢弃」拦；扩容包要先删光它扩出的格子里的物品。"),
        );
        render();
        readBag();
      }

      function subMail(box) {
        const to = field("目标角色名（离线可投）", who());
        const title_ = field("标题（_ 转空格 ≤64）", "", "w-lg");
        // 正文是文本域：world 按空白切字段、再把 _ 转回空格——换行同样折叠成 _
        const content = h("textarea", { class: "inp mono", rows: "4", placeholder: "正文（_ 转空格 ≤1024；换行折叠成 _）", style: "width:100%;resize:vertical", "aria-label": "邮件正文" });
        const amount = field("数量", "1", "w-xs");
        const attachLbl = h("span", { class: "dim" }, ["（无附件——在下方表格点一行选中）"]);
        const picker = itemPicker((r) => {
          attachLbl.textContent = (r.name || r.id) + "（" + r.id + "）";
          attachLbl.classList.remove("dim");
        });
        box.append(
          title("mail", "GM 系统邮件"),
          h("div", { class: "frow" }, [h("label", {}, ["收件人"]), to, hint("在线：单行 0x11 直推 + 存档；离线：store 往返（LoadRole → 补信 → SaveRole）。")]),
          h("div", { class: "frow" }, [h("label", {}, ["标题"]), title_]),
          h("div", { class: "frow" }, [h("label", {}, ["正文"]), h("div", { style: "flex:1;min-width:280px" }, [content])]),
          h("div", { class: "frow" }, [h("label", {}, ["附件"]), h("span", { style: "flex:1;min-width:200px" }, [attachLbl]), amount, act("清除附件", () => {
            picker.clearPick();
            attachLbl.textContent = "（无附件——在下方表格点一行选中）";
            attachLbl.classList.add("dim");
          }), hint("附件入包 0x19+0x18；邮箱容量 50；不选即纯文本信。")]),
          h("div", { class: "frow" }, [h("label"), act("发信", async () => {
            if (!to.value || !title_.value) return UI.toast("收件人与标题必填", "warn");
            // world 按空白切字段、再把 _ 转回空格：标题 / 正文里的空白先换成 _，否则带空格的标题会把正文挤到附件位
            const flat = (s) => s.trim().replace(/\s+/g, "_");
            const parts = ["gm mail", to.value.trim(), flat(title_.value), flat(content.value) || "-"];
            const attach = picker.picked();
            if (attach) parts.push(attach.id + ":" + (amount.value || "1"));
            await send(parts.join(" "));
          }, "btn-primary")]),
          picker.el,
        );
        picker.search(); // 初始装载：全量首屏（gm items - 0 300）
      }

      function subSkill(box) {
        const ratio = field("倍率", "1", "w-xs");
        const vipType = h("select", { class: "sel" }, [h("option", { value: "mingjun" }, ["名俊"]), h("option", { value: "jingxiu" }, ["精修"])]);
        const vipDays = field("天数", "30", "w-xs");
        const lpPts = field("历练点数 1–999", "100", "w-xs");
        const facVal = field("修为数量", "1000000");
        const zqPts = field("真气点数", "100000");
        // 资源输入框取值：留空＝不发；填了就要是 world 受理区间内的整数（越界 / 小数 /
        // 非数字弹提示，不进控制台历史）
        const amountOf = (inp, label, max) => {
          const v = inp.value.trim();
          if (!v) return "";
          if (!/^\d+$/.test(v) || Number(v) < 1 || Number(v) > max) {
            UI.toast(label + "要填 1–" + max + " 的整数", "warn");
            return "";
          }
          return v;
        };
        // 学习套路：套路下拉与「AI 玩家」同一份预设清单（gm bot taolus，静默取、不进
        // 控制台；world gmskilllearn.go）。打开才加载、输入即过滤。清单按武器类型分类：
        // 每套带 weapons（各招使用限制声明的兵器归类，主武器在前），下拉里同类连着、前面
        // 插分组头；行首的武器下拉把清单收到一类（多兵器的套路每类都算）——它顶替这一行
        // 的标签位，整行在 1360 宽的窗口里也摆得下。
        const weaponSel = h("select", { class: "sel", "aria-label": "武器类型", title: "只列这一类武器的套路", style: "width:148px" }, [h("option", { value: "" }, ["武器：全部"])]);
        let taolus = [];
        // 武器下拉的选项：清单里出现过的类型（主武器序＝world 的清单排序）各几套；重取后
        // 选着的那类没了就回「武器：全部」。旧版 world 的清单没有武器类型列 → 只有「武器：全部」。
        const fillWeapons = () => {
          const keep = weaponSel.value;
          const groups = S.botWeaponGroups(taolus);
          weaponSel.replaceChildren(h("option", { value: "" }, ["武器：全部"]), ...groups.map((g) => h("option", { value: g.name }, ["武器：" + g.name + "（" + g.count + "）"])));
          weaponSel.value = groups.some((g) => g.name === keep) ? keep : "";
        };
        const taoluCombo = UI.combo({
          value: "",
          placeholder: "选套路…（输入名字 / 键过滤）",
          title: "打开才加载清单；输入即过滤",
          unit: "个套路", kind: "套路", loading: "加载套路清单…", empty: "（没有套路——数据根缺 ini/Skill）",
          onToggle: popOut,
          onLoad: async (force) => {
            taolus = await S.loadBotTaolus(force);
            if (!taolus.length && S.botTaolusError) throw new Error(S.botTaolusError);
            fillWeapons();
            return taolus.map((t) => ({
              value: t.key,
              label: taoluOptLabel(t),
              sub: (t.weapons.length ? t.weapons.join("/") + " · " : "") + (t.usable.length + t.rest.length) + " 招", // 真人整套都学：可出 + 不出的
              group: t.weapons[0] || "", // 分组头按主武器
              weapons: t.weapons,
              search: t.key + " " + t.name + " " + t.weapons.join(" "),
            }));
          },
          where: (it) => !weaponSel.value || it.weapons.includes(weaponSel.value),
        });
        weaponSel.addEventListener("change", () => taoluCombo.refresh());
        taoluCombo.el.style.width = "380px"; // 名字（键）要摆得下
        // 层数框留空＝各招满层
        const level = numInp("层数（空＝满层）", 150);
        // 层数框 → 命令的层数位（学习套路 / 赋予内功共用）：留空＝满层（不带这一位）；max＝max；
        // ≥ 1 的整数原样；填错的弹提示、回 null（不发）
        const levelArgOf = (inp) => {
          const v = inp.value.trim();
          if (!v) return "";
          if (/^max$/i.test(v)) return "max";
          if (/^\d+$/.test(v) && Number(v) >= 1) return v;
          UI.toast("层数要填 ≥ 1 的整数或 max（留空＝满层）", "warn");
          return null;
        };
        const learn = async () => {
          if (!need()) return;
          if (!taoluCombo.value) return UI.toast("先选一套套路", "warn");
          const levelArg = levelArgOf(level);
          if (levelArg === null) return;
          await send("gm skill " + who() + " learn " + taoluCombo.value + (levelArg ? " " + levelArg : ""));
        };
        // 赋予内功：内功下拉与「AI 玩家」「内功点数」页同一份目录（S.loadNgBooks ← gm ngbooks，静默
        // 取、不进控制台；world gmneigong.go）。内功按门派分类：world 的目录行已按 门派 → 势力 →
        // 江湖 → 其它、各家代码排好，下拉里同一家的连着、前面插分组头；行首的门派下拉把清单收到
        // 一家（括号里是这一家的门数）——同学习套路的武器下拉，它顶替这一行的标签位（宽度同它：
        // 1360 宽的窗口里这一行 858px，右栏 872px，再宽就把「已学内功」挤到第二行）。
        const sectSel = h("select", { class: "sel", "aria-label": "门派", title: "只列这一家的内功", style: "width:148px" }, [h("option", { value: "" }, ["门派：全部"])]);
        // 门派下拉的选项：目录里出现过的各家（按 world 的分组序：门派 / 势力 / 江湖 / 其它各成一组）
        // 各几门；重取后选着的那家没了就回「门派：全部」。没取到目录＝只有「门派：全部」。
        const fillSects = (books) => {
          const keep = sectSel.value;
          const groups = S.groupNgBooks(books);
          sectSel.replaceChildren(h("option", { value: "" }, ["门派：全部"]), ...groups.map((g) => h("optgroup", { label: g.kind },
            g.schools.map((sc) => h("option", { value: sc.school }, ["门派：" + (sc.name || sc.school) + "（" + sc.books.length + "）"])))));
          sectSel.value = groups.some((g) => g.schools.some((sc) => sc.school === keep)) ? keep : "";
        };
        const ngCombo = UI.combo({
          value: "",
          placeholder: "选内功…（输入书名 / 书号 / 门派过滤）",
          title: "打开才加载目录；输入即过滤",
          unit: "门内功", kind: "内功", loading: "加载内功目录…", empty: "（没有内功目录——数据根缺 share/skill/neigong）",
          onToggle: popOut,
          onLoad: async (force) => {
            const cat = await S.loadNgBooks(force);
            if (!cat) throw new Error(S.ngBooksError || "（无应答）");
            fillSects(cat.books);
            return cat.books.map((b) => ({
              value: b.id,
              label: (b.name || b.id) + "（" + b.id + "）",
              sub: (b.schoolName ? b.schoolName + " · " : "") + "满层 " + b.max + (b.camp !== "-" ? " · " + b.camp : ""),
              group: b.schoolName || b.school || "未归类", // 分组头＝门派 / 势力名（world 已按它排好，同家连着）
              school: b.school,
              search: b.id + " " + b.name + " " + (b.schoolName || "") + " " + b.kind,
            }));
          },
          where: (it) => !sectSel.value || it.school === sectSel.value,
        });
        sectSel.addEventListener("change", () => ngCombo.refresh());
        ngCombo.el.style.width = "380px"; // 名字（书号）＋门派与满层要摆得下
        // 层数框留空＝满层（与学习套路同一个提示语；aria-label 分开，读屏与测试认得出是哪一个）
        const ngLevel = numInp("层数（空＝满层）", 150);
        ngLevel.setAttribute("aria-label", "内功层数");
        const grant = async () => {
          if (!need()) return;
          if (!ngCombo.value) return UI.toast("先选一门内功", "warn");
          const levelArg = levelArgOf(ngLevel);
          if (levelArg === null) return;
          await send("gm neigong " + who() + " learn " + ngCombo.value + (levelArg ? " " + levelArg : ""));
        };
        box.append(
          title("grad", "重发视图", h("span", { class: "hint", style: "margin-left:8px" }, ["数据源 = roleState（nx_roles.role_state_json）"])),
          h("div", { class: "frow" }, [h("label", {}, ["视图"]), act("武学 View40", () => need() && send("gm view " + who() + " 40")), act("内功 View43", () => need() && send("gm view " + who() + " 43")), act("轻功 View46", () => need() && send("gm view " + who() + " 46"))]),
          title("sword", "学习套路", h("span", { class: "hint", style: "margin-left:8px" }, ["整套学会：没学的追加招式行，已学的改到指定层"])),
          h("div", { class: "frow" }, [weaponSel, taoluCombo.el, level, act("学会套路", learn, "btn-primary"), act("已学招式", () => need() && send("gm skill " + who() + " list"))]),
          h("div", { class: "hint" }, ["套路清单与「AI 玩家」同一份（gm bot taolus），按武器类型分组（各招使用限制声明的兵器；一招都没声明的算徒手，暗器各亚类并成一类）；行首的武器下拉只看一类（括号里是能用这类武器的套数，多兵器的套路每类都算），输入框里也能按武器名过滤。层数留空或 max＝各招满层，超出某招可修炼满层的按满层学；目标须在线，学会即下发并存档。"]),
          title("scroll", "赋予内功", h("span", { class: "hint", style: "margin-left:8px" }, ["gm neigong：没学的新学，已学的改到指定层"])),
          h("div", { class: "frow" }, [sectSel, ngCombo.el, ngLevel, act("赋予内功", grant, "btn-primary"), act("已学内功", () => need() && send("gm neigong " + who() + " list"))]),
          h("div", { class: "hint" }, ["内功目录与「AI 玩家」「内功点数」同一份（gm ngbooks），按门派分类（门派 → 势力 → 江湖，下拉里同一家的连着、前面是分组头）；行首的门派下拉只看一家（括号里是这一家的门数），输入框里也能按门派名过滤。层数留空或 max＝满层，超出满层的按满层：没学的直接学到该层（修炼上限＝满层），已学的改到该层、进度归零，修炼上限只抬不降。不改运行内功——要换运行内功在客户端内功面板里切。目标须在线，赋予即下发并存档。"]),
          title("plus", "增加资源", h("span", { class: "hint", style: "margin-left:8px" }, ["历练进五级槽起；修为直接加（潜能不动）；真气入账修炼中的经脉"])),
          h("div", { class: "frow" }, [h("label", {}, ["历练"]), lpPts, act("增加历练", () => {
            const v = amountOf(lpPts, "历练点数", 999);
            if (need() && v) send("gm livepoint " + who() + " " + v);
          }, "btn-primary"), hint("1–999 点，从五级槽起往下填，槽满部分丢弃。")]),
          h("div", { class: "frow" }, [h("label", {}, ["修为"]), facVal, act("增加修为", () => {
            const v = amountOf(facVal, "修为", 2000000000);
            if (need() && v) send("gm faculty " + who() + " " + v);
          }, "btn-primary"), hint("加到修为余额，潜能不动；修炼资源批即时生效并存档。")]),
          h("div", { class: "frow" }, [h("label", {}, ["真气"]), zqPts, act("增加真气", () => {
            const v = amountOf(zqPts, "真气点数", 10000000);
            if (need() && v) send("gm jingmai " + who() + " zhenqi " + v);
          }, "btn-primary"), hint("入账修炼中的经脉（追加今日额度，升层照走）；目标没设修炼位时 world 回提示——控制台 gm jingmai <目标> list 取经脉 ID、cultivate <ID> 设修炼。")]),
          h("div", { class: "frow" }, [h("label", {}, ["读数"]), act("修为 / 历练", () => need() && send("gm livepoint " + who())), act("真气 / 经脉", () => need() && send("gm jingmai " + who() + " info"))]),
          title("zap", "内功点数"),
          // 计算器已提为独立功能（pages/ngpoint.js，不属于 GM 控制台）：这里只留入口，
          // 带着当前目标过去、落页即载入其已学内功的层数
          h("div", { class: "frow" }, [h("label", {}, ["计算器"]), act("打开「内功点数」页", () => {
            App.ngPointLoad = who();
            App.go("ngpoint");
          }, "btn-primary"), hint("按门派 / 势力列出全部内功，设各门层数实时算总点数与阴 / 阳 / 太极三才等级；可载入目标角色已学内功再试算。")]),
          title("gauge", "演武收益倍率", h("span", { class: "hint", style: "margin-left:8px" }, ["全服热值，不落盘；重启回 env NINEYIN_ACT_RATIO"])),
          h("div", { class: "frow" }, [h("label", {}, ["倍率"]), ratio, act("设置", () => need() && ratio.value && send("gm actratio " + who() + " " + ratio.value), "btn-primary"), act("读取", () => need() && send("gm actratio " + who())), act("回缺省", () => need() && send("gm actratio " + who() + " reset"))]),
          title("shield", "名俊 / 精修", h("span", { class: "hint", style: "margin-left:8px" }, ["落档并推 vip_info_rec 改格，客户端即时生效；名俊在期历练转化无损"])),
          h("div", { class: "frow" }, [h("label", {}, ["会员"]), vipType, vipDays, act("开通 / 续期", () => need() && vipDays.value && send("gm vip " + who() + " " + vipType.value + " " + vipDays.value), "btn-primary"), act("关闭", () => need() && send("gm vip " + who() + " " + vipType.value + " off")), act("读数", () => need() && send("gm vip " + who()))]),
        );
      }

      function subDummy(box) {
        const hp = field("血量", "100000", "w-xs");
        const count = field("数量", "1", "w-xs");
        box.append(
          title("target", "训练木桩", h("span", { class: "hint", style: "margin-left:8px" }, ["新手村官方练习木桩 funnpcborn003043：不还手、不移动、脱战不回血"])),
          h("div", { class: "frow" }, [h("label", {}, ["生成"]), hp, count, act("生成木桩", () => need() && send("gm dummy " + who() + " " + (hp.value || "100000") + " " + (count.value || "1")), "btn-primary"), act("100 万血木桩", () => need() && send("gm dummy " + who() + " 1000000")), act("清除全部", () => need() && send("gm dummy " + who() + " clear"), "btn-danger")]),
          h("div", { class: "hint" }, ["单只 = 面朝方向前 1.8 米，多只环绕 3 米；每人场上上限 20 只，切场景 / 下线自动清除；只对生成者可见。"]),
        );
      }

      function subScene(box) {
        // 当前坐标读数：一行排开（紧凑），读到坐标才展开
        const posV = {};
        const items = ["x", "y", "z", "orient"].map((k) => h("span", { class: "pos-item" }, [h("span", { class: "pos-k" }, [k === "orient" ? "朝向" : k]), (posV[k] = h("span", { class: "pos-v" }, ["-"]))]));
        // 没数据时数值项收起、只在行内用灰字给原因（不摆一排「-」）
        const posItems = h("span", { class: "pos-items", style: "display:none" }, items);
        const posScene = h("span", { class: "pos-v", style: "margin-right:8px" });
        const posNote = h("span", { class: "hint" });
        let posSeq = 0; // 最新一次请求序：换目标后迟到的旧应答丢弃
        async function refreshPos() {
          const name = who();
          if (!name) {
            posSeq++;
            posItems.style.display = "none";
            posScene.textContent = "";
            posNote.textContent = "world 不可达或未选择目标";
            return;
          }
          const seq = ++posSeq;
          let lines;
          try {
            lines = await S.gmRaw("gm state " + name);
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (seq !== posSeq) return; // 已换目标：旧应答丢弃
          const pos = S.parsePos(lines);
          const ok = !!(pos && pos.scene);
          const sceneCN = ok ? S.sceneName(pos.scene) : "";
          posScene.textContent = ok ? (sceneCN || pos.scene) + (sceneCN ? "（" + pos.scene + "）" : "") : "";
          posItems.style.display = ok ? "" : "none";
          if (ok) {
            posItems.style.display = "";
            for (const k of ["x", "y", "z"]) posV[k].textContent = pos[k];
            posV.orient.textContent = pos.orient + " ≈ " + pos.degrees + "°";
          }
          posNote.textContent = ok ? "" : pos ? "未进场" : (lines[0] || "（无应答）");
        }
        posRefresh = refreshPos; // 全局 tick / 换目标时静默重读（不进应答历史）
        const posLine = h("div", { class: "toolbar", style: "min-height:24px" }, [h("span", { class: "pos-k" }, ["当前坐标"]), posScene, posItems, posNote, act("刷新", refreshPos)]);

        const tx = field("x", "", "w-xs"), ty = field("y", "", "w-xs"), tz = field("z", "", "w-xs"), to = field("朝向（默认 1）", "", "w-xs");
        // 跨场景切换：场景下拉（/api/gm/scenes，按类分组）+ 可选驿站（选中即以其
        // 坐标覆盖落点）。接口取不到时回退静态预设（无驿站）。
        const sceneSel = h("select", { class: "sel", style: "width:260px" }, [h("option", { value: "" }, ["加载场景表…"])]);
        const wpSel = h("select", { class: "sel", style: "width:180px" }, [h("option", { value: "" }, ["默认落点"])]);
        const sx = field("覆盖 x", "", "w-xs"), sy = field("覆盖 y", "", "w-xs"), sz = field("覆盖 z", "", "w-xs"), so = field("朝向", "", "w-xs");
        const sceneNote = h("span", { class: "hint" });
        const sceneByKey = () => new Map((S.scenes || []).map((sc) => [sc.key, sc]));
        const fillWp = (keep) => {
          const sc = sceneByKey().get(sceneSel.value);
          const wps = (sc && sc.waypoints) || [];
          wpSel.replaceChildren(h("option", { value: "" }, ["默认落点"]), ...wps.map((w) => h("option", { value: w.name }, [w.title || w.name])));
          if (!keep) {
            wpSel.value = "";
            sx.value = sy.value = sz.value = so.value = "";
          }
        };
        const applyWp = () => {
          const wps = ((sceneByKey().get(sceneSel.value) || {}).waypoints) || [];
          const wp = wps.find((w) => w.name === wpSel.value);
          sx.value = wp ? String(wp.x) : "";
          sy.value = wp ? String(wp.y) : "";
          sz.value = wp ? String(wp.z) : "";
          so.value = wp ? String(wp.orient) : "";
        };
        sceneSel.addEventListener("change", () => fillWp(false));
        wpSel.addEventListener("change", applyWp);
        function fillScenes() {
          const prev = sceneSel.value;
          sceneSel.replaceChildren(...S.sceneGroups.map((g) => h("optgroup", { label: g.label }, g.options.map((o) => h("option", { value: o.value }, [o.label])))));
          const first = sceneSel.options[0];
          sceneSel.value = S.sceneGroups.some((g) => g.options.some((o) => o.value === prev)) ? prev : first ? first.value : "";
          fillWp(false);
          sceneNote.textContent = S.sceneSource === "fallback" ? "场景表接口取不到，已回退静态预设：" + S.scenesError : "";
        }
        if (S.sceneGroups.length && S.sceneSource) fillScenes();
        S.loadScenes().then(fillScenes);

        box.append(
          title("crosshair", "当前坐标"),
          posLine,
          title("map", "场景内瞬移", h("span", { class: "hint", style: "margin-left:8px" }, ["0x1F LocationFrame"])),
          h("div", { class: "frow" }, [h("label", {}, ["坐标"]), tx, ty, tz, to, act("瞬移", async () => {
            if (!need() || !num(tx.value) || !num(ty.value) || !num(tz.value)) return UI.toast("x / y / z 须是数值", "warn");
            await send(["gm tp", who(), tx.value, ty.value, tz.value, num(to.value) ? to.value : "1"].join(" "));
            refreshPos();
          }, "btn-primary")]),
          title("mountain", "跨场景切换", h("span", { class: "hint", style: "margin-left:8px" }, ["0x0C 退出 → 750ms → 0x0B/0x0D 进新场景"])),
          h("div", { class: "frow" }, [h("label", {}, ["场景"]), sceneSel, wpSel, sceneNote]),
          h("div", { class: "frow" }, [h("label", {}, ["落点"]), sx, sy, sz, so, act("切换场景", async () => {
            if (!need() || !sceneSel.value) return;
            const parts = ["gm scene", who(), sceneSel.value];
            if (num(sx.value) && num(sy.value) && num(sz.value)) {
              parts.push(sx.value, sy.value, sz.value);
              if (num(so.value)) parts.push(so.value);
            }
            await send(parts.join(" "));
            refreshPos();
          }, "btn-danger"), hint("落点默认该场景出生点或默认驿站；选驿点即按点传送。")]),
        );
        refreshPos();
      }

      function subDebug(box) {
        const msgId = field("mXXX（≥256）", "", "w-xs"), msgArgs = field("int 参数（空格分隔，可空）", "", "w-lg");
        const rage = field("怒气", "100", "w-xs"), regen = field("回复/秒", "0", "w-xs");
        const speed = field("移动速度", "3.9", "w-xs"), gravity = field("下落重力", "9.8", "w-xs");
        box.append(
          title("send", "自定义帧探针", h("span", { class: "hint", style: "margin-left:8px" }, ["数值寻址 mXXX，用于帧对拍"])),
          h("div", { class: "frow" }, [h("label", {}, ["消息"]), msgId, msgArgs, act("发送", () => need() && msgId.value && send(("gm msg " + who() + " " + msgId.value + " " + msgArgs.value).trim()), "btn-primary"), act("重放 ReadyFrames", () => need() && send("gm flush " + who()), "btn-warn")]),
          title("zap", "怒气", h("span", { class: "hint", style: "margin-left:8px" }, ["SP，每次登录从 0 起；上限 = 50 + 运行内功档位"])),
          h("div", { class: "frow" }, [h("label", {}, ["设置"]), rage, regen, act("设置怒气", () => need() && rage.value && send(["gm rage", who(), rage.value, regen.value].join(" ").trim()), "btn-primary"), act("回满", () => need() && send(["gm rage", who(), "max"].concat(regen.value ? [regen.value] : []).join(" "))), act("读取", () => need() && send("gm rage " + who()))]),
          title("move", "移动参数", h("span", { class: "hint", style: "margin-left:8px" }, ["纯客户端物理，0x10 热发；重登回默认 3.9 / 9.8"])),
          h("div", { class: "frow" }, [h("label", {}, ["参数"]), speed, act("应用速度", () => need() && speed.value && send("gm move " + who() + " speed " + speed.value), "btn-primary"), gravity, act("应用重力", () => need() && gravity.value && send("gm move " + who() + " gravity " + gravity.value), "btn-primary"), act("恢复默认", () => need() && send("gm move " + who() + " reset"))]),
        );
      }

      function subArchive(box) {
        box.append(
          title("save", "存档回写", h("span", { class: "hint", style: "margin-left:8px" }, ["gm set → 内存 + 0x10 热发 → gm save / 下线自动存 → 0x04 merge 落 nx_roles.role_state_json"])),
          h("div", { class: "frow" }, [h("label", {}, ["存档"]), act("立即存档（0x04）", () => need() && send("gm save " + who()), "btn-danger"), act("读状态", refreshState), hint("store 端 merge 保留 world 不可知列（save_para1 / role_index）。")]),
          title("user", "状态快照"),
          stateBox,
        );
        refreshState();
      }

      /* ---- 定制装备（world equiptmpl.go / equiptaolu.go：60501 家族金装模板 + 词条烙印） ---- */
      function subEquip(box) {
        const opt = (pairs) => pairs.map(([v, l]) => h("option", { value: v }, [l + "（" + v + "）"]));
        const weaponSel = h("select", { class: "sel" }, opt(GMC.WEAPONS));
        const crafterSel = h("select", { class: "sel" }, opt(GMC.CRAFTERS));
        const armorSel = h("select", { class: "sel" }, opt(GMC.ARMORS));
        crafterSel.value = "smith"; // 缺省铁匠口径：3 属性＋实 / 虚 / 怒三条招式词条
        // 套路下拉：按武器类型向 world 取清单（gm taolu <type>，静默读数、不进控制台）。
        // 首项「随机」= 命令不带套路位（按武器随机套路，后两条 40% / 20% 沿用第一条的）。
        const taoluRandom = h("option", { value: "" }, ["随机套路（后两条 40% / 20% 同套路）"]);
        const taoluSel = h("select", { class: "sel" }, [taoluRandom]);
        const taoluHint = h("span", { class: "hint" }, [""]);
        let taoluSeq = 0; // 最新一次清单请求序：换武器类型后迟到的旧清单丢弃
        const loadTaolu = async () => {
          const seq = ++taoluSeq;
          const type = weaponSel.value;
          let lines;
          try {
            lines = await S.gmRaw("gm taolu " + type);
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (seq !== taoluSeq) return;
          const list = S.parseTaoluLines(lines);
          taoluSel.replaceChildren(taoluRandom, ...list.map((t) => h("option", { value: t.key }, [
            (t.name && t.name !== t.key ? t.name + "（" + t.key + "）" : t.key) + "　实" + t.shi + " 虚" + t.xu + " 怒" + t.nu,
          ])));
          taoluSel.value = "";
          taoluHint.textContent = list.length ? "" : "没取到 " + type + " 的套路清单（" + ((lines && lines[0]) || "无应答") + "）";
        };
        weaponSel.addEventListener("change", loadTaolu);
        const last = h("div", { class: "hint" }, ["生成的装备进目标的装备背包并立即落档。"]);
        const gen = async (line) => {
          if (!need()) return;
          const lines = await send(line);
          last.textContent = lines[0] || "";
        };
        box.append(
          title("package", "定制装备", hint("铁匠口径带三条招式词条（实 / 虚 / 怒各一，按所选套路出；随机套路时后两条 40% / 20% 同套路）、厨师 6 属性（选了套路才带招式词条）、防具八部位固定红词条、护腕走徒手 / 暗器招式口径")),
          h("div", { class: "frow" }, [h("label", {}, ["武器"]), weaponSel, crafterSel, taoluSel, act("生成武器", () => {
            const taolu = taoluSel.value;
            gen("gm equiptmpl " + who() + " weapon " + weaponSel.value + " " + crafterSel.value + (taolu ? " " + taolu : ""));
          }, "btn-primary")]),
          h("div", { class: "frow" }, [h("label", {}, ["套路"]), taoluHint]),
          h("div", { class: "frow" }, [h("label", {}, ["防具"]), armorSel, act("生成防具", () => gen("gm equiptmpl " + who() + " armor " + armorSel.value), "btn-primary")]),
          h("div", { class: "frow" }, [h("label", {}, ["护腕"]), act("生成护腕", () => gen("gm equiptmpl " + who() + " wrist"), "btn-primary")]),
          last,
        );
        loadTaolu();
      }

      /* ---- 火浣台（world treasure.go / treasureentry.go）：宝物发放 + 免格位开窗 ---- */
      function subTreasure(box) {
        const opt = (pairs) => pairs.map(([v, l]) => h("option", { value: v }, [l + "（" + v + "）"]));
        const itemSel = h("select", { class: "sel" }, opt([
          ["gn_Procon_001", "火浣台"], ["hecheng_treasure_10003", "宝物兑换凭证"],
          ["treasure_hht_1", "未辨识青铜墨玉璜"], ["treasure_hht_2", "未辨识白银墨玉璜"], ["treasure_hht_3", "未辨识黄金墨玉璜"], ["treasure_hht_4", "未辨识翡翠墨玉璜"],
          ["treasure_31111", "翡翠墨玉璜（成品）"],
        ]));
        const countIn = h("input", { class: "inp", type: "number", min: "1", max: "999", value: "10", style: { width: "76px" }, "aria-label": "件数" });
        const last = h("div", { class: "hint" }, ["发放进目标背包并落档；未辨识的是箱，右键开出成品并掷词条。"]);
        const give = async () => {
          if (!need() || !num(countIn.value) || Number(countIn.value) < 1) return;
          const lines = await send("gm treasure " + who() + " give " + itemSel.value + " " + Number(countIn.value));
          last.textContent = lines[0] || "";
        };
        box.append(
          title("layers", "宝物发放", hint("gm treasure give；成品入包即掷词条（7 条属性 + 3~5 招式）")),
          h("div", { class: "frow" }, [h("label", {}, ["发放"]), itemSel, countIn, act("发放", give, "btn-primary")]),
          last,
          title("package", "免格位开窗", h("span", { class: "hint", style: "margin-left:8px" }, ["gm treasure window：客户端不用先点开背包里的宝物"])),
          h("div", { class: "frow" }, [h("label", {}, ["开窗"]),
            act("精炼", () => need() && send("gm treasure " + who() + " window 1")),
            act("属性值重制", () => need() && send("gm treasure " + who() + " window 2")),
            act("洗炼", () => need() && send("gm treasure " + who() + " window 3")),
            act("兑换（浣金鼎）", () => need() && send("gm treasure " + who() + " window 4"))]),
          hint("NPC 入口：运营管理专员（DialogID 4484）的对话菜单——三个开窗行 + 官服五条兑换行。"),
        );
      }

      /* ---- 大轻功（world gmqinggong.go / yufeng.go）：学会 / 激活 / 读数 + 御风两段流 ---- */
      function subQingGong(box) {
        const qgID = field("实例 configID（QG_JH_gj_001…）", "", "w-lg");
        const qgIDOk = () => {
          if (!need()) return false;
          const id = qgID.value.trim();
          if (!id) { UI.toast("先填实例 configID", "warn"); return false; }
          return id;
        };
        box.append(
          title("zap", "大轻功", hint("gm qinggong：学会即追加 View46 行（被动再进 ActiveQGSkillRec，首个高阶补 QingGongRec 六行）；激活走 217 子令 1 同路（大轻功本体才占激活位）")),
          h("div", { class: "frow" }, [
            act("学会全部", () => need() && send("gm qinggong " + who() + " learn all"), "btn-primary"),
            act("读数", () => need() && send("gm qinggong " + who() + " info")),
            act("重推视图", () => need() && send("gm view " + who() + " 46")),
          ]),
          h("div", { class: "frow" }, [h("label", {}, ["实例"]), qgID,
            act("学会", () => { const id = qgIDOk(); if (id) send("gm qinggong " + who() + " learn " + id); }),
            act("激活", () => { const id = qgIDOk(); if (id) send("gm qinggong " + who() + " active " + id); })]),
          title("gauge", "御风（两段流）", hint("gm yufeng：on 走道具同款（读条 2s → 蓄力开始，完成仍要客户端 249）；off 清御风给 3s 急降宽限")),
          h("div", { class: "frow" }, [
            act("起跑两段流", () => need() && send("gm yufeng " + who() + " on"), "btn-primary"),
            act("清御风", () => need() && send("gm yufeng " + who() + " off")),
          ]),
          hint("读数行：已学 / 层 / 激活 / 高阶轻功值（GJ 池 150＋20×gjskill 层）/ 普通池 / 链状态（curType / stage / rush）。"),
        );
      }

      /* ---- 坐骑（world gmmount.go）：拥有行 / 勾选 / 上下马 / 删行 ---- */
      function subMount(box) {
        const artNo = h("input", { class: "inp", type: "number", min: "1", placeholder: "坐骑号", style: { width: "96px" }, "aria-label": "坐骑号" });
        const artOk = () => {
          if (!need()) return false;
          if (!num(artNo.value) || Number(artNo.value) < 1) {
            UI.toast("先填坐骑号", "warn"); return false;
          }
          return Number(artNo.value);
        };
        const days = h("input", { class: "inp", type: "number", placeholder: "天数（缺省永久）", style: { width: "130px" }, "aria-label": "天数" });
        box.append(
          title("flag", "坐骑（NewRide）", hint("gm mount：give 直接落拥有行（绕过道具）；ride 走坐骑键（266[4]）同一条链——闸门（已学骑术 / 勾选且有时效 / 冷却）都在；上马动作约 1.75s 后帧组")),
          h("div", { class: "frow" }, [
            act("读数", () => need() && send("gm mount " + who() + " list")),
            act("上马", () => need() && send("gm mount " + who() + " ride"), "btn-primary"),
            act("下马", () => need() && send("gm mount " + who() + " dismount")),
          ]),
          h("div", { class: "frow" }, [h("label", {}, ["坐骑"]), artNo, days,
            act("给予", () => { const art = artOk(); if (art) send("gm mount " + who() + " give " + art + (num(days.value) ? " " + Number(days.value) : "")); }),
            act("勾选", () => { const art = artOk(); if (art) send("gm mount " + who() + " select " + art); }),
            act("取消勾选", () => { const art = artOk(); if (art) send("gm mount " + who() + " unselect " + art); }),
            act("删行", () => { const art = artOk(); if (art) send("gm mount " + who() + " forget " + art); })]),
          hint("读数行：坐骑目录节数 / 拥有行（天数·激活日·勾选）/ 骑乘态。9513＝绝地（新手任务 1648 的 7 天坐骑）。"),
        );
      }

      /* ---- 风物志 / 身份装（world card.go / fashion.go）：卡牌收集穿戴 + 时装激活穿脱 ---- */
      function subCard(box) {
        const cardNo = h("input", { class: "inp", type: "number", min: "1", placeholder: "卡号", style: { width: "96px" }, "aria-label": "卡号" });
        const suit = field("服装 configID（equipment.ini 节名，如 shaolin01）", "", "w-lg");
        const slotSel = h("select", { class: "sel" }, [["", "全部服装槽"], ["Suit", "16 门派套装"], ["FashionCoat", "17 时装外套"], ["FashionHat", "18 时装帽"], ["FashionShoes", "19 时装鞋"], ["NewSuit", "40 新体型套装"], ["NewFashionCoat", "41"], ["NewFashionHat", "42"], ["NewFashionShoes", "43"]].map(([v, l]) => h("option", { value: v }, [l])));
        const cardNoOk = () => {
          if (!need()) return false;
          if (!num(cardNo.value) || Number(cardNo.value) < 1) {
            UI.toast("先填卡号", "warn");
            return false;
          }
          return true;
        };
        box.append(
          title("sword", "风物志卡牌", hint("gm card：持有卡牌道具即解锁；一键全收集后可在风物志面板里穿戴；头发和服饰分开的风物志，头发是图纸另给的（穿卡不自动带头）——发卡牌道具（开箱、邮件等拿到卡牌道具的途径同理）会跟着发这个号性别的头发图纸：开礼盒拿到的按礼盒说明的张数，GM 发卡、邮件附件这类发整单")),
          h("div", { class: "frow" }, [h("label", {}, ["卡牌"]),
            act("一键全收集", () => need() && send("gm card " + who() + " grantall"), "btn-primary"),
            act("看收集 / 穿戴", () => need() && send("gm card " + who() + " list")),
            act("重推卡牌表", () => need() && send("gm card " + who() + " push"))]),
          h("div", { class: "frow" }, [h("label", {}, ["卡号"]), cardNo,
            act("发卡牌道具", () => cardNoOk() && send("gm card " + who() + " give " + Number(cardNo.value))),
            act("只发头发图纸", () => cardNoOk() && send("gm card " + who() + " hair " + Number(cardNo.value))),
            act("穿戴此卡", () => cardNoOk() && send("gm card " + who() + " equip " + Number(cardNo.value))),
            act("脱此卡", () => cardNoOk() && send("gm card " + who() + " unequip " + Number(cardNo.value))),
            act("全脱", () => need() && send("gm card " + who() + " unequip"))]),
          title("package", "身份装 / 时装", hint("gm fashion：栏位 16–19（旧体型）/ 40–43（新体型）；穿戴时背包有件穿上、没有就造件")),
          h("div", { class: "frow" }, [h("label", {}, ["时装"]),
            act("一键全激活", () => need() && send("gm fashion " + who() + " grantall"), "btn-primary"),
            act("看栏位 / 激活", () => need() && send("gm fashion " + who() + " list")),
            act("重推时装表", () => need() && send("gm fashion " + who() + " push"))]),
          h("div", { class: "frow" }, [h("label", {}, ["穿 / 脱"]), suit,
            act("穿戴此装", () => {
              if (!need()) return;
              if (!suit.value.trim()) return UI.toast("先填服装 configID", "warn");
              return send("gm fashion " + who() + " wear " + suit.value.trim());
            }, "btn-primary"),
            slotSel,
            act("卸下", () => need() && send("gm fashion " + who() + " unequip" + (slotSel.value ? " " + slotSel.value : "")))]),
        );
      }

      /* ---- 经脉（world jingmai.go）：读数 + 重置经脉数据 ---- */
      function subJingmai(box) {
        const grid = h("div", { class: "state-grid" });
        function renderInfo(info, lines) {
          if (!info) return grid.replaceChildren(h("div", { class: "hint" }, [(lines && lines[0]) || "（没有经脉读数——目标未进场，或 world 数据根没有经脉目录）"]));
          const cells = [
            ["修炼中", info.cur || "（未设）"],
            ["已激活 / 条数上限", info.active.length + " / " + info.actLimit + (info.active.length ? "：" + info.active.join(", ") : "")],
            ["总层数", String(info.totalLevel)], ["今日真气", info.zhenqiToday + " / " + info.zhenqiCap],
            ["额外 / 储备", info.extra + " / " + info.bank], ["穴位", String(info.xuewei)], ["珍宝", String(info.tonics)],
            ["武技点", info.wuji + " / " + info.wujiMax], ["加成位", info.bonus.length ? info.bonus.join(", ") : "-"],
          ];
          grid.replaceChildren(...cells.map(([k, v]) => h("div", { class: "state-cell", style: k === "已激活 / 条数上限" || k === "加成位" ? "grid-column:1/-1" : "" }, [h("div", { class: "k" }, [k]), h("div", { class: "v" }, [v])])));
        }
        let infoSeq = 0; // 最新一次读数请求序：换目标后迟到的旧读数丢弃
        async function readInfo() {
          if (!who()) return;
          const seq = ++infoSeq;
          let lines;
          try {
            lines = await S.gmRaw("gm jingmai " + who() + " info");
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (seq !== infoSeq) return;
          renderInfo(S.parseJingmaiInfo(lines), lines);
        }
        box.append(
          title("activity", "经脉状态", h("span", { class: "grow" }), act("读状态", readInfo), act("经脉列表", () => need() && send("gm jingmai " + who() + " list"))),
          grid,
          title("rotate", "重置经脉数据", h("span", { class: "hint", style: "margin-left:8px" }, ["gm jingmai reset"])),
          h("div", { class: "frow" }, [h("label", {}, ["重置"]), act("重置经脉数据", () => {
            if (!need()) return;
            UI.confirm({
              title: "重置 " + who() + " 的经脉数据",
              message: "经脉行集回到建号态（再战江湖十六脉 1 周天）：层数、穴位、激活、珍宝记录、武技点全部清零，客户端视图同步并立即落档。不可撤销。",
              tone: "danger",
              okText: "重置",
            }).then((ok) => (ok ? send("gm jingmai " + who() + " reset") : null))
              .then((lines) => {
                if (!lines) return; // 取消：不发也不重读
                UI.toast(lines[0] || "已重置", "warn", "重置经脉");
                return readInfo();
              });
          }, "btn-danger"), hint("行集回到建号态：层数 / 穴位 / 激活 / 珍宝记录 / 武技点清零，客户端视图同步、立即落档。不可撤销。")]),
        );
        readInfo();
      }

      /* ---- AI 玩家（world botconfig.go / bot.go）：按目标档案克隆机器人 + 设置 ----
       * 设置项都是 gm bot <who> spawn 的选项：taolu= 套路键、skills= 招式 configID 串、
       * level= / neigong= / nglevel= / hp= / dmg=、style= 分类（主进攻格挡少 / 主防御格挡多）。
       * 性别不在设置里——克隆人性别与目标一致（world 对 sex= 一律拒绝）。套路清单与内功
       * 目录静默取（gm bot taolus / gm ngbooks，不进应答输出），生成 / 清除 / 切模式才进。 */
      function subBot(box) {
        const modeSel = h("select", { class: "sel", "aria-label": "模式" }, [["follow", "跟随"], ["assist", "陪打"]].map(([v, l]) => h("option", { value: v }, [l])));
        // 分类（world bot.go）：不格挡（不带 style=）/ 主进攻——血量吃紧才架 / 主防御——对手一起手就架。
        const styleSel = h("select", { class: "sel", "aria-label": "分类" }, [["", "不格挡"], ["attack", "主进攻（格挡少）"], ["defense", "主防御（格挡多）"]].map(([v, l]) => h("option", { value: v }, [l])));
        const count = field("数量 1–5", "1", "w-xs");
        const nameIn = field("名字（可空；空格转下划线）", "", "w-lg");
        const level = numInp("招式层数（空＝满层）", 150);
        const ngLevel = numInp("内功层数（空＝满层）", 150);
        const hp = numInp("血上限白板（空＝不改）", 152);
        const dmg = numInp("每击伤害（空＝按公式）", 156);
        const skillsTa = h("textarea", { class: "inp mono", rows: "2", placeholder: "留空＝出套路里全部可出的招；填了只出列出的（招式名或 configID，逗号分隔）", style: "width:100%;resize:vertical", "aria-label": "招式" });
        let taolus = []; // 套路清单（下拉装载时从 S 接过来：名字 ↔ 键 / configID）
        const taoluCombo = UI.combo({
          value: "",
          placeholder: "选套路预设…（输入过滤）",
          title: "打开才加载清单；输入即过滤",
          unit: "个套路", kind: "套路", loading: "加载套路清单…", empty: "（没有套路预设——数据根缺 ini/Skill）",
          onToggle: popOut,
          onLoad: async (force) => {
            taolus = await S.loadBotTaolus(force);
            if (!taolus.length && S.botTaolusError) throw new Error(S.botTaolusError);
            return [
              { value: "", label: "不配（克隆档案原样的武学）", search: "不配 原样", aux: true },
              { value: "random", label: "随机套路（每只各摇一套）", search: "random 随机", aux: true },
            ].concat(taolus.map((t) => ({
              value: t.key,
              label: taoluOptLabel(t),
              sub: "可出 " + t.usable.length + " / " + (t.usable.length + t.rest.length) + " 招",
              search: t.key + " " + t.name,
            })));
          },
          onChange: (key) => {
            // 选一套：可出的招按名字填进招式框（可增删；留空＝出套路里全部可出的）
            const t = taolus.find((x) => x.key === key);
            if (t) skillsTa.value = t.usable.map((sk) => sk.name || sk.id).join(", ");
          },
        });
        const ngCombo = UI.combo({
          value: "",
          placeholder: "选内功…（输入过滤）",
          title: "打开才加载目录；输入即过滤",
          unit: "门内功", kind: "内功", loading: "加载内功目录…", empty: "（没有内功目录——数据根缺 share/skill/neigong）",
          onToggle: popOut,
          onLoad: async (force) => {
            const cat = await S.loadNgBooks(force);
            if (!cat) throw new Error(S.ngBooksError || "（无应答）");
            return [{ value: "", label: "不配（克隆档案原样的内功）", search: "不配 原样", aux: true }].concat(cat.books.map((b) => ({
              value: b.id,
              label: (b.name || b.id) + "（" + b.id + "）",
              sub: (b.schoolName ? b.schoolName + " " : "") + "满层 " + b.max,
              search: b.id + " " + b.name + " " + (b.schoolName || ""),
            })));
          },
        });
        // 招式框 → skills= 的串：招式名按清单换成 configID（先在所选套路里找，再查全
        // 表；重名 / 认不得的原样交给 world 判——它会回「重名 / 无法识别」）。带空白
        // 的片换不成 configID 就发不出去（world 按空白切字段），拦下来提示。
        const skillsArg = () => {
          const idOf = (name, list) => {
            const hits = [];
            for (const t of list) for (const sk of t.usable.concat(t.rest)) if (sk.name === name && !hits.includes(sk.id)) hits.push(sk.id);
            return hits.length === 1 ? hits[0] : "";
          };
          const picked = taolus.filter((x) => x.key === taoluCombo.value);
          const ids = [];
          for (const tok of skillsTa.value.split(/[,，;；|/\n]+/).map((s) => s.trim()).filter(Boolean)) {
            const id = /^[\w.-]+$/.test(tok) ? tok : idOf(tok, picked) || idOf(tok, taolus) || tok;
            if (/\s/.test(id)) {
              UI.toast("「" + tok + "」换不出 configID：招式名里不能带空白，改填 configID", "warn");
              return undefined;
            }
            if (!ids.includes(id)) ids.push(id);
          }
          return ids.join(",");
        };
        const spawn = async () => {
          if (!need()) return;
          const skills = skillsArg();
          if (skills === undefined) return;
          const parts = ["gm bot", who(), "spawn", "mode=" + modeSel.value];
          if (styleSel.value) parts.push("style=" + styleSel.value);
          if (count.value.trim()) parts.push("n=" + count.value.trim());
          if (nameIn.value.trim()) parts.push("name=" + nameIn.value.trim().replace(/\s+/g, "_")); // world 把下划线转回空格
          if (taoluCombo.value) parts.push("taolu=" + taoluCombo.value);
          if (skills) parts.push("skills=" + skills);
          if (ngCombo.value) parts.push("neigong=" + ngCombo.value);
          for (const [inp, key] of [[level, "level"], [ngLevel, "nglevel"], [hp, "hp"], [dmg, "dmg"]]) {
            const v = inp.value.trim();
            if (!v) continue;
            if (!/^\d+$/.test(v)) return UI.toast(key + "= 要填非负整数", "warn");
            parts.push(key + "=" + v);
          }
          await send(parts.join(" "));
          return readBots();
        };

        /* 状态表：gm bot <who> list 静默重读（换目标 / 生成后 / 每两拍），不进应答输出 */
        const MODE_CN = { follow: "跟随", assist: "陪打" };
        const STATE_CN = { stand: "站立", walk: "行走", cast: "出招", sit: "打坐", guard: "架招" };
        const STYLE_CN = { attack: "主进攻", defense: "主防御" };
        const t = UI.table([{ title: "名字" }, { title: "模式" }, { title: "状态" }, { title: "血量" }, { title: "坐标" }, { title: "可出招" }, { title: "套路" }, { title: "内功" }, { title: "分类" }]);
        const note = h("span", { class: "hint" });
        let bots = [], pickedName = "", botSeq = 0; // botSeq：迟到的旧清单不作数
        const taoluLabel = (key) => {
          const x = taolus.find((y) => y.key === key);
          return x && x.name !== x.key ? x.name + "（" + x.key + "）" : key;
        };
        function renderBots() {
          t.setRows(bots.length ? bots.map((b) => h("tr", {
            class: "clickable" + (b.name === pickedName ? " picked" : ""),
            onClick: () => { pickedName = b.name; renderBots(); },
          }, [
            h("td", {}, [b.name]),
            h("td", {}, [MODE_CN[b.mode] || b.mode]),
            h("td", {}, [STATE_CN[b.state] || b.state]),
            h("td", { class: "num" }, [b.hp + " / " + b.maxHP]),
            h("td", { class: "mono" }, [b.pos]),
            h("td", { class: "num" }, [String(b.skills)]),
            h("td", { class: "mono" }, [b.taolu ? taoluLabel(b.taolu) : "-"]),
            h("td", { title: b.ngID }, [b.ngID ? (b.ngName ? b.ngName + " " : "") + b.ngLevel : "-"]),
            h("td", {}, [b.style ? STYLE_CN[b.style] || b.style : "不格挡"]),
          ])) : [UI.emptyRow(9, "（场上没有 AI 玩家）", "users")]);
        }
        async function readBots() {
          const seq = ++botSeq;
          const name = who();
          if (!name) {
            bots = [];
            pickedName = "";
            renderBots();
            note.textContent = "未选择目标";
            return;
          }
          let lines;
          try {
            lines = await S.gmRaw("gm bot " + name + " list");
          } catch (err) {
            lines = [String((err && err.message) || err)];
          }
          if (seq !== botSeq || name !== who()) return; // 已换目标 / 又读过：旧的不作数
          bots = S.parseBotList(lines);
          if (!bots.some((b) => b.name === pickedName)) pickedName = ""; // 选中的那只已下场
          renderBots();
          note.textContent = !bots.length && lines[0] && !/no bots/.test(lines[0]) ? lines[0] : "";
        }
        botRefresh = readBots;
        taoluCombo.el.style.width = "380px"; // 名字（键）＋可出招数要摆得下
        ngCombo.el.style.width = "380px";
        const after = (lines) => (lines ? readBots() : undefined); // 取消 / 没发时不重读
        box.append(
          title("users", "生成 AI 玩家", hint("按目标的档案克隆出机器人（同场景所有人可见；不占名额、不存档）；设置只落在克隆出来的那一份档上，目标的档不动")),
          h("div", { class: "frow" }, [h("label", {}, ["模式"]), modeSel, styleSel, count, nameIn, act("生成", spawn, "btn-primary"), act("清除全部", () => need() && send("gm bot " + who() + " clear").then(after), "btn-danger")]),
          h("div", { class: "frow" }, [h("label", {}, ["套路"]), taoluCombo.el, hint("整套学会，只出其中可出的招；「随机」＝每只各摇一套")]),
          h("div", { class: "frow" }, [h("label", {}, ["招式"]), h("div", { style: "flex:1;min-width:280px" }, [skillsTa])]),
          h("div", { class: "frow" }, [h("label", {}, ["内功"]), ngCombo.el, ngLevel, level, hint("学会并设为运行内功")]),
          h("div", { class: "frow" }, [h("label", {}, ["数值"]), hp, dmg, hint("血上限白板同 gm set hp（登场满血）；每击伤害固定、不按公式")]),
          title("users", "场上 AI 玩家", h("span", { class: "grow" }), act("刷新", readBots),
            act("切跟随", () => need() && send("gm bot " + who() + " follow").then(after)),
            act("切陪打", () => need() && send("gm bot " + who() + " assist").then(after)),
            act("解散选中", () => {
              if (!need()) return;
              if (!pickedName) return UI.toast("先在表格里点一只", "warn");
              return send("gm bot " + who() + " dismiss " + pickedName).then(after);
            }, "btn-warn")),
          t.el,
          note,
        );
        renderBots();
        readBots();
      }

      ({ role: subRole, item: subItem, bag: subBag, equip: subEquip, treasure: subTreasure, card: subCard, qinggong: subQingGong, mount: subMount, jingmai: subJingmai, mail: subMail, skill: subSkill, dummy: subDummy, bot: subBot, scene: subScene, debug: subDebug, archive: subArchive }[sub])(cBd);
      renderOut();
      // 有读数的子页在上面已按当前目标做过首读（目标来自 App.gmTarget 或上次选择）；
      // 这里记下，之后换目标才再读
      loadedWho = targetName;

      // 坐标每两拍（5s）静默重读一次——每次 gm state 都会在 world 日志留一行 echo client
      return {
        refresh: () => {
          errLbl.textContent = S.playersError || ""; // 名单加载失败的原因（下拉里也有，这里关着下拉也看得见）
          errLbl.title = S.playersError;
          if (posRefresh && who() && S.tick % 2 === 0) posRefresh();
          if (botRefresh && who() && S.tick % 2 === 0) botRefresh();
          if (bagRefresh && who() && S.tick % 2 === 0) bagRefresh();
        },
        setTarget(name) { // 外部指定目标（测试 / 页面跳转带目标）
          target.set(name, name);
          targetName = name;
          onTargetChanged();
        },
      };
    },
  };
})();
