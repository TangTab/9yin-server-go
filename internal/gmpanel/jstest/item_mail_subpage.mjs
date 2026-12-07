// item_mail_subpage.mjs —— GM「货币与物品」与「邮件」子页的物品检索分页表回归
// （由 Go 测试 jstest_test.go 在 Node 可用时调起）：
//   - 初始装载：挂页即静默发 gm items - 0 300（`-` = 全量首屏；不进应答输出）；
//   - 分页：默认 10 行/页，‹ 上一页 / 下一页 › 与页码读数、边界禁用、每页行数切换；
//   - 检索：关键字回车 / 点搜索 → gm items <关键字> <页> 300；命中读数与空结果提示；
//   - 选中行（高亮）→ 发放行标签更新；「发放」在表格上方：gm item <who> <id> <数量>；
//     未选不发；
//   - 「货币与物品」不再有状态快照：不静默读 gm state、没有读数格；
//   - 「邮件」：正文是文本域；附件从表格里选（config:数量）；清除附件；标题 / 正文
//     空白折叠成 _（换行同）；缺标题不发。
// 命令行方言与 world（gmcmd.go gm item / gm items / gm mail）逐字对得上。
import { makeWorld, mount, button, byPlaceholder, settle, consoleHas } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// 物品行桩（world gm items 行协议 configID|name|view|equipType|maxAmount）
const itemRows = (n, viewPage = 1) => Array.from({ length: n }, (_, i) =>
  "it_" + String(i + 1).padStart(3, "0") + "|测试物品" + (i + 1) + "|" + viewPage + "||99");
// 装一个 world：gm items 按当前过滤词回桩（12 件 → 两页）
function makeItemWorld() {
  const w = makeWorld();
  w.answer = (line) => {
    if (!line.startsWith("gm items ")) return ["ok"];
    const q = line.split(" ")[2];
    if (q && q !== "-") return ["wuqi_dao_01|精钢刀|2|Blade|0", "gm items: 1 行"];
    return itemRows(12).concat(["gm items: 12 行"]);
  };
  return w;
}

// 表体行（首行是表头）
const bodyRows = (view) => view.collect("TR").slice(1);
const rowText = (tr) => tr.children.map((td) => td.textContent).join("|");
const pagerBtn = (view, label) => view.collect("BUTTON").find((b) => b.textContent === label);
const pagerText = (view, prefix) => view.collect("SPAN").find((s) => (s.textContent || "").startsWith(prefix));

