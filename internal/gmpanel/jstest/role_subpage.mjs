// role_subpage.mjs —— GM「角色状态」子页回归（由 Go 测试 jstest_test.go 在 Node 可用时调起）：
//   - 状态快照格读的是 world 内存里此刻生效的值（gm state 新方言，world gmstate.go）：
//     气血 / 内力 / 招架 / 怒气是「当前 / 上限」，五维带加成位拆分，不是存档白板；
//   - 战斗面板：基础 / 加成 / 总量 三列，分「五维与资源 / 攻击 / 防御」三张表，行序跟
//     world 的 panel 段，正加成带号、负加成带号；world 以后加的位排在最后一组末尾；
//   - 旧版 world（只回存档白板、没有 panel 段）：格照出、没有的键「-」、面板表只列
//     五维并给说明；
//   - 「读状态」重读；读数失败给原因并清面板表。
import { makeWorld, mount, button, settle } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// 快照格（state-cell：.k 标签 + .v 值）的值
const cellValue = (view, k) => {
  const cell = view.find((n) => (n._class || "").split(" ")[0] === "state-cell" && n.children[0] && n.children[0].textContent === k);
  return cell ? cell.children[1].textContent : undefined;
};
// 战斗面板的三张表（.panel-cols 下的 table）→ 每表每行「属性|基础|加成|总量」
const panelTables = (view) => {
  const box = view.find((n) => n._class === "panel-cols");
  return box.collect("TABLE").map((tbl) => tbl.children[1].children.map((tr) => tr.children.map((td) => td.textContent).join("|")));
};
const panelNote = (view) => view.collect("SPAN").find((s) => (s.textContent || "").startsWith("world 没给面板读数"));

/* ================= 一、新方言：实际值快照 + 战斗面板三表 ================= */
{
  const w = makeWorld();
  const { view } = await mount("role", w, appDir, { target: "岳绮丝" });
  eq(w.stateQueries, ["gm state 岳绮丝"], "指定目标后静默首读 gm state");
  ok(!view.textContent.includes("$ gm state"), "读数不进应答输出");

  // 快照格：实际值
  eq([cellValue(view, "臂力"), cellValue(view, "身法"), cellValue(view, "内息"), cellValue(view, "罡气"), cellValue(view, "体魄")],
    ["8(3+5)", "3", "3", "3", "6(3+3)"], "五维＝总量(基础+加成)，加成为 0 只显示总量");
  eq([cellValue(view, "气血"), cellValue(view, "内力"), cellValue(view, "招架耐力"), cellValue(view, "怒气"), cellValue(view, "战意")],
    ["150/162", "33/55", "98/100", "0/80", "0"], "生存资源是 当前 / 上限");
  eq([cellValue(view, "碎银"), cellValue(view, "修为"), cellValue(view, "技能 / 内功"), cellValue(view, "当前内功"), cellValue(view, "buff"), cellValue(view, "攻击模式"), cellValue(view, "逻辑态")],
    ["9,999", "123,456", "27 / 6", "ng_wd_001 L1", "2", "1 和平", "0 常态"], "其余读数");
  eq(cellValue(view, "修为种子"), undefined, "存档建号种子不再占快照格");

  // 战斗面板三表：行序跟 world 的 panel 段，五维在前；属性名在行的悬浮提示里
  const panelBox = () => view.find((n) => n._class === "panel-cols");
  eq(panelBox().hidden, true, "战斗面板默认收起（状态快照才是常看的）");
  const t = panelTables(view);
  eq(t.length, 3, "三张表：五维与资源 / 攻击 / 防御");
  eq(t[0], [
    "臂力|3|+5|8", "内息|3|0|3", "身法|3|0|3", "罡气|3|0|3", "体魄|3|+3|6",
    "气血上限|122|+40|162", "内力上限|40|+15|55", "招架耐力上限|100|0|100",
  ], "五维与资源");
  eq(t[1], [
    "近身威力|3|+5|8", "远程威力|3|0|3", "内功威力|3|0|3",
    "最小打击伤害|20|0|20", "最大打击伤害|35|0|35", "最小内功伤害|20|0|20", "最大内功伤害|35|0|35",
    "外功命中|3|0|3", "内功命中|3|0|3", "闪避|3|0|3", "外功暴击值|3|0|3", "内功暴击值|3|0|3",
  ], "攻击");
  eq(t[2], [
    "外功防御|18|0|18", "内功防御|1|0|1", "封劲|3|0|3",
    "刚防御|0|+13|13", "柔防御|0|0|0", "阴防御|0|0|0", "阳防御|0|0|0",
  ], "防御");
  eq(panelBox().collect("TABLE")[0].children[1].children.slice(0, 2).map((tr) => tr.attrs.title),
    ["Str", "Ing"], "行的悬浮提示是属性名");
  ok(!panelNote(view), "新方言不出「没给面板读数」说明");
  // 「展开」出表、按钮变「收起」；再点收起。重读不改变展开状态
  await button(view, "展开").fire("click");
  eq([panelBox().hidden, !!button(view, "收起"), !!button(view, "展开")], [false, true, false], "展开");
  await button(view, "读状态").fire("click");
  await settle(30);
  eq(panelBox().hidden, false, "重读后仍展开");
  await button(view, "收起").fire("click");
  eq([panelBox().hidden, !!button(view, "展开")], [true, true], "收起");

  // 「读状态」重读一次
  const before = w.stateQueries.length;
  await button(view, "读状态").fire("click");
  await settle(30);
  eq(w.stateQueries.length, before + 1, "读状态重读 gm state");
}

