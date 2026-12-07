// ngpoint_page.mjs —— 「内功点数」页（独立功能，不属于 GM 控制台）逻辑回归（由 Go
// 测试 jstest_test.go 在 Node 可用时调起）：最小假 DOM + fetch 桩，真跑
// pages/ngpoint.js 的 mount(view)。
//
// 目录首读一次常驻（gm ngbooks）；按门派 / 势力 / 江湖分组、每个门派一张卡；
// 层数文本框每敲一下重算（该行点数、门派小计、合计与阴 / 阳 / 太极），填错 /
// 曲线有洞 / 超满层各有标记；满层 / 清空；筛选；载入角色已学内功（gm ngpoint
// <who> 逐书行）替换全部层数，从 GM 控制台带目标进来时落页即载入；目录取不到
// 给原因并可重试。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/*.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { El, installContext } from "./fakedom.mjs";
import { makeWorld, settle, button, byPlaceholder } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

// world 桩的目录（gmngbooks.go 行方言；echocli 已剥前导 >）：行序＝门派 → 势力 → 江湖
const CATALOG = [
  "gm ngbooks: 5 门（江湖×2=major）",
  "ng_em_001|气桩功|ng_em|峨眉|门派|阴|3|0|7,8,9",
  "ng_em_101|会意功（峨眉）|ng_em|峨眉|门派|阴|2|0|67,141",
  "ng_zz_001|无名势力功|ng_zz|ng_zz|势力|-|2|0|1,2",
  "ng_jh_001|坐忘功|ng_jh|江湖|江湖|阴|3|0|1,2,3",
  "ng_jh_201|无妄神功|ng_jh|江湖|江湖|阳|3|1|33,x,35",
];
// gm ngpoint <who> 的逐书行（neigonguse.go 方言）：已学两门＋一门目录外＋汇总行
const LEARNED = [
  "ng_em_001 气桩功 L2/3 阴 8",
  "ng_jh_201 无妄神功 L3/3 阳 35 ×2",
  "ng_ghost L5/0 - ？（varprop 档缺）",
  "gm ngpoint 岳绮丝: 内功等级 43（单倍 Σ）；三才等级（下发值，江湖×2=major）阴 8 + 阳 70 + 太极 0（未归类 0；翻倍 1 门）",
];
const withCatalog = (w, failWith) => {
  w.answer = (line) => {
    if (line === "gm ngbooks") return failWith || CATALOG;
    if (line === "gm ngpoint 岳绮丝") return LEARNED;
    return ["ok"];
  };
  return w;
};

// mountPage(world, { target, load }) 新上下文里装页面。target = 先在 GM 控制台
// 选定的目标（本页角色框的缺省值）；load = 从 GM 控制台「武学与修炼」入口带来的
// 目标（App.ngPointLoad，落页即载入）。
async function mountPage(world, opts = {}) {
  const ctx = installContext(appDir, { fetch: world.fetch });
  if (opts.target) {
    ctx.Pages.gm.mount(new El("div"), "mail").setTarget(opts.target);
    await settle();
    world.posted.length = 0;
  }
  if (opts.load) ctx.App.ngPointLoad = opts.load;
  const view = new El("div");
  ctx.Pages.ngpoint.mount(view);
  await settle(80);
  return { ctx, view };
}

