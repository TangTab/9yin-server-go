// clone_subpage.mjs —— 「副本」子页逻辑回归（由 Go 测试 jstest_test.go 在
// Node 可用时调起）：最小假 DOM + fetch 桩，真跑 pages/clone.js 的 mount(view)。
// 断言 gm clone / gm clone anchor 命令行与 world echo 方言（clonescene.go /
// cloneanchor.go）逐字对得上；空输入不发；目标缺省取 GM 控制台所选；副本是
// 下拉（选项 = gm clone list 应答，难度档随所选副本）。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/*.js
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { El, installContext } from "./fakedom.mjs";
import { makeWorld, settle, button, byPlaceholder } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

// mountClone(w, target) 新上下文（全新的模块级状态）里装副本页。target = 先在
// GM 控制台选定的目标（副本页的目标缺省取它）。
async function mountClone(world, target) {
  const ctx = installContext(appDir, { fetch: world.fetch });
  if (target) {
    ctx.Pages.gm.mount(new El("div"), "mail").setTarget(target); // mail 子页没有首读
    await settle();
    world.posted.length = 0; // 选目标触发的 gm state 不算副本页的
  }
  const view = new El("div");
  ctx.Pages.clone.mount(view);
  await settle(60);
  return { ctx, view };
}

const input = (view, prefix) => byPlaceholder(view, prefix);
const posted = (w) => { const p = w.posted.slice(); w.posted.length = 0; return p; };
const toasts = (ctx) => ctx.document.getElementById("toasts");
const sel = (view, label) => view.collect("SELECT").find((n) => n.attrs["aria-label"] === label);
const vals = (select) => select.options.map((o) => o.value);
const texts = (select) => select.options.map((o) => o.textContent);
// 门槛读数行（实例操作工具条下那行 hint）
const gateOf = (view) => view.collect("DIV").find((n) => n._class === "hint" && /^(档|没有入口门)/.test(n.textContent));

// world 桩：gm clone x list 的应答（clonescene.go list 分支方言，echocli 已剥前导 >；
// 顺序故意打乱——world 的目录序是 Go map 序，前端要自己按基名排）。
const LIST = [
  "prison01 死牢 [无入口门]",
  "clone021 青云堡",
  "  档1 门槛36 关数3 → 关:关 clone021_231 的 Boss bossclone021001 无来处（不在摆放、无补位行）",
  "  档2 门槛200 关数6 → 关:该档未开放（cloneinfo 门槛 200）",
  "  档3 门槛56 关数7 → 开",
  "clone003 暮色之村",
  "  档1 门槛11 关数5 → 开",
  "  档2 门槛200 关数5 → 关:该档未开放（cloneinfo 门槛 200）",
  "（实例表：gm clone <who> insts）",
];
const withList = (w) => { w.answer = (line) => (line === "gm clone x list" ? LIST : ["ok"]); return w; };

// ---- 1. 装配：首读一份清单同时进输出区和下拉；GM 控制台没选目标 → 目标为空 ----
const w = withList(makeWorld());
const ui = await mountClone(w);
assert.deepEqual(posted(w), ["gm clone x list"], "装配首读 gm clone x list（同一份应答填下拉，不重发）");
const who = input(ui.view, "目标角色名");
assert.equal(who.value, "", "GM 控制台没选目标 → 目标为空");
const [baseSel, lvSel, aBaseSel] = [sel(ui.view, "副本"), sel(ui.view, "难度"), sel(ui.view, "副本（补位表）")];
assert.deepEqual(vals(baseSel), ["clone003", "clone021", "prison01"], "基名下拉 = 清单按基名排序");
assert.deepEqual(texts(baseSel), ["clone003 暮色之村", "clone021 青云堡", "prison01 死牢（无入口门）"], "选项文字：基名＋名称，无入口门标注");
assert.equal(baseSel.value, "clone003", "缺省首项");
assert.deepEqual(vals(aBaseSel), ["clone003", "clone021", "prison01"], "补位表的基名下拉同一份选项");
assert.deepEqual([lvSel.value, ...texts(lvSel)], ["1", "难度1", "难度2（关）"], "难度档 = 该副本有关链的档，缺省首个开放的档");
assert.ok(!input(ui.view, "基名"), "基名不再是手填输入框");

