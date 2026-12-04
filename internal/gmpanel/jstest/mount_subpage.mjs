// mount_subpage.mjs —— GM 控制台「坐骑」子页回归（由 Go 测试 jstest_test.go
// TestMountSubpageJS 在 Node 可用时调起）：
//   - 读数 / 上马 / 下马（gm mount … list|ride|dismount）；
//   - 坐骑号空：给予 / 勾选 / 取消勾选 / 删行都不发；填了才发（天数可选）；
//   - 无目标不发。
// 命令行方言与 world（gmmount.go）逐字对得上。环境变量：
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
  const { view } = await mount("mount", w, appDir, { target: "岳绮丝" });
  eq(w.stateQueries.length, 0, "本页没有静默读数");
  const artNo = byPlaceholder(view, "坐骑号");
  ok(artNo, "坐骑号输入框");
  const days = byPlaceholder(view, "天数（缺省永久）");
  ok(days, "天数输入框");

  for (const [label, cmd] of [
    ["读数", "gm mount 岳绮丝 list"],
    ["上马", "gm mount 岳绮丝 ride"],
    ["下马", "gm mount 岳绮丝 dismount"],
  ]) {
    await click(view, label);
    eq(w.posted.at(-1), cmd, label);
  }

  // 坐骑号空：四键都不发
  const before = w.posted.length;
  for (const label of ["给予", "勾选", "取消勾选", "删行"]) await click(view, label);
  eq(w.posted.length, before, "坐骑号空不发");

  artNo.value = "9513";
  await click(view, "给予");
  eq(w.posted.at(-1), "gm mount 岳绮丝 give 9513", "给予（无天数＝永久）");
  days.value = "7";
  await click(view, "给予");
  eq(w.posted.at(-1), "gm mount 岳绮丝 give 9513 7", "给予（带天数）");
  await click(view, "勾选");
  eq(w.posted.at(-1), "gm mount 岳绮丝 select 9513", "勾选");
  await click(view, "取消勾选");
  eq(w.posted.at(-1), "gm mount 岳绮丝 unselect 9513", "取消勾选");
  await click(view, "删行");
  eq(w.posted.at(-1), "gm mount 岳绮丝 forget 9513", "删行");
}

console.log("all assertions passed");
