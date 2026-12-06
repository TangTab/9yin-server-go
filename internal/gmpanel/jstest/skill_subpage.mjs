// skill_subpage.mjs —— GM 控制台「武学与修炼」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 pages/gm.js 的 mount(view, "skill")：
// 重发 View40/43/46 三个既有按钮不回归；内功点数的 gm ngpoint 命令行（逐书
// 汇总 / 单门计算，层参留空不带）与演武倍率的 gm actratio 命令行（设置 /
// 读取 / 回缺省）须与 world echo 方言（gmcmd.go）逐字对得上；名俊 / 精修的 gm vip
// 命令行（开通续期 / 关闭 / 读数，vip.go）同；增加资源的 gm livepoint / gm faculty /
// gm jingmai zhenqi 三条命令行、读数两键与输入校验（留空 / 越界 / 小数不发）同。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/gm.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { makeWorld, mount, button, byPlaceholder, settle, consoleHas } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

// mountSkill(world, target) 装子页；target = 预先指定的目标角色（下拉懒加载）
async function mountSkill(world, target) {
  const { ctx, view } = await mount("skill", world, appDir, { target });
  await settle(40);
  const targetInput = view.find((n) => n._class.split(" ").includes("combo-in"));
  return {
    ctx, view, targetInput,
    ngID: byPlaceholder(view, "内功 configID"), ngLv: byPlaceholder(view, "层"),
    ratio: byPlaceholder(view, "倍率"),
    lpPts: byPlaceholder(view, "历练点数"), facVal: byPlaceholder(view, "修为数量"), zqPts: byPlaceholder(view, "真气点数"),
  };
}

// ---- 1. 装配：既有三按钮 + 内功点数两输入框 + 增加资源三输入框五按钮，分组标题 ----
const w = makeWorld();
const ui = await mountSkill(w, "岳绮丝");
assert.equal(ui.targetInput.value, "岳绮丝", "目标 = 预先指定的角色");
assert.equal(w.playersCalls, 0, "名单懒加载：没打开下拉不请求");
for (const label of ["武学 View40", "内功 View43", "轻功 View46", "逐书汇总", "计算", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉"]) {
  assert.ok(button(ui.view, label), "按钮 " + label);
}
assert.ok(ui.ngID && ui.ngLv, "内功点数输入框");
assert.ok(ui.lpPts && ui.facVal && ui.zqPts, "增加资源三个输入框");
const titles = ui.view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
assert.ok(titles.some((t) => t.startsWith("内功点数")), "分组标题");
assert.ok(titles.some((t) => t.startsWith("增加资源")), "分组标题：增加资源");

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

// ---- 3. 内功点数：逐书汇总零参；单门计算层参留空不带 ----
await button(ui.view, "逐书汇总").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm ngpoint 岳绮丝", "逐书汇总 = 裸 gm ngpoint");
ui.ngID.value = "ng_em_005";
await button(ui.view, "计算").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm ngpoint 岳绮丝 ng_em_005", "单门：层留空不带层参");
ui.ngLv.value = "49";
await button(ui.view, "计算").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm ngpoint 岳绮丝 ng_em_005 49", "单门：带层参");
assert.ok(consoleHas(ui.view, "gm ngpoint 岳绮丝 ng_em_005 49", ["ok"]), "应答进应答区");
ui.ngID.value = "";
w.posted.length = 0;
await button(ui.view, "计算").fire("click");
assert.equal(w.posted.length, 0, "configID 留空不发");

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
for (const label of ["武学 View40", "逐书汇总", "计算", "增加历练", "增加修为", "增加真气", "修为 / 历练", "真气 / 经脉"]) {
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

console.log("all assertions passed");
process.exit(0);
