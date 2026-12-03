// feature_subpage.mjs —— GM 控制台新增功能的回归（由 Go 测试 jstest_test.go 在
// Node 可用时调起）：
//   - 控制台补全弹层：输入即出候选、Tab 补全、↑↓ 选、半个词上 Enter 先补全、
//     Esc 收起、目标位按需拉名单、翻历史；
//   - 「定制装备」子页：gm equiptmpl weapon / armor / wrist 命令行、套路下拉
//     （gm taolu <type> 取清单）；
//   - 「经脉」子页：gm jingmai info 静默读数解析、list、reset（确认框）；
//   - 「全局参数」页：gm ratio 读 / 设 / 回缺省与热值标记、非法入参。
// 命令行方言与 world（gmcmd.go / equiptmpl.go / jingmai.go / globalratio.go）
// 逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { El } from "./fakedom.mjs";
import { makeWorld, mount, button, settle, consoleHas, consoleInput, dialogButton } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => assertDeep(a, b, msg);
function assertDeep(a, b, msg) {
  // 不引 node:assert 之外的依赖：JSON 串比较（vm 上下文的数组是异 realm 的）
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
}
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

const acPop = (view) => view.find((n) => n._class === "ac-pop");
const acItems = (view) => acPop(view).find((n) => n._class === "ac-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "ac-item");
const acVals = (view) => acItems(view).map((n) => n.children[0].textContent);
const acActive = (view) => acItems(view).find((n) => n._class.split(" ").includes("on"));

/* ================= 一、控制台补全弹层 ================= */
{
  const w = makeWorld();
  const { view } = await mount("role", w, appDir, { target: "岳绮丝" });
  const input = consoleInput(view);
  ok(input, "控制台输入框");
  ok(acPop(view).hidden, "初始收起");
  const before = w.posted.length;

  // 输入即出候选：命令名前缀
  input.value = "gm st";
  input.fire("input");
  ok(!acPop(view).hidden, "输入后展开");
  eq(acVals(view), ["state"], "命令名前缀过滤");
  ok(acPop(view).textContent.includes("gm <命令>"), "命令列表面的用法行");
  ok(acItems(view)[0].textContent.includes("读角色状态快照"), "候选里带命令说明");
  ok(acItems(view)[0].textContent.includes("gm state <who>"), "候选里带该命令的用法");

  // Tab 补全 → 目标位：名单没取过 → 按需拉一次，候选 = 名单
  eq(w.playersCalls, 0, "打字到目标位之前不请求名单");
  input.fire("keydown", { key: "Tab" });
  ok(input.value === "gm state ", "Tab 补全命令名：得到 " + input.value);
  ok(acPop(view).textContent.includes("gm state <who>"), "补全后用法行切到该命令");
  await settle();
  eq(w.playersCalls, 1, "走到目标位才拉名单（懒加载，一次）");
  eq(acVals(view), ["岳绮丝", "风清扬"], "目标位候选 = 名单");
  ok(acActive(view) === acItems(view)[0], "默认高亮第一项");

  // ↑↓ 在候选间移动；继续输入即过滤
  input.fire("keydown", { key: "ArrowDown" });
  ok(acActive(view) === acItems(view)[1], "↓ 移到第二项");
  input.fire("keydown", { key: "ArrowUp" });
  ok(acActive(view) === acItems(view)[0], "↑ 移回第一项");
  input.value = "gm state 岳";
  input.fire("input");
  eq(acVals(view), ["岳绮丝"], "目标位按名字过滤");

  // 半个词上 Enter：先补全不发送；恰好完整再 Enter 才发送
  input.fire("keydown", { key: "Enter" });
  ok(input.value === "gm state 岳绮丝 ", "Enter 在半个词上先补全：得到 " + input.value);
  eq(w.posted.length, before, "补全不发送");
  input.fire("keydown", { key: "Enter" });
  await settle();
  eq(w.posted.at(-1), "gm state 岳绮丝", "完整命令 Enter 发送");
  ok(consoleHas(view, "gm state 岳绮丝", w.stateLines()), "应答（gm state 六行）进控制台");
  ok(input.value === "", "发送后清空");
  ok(acPop(view).hidden, "发送后收起补全");

  // Esc 收起；自由参数位只给提示；发送按钮不走补全
  input.value = "gm set 岳绮丝 hp ";
  input.fire("input");
  eq(acVals(view), [], "自由参数位没有候选");
  ok(acPop(view).textContent.includes("数值 ≥ 0") && acPop(view).textContent.includes("gm set <who> <prop> <value>"), "自由参数位：提示 + 用法行");
  input.fire("keydown", { key: "Escape" });
  ok(acPop(view).hidden, "Esc 收起");
  input.value = "gm st";
  input.fire("input");
  button(view, "发送").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm st", "发送按钮按原文发送（不补全）");

  // 子动作分支
  input.value = "gm equiptmpl 岳绮丝 weapon ";
  input.fire("input");
  eq(acVals(view), ["101", "102", "103", "104", "105", "106", "107", "108", "122"], "定制装备：武器类型候选");
  input.fire("keydown", { key: "Tab" });
  ok(input.value === "gm equiptmpl 岳绮丝 weapon 101 ", "Tab 取第一项");
  eq(acVals(view), ["cook", "smith"], "下一位：制作口径");
  input.fire("keydown", { key: "Escape" });

  // 翻历史：无候选时 ↑↓ 才翻；翻回末尾还原半行
  input.value = "";
  input.fire("keydown", { key: "ArrowUp" });
  ok(input.value === "gm st", "↑ 取上一条：" + input.value);
  input.fire("keydown", { key: "ArrowUp" });
  ok(input.value === "gm state 岳绮丝", "↑ 再上一条");
  input.fire("keydown", { key: "ArrowDown" });
  ok(input.value === "gm st", "↓ 下一条");
  input.value = "gm li";
  input.fire("input");
  input.fire("keydown", { key: "ArrowUp" }); // 候选里有 livepoint 等：先在候选里移动，不翻历史
  ok(input.value === "gm li", "候选存在时 ↑ 不翻历史");
  ok(acActive(view) === acItems(view)[acItems(view).length - 1], "↑ 环到最后一项");
  input.fire("keydown", { key: "Escape" });
  input.fire("keydown", { key: "ArrowUp" });
  ok(input.value === "gm st", "Esc 后 ↑ 翻历史");
}

/* ================= 二、定制装备子页 ================= */
{
  const w = makeWorld();
  // gm taolu 的清单桩（world equiptaolu.go 方言 `>键|名|实n 虚n 怒n`；类型没有套路时回 usage）
  w.answer = (line) => {
    if (line === "gm taolu 101") return [">cs_by_xyjj|两仪剑法|实6 虚2 怒2", ">cs_wd_tjj|太极剑|实8 虚2 怒2", ">end"];
    if (line.startsWith("gm taolu ")) return [">usage: gm taolu <101|102|103|104|105|106|107|108|122>", ">end"];
    return ["ok"];
  };
  const { view } = await mount("equip", w, appDir, { target: "岳绮丝" });
  const [weaponSel, crafterSel, taoluSel, armorSel] = view.collect("SELECT");
  ok(weaponSel && crafterSel && taoluSel && armorSel, "四个下拉");
  eq(weaponSel.options.map((o) => o.value), ["101", "102", "103", "104", "105", "106", "107", "108", "122"], "武器类型");
  eq(armorSel.options.map((o) => o.value), ["helmet", "amulet", "cloth", "pants", "leg", "shoes", "ear", "ring"], "防具八部位");
  eq(crafterSel.value, "smith", "缺省铁匠口径（带招式词条）");
  eq(w.stateQueries.length, 0, "本页没有静默读数");
  // 装页按缺省武器类型取一次套路清单（静默，不进控制台）；下拉 = 随机 + 清单
  eq(w.posted.filter((l) => l.startsWith("gm taolu ")), ["gm taolu 101"], "装页取缺省武器类型的套路清单");
  ok(!view.textContent.includes("$ gm taolu"), "取清单不进控制台");
  eq(taoluSel.options.map((o) => o.value), ["", "cs_by_xyjj", "cs_wd_tjj"], "套路下拉：随机 + 清单键");
  eq(taoluSel.value, "", "缺省随机套路");
  ok(taoluSel.options[2].textContent.includes("太极剑（cs_wd_tjj）") && taoluSel.options[2].textContent.includes("实8 虚2 怒2"), "选项文案：" + taoluSel.options[2].textContent);
  ok(!view.textContent.includes("没取到"), "有清单时不出失败说明");
  const before = w.posted.length;
  await button(view, "生成武器").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm equiptmpl 岳绮丝 weapon 101 smith", "武器：缺省 101 + 铁匠口径 + 随机套路（不带套路位）");
  ok(consoleHas(view, "gm equiptmpl 岳绮丝 weapon 101 smith", ["ok"]), "应答进控制台");
  ok(view.textContent.includes("生成的装备") === false, "应答后说明行换成 world 的摘要");
  taoluSel.value = "cs_wd_tjj";
  await button(view, "生成武器").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm equiptmpl 岳绮丝 weapon 101 smith cs_wd_tjj", "选了套路：命令带套路键");
  // 换武器类型：重取清单；该类型没有套路 → 只剩随机、说明行给 world 的回执
  weaponSel.value = "122";
  weaponSel.fire("change");
  await settle();
  eq(w.posted.at(-1), "gm taolu 122", "换武器类型重取清单");
  eq(taoluSel.options.map((o) => o.value), [""], "没有套路的武器类型只剩随机");
  ok(view.textContent.includes("没取到 122 的套路清单"), "说明行给原因");
  armorSel.value = "ring";
  await button(view, "生成防具").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm equiptmpl 岳绮丝 armor ring", "防具：戒指");
  await button(view, "生成护腕").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm equiptmpl 岳绮丝 wrist", "护腕无参数");
  eq(w.posted.slice(before), ["gm equiptmpl 岳绮丝 weapon 101 smith", "gm equiptmpl 岳绮丝 weapon 101 smith cs_wd_tjj", "gm taolu 122", "gm equiptmpl 岳绮丝 armor ring", "gm equiptmpl 岳绮丝 wrist"], "四次生成四条命令＋一次清单重取");
  eq(w.playersCalls, 0, "名单懒加载：本页没打开下拉");

  // 另一副清单：换武器类型后下拉换成新类型的清单
  const w3 = makeWorld();
  w3.answer = (line) => (line === "gm taolu 101" ? [">cs_wd_tjj|太极剑|实8 虚2 怒2", ">end"] : [">cs_jsz|君子腿法|实5 虚1 怒1", ">end"]);
  const third = await mount("equip", w3, appDir, { target: "岳绮丝" });
  const sel3 = third.view.collect("SELECT")[2];
  eq(sel3.options.map((o) => o.value), ["", "cs_wd_tjj"], "首读 = 缺省类型的清单");
  const weapon3 = third.view.collect("SELECT")[0];
  weapon3.value = "122";
  weapon3.fire("change");
  await settle();
  eq(sel3.options.map((o) => o.value), ["", "cs_jsz"], "新清单到位");
  ok(sel3.options[1].textContent.includes("君子腿法（cs_jsz）"), "选项文案：" + sel3.options[1].textContent);

  // 无目标：按钮一律不发（取清单本来就没有目标，不算）
  const bare = await mount("equip", makeWorld(), appDir);
  for (const label of ["生成武器", "生成防具", "生成护腕"]) await button(bare.view, label).fire("click");
  await settle();
  eq(bare.view.textContent.includes("$ gm"), false, "无目标不发命令");
}

/* ================= 三、经脉子页 ================= */
{
  const w = makeWorld();
  const { ctx, view } = await mount("jingmai", w, appDir, { target: "岳绮丝" });
  // 首读：gm jingmai info 静默（不进控制台）
  eq(w.stateQueries, ["gm jingmai 岳绮丝 info"], "指定目标后首读经脉读数");
  ok(!view.textContent.includes("$ gm jingmai"), "读数不进应答输出");
  const cells = Object.fromEntries(view.collect("DIV").filter((n) => n._class === "state-cell").map((c) => [c.children[0].textContent, c.children[1].textContent]));
  eq(cells["修炼中"], "jm_a", "读数解析：修炼中");
  eq(cells["已激活 / 条数上限"], "2 / 3：jm_a, jm_b", "已激活 / 条数上限");
  eq(cells["总层数"], "5");
  eq(cells["今日真气"], "120 / 500");
  eq(cells["穴位"], "7");
  eq(cells["珍宝"], "2");
  eq(cells["武技点"], "81 / 95");
  eq(cells["加成位"], "StaAdd, MaxHPAdd");

  await button(view, "经脉列表").fire("click");
  await settle();
  eq(w.posted.at(-1), "gm jingmai 岳绮丝 list", "经脉列表进控制台");

  // 重置：先确认，取消不发（也不重读）；确认后发 reset、应答进控制台、重读读数
  const cmds = () => w.posted.filter((l) => !/ info$/.test(l)); // posted 含静默读数，这里只数进控制台的命令
  const before = cmds().length;
  const readsBefore = w.stateQueries.length;
  await button(view, "重置经脉数据").fire("click");
  await settle();
  ok(dialogButton(ctx, "重置"), "弹确认框");
  dialogButton(ctx, "取消").fire("click");
  await settle();
  eq(cmds().length, before, "取消不发");
  eq(w.stateQueries.length, readsBefore, "取消不重读");
  await button(view, "重置经脉数据").fire("click");
  await settle();
  const dlg = ctx.document.getElementById("dlg-root");
  ok(dlg.textContent.includes("不可撤销"), "确认框写明不可撤销");
  dialogButton(ctx, "重置").fire("click");
  await settle();
  eq(cmds().at(-1), "gm jingmai 岳绮丝 reset", "重置经脉数据");
  ok(consoleHas(view, "gm jingmai 岳绮丝 reset", ["ok"]), "应答进控制台");
  eq(w.stateQueries.length, readsBefore + 1, "重置后重读一次读数");

  // 读不到经脉（没有目录）：world 回一行说明、没有读数行 → 说明行给原因，不出读数格
  const w2 = makeWorld();
  w2.jingmaiInfo = "gm jingmai %WHO%: 没有经脉目录（数据根缺 jingmai.ini）";
  const noInfo = await mount("jingmai", w2, appDir, { target: "岳绮丝" });
  ok(noInfo.view.textContent.includes("没有经脉目录"), "读数失败给原因");
  eq(noInfo.view.collect("DIV").filter((n) => n._class === "state-cell").length, 0, "不出读数格");
}

/* ================= 四、全局参数页 ================= */
{
  const w = makeWorld();
  const ctx2 = (await import("./fakedom.mjs")).installContext(appDir, { fetch: w.fetch });
  const view = new El("div");
  ctx2.Pages.ratio.mount(view);
  await settle();
  eq(w.posted, ["gm ratio", "gm loot"], "挂载读一次 gm ratio 与 gm loot");
  const rows = view.collect("TR").slice(1);
  eq(rows.length, 6, "六个倍率（含 respawn / drop）");
  const rowText = (tr) => tr.children.map((td) => td.textContent);
  eq(rowText(rows[0]), ["演武收益倍率act", "×1", "NINEYIN_ACT_RATIO = 1", "每张卡收益与等额修为消耗，费用不变", "设置回缺省"], "第一行：演武");
  eq(rowText(rows[1]), ["历练转化速度倍率livepoint", "×1", "NINEYIN_LIVEPOINT_RATIO = 1", "每 100s 一步的历练转化量", "设置回缺省"], "第二行：历练转化速度");
  ok(!view.textContent.includes("null"), "条件子节点不留 null 文本");
  eq(rowText(rows[2])[0], "内修转化倍率faculty");
  eq(rowText(rows[3])[0], "真气获取倍率zhenqi");
  eq(rowText(rows[4])[0], "怪物重生间隔倍率respawn");
  eq(rowText(rows[5])[0], "怪物掉落倍率drop");

  // 非法入参不发；合法入参 → gm ratio <key> <倍率> → 重读 → 热值标记
  const liveRow = rows[1];
  const inp = liveRow.find((n) => n.tagName === "INPUT");
  const rowBtn = (label) => liveRow.find((n) => n.tagName === "BUTTON" && n.textContent === label);
  inp.value = "abc";
  rowBtn("设置").fire("click");
  await settle();
  eq(w.posted, ["gm ratio", "gm loot"], "非法入参不发");
  inp.value = "10";
  rowBtn("设置").fire("click");
  await settle();
  eq(w.posted.slice(-3), ["gm ratio livepoint 10", "gm ratio", "gm loot"], "设置后重读");
  eq(rowText(liveRow).slice(0, 2), ["历练转化速度倍率livepoint", "×10热值"], "改过的标热值");
  eq(rowText(rows[0])[1], "×1", "别的行不变");
  ok(inp.value === "", "设置后清空输入");
  rowBtn("回缺省").fire("click");
  await settle();
  eq(w.posted.slice(-3), ["gm ratio livepoint reset", "gm ratio", "gm loot"], "回缺省");
  eq(rowText(liveRow)[1], "×1", "回到缺省、热值标记消失");

  // 怪物掉落倍率 drop 设置
  const dropRow = rows[5];
  const dropInp = dropRow.find((n) => n.tagName === "INPUT");
  const dropBtn = (label) => dropRow.find((n) => n.tagName === "BUTTON" && n.textContent === label);
  dropInp.value = "2";
  dropBtn("设置").fire("click");
  await settle();
  eq(w.posted.slice(-3), ["gm ratio drop 2", "gm ratio", "gm loot"], "drop 设置后重读");
  eq(rowText(dropRow).slice(0, 2), ["怪物掉落倍率drop", "×2热值"], "drop 标热值");

  // 怪物掉落策略卡片（gm loot 热切 + 回缺省）
  ok(view.textContent.includes("怪物掉落策略"), "展示怪物掉落策略卡片");
  ok(view.textContent.includes("NINEYIN_LOOT_MODE = normal"), "展示 env 缺省");
  button(view, "必掉 (always)").fire("click");
  await settle();
  eq(w.posted.slice(-3), ["gm loot always", "gm ratio", "gm loot"], "切换到 always 并重读");
  ok(view.textContent.includes("必掉 (always)热值"), "always 标热值");
  const lootCard = view.find((n) => n._class === "card" && n.textContent.includes("怪物掉落策略"));
  lootCard.find((n) => n.tagName === "BUTTON" && n.textContent === "回缺省").fire("click");
  await settle();
  eq(w.posted.slice(-3), ["gm loot reset", "gm ratio", "gm loot"], "loot 回缺省");
  ok(!view.textContent.includes("必掉 (always)热值"), "回缺省后热值标记消失");

  // world 不可达：横幅给原因与重试
  w.rawError = "echo 127.0.0.1:15001 不可达: dial tcp";
  button(view, "刷新").fire("click");
  await settle();
  ok(view.textContent.includes("world echo 不可达：echo 127.0.0.1:15001 不可达"), "错误横幅");
  ok(view.textContent.includes("重试"), "重试入口");
}

console.log("all assertions passed");
process.exit(0);