// ---- 2. 换副本：难度档跟着换；都不开放之外的缺省 = 首个开放的档；门槛读数行 ----
baseSel.value = "clone021";
baseSel.fire("change");
assert.deepEqual([lvSel.value, ...texts(lvSel)], ["3", "难度1（关）", "难度2（关）", "难度3"], "clone021：档 1 / 2 关着仍可选，缺省落到开放的档 3");
const gate = gateOf(ui.view);
assert.ok(gate, "门槛读数行");
assert.equal(gate.hidden, false, "选了副本：读数行可见");
assert.equal(gate.textContent, "档3 · 门槛56 · 7 关 · 开");
baseSel.value = "prison01";
baseSel.fire("change");
assert.deepEqual(vals(lvSel), ["1", "2", "3", "4"], "没有关链的副本：难度下拉回退四档");
assert.equal(gate.textContent, "没有入口门落点：面板进不了（gm clone enter 须显式坐标）", "无入口门在读数行说明");

// 上次选的副本：同一上下文里切走再回来（页面重装）不丢
baseSel.value = "clone021";
baseSel.fire("change");
const again = new El("div");
ui.ctx.Pages.clone.mount(again);
await settle(60);
posted(w);
assert.equal(sel(again, "副本").value, "clone021", "切页再回来：上次选的副本保持");
assert.equal(sel(again, "副本（补位表）").value, "clone021", "补位表的基名下拉同样从上次选的起");
assert.equal(sel(again, "难度").value, "3", "难度档按该副本的缺省重取");

// ---- 3. 目标缺省取 GM 控制台所选；命令行用缺省目标＋下拉基名＋所选难度 ----
const w2 = withList(makeWorld());
const ui2 = await mountClone(w2, "岳绮丝");
posted(w2);
const who2 = input(ui2.view, "目标角色名");
const base2 = sel(ui2.view, "副本");
const lv2 = sel(ui2.view, "难度");
assert.equal(who2.value, "岳绮丝", "目标缺省 = GM 控制台当前所选");
assert.equal(base2.value, "clone003", "缺省首项");
lv2.value = "2";
await button(ui2.view, "进入").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 岳绮丝 enter clone003 2"], "enter 命令行：缺省目标＋下拉基名＋所选难度");
base2.value = "clone021";
base2.fire("change");
await button(ui2.view, "进入").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 岳绮丝 enter clone021 3"], "换副本后难度取该副本的缺省档");
await button(ui2.view, "离开").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 岳绮丝 leave"], "leave 命令行");
await button(ui2.view, "销毁").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 岳绮丝 destroy"], "destroy 命令行");
await button(ui2.view, "info").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 岳绮丝 info"], "info 命令行");
// 手改目标优先生效
who2.value = "风清扬";
await button(ui2.view, "info").fire("click");
await settle();
assert.deepEqual(posted(w2), ["gm clone 风清扬 info"], "手改的目标优先于缺省");

// 无入口门的副本：不发 enter、提示原因
base2.value = "prison01";
base2.fire("change");
toasts(ui2.ctx).replaceChildren();
await button(ui2.view, "进入").fire("click");
await settle();
assert.equal(w2.posted.length, 0, "无入口门：不发 enter");
assert.ok(toasts(ui2.ctx).textContent.includes("没有入口门落点"), "无入口门：提示原因");

// 空保护：不填目标不发。
who2.value = "";
for (const label of ["进入", "离开", "销毁", "info"]) {
  await button(ui2.view, label).fire("click");
}
await settle();
assert.equal(w2.posted.length, 0, "无目标不发命令");

// ---- 4. 从在线角色页带目标进 GM 控制台（App.gmTarget）→ 副本页同样缺省取到 ----
{
  const w2b = withList(makeWorld());
  const ctx = installContext(appDir, { fetch: w2b.fetch });
  ctx.App.gmTarget = "风清扬";
  ctx.Pages.gm.mount(new El("div"), "mail");
  const view = new El("div");
  ctx.Pages.clone.mount(view);
  await settle(60);
  assert.equal(input(view, "目标角色名").value, "风清扬", "带过来的目标经 GM 控制台落到副本页缺省");
}