const posted = (w) => { const p = w.posted.slice(); w.posted.length = 0; return p; };
const toasts = (ctx) => ctx.document.getElementById("toasts");
// toastMsg(ctx) 最近一条 toast 的正文（不含标题）
const toastMsg = (ctx) => toasts(ctx).children.at(-1).find((n) => n._class === "m").textContent;
const classOf = (n, c) => n._class.split(" ").includes(c);
const sectionTitles = (view) => view.collect("DIV").filter((n) => n._class === "section-title").map((n) => n.textContent);
// 一个门派 / 势力一张卡：{ title, sub, subEl, max, clear }（合计 / 工具条两张无头卡不算）
const cards = (view) => view.collect("SECTION").filter((c) => c.find((n) => n._class === "card-hd" && n.find((x) => x._class === "hd-r"))).map((c) => {
  const hd = c.find((n) => n._class === "card-hd");
  const right = hd.find((n) => n._class === "hd-r");
  const btns = right.collect("BUTTON");
  return {
    title: hd.find((n) => n.tagName === "H2").textContent,
    sub: hd.find((n) => n._class === "sub").textContent,
    subEl: right.children[0].textContent,
    max: btns.find((b) => b.textContent === "满层"),
    clear: btns.find((b) => b.textContent === "清空"),
  };
});
// kpis(view) → { 标签: [值, 副文案] }
const kpis = (view) => Object.fromEntries(view.collect("DIV").filter((n) => n._class === "kpi").map((k) => [
  k.find((n) => n._class === "kpi-label").textContent,
  [k.find((n) => classOf(n, "kpi-value")).textContent, (k.find((n) => n._class === "kpi-sub") || { textContent: "" }).textContent],
]));
const levelInput = (view, name) => view.collect("INPUT").find((n) => n.attrs["aria-label"] === "层数 " + name);
// 该行点数格的文字（行 = 名称 / configID / 层数 / 点数）
const pointOf = (input) => input.parent.parent.children[3].textContent;
const type = async (view, name, value) => {
  const input = levelInput(view, name);
  input.value = value;
  input.fire("input");
  await settle(0);
  return input;
};
// 工具条上的来源提示（「当前基于 X 的已学内功…」；手工试算时为空）
const srcHintOf = (view) => view.collect("DIV").find((n) => n._class === "toolbar").children.find((n) => n._class === "hint");

/* ---- 1. 装配：目录首读一次；分组、卡头、文本框；合计全零 ---- */
const w = withCatalog(makeWorld());
const ui = await mountPage(w);
assert.deepEqual(posted(w), ["gm ngbooks"], "装配首读 gm ngbooks（无目标玩家）");
assert.deepEqual(sectionTitles(ui.view), ["门派1 家 · 2 门", "势力1 家 · 1 门", "江湖1 家 · 2 门"], "按 门派 / 势力 / 江湖 分三段，各段带门派数与内功数");
{
  const cs = cards(ui.view);
  assert.deepEqual(cs.map((c) => [c.title, c.sub]), [["峨眉", "ng_em · 2 门"], ["ng_zz", "1 门"], ["江湖", "ng_jh · 2 门"]], "卡头：门派名（副题带代码）；没有中文名的势力显示代码");
  assert.ok(cs.every((c) => c.max && c.clear), "每张卡带「满层 / 清空」");
  assert.deepEqual(cs.map((c) => c.subEl), ["", "", ""], "没修：门派小计留空");
}
const names = ui.view.collect("INPUT").filter((n) => String(n.attrs["aria-label"] || "").startsWith("层数 ")).map((n) => n.attrs["aria-label"].slice(3));
assert.deepEqual(names, ["气桩功", "会意功（峨眉）", "无名势力功", "坐忘功", "无妄神功"], "每门内功一个层数文本框，按行序");
assert.equal(levelInput(ui.view, "气桩功").attrs.placeholder, "0–3", "文本框提示带满层");
assert.equal(levelInput(ui.view, "气桩功").value, "", "初始为空");
assert.deepEqual(kpis(ui.view), {
  内功点数: ["0", "Σ 单门点数（单倍）＝ 内功等级"],
  已修: ["0 门", "填各门层数即入算"],
  阴: ["0", "三才等级 · 江湖×2=major"],
  阳: ["0", ""],
  太极: ["0", ""],
}, "合计全零；翻倍开关取 world 现值");
assert.equal(pointOf(levelInput(ui.view, "气桩功")), "—", "没修的点数格");

