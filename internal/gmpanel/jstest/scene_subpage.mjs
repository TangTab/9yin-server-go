// scene_subpage.mjs —— GM 控制台「传送与场景」子页逻辑回归（由 Go 测试
// jstest_test.go 在 Node 可用时调起；场景数据取自真起的面板测试服务）。
//
// 最小假 DOM（fakedom.mjs）+ fetch 桩，真跑 pages/gm.js 的 mount(view, "scene")：
// 加载场景表 → 填充下拉（分组/重名/回退键）→ 选驿站填坐标 → 生成 gm scene
// 命令行 → 接口失败回退静态预设 → 当前坐标读数（静默 gm state、迟到应答
// 丢弃、三种失败态收起数值项）。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/gm.js（从嵌入资源拷出）
//	GM_JS_SCENES=<文件>   /api/gm/scenes 的 JSON
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { makeWorld, mount, button, settle, consoleHas } from "./gmharness.mjs";

// vm 上下文里产生的对象 / 数组是异 realm 的，strict deepEqual 会因原型不同判不等：先 JSON 归一
const eq = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual)), JSON.parse(JSON.stringify(expected)), msg);

const appDir = process.env.GM_JS_APP;
const scenesFile = process.env.GM_JS_SCENES;
if (!appDir || !scenesFile) {
  throw new Error("GM_JS_APP / GM_JS_SCENES 未设置");
}
const scenes = JSON.parse(readFileSync(scenesFile, "utf8")).scenes;
const STATIC_PRESETS = 23; // data.js 的 SCENE_PRESETS 条数（回退表）

const lastSceneCmd = (w) => w.posted.filter((l) => l.startsWith("gm scene ")).pop();

// mountScene(world, target) 装子页；target = 预先指定的目标角色（名单懒加载：不打开
// 下拉就不会请求 /api/players）
async function mountScene(world, target) {
  const { ctx, view, inst } = await mount("scene", world, appDir, { target });
  const [presetSel, wpSel] = view.collect("SELECT");
  // 子页里的输入框（排除目标下拉与控制台输入行）：x/y/z/orient（瞬移）+ 覆盖x/y/z/朝向
  const inputs = view.collect("INPUT").filter((n) => !n._class.split(" ").includes("combo-in") && !(n.attrs.placeholder || "").startsWith("输入 gm 命令"));
  const [tpX, tpY, tpZ] = inputs.slice(0, 3);
  const [sx, sy, sz, so] = inputs.slice(4, 8);
  const btn = button(view, "切换场景");
  assert.ok(presetSel && wpSel && btn, "scene toolbar built");
  // 当前坐标读数（一行）：场景 + 四项数值（标签 → 值，没数据时整组收起）+ 说明
  const line = view.find((n) => n._class === "toolbar" && n.textContent.startsWith("当前坐标"));
  const part = (cls) => line.children.find((c) => c.nodeType === 1 && c._class.split(" ")[0] === cls);
  const items = part("pos-items");
  const val = Object.fromEntries(items.collect("SPAN").filter((n) => n._class === "pos-item").map((it) => [it.children[0].textContent, it.children[1]]));
  return {
    ctx, view, inst, presetSel, wpSel, sx, sy, sz, so, btn, tpX, tpY, tpZ, val,
    targetInput: view.find((n) => n._class.split(" ").includes("combo-in")),
    scene: part("pos-v"), items, note: part("hint"),
    refresh: button(view, "刷新"), tp: button(view, "瞬移"),
  };
}

// 坐标读数四项的当前文本（x / y / z / 朝向）
const posText = (ui) => ["x", "y", "z", "朝向"].map((k) => ui.val[k].textContent);
const labels = (group) => group.children.filter((c) => c.nodeType === 1 && c.tagName === "OPTION").map((o) => o.textContent);