/* ================= 一、「货币与物品」：检索分页表 + 发放在上方 ================= */
{
  const w = makeItemWorld();
  const { view } = await mount("item", w, appDir, { target: "岳绮丝" });

  // 初始装载：静默全量首屏（不进应答输出）
  eq(w.posted.filter((l) => l.startsWith("gm items")), ["gm items - 0 300"], "挂页即取全量首屏");
  ok(!view.textContent.includes("$ gm items"), "检索不进应答输出");
  eq(w.stateQueries, [], "本页不再有状态快照的静默读数");
  eq(view.collect("DIV").filter((n) => n._class === "state-grid").length, 0, "没有状态快照读数格");
  ok(!view.textContent.includes("状态快照"), "标题里也没有状态快照");

  // 表格：默认 10 行/页 → 12 件两页；页码与边界禁用
  const rows = bodyRows(view);
  eq(rows.length, 10, "首页 10 行");
  eq(rowText(rows[0]), "测试物品1|it_001|1|-|99", "首行内容：" + rowText(rows[0]));
  eq(pagerText(view, "第 ").textContent, "第 1 / 2 页", "页码读数");
  ok(pagerBtn(view, "‹ 上一页").disabled === true, "首页上一页禁用");
  eq(pagerBtn(view, "下一页 ›").disabled, false, "首页下一页可用");
  eq(pagerText(view, "命中").textContent, "命中 12", "命中读数");

  // 翻页：第二页 2 行、下一页禁用；翻回第一页
  pagerBtn(view, "下一页 ›").fire("click");
  let page2 = bodyRows(view);
  eq(page2.length, 2, "第二页 2 行");
  eq(rowText(page2[0]), "测试物品11|it_011|1|-|99", "第二页首行");
  eq(pagerText(view, "第 ").textContent, "第 2 / 2 页");
  eq(pagerBtn(view, "下一页 ›").disabled, true, "末页下一页禁用");
  pagerBtn(view, "‹ 上一页").fire("click");
  eq(bodyRows(view).length, 10, "翻回首页");

  // 每页行数切 50：12 件一页装下
  const sizeSel = view.collect("SELECT").find((s) => (s.firstChild && s.firstChild.textContent || "").includes("行/页"));
  sizeSel.value = "50";
  sizeSel.fire("change");
  eq(bodyRows(view).length, 12, "50 行/页一页装下");
  eq(pagerText(view, "第 ").textContent, "第 1 / 1 页");

  // 选中行：高亮 + 发放行标签；发放 → gm item <who> <id> <数量>
  const before = w.posted.length;
  bodyRows(view)[2].fire("click");
  ok(bodyRows(view)[2].classList.contains("picked"), "选中行高亮");
  const amount = byPlaceholder(view, "数量");
  ok(view.textContent.includes("测试物品3（it_003）· 页1"), "发放行标签带选中项");
  amount.value = "5";
  await button(view, "发放").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm item 岳绮丝 it_003 5", "发放：选中行 + 数量");
  ok(consoleHas(view, "gm item 岳绮丝 it_003 5", ["ok"]), "发放进控制台");

  // 未选不发：无目标时 need() 拦截（选中态在 picker 里，不单独驱赶）
  const bareW = makeItemWorld();
  const bare = await mount("item", bareW, appDir); // 无目标
  await button(bare.view, "发放").fire("click");
  await settle();
  ok(!bareW.posted.some((l) => l.startsWith("gm item ")), "无目标不发发放");
  eq(bareW.stateQueries, [], "无目标也不发静默读数");

  // 关键字检索：回车与按钮同路；结果换成命中行
  const keyword = byPlaceholder(view, "关键字");
  keyword.value = "刀";
  keyword.fire("keydown", { key: "Enter" });
  await settle();
  eq(w.posted.at(-1), "gm items 刀 0 300", "回车检索");
  const hitRows = bodyRows(view);
  eq(hitRows.length, 1, "命中 1 行");
  eq(rowText(hitRows[0]), "精钢刀|wuqi_dao_01|2|Blade|0", "装备行带类型");

  // 空结果：表给占位行、说明给原因
  const w2 = makeItemWorld();
  w2.answer = (line) => (line.startsWith("gm items") ? ["gm items: 0 行"] : ["ok"]);
  const none = await mount("item", w2, appDir, { target: "岳绮丝" });
  await settle();
  eq(bodyRows(none.view).length, 1, "占位一行");
  ok(none.view.textContent.includes("没有匹配项"), "空结果提示");

  // world 不可达：说明行带错误
  const w3 = makeItemWorld();
  w3.rawError = "echo 不可达";
  const down = await mount("item", w3, appDir, { target: "岳绮丝" });
  await settle();
  ok(down.view.textContent.includes("echo 不可达"), "检索失败给原因");
}

/* ================= 二、「邮件」：附件表格 + 正文文本域 ================= */
{
  const w = makeItemWorld();
  const { view } = await mount("mail", w, appDir, { target: "岳绮丝" });
  eq(w.posted.filter((l) => l.startsWith("gm items")), ["gm items - 0 300"], "邮件页同样初始装载");

  // 正文是文本域
  const areas = view.collect("TEXTAREA");
  eq(areas.length, 1, "正文文本域");
  ok((areas[0].attrs.placeholder || "").includes("正文"), "正文占位");

  // 附件：从表格选行 → 发信带 config:数量；空白折叠成 _（换行同）
  const rows = bodyRows(view);
  rows[4].fire("click"); // it_005
  ok(view.textContent.includes("测试物品5（it_005）"), "附件标签带选中项");
  const to = byPlaceholder(view, "目标角色名");
  const title = byPlaceholder(view, "标题");
  to.value = "风清扬";
  title.value = "系统 补偿";
  areas[0].value = "你好\n世界";
  await button(view, "发信").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm mail 风清扬 系统_补偿 你好_世界 it_005:1", "发信：标题 / 正文折叠 + 附件 config:数量");
  ok(consoleHas(view, "gm mail 风清扬 系统_补偿 你好_世界 it_005:1", ["ok"]), "发信进控制台");

  // 数量位跟着附件
  const amount = byPlaceholder(view, "数量");
  amount.value = "3";
  rows[6].fire("click"); // 换 it_007
  await button(view, "发信").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm mail 风清扬 系统_补偿 你好_世界 it_007:3", "换附件与数量");

  // 清除附件：纯文本信（正文空 → -）
  await button(view, "清除附件").fire("click");
  ok(view.textContent.includes("（无附件"), "清除后标签复位");
  areas[0].value = "";
  await button(view, "发信").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm mail 风清扬 系统_补偿 -", "纯文本信：正文空 → -");

  // 缺标题不发
  title.value = "";
  const before = w.posted.length;
  await button(view, "发信").fire("click");
  await settle();
  eq(w.posted.length, before, "缺标题不发");
}

console.log("all assertions passed");
process.exit(0);