/* ---- 2. 逐层实时计算 ---- */
await type(ui.view, "气桩功", "2");
assert.equal(pointOf(levelInput(ui.view, "气桩功")), "8", "L2 = 8 分");
assert.deepEqual([kpis(ui.view).内功点数[0], kpis(ui.view).已修[0], kpis(ui.view).阴[0]], ["8", "1 门", "8"]);
assert.equal(cards(ui.view)[0].subEl, "已修 1 门 · 8 分", "门派小计");
await type(ui.view, "无妄神功", "3");
assert.equal(pointOf(levelInput(ui.view, "无妄神功")), "35×2 → 70", "翻倍的书：单门点数＋三才口径的翻倍值");
assert.deepEqual([kpis(ui.view).内功点数[0], kpis(ui.view).已修, kpis(ui.view).阴[0], kpis(ui.view).阳[0]], ["43", ["2 门", "翻倍 1 门"], "8", "70"], "总点数单倍 Σ＝8＋35；阳＝35×2");
assert.equal(cards(ui.view)[2].subEl, "已修 1 门 · 35 分");
// 曲线有洞的层：标「档缺」、不入算
await type(ui.view, "无妄神功", "2");
assert.equal(pointOf(levelInput(ui.view, "无妄神功")), "档缺");
assert.deepEqual([kpis(ui.view).内功点数[0], kpis(ui.view).已修[0], kpis(ui.view).阳[0]], ["8", "1 门", "0"]);
// 填错：文本框标红、不入算、合计里报错处数
const badInput = await type(ui.view, "会意功（峨眉）", "abc");
assert.equal(pointOf(badInput), "层数须为 1–2 的整数");
assert.ok(classOf(badInput, "bad"), "填错的文本框带 bad 类");
assert.deepEqual([kpis(ui.view).内功点数[0], kpis(ui.view).已修], ["8", ["1 门", "1 处层数填错"]]);
for (const v of ["1.5", "-1", "x"]) {
  const inp = await type(ui.view, "会意功（峨眉）", v);
  assert.ok(classOf(inp, "bad"), "层数 " + v + " 算填错");
}
// 超满层：钳到满层计并标注
await type(ui.view, "无妄神功", "99");
assert.equal(pointOf(levelInput(ui.view, "无妄神功")), "35×2 → 70超满层按 L3 计");
assert.equal(kpis(ui.view).内功点数[0], "43");
// 0 与清空都是没修
await type(ui.view, "无妄神功", "0");
assert.deepEqual([pointOf(levelInput(ui.view, "无妄神功")), kpis(ui.view).内功点数[0]], ["—", "8"]);
await type(ui.view, "会意功（峨眉）", "");
assert.equal(classOf(levelInput(ui.view, "会意功（峨眉）"), "bad"), false, "清掉填错的值后红框消失");
// 1 层 0 点的层照常入算（count 变、点数不变）
await type(ui.view, "无名势力功", "1");
assert.deepEqual([pointOf(levelInput(ui.view, "无名势力功")), kpis(ui.view).内功点数[0], kpis(ui.view).已修], ["1", "9", ["2 门", "未归类 1 分"]], "阵营未归类的点数单列");

/* ---- 3. 门派「满层 / 清空」与全局「清空层数」 ---- */
await cards(ui.view)[0].max.fire("click");
assert.deepEqual([levelInput(ui.view, "气桩功").value, levelInput(ui.view, "会意功（峨眉）").value], ["3", "2"], "满层：本门全部设为满层");
assert.equal(kpis(ui.view).内功点数[0], "151", "峨眉满层 9＋141，加上别的门派没动的无名势力功 L1 = 1");
assert.equal(cards(ui.view)[0].subEl, "已修 2 门 · 150 分", "门派小计只算本门");
assert.equal(levelInput(ui.view, "无名势力功").value, "1", "满层不动别的门派");
await cards(ui.view)[0].clear.fire("click");
assert.deepEqual([levelInput(ui.view, "气桩功").value, cards(ui.view)[0].subEl], ["", ""], "清空：只清本门");
assert.equal(kpis(ui.view).内功点数[0], "1", "别的门派的层数还在");
await type(ui.view, "坐忘功", "3");
assert.equal(kpis(ui.view).内功点数[0], "4");
await button(ui.view, "清空层数").fire("click");
assert.equal(kpis(ui.view).内功点数[0], "0", "全局清空");
assert.ok(ui.view.collect("INPUT").filter((n) => String(n.attrs["aria-label"] || "").startsWith("层数 ")).every((n) => n.value === ""), "全部文本框清空");

