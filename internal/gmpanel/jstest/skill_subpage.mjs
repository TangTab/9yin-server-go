// skill_subpage.mjs —— GM 控制台「武学与修炼」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 pages/gm.js 的 mount(view, "skill")：
// 重发 View40/43/46 三个既有按钮不回归；内功点数已提为独立页面（ngpoint_page.mjs），
// 这里只剩入口——带着当前目标跳过去；演武倍率的 gm actratio 命令行（设置 /
// 读取 / 回缺省）须与 world echo 方言（gmcmd.go）逐字对得上；名俊 / 精修的 gm vip
// 命令行（开通续期 / 关闭 / 读数，vip.go）同；增加资源的 gm livepoint / gm faculty /
// gm jingmai zhenqi 三条命令行、读数两键与输入校验（留空 / 越界 / 小数不发）同；学习套路的
// gm skill <who> learn <套路键> [层数|max] 命令行、套路下拉（打开才取 gm bot taolus 清单、
// 静默；输入即过滤）、「已学招式」读数、没选套路 / 层数填错 / 无目标不发同。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/gm.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { makeWorld, mount, button, byPlaceholder, settle, consoleHas, consoleLines } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
// gm bot taolus 的清单行（botconfig.go gmBotTaolus 行方言）：可出数 | 不出数 | 可出招 | 不出的招
const TAOLUS = [
  "gm bot taolus: 2 个套路",
  "cs_jh_cqgf|粗浅功夫|3|1|CS_jh_cqgf02:白云盖顶,CS_jh_cqgf04:猛虎推山,CS_jh_cqgf06:拳打脚踢|CS_jh_cqgf01::锁定技",
  "cs_wd_tjj|太极剑|4|3|CS_wd_tjj04:燕子掠波,CS_wd_tjj05:蜻蜓点水,CS_wd_tjj07:太极剑舞,CS_wd_tjj08:燕子惊潭|CS_wd_tjj01:狮子摇头:锁定技,CS_wd_tjj02:天马行空:无伤害包,CS_wd_tjj03:三环套月:无伤害包",
];
const LEARN_REPLY = [
  "gm skill 岳绮丝: learn cs_jh_cqgf（粗浅功夫）4 招 → 5 层：新学 4、改层 0、已是 0（已存档）",
  "  新学 舞花坐山（CS_jh_cqgf01）L5/M16",
];
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };
// 套路下拉（UI.combo）的取控件小件（同 bot_subpage.mjs）
const comboList = (input) => input.parent.find((n) => n._class === "combo-list");
const comboPop = (input) => input.parent.find((n) => n._class === "combo-pop");
const comboMeta = (input) => input.parent.find((n) => n._class === "combo-meta");
const options = (input) => comboList(input).collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt");
const optionLabels = (input) => options(input).map((o) => o.children[0].textContent);
// pick(input, 过滤词, 下标)：打开下拉 → 过滤 → 点第 index 项
const pick = async (input, filter, index) => {
  input.fire("focus");
  await settle();
  if (filter !== undefined) {
    input.value = filter;
    input.fire("input");
  }
  const opt = options(input)[index];
  ok(opt, "下拉里有第 " + index + " 项：" + JSON.stringify(optionLabels(input)));
  opt.fire("click");
};
const click = async (view, label) => {
  const b = button(view, label);
  ok(b, "按钮：" + label);
  await b.fire("click");
  await settle();
};

// mountSkill(world, target) 装子页；target = 预先指定的目标角色（下拉懒加载）
async function mountSkill(world, target) {
  const { ctx, view } = await mount("skill", world, appDir, { target });
  await settle(40);
  const targetInput = view.find((n) => n._class.split(" ").includes("combo-in"));
  return {
    ctx, view, targetInput,
    ratio: byPlaceholder(view, "倍率"),
    lpPts: byPlaceholder(view, "历练点数"), facVal: byPlaceholder(view, "修为数量"), zqPts: byPlaceholder(view, "真气点数"),
  };
}