/* ================= 二、负加成带号；world 以后加的位排到最后一组末尾 ================= */
{
  const w = makeWorld();
  w.panelText = "MaxHP:162(122+40),VaDef:3(4-1),PhyDef:18(18+0),NewThing:7(3+4)";
  w.stateLines = () => ["account=test001 name=岳绮丝 state=Online", "str=94(99-5) dex=3(3+0) ing=3(3+0) spi=3(3+0) sta=6(3+3)", "panel=" + w.panelText];
  const { view } = await mount("role", w, appDir, { target: "岳绮丝" });
  eq(cellValue(view, "臂力"), "94(99-5)", "负加成");
  const t = panelTables(view);
  eq(t[0].slice(-1), ["气血上限|122|+40|162"], "五维与资源：五维 + panel 段里的资源上限");
  eq(t[2], ["封劲|4|-1|3", "外功防御|18|0|18", "NewThing|3|+4|7"], "防御：行序跟 panel 段；负加成带号；表外的位排在最后一组末尾、没有中文名就只显示属性名");
  eq(t[1], [], "panel 段没有攻击位：空表");
}

/* ================= 三、旧版 world（只回存档白板） ================= */
{
  const w = makeWorld();
  w.stateLines = () => [
    "account=test001 name=岳绮丝 state=Online",
    "str=3 dex=3 ing=3 spi=3 sta=3",
    "hp=70 mp=40 parry=100",
    "money=9999 official=0 gold=0",
    "scene=born01 pos=1,2,3,4",
    "skills=27 neigong=6 cur=ng_wd_001 facultySeed=0",
  ];
  const { view } = await mount("role", w, appDir, { target: "岳绮丝" });
  eq([cellValue(view, "臂力"), cellValue(view, "气血"), cellValue(view, "怒气"), cellValue(view, "潜能"), cellValue(view, "逻辑态")],
    ["3", "70", "-", "-", "-"], "旧方言照出，没有的键「-」");
  const t = panelTables(view);
  eq(t[0], ["臂力|-|-|3", "内息|-|-|3", "身法|-|-|3", "罡气|-|-|3", "体魄|-|-|3"], "面板表只列五维，没有拆分");
  eq([t[1], t[2]], [[], []]);
  ok(panelNote(view) && panelNote(view).textContent.includes("旧版 world"), "说明 world 没给面板读数：" + (panelNote(view) || {}).textContent);
}

/* ================= 四、读数失败：给原因、清面板表 ================= */
{
  const w = makeWorld();
  const { view } = await mount("role", w, appDir, { target: "岳绮丝" });
  ok(panelTables(view)[1].length === 12, "先有读数");
  w.stateError = 'gm state: player "岳绮丝" not found';
  await button(view, "读状态").fire("click");
  await settle(30);
  const box = view.find((n) => n._class === "state-grid");
  ok(box.textContent.includes("not found"), "读数失败给原因：" + box.textContent.slice(0, 80));
  eq(panelTables(view).map((rows) => rows.length), [0, 0, 0], "面板表清空");
  ok(!view.textContent.includes("$ gm state"), "静默读数失败也不进应答输出");
}

console.log("all assertions passed");
process.exit(0);
