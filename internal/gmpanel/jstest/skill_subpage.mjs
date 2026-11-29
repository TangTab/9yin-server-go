// skill_subpage.mjs —— GM 测试台「武学与修炼」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 panels/test.js 的
// mount(view, "skill")：重发 View40/43/46 三个既有按钮不回归；内功点数组
// 的 gm ngpoint 命令行（逐书汇总 / 单门计算，层参留空不带）与演武倍率的
// gm actratio 命令行（设置 / 读取 / 回缺省）须与 world echo 方言
//（gmcmd.go、facultyact.go）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      含 ui.js / api.js / panels/test.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { pathToFileURL } from "node:url";
import path from "node:path";
import assert from "node:assert/strict";
import { El, installDOM } from "./fakedom.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

installDOM();

const reply = (body) => ({ ok: true, status: 200, json: async () => body });
const fail = () => ({ ok: false, status: 404, json: async () => ({}) });
const posted = []; // 全部 gm 命令行
let playersAvailable = true; // 第 4 节起 /api/players 不给数据（无目标）
globalThis.fetch = async (url, init = {}) => {
  if (url === "/api/players") {
    return playersAvailable
      ? reply({ players: [{ account: "test001", name: "岳绮丝", state: "Online" }] })
      : fail();
  }
  if (url === "/api/gm/raw") {
    const line = JSON.parse(init.body || "{}").line;
    posted.push(line);
    return reply({ lines: ["gm ok: " + line] });
  }
  return fail();
};

const testURL = pathToFileURL(path.join(appDir, "panels", "test.js")).href;
const mod = await import(testURL);
const settle = () => new Promise((r) => setTimeout(r, 20));

async function mountSkill() {
  const view = new El("div");
  mod.mount(view, "skill");
  await settle(); // 等玩家名单
  const [target] = view.collect("SELECT");
  const button = (label) => view.find((n) => n.tagName === "AX-BTN" && n.attrs.label === label);
  const byPlaceholder = (prefix) =>
    view.collect("INPUT").find((n) => (n.attrs.placeholder || "").startsWith(prefix));
  return {
    view, target, button,
    ngID: byPlaceholder("内功 configID"), ngLv: byPlaceholder("层（可空）"),
    ratio: byPlaceholder("倍率"),
    log: view.find((n) => n._class === "log-box"),
  };
}

// ---- 1. 装配：既有三按钮 + 内功点数两输入框，分组标签 ----
const ui = await mountSkill();
assert.equal(ui.target.value, "岳绮丝", "目标 = 在线名单的名字");
for (const label of ["重发武学 View40", "重发内功 View43", "重发轻功 View46", "逐书汇总（gm ngpoint）", "单门计算"]) {
  assert.ok(ui.button(label), "按钮 " + label);
}
assert.ok(ui.ngID && ui.ngLv, "内功点数输入框");
assert.ok(
  ui.view.collect("SPAN").some((n) => n._class === "group-label" && n.textContent === "内功点数"),
  "分组标签",
);

// ---- 2. 既有重发按钮不受影响 ----
await ui.button("重发内功 View43").fire("click");
await settle();
assert.equal(posted.pop(), "gm view 岳绮丝 43");

// ---- 3. 内功点数：逐书汇总零参；单门计算层参留空不带 ----
await ui.button("逐书汇总（gm ngpoint）").fire("click");
await settle();
assert.equal(posted.pop(), "gm ngpoint 岳绮丝", "逐书汇总 = 裸 gm ngpoint");
ui.ngID.value = "ng_em_005";
await ui.button("单门计算").fire("click");
await settle();
assert.equal(posted.pop(), "gm ngpoint 岳绮丝 ng_em_005", "单门：层留空不带层参");
ui.ngLv.value = "49";
await ui.button("单门计算").fire("click");
await settle();
assert.equal(posted.pop(), "gm ngpoint 岳绮丝 ng_em_005 49", "单门：带层参");
assert.ok(ui.log.textContent.includes("$ gm ngpoint 岳绮丝 ng_em_005 49\n"), "应答进应答区");
ui.ngID.value = "";
posted.length = 0;
await ui.button("单门计算").fire("click");
assert.equal(posted.length, 0, "configID 留空不发");

// ---- 4. 无目标（名单取不到）：按钮一律不发 ----
playersAvailable = false;
const bare = await mountSkill();
assert.ok(!bare.target.value, "名单取不到：无目标");
posted.length = 0;
for (const label of ["逐书汇总（gm ngpoint）", "单门计算"]) {
  await bare.button(label).fire("click");
}
await settle();
assert.equal(posted.length, 0, "无目标不发命令");

// ---- 5. 演武倍率（全服热值）：设置带倍率参、读取零参、回缺省 reset；留空不发 ----
playersAvailable = true;
const ui5 = await mountSkill();
for (const label of ["设置（gm actratio）", "读取倍率", "回缺省"]) {
  assert.ok(ui5.button(label), "按钮 " + label);
}
assert.ok(ui5.ratio && ui5.ratio.value === "1", "演武倍率输入框（缺省 1）");
ui5.ratio.value = "10";
await ui5.button("设置（gm actratio）").fire("click");
await settle();
assert.equal(posted.pop(), "gm actratio 岳绮丝 10", "设置 = 倍率原样作第三参");
ui5.ratio.value = "1.5";
await ui5.button("设置（gm actratio）").fire("click");
await settle();
assert.equal(posted.pop(), "gm actratio 岳绮丝 1.5", "小数倍率");
await ui5.button("读取倍率").fire("click");
await settle();
assert.equal(posted.pop(), "gm actratio 岳绮丝", "读取 = 裸 gm actratio");
await ui5.button("回缺省").fire("click");
await settle();
assert.equal(posted.pop(), "gm actratio 岳绮丝 reset", "回缺省 = reset");
ui5.ratio.value = "";
posted.length = 0;
await ui5.button("设置（gm actratio）").fire("click");
await settle();
assert.equal(posted.length, 0, "倍率留空不发");

console.log("all assertions passed");
process.exit(0); // mount 的玩家名单轮询 setInterval 会吊住事件循环