// ---- 1. 装配：既有三按钮 + 内功点数入口 + 增加资源三输入框五按钮，分组标题 ----
const w = makeWorld();
const ui = await mountSkill(w, "岳绮丝");
assert.equal(ui.targetInput.value, "岳绮丝", "目标 = 预先指定的角色");
assert.equal(w.playersCalls, 0, "名单懒加载：没打开下拉不请求");
for (const label of ["武学 View40", "内功 View43", "轻功 View46", "学会套路", "已学招式", "打开「内功点数」页", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉"]) {
  assert.ok(button(ui.view, label), "按钮 " + label);
}
assert.ok(ui.lpPts && ui.facVal && ui.zqPts, "增加资源三个输入框");
const titles = ui.view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
assert.ok(titles.some((t) => t.startsWith("学习套路")), "分组标题：学习套路");
assert.ok(titles.some((t) => t.startsWith("内功点数")), "分组标题");
assert.ok(titles.some((t) => t.startsWith("增加资源")), "分组标题：增加资源");
// 学习套路排在重发视图之后、增加资源之前
const order = titles.map((t) => (t.startsWith("重发视图") ? "view" : t.startsWith("学习套路") ? "learn" : t.startsWith("增加资源") ? "res" : "")).filter(Boolean);
assert.deepEqual(order.slice(0, 3), ["view", "learn", "res"], "分组顺序：重发视图 → 学习套路 → 增加资源");

// ---- 2. 既有重发按钮不受影响 ----
await button(ui.view, "内功 View43").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm view 岳绮丝 43");
await button(ui.view, "武学 View40").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm view 岳绮丝 40");
await button(ui.view, "轻功 View46").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm view 岳绮丝 46");

// ---- 3. 内功点数：已提为独立页面（不属于 GM 控制台），这里只留入口——带当前目标跳过去，不发命令 ----
{
  const goes = [];
  ui.ctx.App.go = (p) => goes.push(p);
  w.posted.length = 0;
  await button(ui.view, "打开「内功点数」页").fire("click");
  assert.equal(ui.ctx.App.ngPointLoad, "岳绮丝", "入口带着当前目标（独立页落页即载入其已学内功）");
  assert.deepEqual(goes, ["ngpoint"], "跳到独立的内功点数页");
  assert.equal(w.posted.length, 0, "入口不发 gm 命令");
  assert.ok(!byPlaceholder(ui.view, "内功 configID"), "configID / 层输入框随功能移走");
}

// ---- 3.5 增加资源：三条命令行与 world echo 方言逐字对齐；读数两键；留空 / 越界不发 ----
assert.equal(ui.lpPts.value, "100", "历练点数缺省 100");
assert.equal(ui.facVal.value, "1000000", "修为缺省 1000000");
assert.equal(ui.zqPts.value, "100000", "真气点数缺省 100000");
await button(ui.view, "增加历练").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm livepoint 岳绮丝 100", "增加历练 = gm livepoint <目标> <点数>");
ui.lpPts.value = "999";
await button(ui.view, "增加历练").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm livepoint 岳绮丝 999");
await button(ui.view, "增加修为").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm faculty 岳绮丝 1000000", "增加修为 = gm faculty <目标> <数量>");
ui.facVal.value = "5000";
await button(ui.view, "增加修为").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm faculty 岳绮丝 5000");
assert.ok(consoleHas(ui.view, "gm faculty 岳绮丝 5000", ["ok"]), "应答进应答区");
await button(ui.view, "增加真气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm jingmai 岳绮丝 zhenqi 100000", "增加真气 = gm jingmai <目标> zhenqi <点数>");
ui.zqPts.value = "88999";
await button(ui.view, "增加真气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm jingmai 岳绮丝 zhenqi 88999");
await button(ui.view, "修为 / 历练").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm livepoint 岳绮丝", "读修为 / 历练 = 裸 gm livepoint");
await button(ui.view, "真气 / 经脉").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm jingmai 岳绮丝 info", "读真气 / 经脉 = gm jingmai info");
// 留空静默不发；填了但不是 world 受理区间内的整数（0 / 负数 / 小数 / 非数字 / 超上限）
// 弹提示、同样不发。各字段上限不同：历练 999、修为 2000000000、真气 10000000。
const toasts = ui.ctx.document.getElementById("toasts");
const badCases = [
  [ui.lpPts, "增加历练", "", ""], [ui.lpPts, "增加历练", "0", "历练点数要填 1–999 的整数"],
  [ui.lpPts, "增加历练", "-1", "历练点数要填 1–999 的整数"], [ui.lpPts, "增加历练", "1.5", "历练点数要填 1–999 的整数"],
  [ui.lpPts, "增加历练", "abc", "历练点数要填 1–999 的整数"], [ui.lpPts, "增加历练", "1000", "历练点数要填 1–999 的整数"],
  [ui.facVal, "增加修为", "", ""], [ui.facVal, "增加修为", "2000000001", "修为要填 1–2000000000 的整数"],
  [ui.facVal, "增加修为", "0", "修为要填 1–2000000000 的整数"], [ui.facVal, "增加修为", "1.5", "修为要填 1–2000000000 的整数"],
  [ui.zqPts, "增加真气", "", ""], [ui.zqPts, "增加真气", "10000001", "真气点数要填 1–10000000 的整数"],
  [ui.zqPts, "增加真气", "-5", "真气点数要填 1–10000000 的整数"], [ui.zqPts, "增加真气", "x", "真气点数要填 1–10000000 的整数"],
];
for (const [inp, label, value, toast] of badCases) {
  inp.value = value;
  w.posted.length = 0;
  toasts.replaceChildren();
  await button(ui.view, label).fire("click");
  await settle();
  assert.equal(w.posted.length, 0, label + " × " + JSON.stringify(value) + " 不应发");
  assert.equal(toasts.textContent, toast, label + " × " + JSON.stringify(value) + " 的提示");
}
// 上限本身可发
ui.lpPts.value = "999";
ui.facVal.value = "2000000000";
ui.zqPts.value = "10000000";
w.posted.length = 0;
for (const label of ["增加历练", "增加修为", "增加真气"]) {
  await button(ui.view, label).fire("click");
  await settle();
}
assert.deepEqual(w.posted.splice(0), ["gm livepoint 岳绮丝 999", "gm faculty 岳绮丝 2000000000", "gm jingmai 岳绮丝 zhenqi 10000000"], "上限值照发");

// ---- 4. 无目标（名单取不到）：按钮一律不发 ----
const w4 = makeWorld();
w4.playersAvailable = false;
const bare = await mountSkill(w4);
assert.ok(!bare.targetInput.value, "未指定目标：无目标");
w4.posted.length = 0;
for (const label of ["武学 View40", "打开「内功点数」页", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉", "学会套路", "已学招式"]) {
  await button(bare.view, label).fire("click");
}
await settle();
assert.equal(w4.posted.length, 0, "无目标不发命令");

// ---- 5. 演武倍率（全服热值）：设置带倍率参、读取零参、回缺省 reset；留空不发 ----
assert.ok(ui.ratio && ui.ratio.value === "1", "演武倍率输入框（缺省 1）");
ui.ratio.value = "10";
await button(ui.view, "设置").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm actratio 岳绮丝 10", "设置 = 倍率原样作第三参");
ui.ratio.value = "1.5";
await button(ui.view, "设置").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm actratio 岳绮丝 1.5", "小数倍率");
await button(ui.view, "读取").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm actratio 岳绮丝", "读取 = 裸 gm actratio");
await button(ui.view, "回缺省").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm actratio 岳绮丝 reset", "回缺省 = reset");
ui.ratio.value = "";
w.posted.length = 0;
await button(ui.view, "设置").fire("click");
await settle();
assert.equal(w.posted.length, 0, "倍率留空不发");

// ---- 6. 名俊 / 精修：开通续期带型与天数、关闭带型与 off、读数裸命令；天数留空不发 ----
const [vipSel] = ui.view.collect("SELECT");
const vipDays = byPlaceholder(ui.view, "天数");
assert.ok(vipSel && vipSel.value === "mingjun" && vipDays.value === "30", "会员：缺省名俊 30 天");
assert.ok(titles.some((t) => t.startsWith("名俊 / 精修")), "分组标题");
await button(ui.view, "开通 / 续期").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm vip 岳绮丝 mingjun 30", "开通续期 = 型 + 天数");
vipSel.value = "jingxiu";
await button(ui.view, "关闭").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm vip 岳绮丝 jingxiu off", "关闭 = 型 + off");
await button(ui.view, "读数").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm vip 岳绮丝", "读数 = 裸 gm vip");
vipDays.value = "";
w.posted.length = 0;
await button(ui.view, "开通 / 续期").fire("click");
assert.equal(w.posted.length, 0, "天数留空不发");

// ---- 7. 学习套路（world gmskilllearn.go）：套路下拉打开才取 gm bot taolus（静默，不进
// 应答输出）、输入即过滤、选项带键与招数；层数留空＝满层（命令不带层数位）、数字 / max 照发；
// 没选套路 / 层数填错不发；「已学招式」= gm skill <目标> list ----
{
  const w7 = makeWorld();
  w7.taoluCalls = 0;
  w7.answer = (line) => {
    if (line === "gm bot taolus") {
      w7.taoluCalls += 1;
      return TAOLUS;
    }
    return line === "gm skill 岳绮丝 learn cs_jh_cqgf" ? LEARN_REPLY : ["ok"];
  };
  const { ctx, view } = await mount("skill", w7, appDir, { target: "岳绮丝" });
  const taoluIn = byPlaceholder(view, "选套路");
  const level = byPlaceholder(view, "层数");
  const toasts = () => ctx.document.getElementById("toasts");
  ok(taoluIn && level, "套路下拉与层数框");
  eq(w7.taoluCalls, 0, "没打开下拉不取套路清单");
  eq(w7.posted, [], "落页不发命令（也不静默取清单）");
  // 内容卡（.card.col）：弹层开着时带 pop-out
  const contentCard = view.find((n) => n._class.split(" ").includes("col") && n._class.split(" ").includes("card"));
  ok(!contentCard._class.split(" ").includes("pop-out"), "弹层没开：内容卡照常裁剪");
  taoluIn.fire("focus");
  await settle();
  eq(w7.taoluCalls, 1, "打开下拉才取清单（一次）");
  eq(options(taoluIn).map((o) => o.children[0].textContent + "|" + (o.children[1] ? o.children[1].textContent : "")),
    ["粗浅功夫（cs_jh_cqgf）|4 招", "太极剑（cs_wd_tjj）|7 招"], "下拉列清单：名字（键）＋招数（可出＋不出）");
  ok(comboMeta(taoluIn).textContent.includes("共 2 个套路"), "提示行：" + comboMeta(taoluIn).textContent);
  ok(contentCard._class.split(" ").includes("pop-out") && !comboPop(taoluIn).hidden, "弹层开着：内容卡放开裁剪");
  taoluIn.value = "cqgf";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["粗浅功夫（cs_jh_cqgf）"], "按键过滤");
  taoluIn.value = "太极";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["太极剑（cs_wd_tjj）"], "按名字过滤");
  ok(!consoleLines(view).some((l) => l.endsWith("$ gm bot taolus")), "取清单不进应答输出");

  // 层数留空＝满层：命令不带层数位；world 的逐行应答进应答输出
  await pick(taoluIn, "粗浅", 0);
  eq(taoluIn.value, "粗浅功夫（cs_jh_cqgf）", "选中后输入框显示名字（键）");
  ok(!contentCard._class.split(" ").includes("pop-out") && comboPop(taoluIn).hidden, "选定收起：内容卡恢复裁剪");
  const skillPosts = () => w7.posted.filter((l) => l.startsWith("gm skill "));
  await click(view, "学会套路");
  eq(skillPosts(), ["gm skill 岳绮丝 learn cs_jh_cqgf"], "层数留空 = gm skill <目标> learn <套路键>");
  ok(consoleHas(view, "gm skill 岳绮丝 learn cs_jh_cqgf", LEARN_REPLY), "命令与 world 的逐行应答进应答输出");
  level.value = "5";
  await click(view, "学会套路");
  eq(skillPosts().at(-1), "gm skill 岳绮丝 learn cs_jh_cqgf 5", "层数原样作第四参");
  level.value = " MAX ";
  await click(view, "学会套路");
  eq(skillPosts().at(-1), "gm skill 岳绮丝 learn cs_jh_cqgf max", "max 不分大小写、去空白");

  // 层数填错（0 / 负数 / 小数 / 非数字）：弹提示、不发（每轮先清提示区——提示是累积的，
  // 不清的话「上一轮的提示还在」会让断言空过）
  const toastText = () => toasts().textContent;
  const levelToast = "层数要填 ≥ 1 的整数或 max（留空＝满层）";
  for (const bad of ["0", "-1", "1.5", "abc", "五"]) {
    level.value = bad;
    const before = skillPosts().length;
    toasts().replaceChildren();
    await click(view, "学会套路");
    eq(skillPosts().length, before, "层数 " + JSON.stringify(bad) + " 不应发");
    eq(toastText(), levelToast, "层数填错的提示：" + JSON.stringify(bad));
  }
  // 换一套：命令带新套路的键
  await pick(taoluIn, "太极", 0);
  level.value = "3";
  await click(view, "学会套路");
  eq(skillPosts().at(-1), "gm skill 岳绮丝 learn cs_wd_tjj 3", "换一套：带新套路的键");
  eq(w7.taoluCalls, 1, "再打开下拉用缓存");
  // 已学招式 = gm skill <目标> list
  await click(view, "已学招式");
  eq(w7.posted.at(-1), "gm skill 岳绮丝 list", "已学招式 = gm skill <目标> list");

  // 没选套路：不发
  const w7b = makeWorld();
  w7b.answer = (line) => (line === "gm bot taolus" ? TAOLUS : ["ok"]);
  const bare7 = await mount("skill", w7b, appDir, { target: "岳绮丝" });
  await click(bare7.view, "学会套路");
  eq(w7b.posted, [], "没选套路不发");
  assert.ok(bare7.ctx.document.getElementById("toasts").textContent.includes("先选一套套路"), "提示先选套路");

  // 清单取不到（旧版 world 不认 gm bot taolus）：提示行给原因，仍能手发命令
  const w7c = makeWorld();
  w7c.answer = (line) => (line === "gm bot taolus" ? ["usage: gm <state|set|…> <who> [args]"] : ["ok"]);
  const old7 = await mount("skill", w7c, appDir, { target: "岳绮丝" });
  const oldIn = byPlaceholder(old7.view, "选套路");
  oldIn.fire("focus");
  await settle();
  ok(comboMeta(oldIn).textContent.includes("world 不认 gm bot taolus"), "清单取不到：提示行给原因：" + comboMeta(oldIn).textContent);
  eq(optionLabels(oldIn), [], "没有可选项");
}

console.log("all assertions passed");
process.exit(0);
