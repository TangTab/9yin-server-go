// bag_subpage.mjs —— GM 控制台「背包」子页回归（由 Go 测试 jstest_test.go
// TestBagSubpageJS 在 Node 可用时调起）：
//   - 挂页即静默读 gm bag <who>（不进应答输出）；表格按 world 行序列出四个分类页的行与
//     扩容包（名称回落 configID、不可丢弃标、品质、绑定、耐久 / 剩余时间——耐久只在装备页的
//     行上显示）；计数读数；
//   - 筛选：分类页下拉、关键字（名称 / configID）；空态三样（没目标 / 空背包 / 没匹配）；
//   - 删除：单件走确认框、成组的件可改件数（缺省整组 → 命令不带数量位；改小 → 带数量；
//     超量拦下不发）、不可丢弃的件与扩容包各自措辞；取消不发；world 拒收时提示且行还在；
//     弹窗开着时换目标，命令打的仍是确认框里的角色；删完重读清单；
//   - 换目标重读；迟到的旧目标清单丢弃；轮询重读；
//   - 清单取不到（旧版 world / 目标不存在 / world 不可达）给原因；
//   - 行解析纯函数 parseBagLines / fmtBagRemain / bagDurability。
// 命令行方言与 world（gmbag.go gm bag / gm bag del）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { makeWorld, mount, settle, consoleHas, dialogButton, reply } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// world 桩的背包行（gmbag.go 行方言十六列；面板 echocli 已剥前导 >）
const row = (view, slot, id, name, rest = {}) => {
  const f = { amount: 1, maxAmount: 0, bind: 0, colorLevel: 0, equipType: "", level: 0, hardiness: 0, maxHardiness: 0, remainSec: 0, flags: "", uid: "", seq: 0, ...rest };
  return [view, slot, id, name, f.amount, f.maxAmount, f.bind, f.colorLevel, f.equipType, f.level, f.hardiness, f.maxHardiness, f.remainSec, f.flags, f.uid, f.seq].join("|");
};
// 金疮药这行在道具页、却带着装备域（world 现在只给装备页的行这几位；面板自己也不认：
// 行帧只在装备页的行上带耐久族）——钉「非装备页的行不显示耐久」。
const HERB = row(2, 9, "additem_0011", "金疮药", { amount: 7, maxAmount: 99, seq: 1, equipType: "Tool", level: 9, hardiness: 80, maxHardiness: 100 });
const BAG = [
  HERB,
  row(2, 7, "quest_mark", "信物", { flags: "D", seq: 3 }),
  row(2, 2, "no_name_item", "", { seq: 6 }),
  row(3, 1, "SC_ITEMBAG_005", "锦囊", { bind: 1, colorLevel: 5, level: 8, maxHardiness: 720, remainSec: 2592000, flags: "A", uid: "u9" }),
  row(121, 5, "wuqi_dao_01", "精钢刀", { bind: 1, colorLevel: 5, equipType: "Blade", level: 11, hardiness: 80, maxHardiness: 100, uid: "u4", seq: 4 }),
  row(123, 12, "material_ore_01", "铁矿石", { amount: 40, maxAmount: 999, seq: 5 }),
  row(125, 1, "task_letter_01", "家书", { seq: 7 }),
];
// 别的目标的背包（风清扬）
const OTHER = [
  row(2, 1, "other_thing", "别人的东西", { seq: 1 }),
  row(123, 12, "other_ore", "别人的矿石", { amount: 5, maxAmount: 999, seq: 2 }),
];
const OTHER_TEXT = [
  "道具|1|别人的东西|other_thing|1|-|-|-|删除",
  "材料|12|别人的矿石|other_ore|5 / 999|-|-|-|删除",
];
const OTHER_STAT = "道具 1 · 装备 0 · 材料 1 · 任务 0 · 扩容包 0";

// 列背包的应答（world gmbag.go：每格一行 + 计数尾行）
const listLines = (rows) => {
  const items = rows.filter((r) => !r.split("|")[13].includes("A"));
  const count = (view) => items.filter((r) => r.split("|")[0] === String(view)).length;
  return rows.concat(["gm bag WHO: 物品 " + items.length + " 行（道具 " + count(2) + " 装备 " + count(121) + " 材料 " + count(123) + " 任务 " + count(125) + "）扩容包 " + (rows.length - items.length)]);
};

