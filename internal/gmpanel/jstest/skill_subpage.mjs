// skill_subpage.mjs —— GM 控制台「武学与修炼」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 pages/gm.js 的 mount(view, "skill")：
// 重发 View40/43/46 三个既有按钮不回归；内功点数的 gm ngpoint 命令行（逐书
// 汇总 / 单门计算，层参留空不带）与演武倍率的 gm actratio 命令行（设置 /
// 读取 / 回缺省）须与 world echo 方言（gmcmd.go）逐字对得上；名俊 / 精修的 gm vip
// 命令行（开通续期 / 关闭 / 读数，vip.go）同。环境变量：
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
  };
}

// ---- 1. 装配：既有三按钮 + 内功点数两输入框，分组标题 ----
const w = makeWorld();
const ui = await mountSkill(w, "岳绮丝");
assert.equal(ui.targetInput.value, "岳绮丝", "目标 = 预先指定的角色");
assert.equal(w.playersCalls, 0, "名单懒加载：没打开下拉不请求");
for (const label of ["武学 View40", "内功 View43", "轻功 View46", "逐书汇总", "计算"]) {
  assert.ok(button(ui.view, label), "按钮 " + label);
}
assert.ok(ui.ngID && ui.ngLv, "内功点数输入框");
const titles = ui.view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
assert.ok(titles.some((t) => t.startsWith("内功点数")), "分组标题");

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

// ---- 4. 无目标（名单取不到）：按钮一律不发 ----
const w4 = makeWorld();
w4.playersAvailable = false;
const bare = await mountSkill(w4);
assert.ok(!bare.targetInput.value, "未指定目标：无目标");
w4.posted.length = 0;
for (const label of ["武学 View40", "逐书汇总", "计算"]) {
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
