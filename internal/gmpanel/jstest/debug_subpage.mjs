// debug_subpage.mjs —— GM 控制台「调试工具」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 pages/gm.js 的 mount(view, "debug")：
// 怒气 / 移动参数两组控件生成的 gm rage / gm move 命令行，须与 world echo
// 方言（gmcmd.go）逐字对得上——命令行两端各写一份，面板拼错一个词，服务端
// 只会回用法行。环境变量：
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

// mountDebug(world, target) 装子页；target = 预先指定的目标角色（下拉懒加载）
async function mountDebug(world, target) {
  const { ctx, view } = await mount("debug", world, appDir, { target });
  await settle(40);
  const targetInput = view.find((n) => n._class.split(" ").includes("combo-in"));
  return {
    ctx, view, targetInput,
    msgId: byPlaceholder(view, "mXXX"), msgArgs: byPlaceholder(view, "int 参数"),
    rage: byPlaceholder(view, "怒气"), regen: byPlaceholder(view, "回复"),
    speed: byPlaceholder(view, "移动速度"), gravity: byPlaceholder(view, "下落重力"),
  };
}

// ---- 1. 装配：六个输入框齐全，怒气 / 移动参数带缺省值，分组标题 ----
const w = makeWorld();
const ui = await mountDebug(w, "岳绮丝");
assert.equal(ui.targetInput.value, "岳绮丝", "目标 = 预先指定的角色");
assert.equal(w.playersCalls, 0, "名单懒加载：没打开下拉不请求");
for (const [name, node] of Object.entries({
  msgId: ui.msgId, msgArgs: ui.msgArgs, rage: ui.rage, regen: ui.regen, speed: ui.speed, gravity: ui.gravity,
})) {
  assert.ok(node, "输入框 " + name);
}
assert.deepEqual([ui.rage.value, ui.regen.value, ui.speed.value, ui.gravity.value], ["100", "0", "3.9", "9.8"], "缺省值");
const titles = ui.view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
assert.ok(titles.some((t) => t.startsWith("怒气")) && titles.some((t) => t.startsWith("移动参数")), "分组标题");

// ---- 2. 原有探针不受影响 ----
ui.msgId.value = "366";
ui.msgArgs.value = "7";
await button(ui.view, "发送").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm msg 岳绮丝 366 7");
ui.msgId.value = "";
w.posted.length = 0;
await button(ui.view, "发送").fire("click");
assert.equal(w.posted.length, 0, "msgId 空不发");
await button(ui.view, "重放 ReadyFrames").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm flush 岳绮丝");

// ---- 3. 怒气：设置怒气 = 怒气值 + 自动回复/秒（留空 = 不动当前速率） ----
await button(ui.view, "设置怒气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 100 0", "缺省：设 100、回复 0");
ui.rage.value = "50";
ui.regen.value = "5";
await button(ui.view, "设置怒气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 50 5");
ui.regen.value = "";
await button(ui.view, "设置怒气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 50", "回复留空 = 不带速率参数");
ui.regen.value = "12";
await button(ui.view, "设置怒气").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 50 12", "回复速率不设上限，原样下发");
ui.regen.value = "3";
await button(ui.view, "回满").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 max 3", "回满走服务端上限");
ui.regen.value = "";
await button(ui.view, "回满").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝 max");
await button(ui.view, "读取").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm rage 岳绮丝", "裸 gm rage = 读当前值");
ui.rage.value = "";
w.posted.length = 0;
await button(ui.view, "设置怒气").fire("click");
assert.equal(w.posted.length, 0, "怒气留空不发");

// ---- 4. 移动参数：速度 / 重力各自应用，留空不发，恢复默认 ----
ui.speed.value = "25";
await button(ui.view, "应用速度").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm move 岳绮丝 speed 25");
ui.gravity.value = "30";
await button(ui.view, "应用重力").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm move 岳绮丝 gravity 30");
ui.speed.value = "";
ui.gravity.value = "";
w.posted.length = 0;
await button(ui.view, "应用速度").fire("click");
await button(ui.view, "应用重力").fire("click");
assert.equal(w.posted.length, 0, "数值留空不发");
await button(ui.view, "恢复默认").fire("click");
await settle();
assert.equal(w.posted.pop(), "gm move 岳绮丝 reset");

// ---- 5. 应答输出：命令与 world 的逐行应答进应答区 ----
assert.ok(consoleHas(ui.view, "gm rage 岳绮丝 50 5", ["ok"]), "gm rage 应答进应答区");
assert.ok(consoleHas(ui.view, "gm move 岳绮丝 speed 25", ["ok"]), "gm move 应答进应答区");

// ---- 6. 无目标（名单取不到）：新加的按钮一律不发 ----
const w6 = makeWorld();
w6.playersAvailable = false;
const bare = await mountDebug(w6);
assert.ok(!bare.targetInput.value, "未指定目标：无目标");
w6.posted.length = 0;
for (const label of ["设置怒气", "回满", "读取", "应用速度", "应用重力", "恢复默认"]) {
  assert.ok(button(bare.view, label), "按钮 " + label);
  await button(bare.view, label).fire("click");
}
await settle();
assert.equal(w6.posted.length, 0, "无目标不发命令");

console.log("all assertions passed");
process.exit(0);
