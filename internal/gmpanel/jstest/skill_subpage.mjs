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
// 静默；输入即过滤）、「已学招式」读数、没选套路 / 层数填错 / 无目标不发同；套路清单按武器
// 类型分类（第 7 列：分组头＋武器下拉筛选＋副标；旧版 world 的 6 列不分组）；赋予内功的
// gm neigong <who> learn <书号> [层数|max] 命令行、内功下拉（gm ngbooks 目录按门派分类：分组头＋
// 门派下拉筛选＋副标）、「已学内功」读数、没选内功 / 层数填错 / 无目标不发同。环境变量：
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
// subLabels 选项的副标（武器类型 · 招数；没有副标给空）；heads 下拉里的分组头文字（组名＋几项）
const subLabels = (input) => options(input).map((o) => (o.children[1] ? o.children[1].textContent : ""));
const heads = (input) => comboList(input).collect("DIV").filter((n) => n._class === "combo-head").map((n) => n.textContent);
// weaponSel 「学习套路」行的武器类型下拉；sectSelOf 「赋予内功」行的门派下拉
const weaponSel = (view) => view.collect("SELECT").find((n) => n.attrs["aria-label"] === "武器类型");
const sectSelOf = (view) => view.collect("SELECT").find((n) => n.attrs["aria-label"] === "门派");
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
for (const label of ["武学 View40", "内功 View43", "轻功 View46", "学会套路", "已学招式", "赋予内功", "已学内功", "打开「内功点数」页", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉"]) {
  assert.ok(button(ui.view, label), "按钮 " + label);
}
assert.ok(ui.lpPts && ui.facVal && ui.zqPts, "增加资源三个输入框");
const titles = ui.view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
assert.ok(titles.some((t) => t.startsWith("学习套路")), "分组标题：学习套路");
assert.ok(titles.some((t) => t.startsWith("赋予内功")), "分组标题：赋予内功");
assert.ok(titles.some((t) => t.startsWith("内功点数")), "分组标题");
assert.ok(titles.some((t) => t.startsWith("增加资源")), "分组标题：增加资源");
// 学习套路、赋予内功排在重发视图之后、增加资源之前
const order = titles.map((t) => (t.startsWith("重发视图") ? "view" : t.startsWith("学习套路") ? "learn" : t.startsWith("赋予内功") ? "ng" : t.startsWith("增加资源") ? "res" : "")).filter(Boolean);
assert.deepEqual(order.slice(0, 4), ["view", "learn", "ng", "res"], "分组顺序：重发视图 → 学习套路 → 赋予内功 → 增加资源");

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
for (const label of ["武学 View40", "打开「内功点数」页", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉", "学会套路", "已学招式", "赋予内功", "已学内功"]) {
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
//（「学习套路」行的武器下拉排在会员型下拉前头，会员型按它的选项认）
const vipSel = ui.view.collect("SELECT").find((s) => s.options.some((o) => o.value === "jingxiu"));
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
  // 旧版 world 的 6 列清单（上面的 TAOLUS，w7b 那套）：没有武器类型——选项不带武器、不分组，
  // 武器下拉只有「武器：全部」
  const old6In = byPlaceholder(bare7.view, "选套路");
  old6In.fire("focus");
  await settle();
  eq(weaponSel(bare7.view).options.map((o) => o.value), [""], "旧版 world：武器下拉只有全部武器");
  eq(heads(old6In), [], "旧版 world：没有分组头");
  eq(subLabels(old6In), ["4 招", "7 招"], "旧版 world：选项不带武器");
}

// ---- 7d. 学习套路的武器类型分类（world botconfig.go 的第 7 列）：下拉里同类连着、前面插
// 分组头（组名＋本组几项）；武器下拉把清单收到一类（多兵器的套路每类都算），提示行计数跟着
// 变、不重取清单；输入过滤时不分组头、能按武器名过滤；重取清单后选着的武器类型没了回
// 「武器：全部」 ----
{
  const w7d = makeWorld();
  w7d.taoluCalls = 0;
  let list = [
    "gm bot taolus: 4 个套路",
    "cs_sl_djgq|太祖长拳|3|1|CS_sl_djgq02:拨草寻蛇,CS_sl_djgq03:抢侄问路,CS_sl_djgq04:扎衣取势|CS_sl_djgq01::锁定技|徒手",
    "cs_tm_jsc|金蛇刺|2|1|CS_tm_jsc01:金蛇吐信,CS_tm_jsc02:拨草寻蛇|CS_tm_jsc03::锁定技|匕首/暗器",
    "cs_wd_tjj|太极剑|4|3|CS_wd_tjj04:燕子掠波,CS_wd_tjj05:蜻蜓点水,CS_wd_tjj07:太极剑舞,CS_wd_tjj08:燕子惊潭|CS_wd_tjj01:狮子摇头:锁定技,CS_wd_tjj02:天马行空:无伤害包,CS_wd_tjj03:三环套月:无伤害包|单剑",
    "cs_jh_dgjj|无我剑诀|1|0|CS_jh_dgjj02:挑灯看剑||单剑",
  ];
  w7d.answer = (line) => (line === "gm bot taolus" ? (w7d.taoluCalls += 1, list) : ["ok"]);
  const { view } = await mount("skill", w7d, appDir, { target: "岳绮丝" });
  const taoluIn = byPlaceholder(view, "选套路");
  const sel = weaponSel(view);
  eq(sel.options.map((o) => o.textContent), ["武器：全部"], "清单没取之前武器下拉只有武器：全部");
  taoluIn.fire("focus");
  await settle();
  eq(w7d.taoluCalls, 1, "打开下拉取一次清单");
  // 组序按主武器的首见序（与分组头同序）：只作副武器出现的「暗器」排在最后，不插在匕首和单剑之间
  eq(sel.options.map((o) => [o.value, o.textContent]), [["", "武器：全部"], ["徒手", "武器：徒手（1）"], ["匕首", "武器：匕首（1）"], ["单剑", "武器：单剑（2）"], ["暗器", "武器：暗器（1）"]],
    "武器下拉：清单里出现过的类型各几套（主武器序；多兵器的金蛇刺在匕首、暗器各记一次）");
  eq(optionLabels(taoluIn), ["太祖长拳（cs_sl_djgq）", "金蛇刺（cs_tm_jsc）", "太极剑（cs_wd_tjj）", "无我剑诀（cs_jh_dgjj）"], "选项照清单序（world 已按主武器排）");
  eq(subLabels(taoluIn), ["徒手 · 4 招", "匕首/暗器 · 3 招", "单剑 · 7 招", "单剑 · 1 招"], "选项副标：武器类型（主武器在前）＋招数");
  eq(heads(taoluIn), ["徒手1 项", "匕首1 项", "单剑2 项"], "同类选项前插分组头（组名＋本组几项；按主武器分，金蛇刺归匕首）");
  ok(comboMeta(taoluIn).textContent.includes("共 4 个套路"), "没筛武器：提示行计数是全量：" + comboMeta(taoluIn).textContent);

  // 武器下拉收到一类：不重取清单，选项与计数跟着变
  taoluIn.fire("blur");
  sel.value = "单剑";
  sel.fire("change");
  eq(w7d.taoluCalls, 1, "筛武器不重取清单");
  eq(optionLabels(taoluIn), ["太极剑（cs_wd_tjj）", "无我剑诀（cs_jh_dgjj）"], "单剑：只列单剑套路");
  eq(heads(taoluIn), ["单剑2 项"], "筛武器后组名照旧");
  ok(comboMeta(taoluIn).textContent.includes("共 2 / 4 个套路"), "筛过武器的计数：「共 几 / 共几」：" + comboMeta(taoluIn).textContent);
  sel.value = "暗器";
  sel.fire("change");
  eq(optionLabels(taoluIn), ["金蛇刺（cs_tm_jsc）"], "暗器：多兵器的套路在它用到的每一类下都列");
  eq(heads(taoluIn), ["匕首1 项"], "分组头按主武器，不跟筛选");
  // 筛着武器学会：发的是选中的那套
  taoluIn.fire("focus");
  await settle();
  await pick(taoluIn, undefined, 0);
  eq(taoluIn.value, "金蛇刺（cs_tm_jsc）", "筛武器后能选");
  await button(view, "学会套路").fire("click");
  await settle();
  eq(w7d.posted.filter((l) => l.startsWith("gm skill ")), ["gm skill 岳绮丝 learn cs_tm_jsc"], "筛着武器学会：命令带选中的套路键");

  // 输入过滤：能按武器名过滤（进 search 文本）；过滤时不插分组头
  taoluIn.fire("blur");
  sel.value = "";
  sel.fire("change");
  eq(optionLabels(taoluIn).length, 4, "回全部武器：四套都在");
  ok(comboMeta(taoluIn).textContent.includes("共 4 个套路"), "回全部武器：计数回全量");
  taoluIn.value = "暗器";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["金蛇刺（cs_tm_jsc）"], "输入武器名也能过滤");
  eq(heads(taoluIn), [], "输入过滤时不分组头");
  taoluIn.value = "剑";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["太极剑（cs_wd_tjj）", "无我剑诀（cs_jh_dgjj）"], "输入过滤照旧按名字 / 键");
  eq(heads(taoluIn), [], "输入过滤时不分组头（多组命中也不插）");

  // 选中的套路被武器筛选筛掉：再打开没有高亮项，Enter 只收起、不换成筛出来的别的套路
  taoluIn.fire("blur");
  sel.value = "";
  sel.fire("change");
  await pick(taoluIn, "太极", 0);
  eq(taoluIn.value, "太极剑（cs_wd_tjj）", "先选中太极剑（输入框显示名字（键））");
  sel.value = "暗器";
  sel.fire("change");
  eq(optionLabels(taoluIn), ["金蛇刺（cs_tm_jsc）"], "太极剑被暗器筛掉");
  taoluIn.fire("focus");
  await settle();
  taoluIn.fire("keydown", { key: "Enter" });
  eq(taoluIn.value, "太极剑（cs_wd_tjj）", "Enter 不把选中的换成筛出来的别的套路");
  ok(comboPop(taoluIn).hidden, "Enter 只收起");

  // 重取清单（刷新）：选着的武器类型没了就回「武器：全部」；选项按新清单重排
  list = [
    "gm bot taolus: 2 个套路",
    "cs_gb_ksbf|哭丧棒法|1|0|CS_gb_ksbf01:杖打狗||短棍",
    "cs_sl_djgq|太祖长拳|3|1|CS_sl_djgq02:拨草寻蛇|CS_sl_djgq01::锁定技|徒手",
  ];
  taoluIn.fire("blur");
  sel.value = "暗器";
  sel.fire("change");
  const refresh = comboMeta(taoluIn).find((n) => n._class === "link");
  await refresh.fire("click");
  await settle();
  eq(w7d.taoluCalls, 2, "刷新重取清单");
  eq(sel.value, "", "选着的武器类型没了：回全部武器");
  eq(sel.options.map((o) => [o.value, o.textContent]), [["", "武器：全部"], ["短棍", "武器：短棍（1）"], ["徒手", "武器：徒手（1）"]], "武器下拉按新清单重填");
  taoluIn.fire("focus"); // 再打开看新清单（打开＝看全量）
  await settle();
  eq(w7d.taoluCalls, 2, "再打开用缓存");
  eq(optionLabels(taoluIn), ["哭丧棒法（cs_gb_ksbf）", "太祖长拳（cs_sl_djgq）"], "选项按新清单");
  eq(heads(taoluIn), ["短棍1 项", "徒手1 项"], "分组头跟着新清单");
}