// ---- 1. 接口数据到达：按类分组、全部场景 + 表外补充键、默认选中首项 ----
const w1 = makeWorld({ scenes });
const ui = await mountScene(w1, "岳绮丝");
assert.equal(ui.targetInput.value, "岳绮丝", "目标 = 预先指定的角色（下拉懒加载）");
assert.equal(w1.playersCalls, 0, "没打开下拉就不请求名单");
// 打开下拉才加载名单，输入即过滤
ui.targetInput.fire("focus");
await settle();
assert.equal(w1.playersCalls, 1, "打开下拉才请求名单（一次）");
let opts = ui.view.find((n) => n._class === "combo-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt");
assert.deepEqual(opts.map((o) => o.children[0].textContent), ["岳绮丝（在线）", "风清扬（在线）"], "下拉列出名单");
ui.targetInput.value = "风";
ui.targetInput.fire("input");
opts = ui.view.find((n) => n._class === "combo-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt");
assert.deepEqual(opts.map((o) => o.children[0].textContent), ["风清扬（在线）"], "输入即过滤");
ui.targetInput.fire("blur");
assert.equal(ui.targetInput.value, "岳绮丝", "失焦收起：回到已选目标");
// 10s 内再打开不重复请求（缓存）
ui.targetInput.fire("focus");
await settle();
assert.equal(w1.playersCalls, 1, "10s 内再次打开用缓存");
const groups = ui.presetSel.children.filter((c) => c.nodeType === 1 && c.tagName === "OPTGROUP");
assert.deepEqual(groups.map((g) => g.attrs.label), ["主城", "出生镇", "门派", "江湖", "其它"]);
assert.equal(ui.presetSel.options.length, scenes.length + 1, "options = 场景表 + 新手引导");
assert.equal(ui.presetSel.value, "city01", "默认选中表首场景");
const [, , school, jianghu, other] = groups.map(labels);
assert.ok(jianghu.includes("凌霄城 scene06") && jianghu.includes("凌霄城 scene25"), "同组重名追加 key");
// 场景名取自文案表的场景配置目录键；星垂城与 scene35 同名，同样追加 key。
assert.ok(school.includes("神机营") && jianghu.includes("星垂城 scene35") && jianghu.includes("星垂城 scene36"), "目录键场景名 + 同组重名");
assert.ok(!school.includes("school21") && !jianghu.includes("scene36"), "有中文名后不再回退资源名");
assert.deepEqual(other, ["新手引导（born_single_01 教学渔村）"], "表外补充键归其它组");
// 表里的每个场景都在下拉里（value = key）——下拉列的 world 都能解析。
const values = new Set(ui.presetSel.options.map((o) => o.value));
for (const sc of scenes) assert.ok(values.has(sc.key), "scene " + sc.key + " listed");

// ---- 2. 选移花宫 → 驿站下拉；选驿站 → 覆盖坐标 → 命令行带坐标朝向 ----
const yihua = scenes.find((sc) => sc.key === "school09");
assert.ok(yihua && yihua.waypoints.length >= 2, "school09 has waypoints");
ui.presetSel.value = "school09";
ui.presetSel.fire("change");
assert.equal(ui.wpSel.options[0].textContent, "默认落点");
assert.deepEqual(ui.wpSel.options.slice(1).map((o) => o.textContent), yihua.waypoints.map((w) => w.title || w.name));
const wp = yihua.waypoints[yihua.waypoints.length - 1];
ui.wpSel.value = wp.name;
ui.wpSel.fire("change");
assert.deepEqual([ui.sx.value, ui.sy.value, ui.sz.value, ui.so.value], [String(wp.x), String(wp.y), String(wp.z), String(wp.orient)]);
await ui.btn.fire("click");
await settle();
// 点击后还会跟一条坐标读数的 gm state：取最后一条 gm scene
assert.equal(lastSceneCmd(w1), ["gm scene", "岳绮丝", "school09", wp.x, wp.y, wp.z, wp.orient].join(" "));

// ---- 3. 默认落点：清空覆盖、不带坐标 ----
ui.wpSel.value = "";
ui.wpSel.fire("change");
assert.deepEqual([ui.sx.value, ui.sy.value, ui.sz.value, ui.so.value], ["", "", "", ""]);
await ui.btn.fire("click");
await settle();
assert.equal(lastSceneCmd(w1), "gm scene 岳绮丝 school09");