// bagWorld() world 应答桩：岳绮丝的背包 = w.rows，别的目标 = OTHER。deletes 记下每条
// gm bag … del；refuse 非空 = 删除一律回这一行（world 拒收）；holdList 置真后下一条
// 列背包应答挂起（迟到应答丢弃用），由 held 里的放行函数择时回；listError 非空 =
// 列背包只回这一行。
function bagWorld() {
  const w = makeWorld();
  w.rows = BAG.slice();
  w.deletes = [];
  w.refuse = "";
  w.holdList = false;
  w.held = [];
  w.listError = "";
  w.answer = (line) => {
    const m = /^gm bag (\S+)(?: del (\d+) (\d+)(?: (\d+))?)?$/.exec(line);
    if (!m) return ["ok"];
    if (!m[2]) {
      if (w.listError) return [w.listError];
      const lines = listLines((m[1] === "岳绮丝" ? w.rows : OTHER).map((r) => r)).map((l) => l.replace("WHO", m[1]));
      if (!w.holdList) return lines;
      w.holdList = false;
      return new Promise((resolve) => w.held.push(() => resolve(reply({ lines }))));
    }
    w.deletes.push({ who: m[1], view: m[2], slot: m[3], count: m[4] || "" });
    if (w.refuse) return [w.refuse];
    const i = w.rows.findIndex((r) => r.split("|")[0] === m[2] && r.split("|")[1] === m[3]);
    if (i < 0) return ["gm bag: 视图 " + m[2] + " 格 " + m[3] + " 没有物品"];
    const f = w.rows[i].split("|");
    const amount = Math.max(Number(f[4]), 1);
    const count = m[4] ? Number(m[4]) : amount;
    const label = f[3] && f[3] !== f[2] ? f[3] + "（" + f[2] + "）" : f[2];
    if (f[13].includes("A")) {
      w.rows.splice(i, 1);
      return ["gm bag " + m[1] + ": 已删扩容包 " + label + "，收回 18 格（视图 " + m[2] + " 格 " + m[3] + "）"];
    }
    if (count < amount) {
      f[4] = String(amount - count);
      w.rows[i] = f.join("|");
      return ["gm bag " + m[1] + ": 已删 " + label + " ×" + count + "，剩 " + (amount - count) + "（视图 " + m[2] + " 格 " + m[3] + "）"];
    }
    w.rows.splice(i, 1);
    return ["gm bag " + m[1] + ": 已删 " + label + " ×" + count + "（视图 " + m[2] + " 格 " + m[3] + "）"];
  };
  return w;
}

// 表体行（首行是表头）与行文字；delB 行里的「删除」按钮
const bodyRows = (view) => view.collect("TR").slice(1);
const rowText = (tr) => tr.children.map((td) => td.textContent).join("|");
const delB = (tr) => tr.find((n) => n.tagName === "BUTTON" && n.textContent === "删除");
const clickDel = (tr) => delB(tr).fire("click");
const toasts = (ctx) => ctx.document.getElementById("toasts").textContent;
const countOf = (arr, pred) => arr.filter(pred).length;

