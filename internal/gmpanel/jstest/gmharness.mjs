// gmharness.mjs —— GM 子页 / 全局参数页回归的共用夹具：fetch 桩（/api/players、
// /api/gm/scenes、/api/gm/raw）+ 装页面 + 取控件。
import { El, installContext } from "./fakedom.mjs";

export const reply = (body) => ({ ok: true, status: 200, json: async () => body });
export const fail = (status = 404) => ({ ok: false, status, json: async () => ({}) });
export const settle = (ms = 30) => new Promise((r) => setTimeout(r, ms));

// makeWorld() 一套可拨的 world echo 应答桩。
//   posted        全部 gm 命令行
//   stateQueries  gm state / gm jingmai … info 命令行（静默读数：坐标 / 状态快照 / 经脉）
//   stateError    非空 = gm state 只回这一行（目标不存在等，无坐标行）
//   holdNext      置真后下一条 gm state 应答挂起（迟到应答丢弃用），由 held 里
//                 的放行函数择时回
//   rawError      非空 = /api/gm/raw 整体回 503（world 不可达）
//   ratios        全服倍率桩（gm ratio 读写的就是它）
//   playersCalls  /api/players 被请求的次数（名单懒加载的断言用）
export function makeWorld(opts = {}) {
  const w = {
    posted: [],
    stateQueries: [],
    scenes: opts.scenes || [],
    scenesAvailable: true,
    playersAvailable: true,
    playersCalls: 0,
    stateError: null,
    stateScene: "ini\\scene\\born_single_01",
    statePos: "200.136,5.685,-116.064,3.140",
    holdNext: false,
    held: [],
    rawError: null,
    ratios: { act: "1", livepoint: "1", faculty: "1", zhenqi: "1", respawn: "1", drop: "1" },
    ratioNotes: { act: "演武收益倍率", livepoint: "历练转化速度倍率", faculty: "内修转化倍率", zhenqi: "真气获取倍率", respawn: "怪物重生间隔倍率", drop: "怪物掉落倍率" },
    ratioDescs: { act: "每张卡收益与等额修为消耗，费用不变", livepoint: "每 100s 一步的历练转化量", faculty: "内修每分钟进度（修为等额消耗）", zhenqi: "经脉修炼真气累积速度（今日配额不变）", respawn: "怪死亡到重生的间隔（尸体停留不变）", drop: "缩放兜底与数据表掉落概率（1=标准，对之后死亡的怪生效）" },
    lootMode: "normal",
    answer: (line) => ["ok"],
    // gm state 方言桩（world gmstate.go：内存实际值九行，面板位读数「总量(基础+加成)」）；
    // 应答内容在请求时刻定格（迟到应答仍是旧值）
    stateLines: () =>
      w.stateError ? [w.stateError] : [
        "account=test001 name=岳绮丝 state=Online",
        "str=8(3+5) dex=3(3+0) ing=3(3+0) spi=3(3+0) sta=6(3+3)",
        "hp=150/162 mp=33/55 parry=98/100 rage=0/80 fp=0",
        "money=9999 official=0 gold=0 faculty=123456 hold=0",
        "scene=" + w.stateScene + " pos=" + w.statePos,
        "skills=27 neigong=6 cur=ng_wd_001 curLevel=1 facultySeed=0 buffs=2",
        "sex=2 pk=1 logic=0",
        "panel=" + w.panelText,
      ],
    // panel 段（world gmStatePanelNames 的序）：属性:总量(基础+加成)
    panelText: "MaxHP:162(122+40),MaxMP:55(40+15),MaxParry:100(100+0),MeleePower:8(3+5),ShotPower:3(3+0),MagicPower:3(3+0)," +
      "MinMeleeDamage:20(20+0),MaxMeleeDamage:35(35+0),MinShotDamage:20(20+0),MaxShotDamage:35(35+0)," +
      "PhyHit:3(3+0),MagicHit:3(3+0),Dodge:3(3+0),PhyVa:3(3+0),MagicVa:3(3+0)," +
      "PhyDef:18(18+0),MinMagicDef:1(1+0),VaDef:3(3+0),StiDef:13(0+13),JujDef:0(0+0),NegDef:0(0+0),MasDef:0(0+0)",
    // gm jingmai info 的读数行（world jingmai.go 方言）
    jingmaiInfo: 'gm jingmai %WHO%: cur=jm_a active=[jm_a,jm_b]/3 totalLevel=5 zhenqi=today 120/500 last 380 extra 20 bank 0 xuewei=7 tonics=2 wuji=81/95 bonus=StaAdd,MaxHPAdd',
  };
  // gm ratio 列全部的行（world globalratio.go 方言：key=倍率 名称 env=名:缺省 说明）
  const ratioLines = () => Object.keys(w.ratios).map((k) => k + "=" + w.ratios[k] + " " + w.ratioNotes[k] + " env=NINEYIN_" + k.toUpperCase() + "_RATIO:1 " + w.ratioDescs[k]);
  w.fetch = async (url, init = {}) => {
    if (url === "/api/gm/scenes") return w.scenesAvailable ? reply({ scenes: w.scenes }) : fail();
    if (url === "/api/players") {
      w.playersCalls += 1;
      return w.playersAvailable
        ? reply({ players: [{ account: "test001", name: "岳绮丝", state: "Online" }, { account: "test002", name: "风清扬", state: "Online" }] })
        : { ok: false, status: 503, json: async () => ({ error: "echo 127.0.0.1:15001 不可达" }) };
    }
    if (url === "/api/gm/raw") {
      const line = JSON.parse(init.body || "{}").line;
      w.posted.push(line);
      if (w.rawError) return { ok: false, status: 503, json: async () => ({ error: w.rawError }) };
      const silent = line.startsWith("gm state ") || /^gm jingmai \S+ info$/.test(line);
      if (silent) w.stateQueries.push(line);
      if (line.startsWith("gm state ")) {
        const lines = w.stateLines(); // 应答内容在请求时刻定格
        if (!w.holdNext) return reply({ lines });
        w.holdNext = false;
        return new Promise((resolve) => w.held.push(() => resolve(reply({ lines }))));
      }
      if (/^gm jingmai \S+ info$/.test(line)) return reply({ lines: [w.jingmaiInfo.replace("%WHO%", line.split(" ")[2])] });
      if (line === "gm ratio") return reply({ lines: ["gm ratio: " + Object.keys(w.ratios).length + " 项（全服热值，重启回 env）"].concat(ratioLines()) });
      if (line === "gm loot") return reply({ lines: ["gm loot: mode=" + w.lootMode + " env=NINEYIN_LOOT_MODE:normal（normal=适中偏保守 / always=必掉 / off=关闭）"] });
      const lm = /^gm loot (\S+)$/.exec(line);
      if (lm) {
        if (lm[1] === "reset") w.lootMode = "normal";
        else if (["normal", "always", "off"].includes(lm[1])) w.lootMode = lm[1];
        else return reply({ lines: ["usage: gm loot [normal|always|off|reset]"] });
        return reply({ lines: ["gm loot: mode=" + w.lootMode + " env=NINEYIN_LOOT_MODE:normal"] });
      }
      const rm = /^gm ratio ([a-z]+)(?: (\S+))?$/.exec(line);
      if (rm) {
        if (!w.ratios[rm[1]]) return reply({ lines: ["usage: gm ratio [key [倍率 0.001-1000 | reset]]（key: act livepoint faculty zhenqi respawn drop）"] });
        if (!rm[2]) return reply({ lines: ["gm ratio " + rm[1] + ": " + w.ratioNotes[rm[1]] + "=" + w.ratios[rm[1]] + "（env NINEYIN_" + rm[1].toUpperCase() + "_RATIO=1；note）"] });
        w.ratios[rm[1]] = rm[2] === "reset" ? "1" : rm[2];
        return reply({ lines: ["gm ratio " + rm[1] + ": " + w.ratioNotes[rm[1]] + "=" + w.ratios[rm[1]]] });
      }
      return reply({ lines: w.answer(line) });
    }
    return fail();
  };
  return w;
}