/* ---- 4. 筛选：按名称 / configID / 门派收窄，目录不重取 ---- */
{
  const filter = byPlaceholder(ui.view, "筛选内功");
  await type(ui.view, "气桩功", "2");
  filter.value = "无妄";
  filter.fire("input");
  assert.deepEqual(sectionTitles(ui.view), ["江湖1 家 · 1 门"], "按名称筛：只剩无妄神功所在的江湖");
  assert.equal(levelInput(ui.view, "气桩功"), undefined, "筛掉的行不渲染");
  assert.equal(levelInput(ui.view, "无妄神功").value, "", "没填过的仍是空");
  filter.value = "NG_EM";
  filter.fire("input");
  assert.deepEqual(sectionTitles(ui.view), ["门派1 家 · 2 门"], "按 configID / 门派代码筛（不分大小写）");
  assert.deepEqual(cards(ui.view).map((c) => c.title), ["峨眉"]);
  assert.equal(levelInput(ui.view, "气桩功").value, "2", "筛选重绘后层数不丢");
  assert.equal(kpis(ui.view).内功点数[0], "8", "合计仍是全部层数的（不随筛选变）");
  filter.value = "zzzz";
  filter.fire("input");
  assert.ok(ui.view.textContent.includes("没有匹配的内功"), "没有匹配");
  filter.value = "";
  filter.fire("input");
  assert.equal(cards(ui.view).length, 3, "清空筛选回到全量");
  assert.deepEqual(posted(w), [], "筛选不重取目录");
}

/* ---- 5. 载入角色已学内功：替换全部层数；目录外的书报数；角色名必填 ---- */
{
  const target = byPlaceholder(ui.view, "角色名");
  assert.equal(target.value, "", "GM 控制台没选目标 → 角色框为空");
  const load = button(ui.view, "载入已学内功");
  await load.fire("click");
  assert.equal(posted(w).length, 0, "没填角色名不发");
  assert.equal(toastMsg(ui.ctx), "先填角色名");
  target.value = "岳绮丝";
  await load.fire("click");
  await settle();
  assert.deepEqual(posted(w), ["gm ngpoint 岳绮丝"], "载入 = gm ngpoint <角色> 的逐书行");
  assert.deepEqual([levelInput(ui.view, "气桩功").value, levelInput(ui.view, "无妄神功").value, levelInput(ui.view, "坐忘功").value], ["2", "3", ""], "载入替换全部层数（原先手工填的清掉）");
  assert.deepEqual([kpis(ui.view).内功点数[0], kpis(ui.view).已修[0], kpis(ui.view).阴[0], kpis(ui.view).阳[0]], ["43", "2 门", "8", "70"], "与 world 汇总行同值：内功等级 43；阴 8 + 阳 70");
  assert.equal(toastMsg(ui.ctx), "已载入 岳绮丝 的 2 门内功层数（1 门不在内功目录里）", "目录外的书不计、报数");
  assert.equal(srcHintOf(ui.view).textContent, "当前基于 岳绮丝 的已学内功（可继续改层数试算）");
  // 载入后照样能改
  await type(ui.view, "气桩功", "3");
  assert.equal(kpis(ui.view).内功点数[0], "44");
  // 载入会清筛选（免得筛掉的行像没载入）
  const filter = byPlaceholder(ui.view, "筛选内功");
  filter.value = "峨眉";
  filter.fire("input");
  assert.equal(cards(ui.view).length, 1);
  w.answer = (line) => (line === "gm ngbooks" ? CATALOG : line === "gm ngpoint 岳绮丝" ? ["gm ngpoint 岳绮丝: 未学任何内功（总点数 0）"] : ["ok"]);
  await load.fire("click");
  await settle();
  assert.equal(toastMsg(ui.ctx), "gm ngpoint 岳绮丝: 未学任何内功（总点数 0）", "没读到逐书行：原样提示、层数不动");
  assert.equal(levelInput(ui.view, "气桩功").value, "3", "层数不动");
  assert.equal(cards(ui.view).length, 1, "没载成：筛选也不动");
  // world 不可达：错误进 toast，层数不动
  w.rawError = "echo 127.0.0.1:15001 不可达";
  await load.fire("click");
  await settle();
  assert.equal(toastMsg(ui.ctx), "echo 127.0.0.1:15001 不可达");
  assert.equal(levelInput(ui.view, "气桩功").value, "3");
  w.rawError = null;
  await button(ui.view, "清空层数").fire("click");
  assert.equal(srcHintOf(ui.view).textContent, "", "清空后回到手工试算");
  assert.deepEqual(posted(w).filter((l) => l === "gm ngbooks"), [], "载入角色不重取目录");
}