/* ================= 一、行解析纯函数 ================= */
{
  const w = bagWorld();
  const { ctx } = await mount("bag", w, appDir, { target: "岳绮丝" });
  const S = ctx.S;
  eq(S.parseBagLines(["usage: gm bag <who> | gm bag …"]), null, "没有计数尾行：不成清单（旧版 world 的用法行）");
  eq(S.parseBagLines(['gm bag 岳绮丝: player "岳绮丝" not found']), null, "面板 / world 的错误文本不成清单");
  eq(S.parseBagLines(["echo 127.0.0.1:15001 不可达"]), null, "world 不可达的错误文本不成清单");
  eq(S.parseBagLines(["gm bag 岳绮丝: 物品 0 行（道具 0 装备 0 材料 0 任务 0）扩容包 0"]), { count: 0, pages: [0, 0, 0, 0], anchors: 0, rows: [] }, "空背包");
  eq(S.parseBagLines(["gm bag 风 清扬: 物品 0 行（道具 0 装备 0 材料 0 任务 0）扩容包 0"]), { count: 0, pages: [0, 0, 0, 0], anchors: 0, rows: [] }, "名字里带空格的目标");

  const head = listLines(BAG)[BAG.length].replace("WHO", "岳绮丝");
  const bag = S.parseBagLines(BAG.concat([head]));
  eq([bag.count, bag.pages, bag.anchors], [6, [3, 1, 1, 1], 1], "计数尾行：物品数 / 四页 / 扩容包");
  eq(bag.rows.length, 7, "行数");
  eq(bag.rows[0], {
    view: 2, slot: 9, configID: "additem_0011", name: "金疮药", amount: 7, maxAmount: 99, bind: 0, colorLevel: 0,
    equipType: "Tool", level: 9, hardiness: 80, maxHardiness: 100, remainSec: 0, anchor: false, cantDelete: false, uid: "", seq: 1, page: 1,
  }, "普通行（十六列都解析）");
  eq([bag.rows[1].cantDelete, bag.rows[1].page], [true, 1], "D＝不可丢弃");
  eq([bag.rows[3].anchor, bag.rows[3].page, bag.rows[3].remainSec, bag.rows[3].view], [true, 1, 2592000, 3], "A＝扩容包（扩展页视图 3 → 道具页）");
  eq([bag.rows[4].page, bag.rows[4].view, bag.rows[4].hardiness, bag.rows[4].maxHardiness], [2, 121, 80, 100], "装备页行");
  eq([bag.rows[6].page, bag.rows[6].view], [4, 125], "任务页行");
  // 坏行跳过：列数不对 / 视图号不是背包页或扩展页（纸娃娃 1、镜像页 174）
  const junk = S.parseBagLines(["2|1|x|y|1", "1|1|doll|纸娃娃|1|0|0|0||0|0|0|0|||1", "174|1|mirror|镜像|1|0|0|0||0|0|0|0|||1"].concat([head]));
  eq(junk.rows, [], "坏行不成行");
  // 名里的全角竖线不被当分隔符（world 把 | 换成了全角）
  const piped = S.parseBagLines([row(2, 3, "odd", "锦囊｜上卷"), head]);
  eq(piped.rows[0].name, "锦囊｜上卷", "名里的全角竖线原样");

  eq(S.fmtBagRemain(0), "已过期", "剩余 0");
  eq(S.fmtBagRemain(-5), "已过期", "负数＝已过期");
  eq(S.fmtBagRemain(7200), "剩 2小时", "小时");
  eq(S.fmtBagRemain(90000), "剩 1天1小时", "天 + 小时");
  eq(S.fmtBagRemain(2592000), "剩 30天", "整天不带小时");
  eq(S.fmtBagRemain(1800), "剩 30分", "分");
  eq(S.fmtBagRemain(30), "剩 1分", "不足一分钟按 1 分");
  eq(S.bagDurability(bag.rows[4]), "80 / 100", "装备页的件：当前 / 上限");
  eq(S.bagDurability(S.parseBagLines([row(121, 8, "blade_bare", "未记耐久的刀", { hardiness: 100, maxHardiness: 100 }), head]).rows[0]), "100 / 100", "装备页的行：world 回落的 100 / 100 照显");
  eq(S.bagDurability(bag.rows[0]), "", "非装备页的行：行上带了耐久也不显示（行帧只在装备页的行上带耐久族）");
  eq(S.bagDurability({ page: 2, anchor: false, maxHardiness: 0, hardiness: 0 }), "", "装备页的行没有耐久值：空");
  eq(S.bagDurability(bag.rows[3]), "剩 30天", "计时的扩容包：剩余时间");
  eq(S.bagDurability({ anchor: true, maxHardiness: 0, hardiness: 0, remainSec: 0 }), "", "不计时的扩容包：空");
  eq(S.BAG_PAGE_CN[4], "任务", "分类页中文名");
  eq(S.BAG_QUALITY_CN[5], "金", "品质中文名");
}