// ---- 4. 换场景清空覆盖 ----
ui.presetSel.value = "scene12";
ui.presetSel.fire("change");
assert.deepEqual([ui.sx.value, ui.sy.value, ui.sz.value, ui.so.value], ["", "", "", ""]);
assert.deepEqual(ui.wpSel.options.map((o) => o.textContent), ["默认落点", "考古点"]);
await ui.btn.fire("click");
await settle();
assert.equal(lastSceneCmd(w1), "gm scene 岳绮丝 scene12");

// ---- 5. 接口取不到：回退静态预设（场景表缓存按上下文计——用新装一份） ----
const w5 = makeWorld({ scenes });
w5.scenesAvailable = false;
w5.playersAvailable = false; // 回退实例同时没有在线名单（无目标）
const fb = await mountScene(w5);
assert.equal(fb.presetSel.options.length, STATIC_PRESETS, "static fallback options");
assert.equal(fb.presetSel.value, "born01");
assert.deepEqual(fb.wpSel.options.map((o) => o.textContent), ["默认落点"]);
assert.deepEqual(fb.presetSel.children.filter((c) => c.nodeType === 1 && c.tagName === "OPTGROUP").map((g) => g.attrs.label), ["出生地", "城市", "门派", "江湖", "其它"], "回退表按键前缀分组（其它殿后）");

// ---- 6. groupScenes 纯函数边界 ----
const S = ui.ctx.S;
eq(S.groupScenes([]), []);
eq(
  S.groupScenes([{ key: "x1", name: "", category: "scene", categoryName: "江湖" }], [["born_single_01", "新手引导"]]),
  [
    { category: "scene", label: "江湖", options: [{ value: "x1", label: "x1" }] },
    { category: "other", label: "其它", options: [{ value: "born_single_01", label: "新手引导" }] },
  ],
);
// 跨组同名不加后缀（念萝坝：门派 school15 / 江湖 scene05）。
const cross = S.groupScenes([
  { key: "school15", name: "念萝坝", category: "school", categoryName: "门派" },
  { key: "scene05", name: "念萝坝", category: "scene", categoryName: "江湖" },
]);
eq(cross.map((g) => g.options[0].label), ["念萝坝", "念萝坝"]);

// ---- 7. 当前坐标读数：选角色即读 gm state（静默，不进应答输出） ----
// 7a. parsePos 纯函数：world gmcmd.go 的 state 行方言
const live = S.parsePos([
  "account=test001 name=岳绮丝 state=Online",
  "str=3 dex=3 ing=3 spi=3 sta=3",
  "scene=ini\\scene\\born_single_01 pos=200.136,5.685,-116.064,3.140",
  "skills=27 neigong=6 cur=ng_wd_001 facultySeed=0",
]);
eq(live, {
  scene: "ini\\scene\\born_single_01", x: "200.136", y: "5.685", z: "-116.064", orient: "3.140", degrees: "179.9",
});
assert.equal(S.parsePos(['gm state: player "ghost" not found']), null, "无坐标行 → null");
assert.equal(S.parsePos([]), null);
assert.equal(S.parsePos(undefined), null, "接口失败无应答行 → null");
assert.equal(S.parsePos(["scene= pos=0.000,0.000,0.000,0.000"]).scene, "", "未进场 scene 空串");
// 朝向弧度折 [0,360)：-π/2 → 270°；驿站表上界 6.21 → 355.8°
assert.equal(S.parsePos(["scene=a pos=0,0,0,-1.571"]).degrees, "270.0");
assert.equal(S.parsePos(["scene=a pos=0,0,0,6.21"]).degrees, "355.8");

// 7b. 指定目标即读；场景键按场景表 / 预设换成中文名并附原键；坐标读取不进应答输出
assert.equal(w1.stateQueries[0], "gm state 岳绮丝", "指定目标后首读坐标");
assert.equal(ui.scene.textContent, "新手引导（ini\\scene\\born_single_01）", "场景中文名（原键）");
assert.ok(!ui.items.style.display, "读到坐标即展开四项");
assert.equal(ui.note.textContent, "");
assert.deepEqual(posText(ui), ["200.136", "5.685", "-116.064", "3.140 ≈ 179.9°"]);
assert.ok(!ui.view.textContent.includes("gm state 岳绮丝"), "坐标读取不进应答输出");
// 没有目标（第 5 节的回退实例）：数值收起，说明行提示，不发查询
assert.equal(w5.stateQueries.length, 0, "无目标不读坐标");
assert.equal(fb.items.style.display, "none");
assert.equal(fb.note.textContent, "world 不可达或未选择目标");