/* ---- 6. 切页再回来：层数与目录都常驻（同一上下文再装一次） ---- */
{
  const f = byPlaceholder(ui.view, "筛选内功"); // 上一步没载成、筛选还留着：先放开
  f.value = "";
  f.fire("input");
  await type(ui.view, "坐忘功", "1");
  const view2 = new El("div");
  ui.ctx.Pages.ngpoint.mount(view2);
  await settle();
  assert.equal(levelInput(view2, "坐忘功").value, "1", "层数是模块级状态：重装不丢");
  assert.equal(kpis(view2).内功点数[0], "1", "重装后合计即算好");
  assert.equal(levelInput(view2, "气桩功").value, "", "上一步清空的仍是空");
  assert.deepEqual(posted(w), [], "目录常驻：重装不重取");
}

/* ---- 7. 目标缺省取 GM 控制台所选；从「武学与修炼」入口带目标进来时落页即载入 ---- */
{
  const w7 = withCatalog(makeWorld());
  const a = await mountPage(w7, { target: "风清扬" });
  assert.equal(byPlaceholder(a.view, "角色名").value, "风清扬", "角色框缺省取 GM 控制台的目标");
  assert.deepEqual(posted(w7), ["gm ngbooks"], "有缺省目标也不自动载入（要点按钮）");
  const b = await mountPage(withCatalog(w7), { load: "岳绮丝" });
  assert.deepEqual(posted(w7), ["gm ngbooks", "gm ngpoint 岳绮丝"], "入口带来目标：落页即载入");
  assert.equal(b.ctx.App.ngPointLoad, "", "一次性标记用掉即清");
  assert.equal(levelInput(b.view, "无妄神功").value, "3");
  assert.equal(byPlaceholder(b.view, "角色名").value, "岳绮丝");
}

/* ---- 8. 目录取不到：给原因、可重试；旧 world 回用法行有专门提示 ---- */
{
  const w8 = withCatalog(makeWorld(), ["gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）"]);
  const a = await mountPage(w8);
  assert.ok(a.view.textContent.includes("内功目录取不到：gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）"), "world 的回执原样带出");
  assert.ok(button(a.view, "重试"), "可重试");
  w8.answer = (line) => (line === "gm ngbooks" ? CATALOG : ["ok"]); // world 那边数据根就位了
  await button(a.view, "重试").fire("click");
  await settle();
  assert.deepEqual(posted(w8), ["gm ngbooks", "gm ngbooks"], "重试再取一次");
  assert.equal(cards(a.view).length, 3, "重试成功后出目录");
  const b = await mountPage(withCatalog(makeWorld(), ["usage: gm <state|set|money|tp|msg|view|flush|item|equiptmpl|treasure> <who> [args]"]));
  assert.ok(b.view.textContent.includes("内功目录取不到：world 不认 gm ngbooks（旧版 world，需重编 world）"), "旧 world：提示重编");
  const w8c = withCatalog(makeWorld());
  w8c.rawError = "echo 127.0.0.1:15001 不可达";
  const c = await mountPage(w8c);
  assert.ok(c.view.textContent.includes("内功目录取不到：echo 127.0.0.1:15001 不可达"), "world 不可达");
  w8c.rawError = null;
  await button(c.view, "重试").fire("click");
  await settle();
  assert.equal(cards(c.view).length, 3);
}

console.log("all assertions passed");
process.exit(0);