/* ================= 二、列背包 + 筛选 ================= */
{
  const w = bagWorld();
  const { view, inst } = await mount("bag", w, appDir, { target: "岳绮丝" });
  ok(view.collect("DIV").some((n) => n._class === "gm-tab on" && n.textContent === "背包"), "侧栏「背包」子页在位");
  eq(w.posted, ["gm bag 岳绮丝"], "挂页即静默读背包");
  ok(!view.textContent.includes("$ gm bag"), "读清单不进应答输出");

  let rows = bodyRows(view);
  eq(rows.length, 7, "七格");
  eq(rowText(rows[0]), "道具|9|金疮药|additem_0011|7 / 99|-|-|-|删除", "成组的件：数量 / 叠上限（道具页的行不显耐久）");
  eq(rowText(rows[1]), "道具|7|信物不可丢弃|quest_mark|1|-|-|-|删除", "不可丢弃的件带标");
  eq(rowText(rows[2]), "道具|2|no_name_item|no_name_item|1|-|-|-|删除", "没有显示名回落 configID");
  eq(rowText(rows[3]), "道具·扩容|1|锦囊|SC_ITEMBAG_005|1|金|绑定|剩 30天|删除", "扩容包行：品质 / 绑定 / 剩余时间");
  eq(rowText(rows[4]), "装备|5|精钢刀|wuqi_dao_01|1|金|绑定|80 / 100|删除", "装备行：耐久");
  eq(rowText(rows[5]), "材料|12|铁矿石|material_ore_01|40 / 999|-|-|-|删除", "材料行");
  eq(rowText(rows[6]), "任务|1|家书|task_letter_01|1|-|-|-|删除", "任务行");
  ok(view.textContent.includes("道具 3 · 装备 1 · 材料 1 · 任务 1 · 扩容包 1"), "计数读数");
  ok(rows[4].attrs.title.includes("Blade") && rows[4].attrs.title.includes("UID u4") && rows[4].attrs.title.includes("视图 121 格 5"), "悬浮提示带视图 / 格 / 类型 / UID");
  ok(rows[0].children[3]._class === "mono wrap", "configID 格可折行：窄窗口下不让「操作」列被挤出视野");
  ok(rows[0].children[8].children[0]._class === "ops", "操作格照面板惯例右对齐（.ops）");

  // 分类页筛选
  const pageSel = view.collect("SELECT").find((s) => s.getAttribute("aria-label") === "分类页");
  eq(pageSel.children.map((o) => o.textContent), ["全部页", "道具", "装备", "材料", "任务"], "分类页下拉的选项取自页名表");
  pageSel.value = "2";
  pageSel.fire("change");
  rows = bodyRows(view);
  eq([rows.length, rowText(rows[0])], [1, "装备|5|精钢刀|wuqi_dao_01|1|金|绑定|80 / 100|删除"], "只看装备页");
  pageSel.value = "0";
  pageSel.fire("change");

  // 关键字：名称 / configID 子串，输入即筛；没匹配给空态
  const keyword = view.collect("INPUT").find((n) => (n.attrs.placeholder || "").startsWith("关键字（名称"));
  keyword.value = "wuqi";
  keyword.fire("input");
  eq(bodyRows(view).length, 1, "按 configID 子串筛");
  ok(bodyRows(view)[0].textContent.includes("精钢刀"), "configID 命中显示名称");
  keyword.value = "矿石";
  keyword.fire("input");
  eq(bodyRows(view).length, 1, "按名称子串筛");
  keyword.value = "不存在的东西";
  keyword.fire("input");
  eq([bodyRows(view).length, bodyRows(view)[0].textContent], [1, "（没有匹配的物品）"], "没匹配的空态");
  keyword.value = "";
  keyword.fire("input");
  eq(bodyRows(view).length, 7, "清空关键字回全部");

  // 轮询重读：静默再来一趟
  const before = countOf(w.posted, (l) => l === "gm bag 岳绮丝");
  await inst.refresh();
  eq(countOf(w.posted, (l) => l === "gm bag 岳绮丝"), before + 1, "refresh 静默重读清单");

  // 换目标：读新目标的背包
  inst.setTarget("风清扬");
  await settle();
  eq(w.posted.at(-1), "gm bag 风清扬", "换目标即读新目标");
  eq(bodyRows(view).map(rowText), OTHER_TEXT, "表格换成新目标的背包");
  ok(view.textContent.includes(OTHER_STAT), "计数读数换成新目标的");
}

