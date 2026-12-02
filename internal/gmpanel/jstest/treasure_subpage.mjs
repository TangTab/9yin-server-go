// treasure_subpage.mjs —— GM 控制台「火浣台」子页回归（由 Go 测试 jstest_test.go
// TestTreasureSubpageJS 在 Node 可用时调起）：
//   - 发放：gm treasure <who> give <configID> <n>（下拉七项 / 件数 / 应答摘要）；
//   - 免格位开窗四键：gm treasure <who> window 1|2|3|4；
//   - 无目标不发；件数非法不发。
// 命令行方言与 world（gmcmd.go gmTreasure）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { makeWorld, mount, button, settle, consoleHas } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

{
  const w = makeWorld();
  const { view } = await mount("treasure", w, appDir, { target: "岳绮丝" });
  eq(w.stateQueries.length, 0, "本页没有静默读数");
  const [itemSel] = view.collect("SELECT");
  ok(itemSel, "物品下拉");
  eq(itemSel.options.map((o) => o.value), [
    "gn_Procon_001", "hecheng_treasure_10003", "treasure_hht_1", "treasure_hht_2", "treasure_hht_3", "treasure_hht_4", "treasure_31111",
  ], "发放下拉七项（官服兑换链上的件）");
  const countIn = view.find((n) => n.tagName === "INPUT" && n.getAttribute("type") === "number");
  ok(countIn, "件数输入框");
  eq(countIn.value, "10", "件数缺省 10");

  const before = w.posted.length;
  await button(view, "发放").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm treasure 岳绮丝 give gn_Procon_001 10", "发放：缺省火浣台 ×10");
  ok(consoleHas(view, "gm treasure 岳绮丝 give gn_Procon_001 10", ["ok"]), "应答进控制台");
  ok(view.textContent.includes("未辨识的是箱") === false, "应答后说明行换成 world 的摘要（ok）");

  itemSel.value = "treasure_31111";
  countIn.value = "1";
  await button(view, "发放").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm treasure 岳绮丝 give treasure_31111 1", "发放成品翡翠墨玉璜 ×1");

  for (const [label, kind] of [["精炼", "1"], ["属性值重制", "2"], ["洗炼", "3"], ["兑换（浣金鼎）", "4"]]) {
    await button(view, label).fire("click");
    await settle();
    eq(w.posted.at(-1), "gm treasure 岳绮丝 window " + kind, "开窗：" + label);
  }
  eq(w.posted.length, before + 6, "两次发放 + 四次开窗 = 六条命令");
  eq(w.playersCalls, 0, "名单懒加载：本页没打开下拉");

  // 件数非法（0 / 空）不发
  countIn.value = "0";
  await button(view, "发放").fire("click");
  await settle();
  eq(w.posted.length, before + 6, "件数 0 不发");
  countIn.value = "";
  await button(view, "发放").fire("click");
  await settle();
  eq(w.posted.length, before + 6, "件数空不发");

  // 无目标：按钮一律不发
  const bare = await mount("treasure", makeWorld(), appDir);
  for (const label of ["发放", "精炼", "属性值重制", "洗炼", "兑换（浣金鼎）"]) await button(bare.view, label).fire("click");
  await settle();
  eq(bare.view.textContent.includes("$ gm"), false, "无目标不发命令");
}

console.log("all assertions passed");