// ---- 8. 赋予内功（world gmneigong.go）：内功下拉打开才取 gm ngbooks（静默，不进应答输出）、
// 内功按门派分类（world 的目录序 门派 → 势力 → 江湖：同一家的连着、前面插分组头；副标＝门派 ·
// 满层 · 阴阳太极）；行首的门派下拉把清单收到一家（各家几门，按 门派 / 势力 / 江湖 分组）、
// 不重取目录；输入能按门派名过滤（过滤时不插分组头）；层数留空＝满层（命令不带层数位）、
// 数字 / max 照发、填错不发；没选内功不发；「已学内功」= gm neigong <目标> list；目录取不到
// （旧版 world）提示行给原因 ----
{
  let list = [
    "gm ngbooks: 5 门（江湖×2=major）",
    "ng_sl_001|易筋经|ng_sl|少林|门派|阴|30|0|7,8",
    "ng_wd_001|两仪护心功|ng_wd|武当|门派|阴|36|0|7,8",
    "ng_wd_002|纯阳无极功|ng_wd|武当|门派|阳|36|0|7,8",
    "ng_bg_001|大巧若拙经|ng_bg|长乐坊|势力|-|10|0|1,2",
    "ng_jh_001|坐忘功|ng_jh|江湖|江湖|阴|36|0|7,8",
  ];
  const GRANT_REPLY = ["gm neigong 岳绮丝: learn 两仪护心功（ng_wd_001）新学 L36/M36（满层；已存档）"];
  const w8 = makeWorld();
  w8.ngCalls = 0;
  w8.answer = (line) => {
    if (line === "gm ngbooks") {
      w8.ngCalls += 1;
      return list;
    }
    return line === "gm neigong 岳绮丝 learn ng_wd_001" ? GRANT_REPLY : ["ok"];
  };
  const { ctx, view } = await mount("skill", w8, appDir, { target: "岳绮丝" });
  const ngIn = byPlaceholder(view, "选内功");
  const ngLevel = view.collect("INPUT").find((n) => n.attrs["aria-label"] === "内功层数");
  const sel = sectSelOf(view);
  const toasts8 = () => ctx.document.getElementById("toasts");
  ok(ngIn && ngLevel && sel, "内功下拉、层数框、门派下拉");
  eq(w8.ngCalls, 0, "没打开下拉不取内功目录");
  eq(w8.posted, [], "落页不发命令（也不静默取目录）");
  eq(sel.options.map((o) => o.textContent), ["门派：全部"], "目录没取之前门派下拉只有门派：全部");
  ngIn.fire("focus");
  await settle();
  eq(w8.ngCalls, 1, "打开下拉才取目录（一次）");
  eq(optionLabels(ngIn), ["易筋经（ng_sl_001）", "两仪护心功（ng_wd_001）", "纯阳无极功（ng_wd_002）", "大巧若拙经（ng_bg_001）", "坐忘功（ng_jh_001）"], "选项照目录序（门派 → 势力 → 江湖，同一家连着）");
  eq(heads(ngIn), ["少林1 项", "武当2 项", "长乐坊1 项", "江湖1 项"], "内功按门派分类：同一家的前面插分组头（门派 / 势力名＋本组几门）");
  eq(subLabels(ngIn), ["少林 · 满层 30 · 阴", "武当 · 满层 36 · 阴", "武当 · 满层 36 · 阳", "长乐坊 · 满层 10", "江湖 · 满层 36 · 阴"], "选项副标：门派 · 满层 · 阴阳太极（没归阵营的不带）");
  ok(comboMeta(ngIn).textContent.includes("共 5 门内功"), "提示行：" + comboMeta(ngIn).textContent);
  eq(sel.collect("OPTGROUP").map((g) => g.attrs.label), ["门派", "势力", "江湖"], "门派下拉按 门派 / 势力 / 江湖 分组");
  eq(sel.options.map((o) => [o.value, o.textContent]), [["", "门派：全部"], ["ng_sl", "门派：少林（1）"], ["ng_wd", "门派：武当（2）"], ["ng_bg", "门派：长乐坊（1）"], ["ng_jh", "门派：江湖（1）"]], "门派下拉：各家几门");
  ok(!consoleLines(view).some((l) => l.endsWith("$ gm ngbooks")), "取目录不进应答输出");

  // 门派下拉收到一家：不重取目录，选项与计数跟着变；分组头照旧
  ngIn.fire("blur");
  sel.value = "ng_wd";
  sel.fire("change");
  eq(w8.ngCalls, 1, "筛门派不重取目录");
  eq(optionLabels(ngIn), ["两仪护心功（ng_wd_001）", "纯阳无极功（ng_wd_002）"], "武当：只列武当的内功");
  eq(heads(ngIn), ["武当2 项"], "筛门派后分组头照旧");
  ok(comboMeta(ngIn).textContent.includes("共 2 / 5 门内功"), "筛过门派的计数：「共 几 / 共几」：" + comboMeta(ngIn).textContent);

  // 筛着门派赋予：发的是选中的书号；层数留空＝满层（命令不带层数位）；world 的逐行应答进应答输出
  ngIn.fire("focus");
  await settle();
  await pick(ngIn, undefined, 0);
  eq(ngIn.value, "两仪护心功（ng_wd_001）", "筛门派后能选");
  const ngPosts = () => w8.posted.filter((l) => l.startsWith("gm neigong "));
  await click(view, "赋予内功");
  eq(ngPosts(), ["gm neigong 岳绮丝 learn ng_wd_001"], "层数留空 = gm neigong <目标> learn <书号>");
  ok(consoleHas(view, "gm neigong 岳绮丝 learn ng_wd_001", GRANT_REPLY), "命令与 world 的逐行应答进应答输出");
  ngLevel.value = "12";
  await click(view, "赋予内功");
  eq(ngPosts().at(-1), "gm neigong 岳绮丝 learn ng_wd_001 12", "层数原样作第四参");
  ngLevel.value = " MAX ";
  await click(view, "赋予内功");
  eq(ngPosts().at(-1), "gm neigong 岳绮丝 learn ng_wd_001 max", "max 不分大小写、去空白");
  // 层数填错（0 / 负数 / 小数 / 非数字）：弹提示、不发（每轮先清提示区——提示是累积的）；
  // 学习套路的层数框是另一个框，不受这里填的值影响
  for (const bad of ["0", "-3", "2.5", "abc"]) {
    ngLevel.value = bad;
    const before = ngPosts().length;
    toasts8().replaceChildren();
    await click(view, "赋予内功");
    eq(ngPosts().length, before, "层数 " + JSON.stringify(bad) + " 不应发");
    eq(toasts8().textContent, "层数要填 ≥ 1 的整数或 max（留空＝满层）", "层数填错的提示：" + JSON.stringify(bad));
  }
  ngLevel.value = "";
  await click(view, "学会套路");
  ok(toasts8().textContent.includes("先选一套套路"), "两个层数框各是各的：学习套路这边没选套路");

  // 输入过滤：能按门派名过滤（进检索文本）；过滤时不插分组头
  ngIn.fire("blur");
  sel.value = "";
  sel.fire("change");
  eq(optionLabels(ngIn).length, 5, "回全部门派：五门都在");
  ok(comboMeta(ngIn).textContent.includes("共 5 门内功"), "回全部门派：计数回全量");
  ngIn.value = "长乐坊";
  ngIn.fire("input");
  eq(optionLabels(ngIn), ["大巧若拙经（ng_bg_001）"], "输入门派名也能过滤");
  eq(heads(ngIn), [], "输入过滤时不分组头");
  ngIn.value = "功";
  ngIn.fire("input");
  eq(optionLabels(ngIn), ["两仪护心功（ng_wd_001）", "纯阳无极功（ng_wd_002）", "坐忘功（ng_jh_001）"], "输入过滤照旧按书名 / 书号（名字里没有这个字的不列）");
  eq(heads(ngIn), [], "输入过滤时不分组头（多组命中也不插）");

  // 选中的内功被门派筛选筛掉：再打开没有高亮项，Enter 只收起、不换成筛出来的别的内功
  ngIn.fire("blur");
  sel.value = "";
  sel.fire("change");
  await pick(ngIn, "易筋", 0);
  eq(ngIn.value, "易筋经（ng_sl_001）", "先选中易筋经");
  sel.value = "ng_jh";
  sel.fire("change");
  eq(optionLabels(ngIn), ["坐忘功（ng_jh_001）"], "易筋经被「江湖」筛掉");
  ngIn.fire("focus");
  await settle();
  ngIn.fire("keydown", { key: "Enter" });
  eq(ngIn.value, "易筋经（ng_sl_001）", "Enter 不把选中的换成筛出来的别的内功");
  ok(comboPop(ngIn).hidden, "Enter 只收起");
  ngLevel.value = "5";
  await click(view, "赋予内功");
  eq(ngPosts().at(-1), "gm neigong 岳绮丝 learn ng_sl_001 5", "筛着别的门派时发的仍是选中的那门");

  // 重取目录（刷新）：门派下拉按新目录重填，选着的门派没了就回「门派：全部」
  ngIn.fire("blur");
  sel.value = "ng_bg";
  sel.fire("change");
  list = ["gm ngbooks: 2 门（江湖×2=major）", "ng_sl_001|易筋经|ng_sl|少林|门派|阴|30|0|7,8", "ng_em_001|气桩功|ng_em|峨眉|门派|阴|36|0|7,8"];
  const refresh8 = comboMeta(ngIn).find((n) => n._class === "link");
  await refresh8.fire("click");
  await settle();
  eq(w8.ngCalls, 2, "刷新重取目录");
  eq(sel.value, "", "选着的门派没了：回门派：全部");
  eq(sel.options.map((o) => [o.value, o.textContent]), [["", "门派：全部"], ["ng_sl", "门派：少林（1）"], ["ng_em", "门派：峨眉（1）"]], "门派下拉按新目录重填");
  eq(sel.collect("OPTGROUP").map((g) => g.attrs.label), ["门派"], "分组跟着新目录");

  // 没选内功：不发；「已学内功」= gm neigong <目标> list
  const w8b = makeWorld();
  w8b.answer = (line) => (line === "gm ngbooks" ? list : ["ok"]);
  const bare8 = await mount("skill", w8b, appDir, { target: "岳绮丝" });
  await click(bare8.view, "赋予内功");
  eq(w8b.posted, [], "没选内功不发");
  assert.ok(bare8.ctx.document.getElementById("toasts").textContent.includes("先选一门内功"), "提示先选内功");
  await click(bare8.view, "已学内功");
  eq(w8b.posted.at(-1), "gm neigong 岳绮丝 list", "已学内功 = gm neigong <目标> list");

  // 目录取不到（旧版 world 不认 gm ngbooks）：提示行给原因，门派下拉只有「门派：全部」
  const w8c = makeWorld();
  w8c.answer = (line) => (line === "gm ngbooks" ? ["usage: gm <state|set|…> <who> [args]"] : ["ok"]);
  const old8 = await mount("skill", w8c, appDir, { target: "岳绮丝" });
  const oldIn = byPlaceholder(old8.view, "选内功");
  oldIn.fire("focus");
  await settle();
  ok(comboMeta(oldIn).textContent.includes("world 不认 gm ngbooks"), "目录取不到：提示行给原因：" + comboMeta(oldIn).textContent);
  eq(optionLabels(oldIn), [], "没有可选项");
  eq(sectSelOf(old8.view).options.map((o) => o.value), [""], "目录没取到：门派下拉只有门派：全部");
}

console.log("all assertions passed");
process.exit(0);