/* ================= 三、删除 ================= */
{
  const w = bagWorld();
  const { view, ctx } = await mount("bag", w, appDir, { target: "岳绮丝" });
  const dels = () => w.deletes.map((d) => [d.view, d.slot, d.count].join("."));

  // 单件：确认框；取消不发
  clickDel(bodyRows(view)[4]);
  await settle();
  ok(dialogButton(ctx, "删除"), "弹确认框");
  ok(ctx.document.getElementById("dlg-root").textContent.includes("精钢刀（wuqi_dao_01）"), "确认框带件名");
  dialogButton(ctx, "取消").fire("click");
  await settle();
  eq(dels(), [], "取消不发");

  clickDel(bodyRows(view)[4]);
  await settle();
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(dels(), ["121.5."], "单件删除：gm bag <who> del <视图> <格>（不带数量）");
  ok(consoleHas(view, "gm bag 岳绮丝 del 121 5", ["gm bag 岳绮丝: 已删 精钢刀（wuqi_dao_01） ×1（视图 121 格 5）"]), "删除进控制台并带 world 回执");
  ok(w.posted.at(-1) === "gm bag 岳绮丝", "删完重读清单");
  eq(bodyRows(view).length, 6, "该行消失");
  ok(toasts(ctx).includes("删除物品"), "成功提示");

  // 成组的件：对话框带件数（缺省整组 → 不带数量位）
  clickDel(bodyRows(view)[0]); // 金疮药 ×7
  await settle();
  const dlgInput = () => ctx.document.getElementById("dlg-root").find((n) => n.tagName === "INPUT");
  eq(dlgInput().value, "7", "件数缺省＝整组");
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(dels().at(-1), "2.9.", "件数没改＝整组：命令不带数量位");
  eq(bodyRows(view).length, 5, "整组删掉");

  // 改小件数 → 带数量位；清单重读后数量跟着变
  clickDel(bodyRows(view).find((r) => r.textContent.includes("铁矿石"))); // 铁矿石 ×40
  await settle();
  dlgInput().value = "15";
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(dels().at(-1), "123.12.15", "改小件数：gm bag <who> del <视图> <格> <件数>");
  const ore = rowText(bodyRows(view).find((r) => r.textContent.includes("铁矿石")));
  ok(ore === "材料|12|铁矿石|material_ore_01|25 / 999|-|-|-|删除", "部分删除后余量：" + ore);

  // 超量 / 非数字：拦下不发
  const postedBefore = w.posted.length;
  for (const bad of ["26", "0", "abc", "-1"]) {
    clickDel(bodyRows(view).find((r) => r.textContent.includes("铁矿石")));
    await settle();
    dlgInput().value = bad;
    dialogButton(ctx, "删除").fire("click");
    await settle();
  }
  eq(w.posted.length, postedBefore, "件数不合法不发");
  ok(toasts(ctx).includes("件数要填 1–25 的整数"), "件数不合法的提示");

  // 不可丢弃的件：确认框点明「玩家自己删不掉」，GM 照删
  clickDel(bodyRows(view).find((r) => r.textContent.includes("信物")));
  await settle();
  ok(ctx.document.getElementById("dlg-root").textContent.includes("玩家自己删不掉的件"), "不可丢弃的件在确认框里点明");
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(dels().at(-1), "2.7.", "不可丢弃的件 GM 照删");

  // 扩容包：单独措辞；视图是扩展页的号
  clickDel(bodyRows(view).find((r) => r.textContent.includes("锦囊")));
  await settle();
  ok(ctx.document.getElementById("dlg-root").textContent.includes("删掉扩容包"), "扩容包的确认框单独措辞");
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(dels().at(-1), "3.1.", "删扩容包：扩展页视图 3");
  ok(!bodyRows(view).some((r) => r.textContent.includes("锦囊")), "扩容包行消失");
}

// 确认框开着的时候目标被换掉（弹窗挂在应用级节点上，切页 / 换目标都不会关它）：命令打的
// 还是确认框里说的那个角色
{
  const w = bagWorld();
  const { view, ctx, inst } = await mount("bag", w, appDir, { target: "岳绮丝" });
  clickDel(bodyRows(view)[0]); // 金疮药 ×7
  await settle();
  ok(dialogButton(ctx, "删除"), "弹确认框");
  inst.setTarget("风清扬");
  await settle();
  eq(bodyRows(view).map(rowText), OTHER_TEXT, "弹窗开着，表格已换成新目标的背包");
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(w.deletes, [{ who: "岳绮丝", view: "2", slot: "9", count: "" }], "命令打的是确认框里的角色，不是此刻的目标");
  ok(consoleHas(view, "gm bag 岳绮丝 del 2 9", ["gm bag 岳绮丝: 已删 金疮药（additem_0011） ×7（视图 2 格 9）"]), "控制台里的命令与回执都是岳绮丝的");
}