// ---- 5. 清单取不到：下拉只有占位项、不发命令；重读后可选 ----
const w3 = makeWorld(); // 默认应答 ["ok"]：没有页脚 = 没有配置
const ui3 = await mountClone(w3);
posted(w3);
const base3 = sel(ui3.view, "副本");
const aBase3 = sel(ui3.view, "副本（补位表）");
assert.deepEqual(vals(base3), [""], "清单没取到：下拉只有占位项");
assert.deepEqual(vals(aBase3), [""], "补位表的基名下拉同样");
input(ui3.view, "目标角色名").value = "岳绮丝";
toasts(ui3.ctx).replaceChildren();
await button(ui3.view, "进入").fire("click");
input(ui3.view, "Boss ID").value = "BossClone003010";
await button(ui3.view, "候选").fire("click");
await settle();
assert.equal(w3.posted.length, 0, "没有可选副本：enter / suggest 都不发");
assert.equal(toasts(ui3.ctx).textContent.match(/副本清单里没有可选项/g).length, 2, "两处都提示去重读");
withList(w3); // world 恢复
await button(ui3.view, "配置与门槛").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x list"], "「配置与门槛」重读清单");
assert.deepEqual(vals(base3), ["clone003", "clone021", "prison01"], "重读后下拉可选");
assert.deepEqual([sel(ui3.view, "难度").value, gateOf(ui3.view).hidden, gateOf(ui3.view).textContent], ["1", false, "档1 · 门槛11 · 5 关 · 开"], "重读后难度档与门槛读数行就位");

// ---- 6. 配置 / 实例表（无目标面） ----
await button(ui3.view, "配置与门槛").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x list"]);
await button(ui3.view, "实例表").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x insts"]);

// ---- 7. 补位表 ----
aBase3.value = "clone021";
await button(ui3.view, "候选").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor suggest clone021"], "suggest 命令行");
await button(ui3.view, "draft").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor draft clone021"], "draft 命令行（A19 直接生效）");

const who3 = input(ui3.view, "目标角色名");
const aBoss = input(ui3.view, "Boss ID");
const aPos = input(ui3.view, "x,y,z");
who3.value = "岳绮丝";
aBoss.value = "BossClone003010";
aPos.value = "11,5,21,1";
await button(ui3.view, "set").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone 岳绮丝 anchor set BossClone003010 11,5,21,1"], "set 带位置用目标名");
// set 不带位置＝站位采样（目标缺省回落 x——无目标面）。
aPos.value = "";
await button(ui3.view, "set").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone 岳绮丝 anchor set BossClone003010"], "set 站位采样不带位置位");
who3.value = "";
await button(ui3.view, "确认").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor confirm BossClone003010"]);
await button(ui3.view, "撤确认").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor unconfirm BossClone003010"]);
await button(ui3.view, "删行").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor rm BossClone003010"]);
await button(ui3.view, "清单").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor list"]);
await button(ui3.view, "落盘").fire("click");
await settle();
assert.deepEqual(posted(w3), ["gm clone x anchor save"]);

// 空保护：Boss 空不发。
aBoss.value = "";
await button(ui3.view, "确认").fire("click");
await settle();
assert.equal(w3.posted.length, 0, "Boss 空不发");

// ---- 8. world 不可达：错误行进应答区不炸；下拉是占位项 ----
const w4 = makeWorld();
w4.rawError = "echo 127.0.0.1:15001 不可达";
const ui4 = await mountClone(w4);
await settle();
const text = ui4.view.collect("DIV").map((n) => n.textContent).join("\n");
assert.ok(text.includes("不可达"), "错误行展示");
assert.deepEqual(vals(sel(ui4.view, "副本")), [""], "不可达：下拉只有占位项");
const errLine = ui4.view.collect("DIV").find((n) => n._class.split(" ").includes("log-line") && n._class.split(" ").includes("err"));
assert.ok(errLine, "错误行走 log-line err（红标）");

console.log("all assertions passed");
