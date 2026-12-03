// qinggong_subpage.mjs —— GM 控制台「大轻功」子页回归（由 Go 测试 jstest_test.go
// TestQingGongSubpageJS 在 Node 可用时调起）：
//   - 学会全部 / 读数 / 重推视图（gm qinggong … / gm view … 46）；
//   - 实例 configID 空：学会 / 激活不发；填了才发；
//   - 御风：起跑两段流（gm yufeng on）/ 清御风（gm yufeng off）；
//   - 无目标不发。
// 命令行方言与 world（gmqinggong.go / yufeng.go）逐字对得上。环境变量：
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
  const { view } = await mount("qinggong", w, appDir, { target: "岳绮丝" });
  eq(w.stateQueries.length, 0, "本页没有静默读数");
  const qgID = byPlaceholder(view, "实例 configID（QG_JH_gj_001…）");
  ok(qgID, "实例 configID 输入框");

  let before = w.posted.length;
  for (const [label, cmd] of [
    ["学会全部", "gm qinggong 岳绮丝 learn all"],
    ["读数", "gm qinggong 岳绮丝 info"],
    ["重推视图", "gm view 岳绮丝 46"],
  ]) {
    await click(view, label);
    eq(w.posted.at(-1), cmd, label);
  }
  // configID 空：两键都不发
  for (const label of ["学会", "激活"]) await click(view, label);
  eq(w.posted.length, before + 3, "configID 空不发");
  qgID.value = "QG_JH_gj_001";
  for (const [label, cmd] of [
    ["学会", "gm qinggong 岳绮丝 learn QG_JH_gj_001"],
    ["激活", "gm qinggong 岳绮丝 active QG_JH_gj_001"],
  ]) {
    await click(view, label);
    eq(w.posted.at(-1), cmd, label);
  }
  eq(w.posted.length, before + 5, "轻功段共五条命令");

  for (const [label, cmd] of [
    ["起跑两段流", "gm yufeng 岳绮丝 on"],
    ["清御风", "gm yufeng 岳绮丝 off"],
  ]) {
    await click(view, label);
    eq(w.posted.at(-1), cmd, label);
  }
  eq(w.posted.length, before + 7, "御风段两条命令");
}

{
  // 无目标不发
  const w = makeWorld();
  const { view } = await mount("qinggong", w, appDir, { target: "" });
  for (const label of ["学会全部", "读数", "起跑两段流"]) await click(view, label);
  eq(w.posted.length, 0, "无目标零命令");
}

console.log("all assertions passed");