// mount(sub, world, appDir, { target }) 装一个 GM 子页（每次 = 全新的模块级状态）。
// target = 预先指定的目标角色（相当于从在线角色页「GM 控制台」带过来）；名单
// 是懒加载的，不打开下拉、不走到目标位的补全就不会请求 /api/players。
export async function mount(sub, world, appDir, opts = {}) {
  const ctx = installContext(appDir, { fetch: world.fetch });
  const view = new El("div");
  if (opts.target) ctx.App.gmTarget = opts.target;
  const inst = ctx.Pages.gm.mount(view, sub);
  await settle(80); // 等首读（状态快照 / 坐标 / 经脉读数）与场景表
  return { ctx, view, inst };
}

export const button = (view, label) => view.find((n) => n.tagName === "BUTTON" && n.textContent === label);
export const byPlaceholder = (view, prefix) =>
  view.collect("INPUT").find((n) => (n.attrs.placeholder || "").startsWith(prefix));
// dialogButton 对话框里的按钮（UI.confirm / UI.dialog 挂在 #dlg-root）
export const dialogButton = (ctx, label) => {
  const root = ctx.document.getElementById("dlg-root");
  return root ? root.find((n) => n.tagName === "BUTTON" && n.textContent === label) : null;
};
// consoleInput 应答输出控制台的命令输入框
export const consoleInput = (view) => byPlaceholder(view, "输入 gm 命令");

// consoleLines 应答输出区的逐行文本：命令行 = 时间戳 + "$ 命令"，应答行 = 原文。
export const consoleLines = (view) => {
  const box = view.find((n) => n._class === "logbox");
  return box.collect("DIV").filter((n) => n._class.split(" ").includes("log-line")).map((n) => n.textContent);
};
// consoleHas 命令后紧跟 world 的逐行应答（防 postJSON 把应答体 lines 丢掉的老 bug）
export const consoleHas = (view, cmd, lines) => {
  const all = consoleLines(view);
  const i = all.findIndex((l) => l.endsWith("$ " + cmd));
  return i >= 0 && lines.every((ln, k) => all[i + 1 + k] === ln);
};
