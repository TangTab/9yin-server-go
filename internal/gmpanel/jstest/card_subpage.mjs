// card_subpage.mjs —— GM 控制台「风物志 / 身份装」子页回归（由 Go 测试 jstest_test.go
// TestCardSubpageJS 在 Node 可用时调起）：
//   - 风物志：gm card <who> grantall | list | push；卡号三键 give / equip / unequip <卡号>；
//     全脱不带卡号；卡号空不发；
//   - 身份装 / 时装：gm fashion <who> grantall | list | push；wear <configID>（首尾空白去掉）；
//     unequip [槽位属性名]；configID 空不发；
//   - 无目标不发。
// 命令行方言与 world（card.go gmCard / fashion.go gmFashion）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { makeWorld, mount, button, byPlaceholder, settle } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };
const click = async (view, label) => {
  const b = button(view, label);
  ok(b, "按钮：" + label);
  await b.fire("click");
  await settle();
};

{
  const w = makeWorld();
  const { view } = await mount("card", w, appDir, { target: "岳绮丝" });
  eq(w.stateQueries.length, 0, "本页没有静默读数");
  const cardNo = view.find((n) => n.tagName === "INPUT" && n.getAttribute("type") === "number");
  ok(cardNo, "卡号输入框");
  const suit = byPlaceholder(view, "服装 configID");
  ok(suit, "服装 configID 输入框");
  const [slotSel] = view.collect("SELECT");
  eq(slotSel.options.map((o) => o.value), ["", "Suit", "FashionCoat", "FashionHat", "FashionShoes", "NewSuit", "NewFashionCoat", "NewFashionHat", "NewFashionShoes"],
    "卸下拉：全部 + 八个服装槽属性名（官方 equipbox.ini）");

  let before = w.posted.length;
  for (const [label, cmd] of [["一键全收集", "grantall"], ["看收集 / 穿戴", "list"], ["重推卡牌表", "push"]]) {
    await click(view, label);
    eq(w.posted.at(-1), "gm card 岳绮丝 " + cmd, label);
  }
  eq(w.posted.length, before + 3, "三条卡牌命令");
  // 卡号空：卡号三键都不发
  for (const label of ["发卡牌道具", "穿戴此卡", "脱此卡"]) await click(view, label);
  eq(w.posted.length, before + 3, "卡号空不发");
  cardNo.value = "9";
  for (const [label, cmd] of [["发卡牌道具", "give 9"], ["穿戴此卡", "equip 9"], ["脱此卡", "unequip 9"]]) {
    await click(view, label);
    eq(w.posted.at(-1), "gm card 岳绮丝 " + cmd, label);
  }
  await click(view, "全脱");
  eq(w.posted.at(-1), "gm card 岳绮丝 unequip", "全脱不带卡号");
  eq(w.posted.length, before + 7, "卡牌段共七条命令");

  before = w.posted.length;
  for (const [label, cmd] of [["一键全激活", "grantall"], ["看栏位 / 激活", "list"], ["重推时装表", "push"]]) {
    await click(view, label);
    eq(w.posted.at(-1), "gm fashion 岳绮丝 " + cmd, label);
  }
  await click(view, "穿戴此装");
  eq(w.posted.length, before + 3, "服装 configID 空不发");
  suit.value = " shaolin01 ";
  await click(view, "穿戴此装");
  eq(w.posted.at(-1), "gm fashion 岳绮丝 wear shaolin01", "穿戴：configID 去首尾空白");
  await click(view, "卸下");
  eq(w.posted.at(-1), "gm fashion 岳绮丝 unequip", "卸下：全部槽不带参数");
  slotSel.value = "FashionHat";
  await click(view, "卸下");
  eq(w.posted.at(-1), "gm fashion 岳绮丝 unequip FashionHat", "卸下：选了槽位属性名");
  eq(w.posted.length, before + 6, "时装段共六条命令");
  eq(w.playersCalls, 0, "名单懒加载：本页没打开下拉");

  // 无目标：按钮一律不发
  const bare = await mount("card", makeWorld(), appDir);
  bare.view.find((n) => n.tagName === "INPUT" && n.getAttribute("type") === "number").value = "9";
  byPlaceholder(bare.view, "服装 configID").value = "shaolin01";
  for (const label of ["一键全收集", "看收集 / 穿戴", "重推卡牌表", "发卡牌道具", "穿戴此卡", "脱此卡", "全脱",
    "一键全激活", "看栏位 / 激活", "重推时装表", "穿戴此装", "卸下"]) await click(bare.view, label);
  eq(bare.view.textContent.includes("$ gm"), false, "无目标不发命令");
}

console.log("all assertions passed");
