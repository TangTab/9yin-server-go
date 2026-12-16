// data.js —— 面板状态仓库 + /api 接线层。没有任何模拟数据：页面展示的每个值
// 都来自面板接口（/api/*），取不到的格子显示「-」或收起。
//
// 纯函数（parseCounts / parsePos / parseState / parseLogLine / groupScenes …）
// 挂在 S 上，供页面与 Node 单测（jstest/*.mjs）直接调用；方言对照服务端：
//   world echo players / plist = internal/fssoloworld/echo.go
//   gm state 应答行            = internal/fssoloworld/gmstate.go（面板位读数「总量(基础+加成)」）
//   gm clone list 应答行       = internal/fssoloworld/clonescene.go（gmCloneCommand list）
//   gm ngbooks 应答行          = internal/fssoloworld/gmngbooks.go（内功点数计算器全目录）
//   gm bot taolus / list 应答行 = internal/fssoloworld/botconfig.go / bot.go（AI 玩家）
//   gm bag 应答行              = internal/fssoloworld/gmbag.go（GM「背包」子页）
//   日志行前缀 / 级别关键字     = internal/gmpanel/api.go（lineLevel）
//   告警类型码                 = internal/fssolomonitor（nx_monitor.type）
(function () {
  "use strict";
  const api = window.API;

  /* ================= 事件总线 ================= */
  const Bus = {
    _m: Object.create(null),
    on(evt, fn) {
      (this._m[evt] || (this._m[evt] = [])).push(fn);
      return fn;
    },
    off(evt, fn) {
      const l = this._m[evt];
      if (!l) return;
      const i = l.indexOf(fn);
      if (i >= 0) l.splice(i, 1);
    },
    emit(evt, data) {
      for (const fn of (this._m[evt] || []).slice()) {
        try {
          fn(data);
        } catch (e) {
          console.error('bus handler "' + evt + '" failed:', e); // 一个订阅者出错不拖垮同拍的其它订阅者与页面刷新
        }
      }
    },
  };

  /* ================= 纯函数 / 词表 ================= */

  // parseCounts world echo players 的计数行：
  // "player: 2, online: 1, offline: 0, active: 1, queuing: 0"；缺项 -1。
  function parseCounts(line) {
    const out = { player: -1, online: -1, offline: -1, active: -1, queuing: -1 };
    for (const seg of String(line || "").split(",")) {
      const m = /^\s*([a-z]+)\s*:\s*(-?\d+)\s*$/.exec(seg);
      if (m && Object.prototype.hasOwnProperty.call(out, m[1])) out[m[1]] = +m[2];
    }
    return out;
  }

  // worldShort world echo status 的 "game server state is Opened" → "Opened"。
  function worldShort(state) {
    const m = /state is (\S+)/.exec(state || "");
    return m ? m[1] : (state || "");
  }

  // ALERT_TYPES nx_monitor.type → 名称（internal/fssolomonitor 各表的 warn 调用；
  // 0 与 4 各覆盖多种原因，取统称）。
  const ALERT_TYPES = {
    0: "资金增长超阀值", 1: "系统创建物品超上限", 2: "同序列号物品重复交易", 4: "附件重复提取 / 堆叠超限",
    5: "系统获取物品次数超阀值", 6: "核心物品获取超阀值", 7: "上线资金检查异常", 8: "下线资金检查异常",
    9: "系统创建重复序列号物品", 10: "交易次数超阀值", 11: "上线背包物品校验", 12: "物品数量非法",
    13: "物品交易获取出错", 14: "同机器登录账号过多", 15: "同机器同时登录过多",
  };

  // alertTypeLabel 告警类型名：type 0 且对象是 "S" = 监控服自身的系统告警。
  function alertTypeLabel(a) {
    if (!a) return "";
    if (a.type === 0 && a.name === "S") return "系统告警";
    return ALERT_TYPES[a.type] || "类型 " + a.type;
  }

  // SCENE_PRESETS /api/gm/scenes 取不到时的静态回退表 + 表外补充键
  //（born_single_01 新手引导）。正式数据是 scenedata 内嵌表，world 侧同一份。
  const SCENE_PRESETS = [
    ["born01", "鸡鸣驿（漠河镇）"], ["born02", "恶人谷"], ["born03", "烟雨庄"], ["born04", "千灯镇"],
    ["born_single_01", "新手引导（born_single_01 教学渔村）"],
    ["city01", "燕京"], ["city02", "苏州"], ["city03", "金陵"], ["city04", "洛阳"], ["city05", "成都"],
    ["school01", "锦衣卫"], ["school02", "丐帮"], ["school03", "君子堂"], ["school04", "极乐谷"], ["school05", "唐门"],
    ["school06", "峨眉"], ["school07", "武当"], ["school08", "少林"], ["school09", "移花宫"],
    ["scene01", "幽云十六州"], ["scene05", "捻罗坝"], ["scene06", "凌霄城"], ["scene08", "塞外大漠"],
  ];

  // groupScenes 场景表 → 下拉分组 [{category, label, options:[{value, label}]}]。
  // 分组与场景序 = 接口序（类序 + 编号）；无中文名回退 key；同组重名追加 key
  // 区分（江湖·凌霄城 scene06 / scene25）；extra = 表外的补充预设，归「其它」组。
  function groupScenes(scenes, extra) {
    const entries = scenes.map((sc) => ({
      value: sc.key, label: sc.name || sc.key, category: sc.category, categoryName: sc.categoryName,
    }));
    for (const [key, label] of extra || []) entries.push({ value: key, label, category: "other", categoryName: "其它" });
    const seen = new Map();
    for (const e of entries) {
      const id = e.category + "/" + e.label;
      seen.set(id, (seen.get(id) || 0) + 1);
    }
    const groups = [];
    const indexOf = new Map();
    for (const e of entries) {
      if (!indexOf.has(e.category)) {
        indexOf.set(e.category, groups.length);
        groups.push({ category: e.category, label: e.categoryName || e.category, options: [] });
      }
      const dup = seen.get(e.category + "/" + e.label) > 1;
      groups[indexOf.get(e.category)].options.push({ value: e.value, label: dup ? e.label + " " + e.value : e.label });
    }
    return groups;
  }

  // parsePos gm state 应答行 → {scene, x, y, z, orient, degrees}（world gmcmd.go 的
  // `scene=<键> pos=x,y,z,orient` 行；orient 弧度，atan2(dx,dz) 口径，degrees =
  // 折到 [0,360) 的角度串）。无坐标行回 null；未进场 = scene 空串。纯函数。
  function parsePos(lines) {
    for (const line of lines || []) {
      const m = /(?:^|\s)scene=(\S*)\s+pos=(-?[\d.]+),(-?[\d.]+),(-?[\d.]+),(-?[\d.]+)(?:\s|$)/.exec(line);
      if (!m) continue;
      const degrees = ((((Number(m[5]) * 180) / Math.PI) % 360) + 360) % 360;
      return { scene: m[1], x: m[2], y: m[3], z: m[4], orient: m[5], degrees: degrees.toFixed(1) };
    }
    return null;
  }

  // parseState gm state 应答行 → {k: v}（行内空格分隔的 key=value 段，前导 > 剥掉）。
  function parseState(lines) {
    const kv = {};
    for (const line of lines || []) {
      for (const seg of line.replace(/^>/, "").split(" ")) {
        const i = seg.indexOf("=");
        if (i > 0) kv[seg.slice(0, i)] = seg.slice(i + 1);
      }
    }
    return kv;
  }

  // parseXAdd gm state 的面板位读数「总量(基础+加成)」（world gmstate.go gmXAdd；加成位
  // 为负写成「基础-n」）→ {total, base, add}。纯数值（旧版 world 发的存档白板）→ 只有
  // total；认不出回 null。纯函数。
  function parseXAdd(text) {
    const m = /^(-?[\d.]+)(?:\((-?[\d.]+)([+-])(-?[\d.]+)\))?$/.exec(String(text == null ? "" : text).trim());
    if (!m) return null;
    const out = { total: Number(m[1]) };
    if (m[2] !== undefined) {
      out.base = Number(m[2]);
      out.add = Number(m[4]) * (m[3] === "-" ? -1 : 1);
    }
    return out;
  }

  // fmtXAdd 快照格的写法：加成位非 0 才带拆分「8(3+5)」，否则只有总量；没有读数「-」。
  function fmtXAdd(text) {
    if (text === undefined || text === null || text === "") return "-";
    const v = parseXAdd(text);
    return v && !v.add ? String(v.total) : String(text);
  }

  // parsePanel gm state 的 panel 段「属性:总量(基础+加成),…」→ [{name, total, base, add}]
  // （world gmStatePanelNames 的序）；认不出的项跳过。纯函数。
  function parsePanel(text) {
    const out = [];
    for (const item of String(text || "").split(",")) {
      const i = item.indexOf(":");
      const v = i > 0 ? parseXAdd(item.slice(i + 1)) : null;
      if (v) out.push(Object.assign({ name: item.slice(0, i) }, v));
    }
    return out;
  }

  // statePanelRows gm state 读数 → 战斗面板行 [{name, total, base, add}]：五维（str /
  // dex / ing / spi / sta 键）在前，其后是 panel 段的位。纯函数。
  function statePanelRows(kv) {
    const out = [];
    for (const pair of [["Str", "str"], ["Ing", "ing"], ["Dex", "dex"], ["Spi", "spi"], ["Sta", "sta"]]) {
      const v = kv && parseXAdd(kv[pair[1]]);
      if (v) out.push(Object.assign({ name: pair[0] }, v));
    }
    return out.concat(kv ? parsePanel(kv.panel) : []);
  }

  // PROP_CN 战斗面板位的中文名（docs/guides/fight-prop-guide.md 协议表）；表外的位显示属性名。
  const PROP_CN = {
    Str: "臂力", Ing: "内息", Dex: "身法", Spi: "罡气", Sta: "体魄",
    MaxHP: "气血上限", MaxMP: "内力上限", MaxParry: "招架耐力上限",
    MeleePower: "近身威力", ShotPower: "远程威力", MagicPower: "内功威力",
    MinMeleeDamage: "最小打击伤害", MaxMeleeDamage: "最大打击伤害", MinShotDamage: "最小内功伤害", MaxShotDamage: "最大内功伤害",
    PhyHit: "外功命中", MagicHit: "内功命中", Dodge: "闪避", PhyVa: "外功暴击值", MagicVa: "内功暴击值",
    PhyDef: "外功防御", MinMagicDef: "内功防御", VaDef: "封劲",
    StiDef: "刚防御", JujDef: "柔防御", NegDef: "阴防御", MasDef: "阳防御",
  };
  // LOGIC_CN 逻辑态（share/logicstate_define.lua；服务端会话态会落的几种，其余显示原值）。
  const LOGIC_CN = { 0: "常态", 1: "战斗", 2: "警戒", 102: "打坐", 108: "修炼" };
  // PK_CN 攻击模式（world entergen/pkmode.go）。
  const PK_CN = { 1: "和平", 2: "江湖", 3: "阵营", 4: "戕屠" };

  // stateCells gm state 读数 → 快照格 [标签, 值, 占整行]（「角色状态」子页与在线角色抽屉
  // 共用）。值是 world 内存里此刻生效的数（gmstate.go）：五维带加成位拆分、血蓝 / 内力 /
  // 招架 / 怒气是「当前 / 上限」；旧版 world 没有的键显示「-」。纯函数。
  function stateCells(kv) {
    const num = (v) => (v === undefined || v === null || v === "" ? "-" : window.UI ? window.UI.fmtNum(v) : String(v));
    const has = (v) => (v === undefined || v === "" ? "-" : v); // 空串（未进场的场景）也按没有读数
    const pair = (a, b) => has(a) + " / " + has(b);
    return [
      ["臂力", fmtXAdd(kv.str)], ["身法", fmtXAdd(kv.dex)], ["内息", fmtXAdd(kv.ing)], ["罡气", fmtXAdd(kv.spi)], ["体魄", fmtXAdd(kv.sta)],
      ["气血", has(kv.hp)], ["内力", has(kv.mp)], ["招架耐力", has(kv.parry)], ["怒气", has(kv.rage)], ["战意", has(kv.fp)],
      ["碎银", num(kv.money)], ["官银", num(kv.official)], ["黄金", num(kv.gold)], ["修为", num(kv.faculty)], ["潜能", num(kv.hold)],
      ["技能 / 内功", pair(kv.skills, kv.neigong)],
      ["当前内功", kv.cur ? kv.cur + (kv.curLevel ? " L" + kv.curLevel : "") : "-"],
      ["buff", has(kv.buffs)],
      ["攻击模式", kv.pk === undefined ? "-" : kv.pk + " " + (PK_CN[kv.pk] || "")],
      ["逻辑态", kv.logic === undefined ? "-" : kv.logic + " " + (LOGIC_CN[kv.logic] || "")],
      ["宝地", has(kv.place)],
      ["场景", has(kv.scene)],
      ["坐标", has(kv.pos), true],
      ["会员", has(kv.vip), true],
    ];
  }

  // 级别判定与服务端 lineLevel 同口径（只看关键字，宁可漏判不可误判）。
  const LOG_PREFIX = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} \S+ /;
  const ERR_RE = /\b(error|fatal|panic|failed|failure)\b|失败|错误|致命/i;
  const WARN_RE = /\b(warn|warning|timeout|retry)\b|警告|超时|重试/i;

  // levelOf 日志正文（已去前缀）的级别：err / warn / info。
  function levelOf(msg) {
    if (ERR_RE.test(msg)) return "err";
    if (WARN_RE.test(msg)) return "warn";
    return "info";
  }

  // parseLogLine 一行日志 → {t, svc, msg, lv}。带 internal/logline 前缀的行取
  // 时间与服务名；面板自己的 ---- x started ---- 标记行记 sys；其余整行作正文、
  // 服务名用调用方给的缺省。t = 毫秒（无前缀 null）。
  function parseLogLine(line, svc) {
    const m = LOG_PREFIX.exec(line);
    if (m) {
      const ms = Date.parse(line.slice(0, 23).replace(" ", "T"));
      return { t: isNaN(ms) ? null : ms, svc: line.slice(24, m[0].length - 1), msg: line.slice(m[0].length), lv: levelOf(line.slice(m[0].length)) };
    }
    if (/^---- .* ----$/.test(line)) return { t: null, svc: "", msg: line, lv: "sys" };
    return { t: null, svc: svc || "", msg: line, lv: levelOf(line) };
  }

  // fmtLogDT 毫秒 → "YYYY-MM-DD HH:MM:SS.mmm"（与日志行前缀同形）。
  function fmtLogDT(ms) {
    const d = new Date(ms);
    const p = (n, w) => String(n).padStart(w || 2, "0");
    return d.getFullYear() + "-" + p(d.getMonth() + 1) + "-" + p(d.getDate()) + " " + p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds()) + "." + p(d.getMilliseconds(), 3);
  }

  // appendedSince(prev, next) 日志尾窗 next 里比 prev 新出来的行。尾窗只进不退时
  // next = prev[k:] + 新行：取最小的 k 让前缀对齐（重复行——空行、分隔行——下
  // 最保守，新行算得最少）；对不上（中间涨过一整窗、换了文件）就整窗都算新行。
  // 日志中心「清屏」后只显示新行靠它。纯函数。
  function appendedSince(prev, next) {
    prev = prev || [];
    next = next || [];
    if (!prev.length) return next.slice();
    for (let k = 0; k < prev.length; k++) {
      if (prev[k] !== next[0]) continue;
      const n = prev.length - k;
      let same = n <= next.length;
      for (let j = 1; same && j < n; j++) if (prev[k + j] !== next[j]) same = false;
      if (same) return next.slice(n);
    }
    return next.slice();
  }

  // parseRatioLines `gm ratio`（无 key = 列全部）的应答行 → [{key, value, label,
  // env, envDefault, note}]。行方言（world globalratio.go）：
  // `gm ratio: N 项（…）` 计数头 + `key=倍率 名称 env=名:缺省 说明`。
  function parseRatioLines(lines) {
    const out = [];
    for (const line of lines || []) {
      const m = /^([a-z]+)=([\d.]+) (.+?) env=([A-Z0-9_]+):([\d.]+)(?: (.*))?$/.exec(String(line).replace(/^>/, "").trim());
      if (m) out.push({ key: m[1], value: m[2], label: m[3], env: m[4], envDefault: m[5], note: m[6] || "" });
    }
    return out;
  }

  // parseLootLine `gm loot` 的应答行 → {mode, env, envDefault}（world loot.go 方言：
  // `gm loot: mode=<cur> env=NINEYIN_LOOT_MODE:<def>...`）；无匹配回 null。
  function parseLootLine(lines) {
    for (const line of lines || []) {
      const m = /^gm loot:\s*mode=([a-z]+)\s+env=([A-Z0-9_]+):([a-z]+)/.exec(String(line).replace(/^>/, "").trim());
      if (m) return { mode: m[1], env: m[2], envDefault: m[3] };
    }
    return null;
  }

  // parseTaoluLines `gm taolu <武器类型>` 的应答行 → [{key, name, shi, xu, nu}]。行方言
  // （world equiptaolu.go）：`>键|名|实n 虚n 怒n`；>end、usage 与别的行跳过。
  function parseTaoluLines(lines) {
    const out = [];
    for (const line of lines || []) {
      const m = /^([^\s|]+)\|([^|]*)\|实(\d+) 虚(\d+) 怒(\d+)/.exec(String(line).replace(/^>/, "").trim());
      if (m) out.push({ key: m[1], name: m[2], shi: +m[3], xu: +m[4], nu: +m[5] });
    }
    return out;
  }

  // parseJingmaiInfo `gm jingmai <who> info` 的读数行 → {cur, active[], actLimit,
  // totalLevel, zhenqiToday, zhenqiCap, zhenqiLast, extra, bank, xuewei, tonics,
  // wuji, wujiMax, bonus[]}；无读数行回 null。行方言（world jingmai.go）：
  // `cur=X active=[a,b]/N totalLevel=N zhenqi=today A/B last C extra D bank E
  //  xuewei=N tonics=N wuji=C/M bonus=x,y`。
  function parseJingmaiInfo(lines) {
    for (const line of lines || []) {
      const m = /cur=(\S*) active=\[([^\]]*)\]\/(\d+) totalLevel=(-?\d+) zhenqi=today (-?\d+)\/(-?\d+) last (-?\d+) extra (-?\d+) bank (-?\d+) xuewei=(\d+) tonics=(\d+) wuji=(\d+)\/(\d+) bonus=(.*)$/.exec(String(line));
      if (!m) continue;
      const split = (s) => (s ? s.split(",").filter(Boolean) : []);
      return {
        cur: m[1], active: split(m[2]), actLimit: +m[3], totalLevel: +m[4],
        zhenqiToday: +m[5], zhenqiCap: +m[6], zhenqiLast: +m[7], extra: +m[8], bank: +m[9],
        xuewei: +m[10], tonics: +m[11], wuji: +m[12], wujiMax: +m[13], bonus: split(m[14]),
      };
    }
    return null;
  }

  // parseCloneList `gm clone <任意> list` 的应答行 → 副本配置清单 [{dir, desc,
  // noEntry, levels:[{n, power, cols, open, why}]}]，按基名排序（world 的目录序
  // 是 Go map 序，每次起服不同）。行方言（world clonescene.go gmCloneCommand 的
  // list 分支；面板 echocli 已剥前导 >）：
  //   `<基名>[ <名>][ [无入口门]]`            一行一个配置
  //   `  档N 门槛P 关数C → 开 | 关:<原因>`     其后每个有关链的难度档一行
  //   `（实例表：gm clone <who> insts）`      末行，只在有配置时发
  // 以末行为界，界前的才算清单：world 的用法行 / 回执、面板的错误文本、表缺席
  // 提示（`clone configs: (none…`）都没有末行，不会被当成配置。纯函数。
  function parseCloneList(lines) {
    const all = (lines || []).map((line) => String(line).replace(/^>/, "").replace(/\r+$/, ""));
    const end = all.findIndex((line) => line.trim().startsWith("（实例表："));
    const defs = [];
    let cur = null;
    for (const line of end < 0 ? [] : all.slice(0, end)) {
      const lv = /^\s*档(\d) 门槛(-?\d+) 关数(\d+) → (.*)$/.exec(line);
      if (lv) {
        const mark = lv[4].trim();
        if (cur) cur.levels.push({ n: +lv[1], power: +lv[2], cols: +lv[3], open: mark === "开", why: mark.startsWith("关:") ? mark.slice(2).trim() : "" });
        continue;
      }
      const head = /^([A-Za-z0-9_-]+)(?: (.*))?$/.exec(line.trim());
      if (!head) continue;
      const rest = (head[2] || "").trim();
      const noEntry = rest.endsWith("[无入口门]");
      cur = { dir: head[1], desc: noEntry ? rest.slice(0, -" [无入口门]".length).trim() : rest, noEntry, levels: [] };
      defs.push(cur);
    }
    return defs.sort((a, b) => (a.dir < b.dir ? -1 : a.dir > b.dir ? 1 : 0));
  }

  // parseBotTaolus `gm bot taolus`（AI 玩家的套路预设；world botconfig.go gmBotTaolus）
  // 的应答行 → [{key, name, usable:[{id, name}], rest:[{id, name, reason}], weapons:[…]}]。行方言
  //（面板 echocli 已剥前导 >）：
  //   `gm bot taolus: N 个套路`                    计数头
  //   `键|名|可出数|不出数|id:名,…|id:名:原因,…|武器类型`   一行一套
  // 招式项恒为 `id:名[:原因]`（名 / 原因可空；名里的 | , : 已换成全角）。第 7 列武器类型＝
  // 各招使用限制声明的兵器归类（徒手 / 单剑 / …，多兵器的主武器在前，`/` 连接）；旧版 world
  // 只回 6 列、使用限制表缺席回空列——都解析成 weapons: []（面板不分组）。以计数头为界：
  // world 的用法行、面板的错误文本都不成行。纯函数。
  function parseBotTaolus(lines) {
    const all = (lines || []).map((line) => String(line).replace(/^>/, "").replace(/\r+$/, ""));
    if (!all.some((line) => /^gm bot taolus: \d+ 个套路$/.test(line.trim()))) return [];
    const entry = (item) => {
      const f = item.split(":");
      return { id: f[0], name: f[1] || "", reason: f.slice(2).join(":") || "" };
    };
    const split = (s) => (s ? s.split(",").filter(Boolean).map(entry) : []);
    const out = [];
    for (const line of all) {
      const f = line.split("|");
      if ((f.length !== 6 && f.length !== 7) || !/^[\w.-]+$/.test(f[0]) || !/^\d+$/.test(f[2]) || !/^\d+$/.test(f[3])) continue;
      out.push({
        key: f[0], name: f[1] || f[0], usable: split(f[4]), rest: split(f[5]),
        weapons: (f[6] || "").split("/").map((w) => w.trim()).filter(Boolean),
      });
    }
    return out;
  }

  // botWeaponGroups 套路清单的武器类型（「学习套路」下拉的武器筛选用）：按清单里的主武器
  // 首见序（world 已按主武器排序：徒手 → 单刀 → 单剑 → …，与下拉里的分组头同序）列出各套路
  // 的 weapons 里出现过的类型 → [{name, count}]；只作为副武器出现的类型排在后面。
  // count＝用到这一类的套路数（多兵器的套路每类各记一次）。清单没有武器类型列（旧版 world）
  // 回空表。纯函数。
  function botWeaponGroups(taolus) {
    const out = [], seen = new Map();
    const add = (w) => {
      let g = seen.get(w);
      if (!g) {
        g = { name: w, count: 0 };
        seen.set(w, g);
        out.push(g);
      }
      return g;
    };
    for (const t of taolus || []) if (t.weapons && t.weapons[0]) add(t.weapons[0]);
    for (const t of taolus || []) for (const w of t.weapons || []) add(w).count += 1;
    return out;
  }

  // parseBotList `gm bot <who> list`（场上机器人清单；world bot.go gmBotList）的应答行
  // → [{name, mode, state, hp, maxHP, target, pos, skills, taolu, ngID, ngName, ngLevel, style}]。
  // 行方言：`名|模式|状态|血/上限|目标|坐标(x,z)|可出招数|套路键|内功号|内功名|层/上限|分类`
  //（性别与生成者一致、不下列；套路 / 内功没配为 -，解析成空串；分类是 style= 的值，
  // 旧版 world 没有第 12 列 → 空串）。按模式位 / 血量位的形态认行：world 的「no bots」、
  // 面板的错误文本都不成行。纯函数。
  function parseBotList(lines) {
    const out = [];
    for (const raw of lines || []) {
      const f = String(raw).replace(/^>/, "").replace(/\r+$/, "").split("|");
      if ((f.length !== 11 && f.length !== 12) || !/^(follow|assist)$/.test(f[1]) || !/^\d+\/\d+$/.test(f[3])) continue;
      const dash = (s) => (s === "-" ? "" : s);
      out.push({
        name: f[0], mode: f[1], state: f[2], hp: +f[3].split("/")[0], maxHP: +f[3].split("/")[1],
        target: f[4], pos: f[5], skills: /^\d+$/.test(f[6]) ? +f[6] : 0,
        taolu: dash(f[7]), ngID: dash(f[8]), ngName: dash(f[9]), ngLevel: dash(f[10]), style: dash(f[11] || ""),
      });
    }
    return out;
  }

  // BAG_PAGE_CN 背包分类页的中文名（world rolestate.BagItem.ViewID：1 道具 / 2 装备 / 3 材料 / 4 任务）。
  const BAG_PAGE_CN = ["", "道具", "装备", "材料", "任务"];
  // BAG_QUALITY_CN 物品品质（ColorLevel 1–6＝木铜铁银金玉；0 / 表外显示空）。
  const BAG_QUALITY_CN = ["", "木", "铜", "铁", "银", "金", "玉"];
  // BAG_VIEWS 背包行的线缆视图号 → 分类页（客户端丢弃 msg34 [34, view, slot, count] 的 view）。
  const BAG_VIEWS = { 2: 1, 121: 2, 123: 3, 125: 4 };
  // BAG_EXT_VIEWS 扩展页的线缆视图号 → 分类页（扩展页上放的是扩容包）。
  const BAG_EXT_VIEWS = { 3: 1, 122: 2, 124: 3, 126: 4 };

  // parseBagLines `gm bag <who>`（目标背包；world gmbag.go）的应答行 → { count, pages:[道具, 装备,
  // 材料, 任务], anchors, rows:[…] }；没有计数尾行回 null（world 的用法行、面板的错误文本）。
  // 行方言（面板 echocli 已剥前导 >）：
  //   `view|slot|configID|name|amount|maxAmount|bind|colorLevel|equipType|level|hardiness|maxHardiness|remainSec|flags|uid|seq`
  //   `gm bag <who>: 物品 N 行（道具 a 装备 b 材料 c 任务 d）扩容包 k`   计数尾行（在最后，以它为界）
  // 行按十六列 + 视图号形态认。view 是线缆视图号（BAG_VIEWS 背包行 / BAG_EXT_VIEWS 扩容包），
  // 删除命令 gm bag <who> del <view> <slot> [count] 用的就是它；flags 里 A＝扩容包、D＝不可丢弃。
  // equipType / level / hardiness / maxHardiness 只有装备页（page 2）的行和扩容包有值（world 按行帧
  // 口径给）；colorLevel 各页都有，装备页的按行帧口径（未记回落 1）。纯函数。
  function parseBagLines(lines) {
    const all = (lines || []).map((line) => String(line).replace(/^>/, "").replace(/\r+$/, ""));
    const end = all.findIndex((line) => /^gm bag .*: 物品 \d+ 行（道具 \d+ 装备 \d+ 材料 \d+ 任务 \d+）扩容包 \d+$/.test(line.trim()));
    if (end < 0) return null;
    const head = /^gm bag .*: 物品 (\d+) 行（道具 (\d+) 装备 (\d+) 材料 (\d+) 任务 (\d+)）扩容包 (\d+)$/.exec(all[end].trim());
    const num = (s) => (/^-?\d+$/.test(s) ? Number(s) : 0);
    const rows = [];
    for (const line of all.slice(0, end)) {
      const f = line.split("|");
      if (f.length !== 16 || !/^\d+$/.test(f[0]) || !/^\d+$/.test(f[1])) continue;
      const view = Number(f[0]);
      const page = BAG_VIEWS[view] || BAG_EXT_VIEWS[view];
      if (!page) continue;
      rows.push({
        view, slot: Number(f[1]), configID: f[2], name: f[3], amount: num(f[4]), maxAmount: num(f[5]), bind: num(f[6]),
        colorLevel: num(f[7]), equipType: f[8], level: num(f[9]), hardiness: num(f[10]), maxHardiness: num(f[11]),
        remainSec: num(f[12]), anchor: f[13].includes("A"), cantDelete: f[13].includes("D"), uid: f[14], seq: num(f[15]), page,
      });
    }
    return { count: Number(head[1]), pages: [Number(head[2]), Number(head[3]), Number(head[4]), Number(head[5])], anchors: Number(head[6]), rows };
  }

  // fmtBagRemain 计时扩容包的剩余秒 → 「剩 2小时」「剩 3天4小时」「剩 30分」；≤0＝「已过期」。纯函数。
  function fmtBagRemain(sec) {
    if (!(sec > 0)) return "已过期";
    const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
    if (d) return "剩 " + d + "天" + (h ? h + "小时" : "");
    if (h) return "剩 " + h + "小时";
    return "剩 " + Math.max(m, 1) + "分";
  }

  // bagDurability 背包表「耐久 / 剩余」格的文字：计时的扩容包（maxHardiness＝总时长 > 0）给剩余时间；
  // 装备页的行给 当前 / 上限（行帧只在装备页的行上带耐久族，world 那几列也只给装备页——未记回落
  // 100 / 100）；其余空串（表格显示 -）。纯函数。
  function bagDurability(r) {
    if (r.maxHardiness <= 0) return "";
    if (r.anchor) return fmtBagRemain(r.remainSec);
    return r.page === 2 ? r.hardiness + " / " + r.maxHardiness : "";
  }

  // parseNgBookLines `gm ngbooks`（内功点数计算器的全目录；world gmngbooks.go）的
  // 应答行 → { mode, books:[{id, name, school, schoolName, kind, camp, max,
  // doubled, points[]}] }。行方言（面板 echocli 已剥前导 >）：
  //   `gm ngbooks: N 门（江湖×2=major）`                       计数头＋翻倍开关现值
  //   `configID|名|门派代码|门派名|门派|势力|江湖|其它|阴|阳|太极|-|满层|翻倍0/1|L1,L2,…`
  // 点数列是 L1 到满层的单门点数（单倍），有洞的层记 x → null。旧版 world 回的
  // 用法行里也有 |：按 configID 形态（无空白）/ 分组名 / 满层数认行，别的不成行。
  // 纯函数。
  const NG_BOOK_KINDS = ["门派", "势力", "江湖", "其它"];
  function parseNgBookLines(lines) {
    const out = { mode: "", books: [] };
    for (const raw of lines || []) {
      const line = String(raw).replace(/^>/, "").trim();
      const head = /^gm ngbooks: \d+ 门（江湖×2=(\w+)）$/.exec(line);
      if (head) {
        out.mode = head[1];
        continue;
      }
      const f = line.split("|");
      if (f.length < 9 || !/^[\w.-]+$/.test(f[0]) || !NG_BOOK_KINDS.includes(f[4]) || !/^\d+$/.test(f[6])) continue;
      out.books.push({
        id: f[0], name: f[1], school: f[2], schoolName: f[3], kind: f[4], camp: f[5], max: +f[6], doubled: f[7] === "1",
        points: f.slice(8).join("|").split(",").map((p) => (/^-?\d+$/.test(p) ? +p : null)),
      });
    }
    return out;
  }

  // groupNgBooks 目录行 → [{kind, schools:[{school, name, books[]}]}]：分组与组内
  // 门派都按行序（world 已按 门派 → 势力 → 江湖 → 其它、门派代码排好），同门派
  // 的行并成一张卡。纯函数。
  function groupNgBooks(books) {
    const sections = [];
    for (const book of books || []) {
      let section = sections.find((s) => s.kind === book.kind);
      if (!section) {
        section = { kind: book.kind, schools: [] };
        sections.push(section);
      }
      let school = section.schools.find((s) => s.school === book.school);
      if (!school) {
        school = { school: book.school, name: book.schoolName || book.school || "未归类", books: [] };
        section.schools.push(school);
      }
      school.books.push(book);
    }
    return sections;
  }

  // ngLevelState 层数文本框的原样输入 → { set, level, point, bad }：空 / 0＝没修
  //（set=false）；正整数＝修到该层，超满层钳到满层（与 world PointOf 同口径）；
  // 其余写法 bad=true（不入算）。point＝该层单门点数（单倍），曲线有洞的层 null。
  function ngLevelState(book, text) {
    const raw = String(text == null ? "" : text).trim();
    if (raw === "" || raw === "0") return { set: false, level: 0, point: null, bad: false };
    if (!/^\d+$/.test(raw)) return { set: true, level: 0, point: null, bad: true };
    const level = Math.min(Number(raw), book.max);
    const point = book.points[level - 1];
    return { set: true, level, point: point == null ? null : point, bad: false };
  }

  // ngAggregate 按各门层数（{configID: 文本框原样输入}）聚合点数，口径同 world
  // neigongdata.AggregatePoints：total＝Σ 单门点数（单倍，即内功等级）；yin /
  // yang / taiji＝各门点数按阵营归阵、标了翻倍的（江湖内功，按 world 开关）×2
  //（三才等级）；none＝阵营未归类的点数；count＝入算的门数；bad＝层数填错的
  // 门数。没修的、曲线有洞的层不入算。纯函数。
  function ngAggregate(books, levels) {
    const out = { total: 0, yin: 0, yang: 0, taiji: 0, none: 0, count: 0, doubled: 0, bad: 0 };
    for (const book of books || []) {
      const st = ngLevelState(book, (levels || {})[book.id]);
      if (st.bad) out.bad++;
      if (!st.set || st.point == null) continue;
      out.count++;
      out.total += st.point;
      let point = st.point;
      if (book.doubled) {
        point *= 2;
        out.doubled++;
      }
      if (book.camp === "阴") out.yin += point;
      else if (book.camp === "阳") out.yang += point;
      else if (book.camp === "太极") out.taiji += point;
      else out.none += point;
    }
    return out;
  }

  // parseNgLearned `gm ngpoint <who>` 逐书汇总的应答行 → [{id, level}]（「内功
  // 点数」页载入角色已学内功用）。行方言（world neigonguse.go）：
  // `<configID>[ <名>] L<层>/<满层> <阴|阳|太极|-> <点数|？…>[ ×2]`——configID 是
  // 首词，层数在 L<层>/ 词里；末尾的汇总行（gm ngpoint <who>: …）与别的文本
  // 不成行，跳过。纯函数。
  function parseNgLearned(lines) {
    const out = [];
    for (const raw of lines || []) {
      const tokens = String(raw).replace(/^>/, "").trim().split(/\s+/);
      const lv = tokens.find((tok) => /^L\d+\/\d+$/.test(tok));
      if (!tokens[0] || tokens[0] === "gm" || !lv) continue;
      out.push({ id: tokens[0], level: Number(lv.slice(1).split("/")[0]) });
    }
    return out;
  }

  /* ================= 状态仓库 ================= */
  const S = {
    Bus,
    tick: 0,
    down: false, // /api/overview 最近一次失败（面板不可达）
    error: "",
    mode: "cluster",
    services: [],
    busy: {}, // 服务名 → 进行中的动作 start/stop/restart（过渡徽标）
    world: { alive: false, state: "", counts: "" },
    online: -1, // -1 = 未知（world 不可达）
    db: { ok: false, ms: 0, configured: false },
    host: null, // /api/overview.host（hostmetrics）
    panel: null, // /api/overview.panel
    players: [],
    playersAt: 0, // 名单取回时刻（0 = 还没取过）；名单按需取，不进全局轮询
    playersLoading: null,
    playersError: "",
    alerts: [],
    alertsError: "",
    logSummary: null, // /api/logs/summary 的 logs
    logSummaryError: "",
    hist: [], // 在线人数历史 [{t, v}]（面板每 histInterval 秒一点；v=-1 = 当时不可达）
    histInterval: 30,
    liveHist: [], // 本页签每次刷新观察到的在线人数（KPI 迷你曲线，最多 60 点）
    cpuHist: [], // 本页签观察到的整机 CPU%（资源卡迷你曲线）
    scenes: null, // /api/gm/scenes 的场景表（null = 取不到，用静态回退）
    sceneSource: "",
    scenesError: "",
    sceneGroups: [],
    sceneNameMap: {},
    env: null, // /api/env

    // ---- 词表 / 纯函数（页面与单测共用） ----
    parseCounts, worldShort, alertTypeLabel, groupScenes, parsePos, parseState, parseXAdd, fmtXAdd, parsePanel, statePanelRows, stateCells,
    PROP_CN, LOGIC_CN, PK_CN, levelOf, parseLogLine, fmtLogDT, appendedSince, parseRatioLines, parseLootLine, parseTaoluLines, parseJingmaiInfo, parseCloneList,
    parseNgBookLines, groupNgBooks, ngLevelState, ngAggregate, parseNgLearned,
    parseBotTaolus, botWeaponGroups, parseBotList, parseBagLines, fmtBagRemain, bagDurability, BAG_PAGE_CN, BAG_QUALITY_CN,
    SCENE_PRESETS, ALERT_TYPES,

    /* ---- 派生 ---- */
    counts() {
      return parseCounts(this.world && this.world.counts);
    },
    svc(name) {
      return this.services.find((s) => s.name === name);
    },
    // svcPid 进程号：托管子进程的面板记得，外部进程取采样器按监听口对回的
    svcPid(s) {
      return (s && (s.pid || (s.metrics && s.metrics.pid))) || 0;
    },
    // svcUpSec 运行时长（秒；-1 = 未知：进程创建时间读不到）
    svcUpSec(s) {
      const st = s && s.metrics && s.metrics.startTime;
      return st > 0 ? Math.max(0, Math.floor(Date.now() / 1000) - st) : -1;
    },
    onlineCount() {
      return this.online;
    },
    // sceneKeyNorm 场景键归一：ini\scene\born03_YanYuZhuang → born03_yanyuzhuang
    //（gm state 的 scene 是 config 路径，场景表 / plist 是 resource 短名）。
    sceneKeyNorm(key) {
      return String(key || "").replace(/\\/g, "/").split("/").pop().toLowerCase();
    },
    // sceneName 场景键 → 中文名（场景表 / 静态回退；查不到回空串）
    sceneName(key) {
      return this.sceneNameMap[this.sceneKeyNorm(key)] || "";
    },
    // playerScene 在线名单的场景显示：有 sceneKey 用中文名（回退键本身），
    // 旧 world 只发场景号则显示「#号」。
    playerScene(p) {
      if (p.sceneKey) {
        const n = this.sceneName(p.sceneKey);
        return n && n !== p.sceneKey ? n + "（" + p.sceneKey + "）" : p.sceneKey;
      }
      return p.scene ? "#" + p.scene : "-";
    },

    // sceneKeys 场景资源键（GM 命令补全的 scene 参数候选）：接口表 + 表外预设。
    sceneKeys() {
      return this.sceneGroups.reduce((out, g) => out.concat(g.options.map((o) => o.value)), []);
    },

    /* ---- 轮询（app.js 每 2.5s 调；分档降频） ----
     * 名单不在这里：/api/players 每次都是一趟 world echo（world 日志留一行），
     * 只有在线角色页 / GM 目标下拉 / 踢人这类真正要名单的地方按需取（loadPlayers）。 */
    async refresh() {
      this.tick++;
      const jobs = [api.get("/api/overview").then((d) => this.applyOverview(d))];
      if (this.tick % 4 === 1) jobs.push(this.loadLogSummary());
      const r = await Promise.allSettled(jobs);
      if (r[0].status === "rejected") {
        this.down = true;
        this.error = r[0].reason.message || String(r[0].reason);
      } else {
        this.down = false;
        this.error = "";
      }
    },
    applyOverview(d) {
      this.mode = d.mode || "cluster";
      this.services = d.services || [];
      this.world = d.world || { alive: false };
      this.online = typeof d.online === "number" ? d.online : -1;
      this.db = { ok: !!d.db, ms: d.dbMs || 0, configured: !!d.dbConfigured };
      this.host = d.host || null;
      this.panel = d.panel || null;
      if (this.online >= 0) this.pushLive(this.liveHist, this.online);
      if (this.host && typeof this.host.cpuPercent === "number" && this.host.cpuPercent >= 0) this.pushLive(this.cpuHist, this.host.cpuPercent);
    },
    pushLive(arr, v) {
      arr.push({ t: Date.now(), v });
      if (arr.length > 60) arr.shift();
    },
    // loadPlayers(force, maxAge) 在线名单按需取：maxAge 毫秒内取过且没出过错就直接
    // 用缓存；进行中的请求合并成一次（下拉打开 + 手点刷新同时发生只打一趟
    // echo；强制刷新撞上进行中的请求时排在其后，不并发打第二趟）。force = 无视
    // 缓存。失败只记 playersError（缓存名单保留）。
    loadPlayers(force, maxAge) {
      if (this.playersLoading) return force ? this.playersLoading.then(() => this.loadPlayers(true, maxAge)) : this.playersLoading;
      const fresh = this.playersAt > 0 && !this.playersError && Date.now() - this.playersAt < (maxAge || 0);
      if (!force && fresh) return Promise.resolve(this.players);
      this.playersLoading = api.get("/api/players")
        .then((d) => {
          this.players = d.players || [];
          this.playersError = "";
          this.playersAt = Date.now();
        }, (e) => {
          this.playersError = e.message || String(e);
        })
        .then(() => {
          this.playersLoading = null;
          return this.players;
        });
      return this.playersLoading;
    },
    loadLogSummary() {
      return api.get("/api/logs/summary").then((d) => {
        this.logSummary = d.logs || [];
        this.logSummaryError = "";
      }, (e) => {
        this.logSummaryError = e.message || String(e);
      });
    },
    loadAlerts(limit) {
      return api.get("/api/alerts?limit=" + (limit || 100)).then((d) => {
        this.alerts = d.alerts || [];
        this.alertsError = "";
        return this.alerts;
      }, (e) => {
        this.alertsError = e.message || String(e);
        return [];
      });
    },
    // loadHist 在线历史（面板内存环形缓冲）；失败保留上次曲线，不向调用方抛。
    loadHist() {
      return api.get("/api/onlinehist").then((d) => {
        this.histInterval = d.interval || 30;
        this.hist = d.points || [];
        return this.hist;
      }, () => this.hist);
    },
    loadEnv() {
      return api.get("/api/env").then((d) => {
        this.env = d;
        return d;
      });
    },
    // loadLog 某服日志尾部（原始行 + 文件大小）。
    loadLog(name, tail) {
      return api.get("/api/logs?name=" + encodeURIComponent(name) + "&tail=" + (tail || 400));
    },
    // loadScenes 场景表（模块级缓存）：接口取不到回退静态预设（sceneSource =
    // fallback），下拉照样可用。
    loadScenes() {
      if (!scenesPromise) {
        scenesPromise = api.get("/api/gm/scenes")
          .then((d) => {
            S.scenes = d.scenes || [];
            S.sceneSource = "api";
            S.scenesError = "";
          })
          .catch((e) => {
            S.scenes = null;
            S.sceneSource = "fallback";
            S.scenesError = e.message || String(e);
          })
          .then(() => {
            S.rebuildSceneIndex();
            return S.scenes;
          });
      }
      return scenesPromise;
    },
    rebuildSceneIndex() {
      const map = {};
      const extra = [];
      for (const [key, label] of SCENE_PRESETS) {
        const k = key.toLowerCase();
        map[k] = label.replace(/（.*$/, ""); // 预设名去括注作短名
        extra.push([key, label]);
      }
      if (this.scenes) {
        // resource 短名与 config 路径（ini\scene\born03_YanYuZhuang，gm state 的 scene 值）都索引到中文名
        for (const sc of this.scenes) {
          if (!sc.name) continue;
          map[sc.key.toLowerCase()] = sc.name;
          if (sc.config) map[this.sceneKeyNorm(sc.config)] = sc.name;
        }
        const have = new Set(this.scenes.map((sc) => sc.key));
        this.sceneGroups = groupScenes(this.scenes, SCENE_PRESETS.filter(([k]) => !have.has(k)));
      } else {
        // 回退：按键前缀分组（表外的「其它」组排在最后）
        const cat = (k) => (k.startsWith("born_single") ? "other" : k.replace(/\d.*$/, ""));
        const name = { born: "出生地", city: "城市", school: "门派", scene: "江湖" };
        const pseudo = SCENE_PRESETS.filter(([k]) => cat(k) !== "other").map(([key, label]) => ({ key, name: label, category: cat(key), categoryName: name[cat(key)] }));
        this.sceneGroups = groupScenes(pseudo, SCENE_PRESETS.filter(([k]) => cat(k) === "other"));
      }
      this.sceneNameMap = map;
    },

    /* ---- 服务启停（POST /api/svc/*；busy 期间徽标显示过渡态） ---- */
    // 服务忙时回 null（调用方不提示「完成」）
    svcAction(action, name) {
      if (this.busy[name]) return Promise.resolve(null);
      this.busy[name] = action;
      Bus.emit("svc");
      return api.post("/api/svc/" + action, { name })
        .then((d) => (d.messages || []).join("；"))
        .finally(() => {
          delete this.busy[name];
          Bus.emit("svc");
        });
    },
    // svcAll 按依赖序全拉 / 逆序全停（服务端排程，请求期间整批标过渡态）。
    svcAll(action) {
      const names = this.services.filter((s) => (action === "start" ? s.state === "stopped" : s.state !== "stopped")).map((s) => s.name);
      if (!names.length) return Promise.resolve("");
      names.forEach((n) => (this.busy[n] = action));
      Bus.emit("svc");
      return api.post("/api/svc/" + (action === "start" ? "startall" : "stopall"))
        .then((d) => (d.messages || []).join("\n"))
        .finally(() => {
          names.forEach((n) => delete this.busy[n]);
          Bus.emit("svc");
        });
    },

    /* ---- GM（world echo 透传；应答行原样返回） ---- */
    gmRaw(line) {
      return api.post("/api/gm/raw", { line }).then((d) => d.lines || []);
    },
    kick(name) {
      return api.post("/api/gm/kick", { name }).then((d) => d.message || "");
    },
    setAccountStatus(account, ban) {
      return api.post("/api/gm/" + (ban ? "ban" : "unban"), { account }).then((d) => d.message || "");
    },
    worldSwitch(open) {
      return api.post("/api/world/" + (open ? "open" : "close")).then((d) => d.message || "");
    },

    /* ---- 角色（MySQL 直连） ---- */
    searchRoles(account) {
      return api.get("/api/roles?account=" + encodeURIComponent(account)).then((d) => d.roles || []);
    },
    roleDetail(r) {
      return api.get("/api/role?account=" + encodeURIComponent(r.account) + "&name=" + encodeURIComponent(r.name) + "&server=" + r.serverId).then((d) => d.meta || {});
    },

    /* ---- 全服倍率（world echo gm ratio；无目标玩家） ---- */
    ratios: [],
    ratiosError: "",
    loadRatios() {
      return this.gmRaw("gm ratio").then((lines) => {
        this.ratios = parseRatioLines(lines);
        this.ratiosError = this.ratios.length ? "" : (lines && lines[0]) || "（无应答）";
        return this.ratios;
      }, (e) => {
        this.ratiosError = e.message || String(e);
        return [];
      });
    },
    // setRatio(key, value) value = 倍率字面 | "reset"；应答行原样返回。
    setRatio(key, value) {
      return this.gmRaw("gm ratio " + key + " " + value);
    },

    /* ---- 怪物掉落策略（world echo gm loot；无目标玩家） ---- */
    lootMode: null,
    lootError: "",
    loadLootMode() {
      return this.gmRaw("gm loot").then((lines) => {
        this.lootMode = parseLootLine(lines);
        this.lootError = this.lootMode ? "" : (lines && lines[0]) || "（无应答）";
        return this.lootMode;
      }, (e) => {
        this.lootError = e.message || String(e);
        return null;
      });
    },
    setLootMode(mode) {
      return this.gmRaw("gm loot " + mode);
    },

    /* ---- 内功点数计算器的目录（world echo gm ngbooks；无目标玩家） ---- */
    ngBooks: null, // { mode, books }（null = 还没取到）
    ngBooksError: "",
    // loadNgBooks 目录整份取一次就常驻（客户端静态表，world 重启前不会变）；失败
    // 只记 ngBooksError、回 null（不抛），下次调用再试。首行没在面板空闲窗口内
    // 到（world 冷启动时现场装载目录）表现为空应答，自动补一趟。force = 丢掉手里的
    // 重取（下拉的「刷新」）。
    async loadNgBooks(force) {
      if (this.ngBooks && !force) return this.ngBooks;
      if (ngBooksPromise) return ngBooksPromise;
      ngBooksPromise = (async () => {
        try {
          let lines = await this.gmRaw("gm ngbooks");
          if (!lines || !lines.length) lines = await this.gmRaw("gm ngbooks");
          const parsed = parseNgBookLines(lines);
          if (!parsed.books.length) {
            const first = (lines && lines[0]) || "";
            throw new Error(/^usage: gm/.test(first) ? "world 不认 gm ngbooks（旧版 world，需重编 world）" : first || "（无应答）");
          }
          this.ngBooks = parsed;
          this.ngBooksError = "";
          return parsed;
        } catch (e) {
          this.ngBooksError = (e && e.message) || String(e);
          return null;
        } finally {
          ngBooksPromise = null;
        }
      })();
      return ngBooksPromise;
    },

    /* ---- AI 玩家的套路预设（world echo gm bot taolus；无目标玩家） ---- */
    botTaolus: null, // [{key, name, usable, rest, weapons}]（null = 还没取到；weapons 按主武器排序）
    botTaolusError: "",
    // loadBotTaolus 清单取一次就常驻（技能产物 + 客户端字表，world 重启前不会变）；
    // 失败只记 botTaolusError、回空表（不抛），下次调用再试。world 冷启动后头一回
    // 要现装内功 / 书档目录并扫字表，首行赶不上面板的行间空闲窗口——表现为空应答，
    // 自动补一趟。force = 丢掉手里的重取。
    async loadBotTaolus(force) {
      if (this.botTaolus && !force) return this.botTaolus;
      if (botTaolusPromise) return botTaolusPromise;
      botTaolusPromise = (async () => {
        try {
          let lines = await this.gmRaw("gm bot taolus");
          if (!lines || !lines.length) lines = await this.gmRaw("gm bot taolus");
          const parsed = parseBotTaolus(lines);
          if (!parsed.length) {
            const first = (lines && lines[0]) || "";
            throw new Error(/^usage: gm/.test(first) ? "world 不认 gm bot taolus（旧版 world，需重编 world）" : first || "（无应答）");
          }
          this.botTaolus = parsed;
          this.botTaolusError = "";
          return parsed;
        } catch (e) {
          this.botTaolusError = (e && e.message) || String(e);
          return [];
        } finally {
          botTaolusPromise = null;
        }
      })();
      return botTaolusPromise;
    },
  };

  let scenesPromise = null;
  let ngBooksPromise = null;
  let botTaolusPromise = null;
  S.rebuildSceneIndex();
  window.S = S;
  window.Bus = Bus;
})();