// world 拒收（如扩容包扩出的格里还有物品）：提示原因、行还在
{
  const w = bagWorld();
  const refuse = "gm bag: 扩容包 锦囊（SC_ITEMBAG_005） 扩出的格子 19–36 里还有物品：信物（quest_mark）（格 19）——先删它";
  w.refuse = refuse;
  const { view, ctx } = await mount("bag", w, appDir, { target: "岳绮丝" });
  clickDel(bodyRows(view)[3]);
  await settle();
  dialogButton(ctx, "删除").fire("click");
  await settle();
  eq(w.deletes.length, 1, "删除命令照发");
  ok(consoleHas(view, "gm bag 岳绮丝 del 3 1", [refuse]), "world 的拒收原因进控制台");
  ok(toasts(ctx).includes("没有删成") && toasts(ctx).includes("先删它"), "提示没删成与原因");
  ok(bodyRows(view).some((r) => r.textContent.includes("锦囊")), "被拒的行还在");
}

/* ================= 四、空态与取不到 ================= */
{
  // 没选目标：不发、空态；也没有删除按钮可点
  const w = bagWorld();
  const bare = await mount("bag", w, appDir);
  eq(w.posted, [], "无目标不发");
  eq(bodyRows(bare.view)[0].textContent, "（先选择目标角色）", "无目标的空态");
  eq(bare.view.collect("BUTTON").filter((b) => b.textContent === "删除").length, 0, "无目标没有删除按钮");

  // 空背包
  const emptyW = bagWorld();
  emptyW.rows = [];
  const empty = await mount("bag", emptyW, appDir, { target: "岳绮丝" });
  eq(bodyRows(empty.view)[0].textContent, "（背包是空的）", "空背包的空态");

  // 旧版 world / 目标不存在 / world 不可达：说明行给原因
  const oldW = bagWorld();
  oldW.listError = 'gm: unknown subcommand "bag"';
  const old = await mount("bag", oldW, appDir, { target: "岳绮丝" });
  ok(old.view.textContent.includes("world 不认 gm bag（旧版 world，需重编 world）"), "旧版 world 的提示");
  eq(bodyRows(old.view)[0].textContent, "（没取到背包）", "取不到的空态");

  const goneW = bagWorld();
  goneW.listError = 'gm bag 岳绮丝: player "岳绮丝" not found';
  const gone = await mount("bag", goneW, appDir, { target: "岳绮丝" });
  ok(gone.view.textContent.includes("player \"岳绮丝\" not found"), "目标不存在的原因");

  const downW = bagWorld();
  downW.rawError = "echo 不可达";
  const down = await mount("bag", downW, appDir, { target: "岳绮丝" });
  ok(down.view.textContent.includes("echo 不可达"), "world 不可达的原因");
}

/* ================= 五、迟到的旧目标清单丢弃 ================= */
{
  const w = bagWorld();
  const { view, inst } = await mount("bag", w, appDir, { target: "岳绮丝" });
  eq(bodyRows(view).length, 7, "岳绮丝的背包");
  // 岳绮丝的清单应答挂起 → 换目标读风清扬 → 旧应答这时才回：不作数
  w.holdList = true;
  inst.refresh();
  eq(w.held.length, 1, "岳绮丝的清单应答已挂起");
  inst.setTarget("风清扬");
  await settle();
  eq(bodyRows(view).map(rowText), OTHER_TEXT, "换成风清扬的背包");
  w.held[0]();
  await settle();
  eq(bodyRows(view).map(rowText), OTHER_TEXT, "迟到的旧目标清单被丢弃");
  ok(view.textContent.includes(OTHER_STAT), "计数读数仍是新目标的");
  ok(!view.textContent.includes("道具 3 · 装备 1"), "旧目标的计数读数没有回来");
}

console.log("all assertions passed");
process.exit(0);