// 7c. 刷新坐标
w1.stateScene = "ini\\scene\\born03";
w1.statePos = "-8.250,0.500,77.000,-1.571";
await ui.refresh.fire("click");
await settle();
assert.equal(ui.scene.textContent, "烟雨庄（ini\\scene\\born03）");
assert.deepEqual(posText(ui), ["-8.250", "0.500", "77.000", "-1.571 ≈ 270.0°"]);

// 7d. gm tp 后重读坐标
w1.statePos = "1.000,2.000,3.000,1.000";
ui.tpX.value = "1";
ui.tpY.value = "2";
ui.tpZ.value = "3";
await ui.tp.fire("click");
await settle();
assert.equal(w1.posted.at(-2), "gm tp 岳绮丝 1 2 3 1");
assert.equal(w1.stateQueries.at(-1), "gm state 岳绮丝", "瞬移后重读坐标");
assert.deepEqual(posText(ui), ["1.000", "2.000", "3.000", "1.000 ≈ 57.3°"]);

// 7e. 换目标即读；先发的旧目标应答迟到不覆盖（请求序丢弃）
w1.holdNext = true;
w1.statePos = "9.000,9.000,9.000,0.000";
ui.inst.setTarget("test002"); // test002 的查询发出，应答挂起
assert.equal(w1.stateQueries.at(-1), "gm state test002", "换目标即读");
assert.equal(w1.held.length, 1);
w1.statePos = "7.000,7.000,7.000,0.000";
ui.inst.setTarget("岳绮丝"); // 换回：新查询立即应答
assert.equal(ui.targetInput.value, "岳绮丝", "下拉回显新目标");
await settle();
assert.deepEqual(posText(ui).slice(0, 3), ["7.000", "7.000", "7.000"]);
w1.held.shift()(); // 旧目标的应答此刻才到
await settle();
assert.deepEqual(posText(ui).slice(0, 3), ["7.000", "7.000", "7.000"], "迟到的旧目标应答丢弃");

// 7f. 目标不存在 / 未进场 / world 不可达：数值收起，说明行给原因
w1.stateError = 'gm state: player "岳绮丝" not found';
await ui.refresh.fire("click");
await settle();
assert.equal(ui.items.style.display, "none", "目标不存在：数值收起");
assert.equal(ui.scene.textContent, "");
assert.equal(ui.note.textContent, 'gm state: player "岳绮丝" not found');
w1.stateError = null;
w1.stateScene = "";
w1.statePos = "0.000,0.000,0.000,0.000";
await ui.refresh.fire("click");
await settle();
assert.equal(ui.items.style.display, "none", "未进场不显示零坐标");
assert.equal(ui.note.textContent, "未进场");
w1.rawError = "echo 127.0.0.1:15001 不可达: dial tcp 127.0.0.1:15001: connectex: No connection could be made";
await ui.refresh.fire("click");
await settle();
assert.equal(ui.items.style.display, "none", "world 不可达：数值收起");
assert.equal(ui.note.textContent, w1.rawError, "world 不可达：错误行作说明");
w1.rawError = null;

// ---- 8. 应答输出显示 world 的逐行应答（gmRaw 曾把应答体的 lines 丢在
// postJSON 里，应答区对任何命令恒显「（无应答）」） ----
assert.ok(consoleHas(ui.view, "gm tp 岳绮丝 1 2 3 1", ["ok"]), "gm tp 应答逐行进应答区");
assert.ok(consoleHas(ui.view, "gm scene 岳绮丝 scene12", ["ok"]), "gm scene 应答逐行进应答区");

// ---- 9. 无目标（名单取不到）：切换 / 瞬移不发命令 ----
const before = w5.posted.length;
fb.presetSel.value = "city01";
fb.tpX.value = "1";
fb.tpY.value = "2";
fb.tpZ.value = "3";
await fb.btn.fire("click");
await fb.tp.fire("click");
await settle();
assert.equal(w5.posted.length, before, "无目标不发命令");

console.log("all assertions passed");
process.exit(0);
