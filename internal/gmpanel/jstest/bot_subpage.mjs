// bot_subpage.mjs —— GM 控制台「AI 玩家」子页回归（由 Go 测试 jstest_test.go
// TestBotSubpageJS 在 Node 可用时调起）：
//   - 套路下拉：打开才取清单（gm bot taolus，静默）、头一趟空应答补一趟、输入即过滤、
//     选中一套把可出的招填进招式框、弹层开着时放开内容卡的裁剪；
//   - 内功下拉：gm ngbooks 目录、选中带 configID；
//   - 生成命令行（gm bot <who> spawn …）：模式 / 分类 style= / 数量 / 名字（空格转下划线）/
//     套路键 /
//     skills= 的 configID 串（招式名按清单换号：先在所选套路里找，重名的原样交给
//     world）/ 内功与层数 / 血量 / 伤害；非数值不发；
//   - 状态表：gm bot <who> list 静默重读、点行选中、切模式 / 清除 / 解散选中；
//   - 无目标不发；清单取不到给原因；两个行解析纯函数。
// 命令行方言与 world（bot.go gmBotCommand / botconfig.go）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { makeWorld, mount, button, byPlaceholder, settle, consoleHas } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

// world 桩的套路清单（botconfig.go gmBotTaolus 行方言；echocli 已剥前导 >）。江湖散手
// 里也有一招叫「燕子掠波」：与太极剑的那招重名。
const TAOLUS = [
  "gm bot taolus: 3 个套路",
  "cs_wd_tjj|太极剑|4|3|CS_wd_tjj04:燕子掠波,CS_wd_tjj05:蜻蜓点水,CS_wd_tjj07:太极剑舞,CS_wd_tjj08:燕子惊潭|CS_wd_tjj01:狮子摇头:锁定技,CS_wd_tjj02:天马行空:无伤害包,CS_wd_tjj03:三环套月:无伤害包",
  "cs_jh_cqgf|粗浅功夫|3|1|CS_jh_cqgf02:白云盖顶,CS_jh_cqgf04:猛虎推山,CS_jh_cqgf06:拳打脚踢|CS_jh_cqgf01::锁定技",
  "cs_jh_san|江湖散手|1|0|CS_jh_san01:燕子掠波|",
];
// gm bot <who> list 的清单行（bot.go gmBotList 十二列方言；第二行是旧版 world 的十一列——
// 没有分类；状态列 sit＝打坐）
const LIST = [
  "太极剑客|follow|stand|5200/5200|0x0|(100,200)|4|cs_wd_tjj|ng_wd_001|两仪护心功|36/36|defense",
  "打手二号|assist|sit|300/5200|0xe000200|(101,201)|1|cs_jh_cqgf|-|-|-",
];
// gm ngbooks 的目录行（gmngbooks.go 行方言）
const NGBOOKS = [
  "gm ngbooks: 2 门（江湖×2=major）",
  "ng_wd_001|两仪护心功|ng_wd|武当|门派|阳|36|0|1,2,3",
  "ng_jh_001|坐忘功|ng_jh|江湖|江湖|阴|42|0|1,2,3",
];
const SPAWN_REPLY = ["gm bot 岳绮丝: spawned 1 bot(s) mode=follow", "套路=cs_wd_tjj 太极剑（7 招，AI 可出 4 招）", "太极剑客"];
const TAOLU_OPTIONS = ["不配（克隆档案原样的武学）", "随机套路（每只各摇一套）", "太极剑（cs_wd_tjj）", "粗浅功夫（cs_jh_cqgf）", "江湖散手（cs_jh_san）"];

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// botWorld() world 应答桩。taoluMode：ok | empty（头一趟空应答，world 冷启动）|
// usage（旧版 world 不认 gm bot taolus）
function botWorld(taoluMode = "ok") {
  const w = makeWorld();
  w.taoluCalls = 0;
  w.list = LIST;
  w.answer = (line) => {
    if (line === "gm bot taolus") {
      w.taoluCalls += 1;
      if (taoluMode === "usage") return ["usage: gm bot <who> [spawn|clear|list|follow|assist|dismiss] ..."];
      if (taoluMode === "empty" && w.taoluCalls === 1) return [];
      return TAOLUS;
    }
    if (line === "gm ngbooks") return NGBOOKS;
    if (/^gm bot \S+ list$/.test(line)) return w.list;
    if (/^gm bot \S+ spawn /.test(line)) return SPAWN_REPLY;
    return ["gm bot 岳绮丝: ok"];
  };
  return w;
}
const gmPosts = (w) => w.posted.filter((l) => l.startsWith("gm "));
const lastSpawn = (w) => gmPosts(w).filter((l) => l.includes(" spawn ")).at(-1);

const comboList = (input) => input.parent.find((n) => n._class === "combo-list");
const comboPop = (input) => input.parent.find((n) => n._class === "combo-pop");
const comboMeta = (input) => input.parent.find((n) => n._class === "combo-meta");
const options = (input) => comboList(input).collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt");
const optionLabels = (input) => options(input).map((o) => o.children[0].textContent);
// pick(input, 过滤词, 下标)：打开下拉 → 过滤 → 点第 index 项
const pick = async (input, filter, index) => {
  input.fire("focus");
  await settle();
  if (filter !== undefined) {
    input.value = filter;
    input.fire("input");
  }
  const opt = options(input)[index];
  ok(opt, "下拉里有第 " + index + " 项：" + JSON.stringify(optionLabels(input)));
  opt.fire("click");
};
const tableRows = (view) => view.find((n) => n.tagName === "TBODY").children.filter((c) => c.tagName === "TR").map((tr) => tr.children.map((td) => td.textContent));
// 内容卡（.card.col）：弹层开着时带 pop-out
const contentCard = (view) => view.find((n) => n._class.split(" ").includes("col") && n._class.split(" ").includes("card"));
const click = async (view, label) => {
  const b = button(view, label);
  ok(b, "按钮：" + label);
  await b.fire("click");
  await settle();
};

/* ---- 0. 行解析纯函数 ---- */
{
  const w = botWorld();
  const { ctx } = await mount("bot", w, appDir, { target: "岳绮丝" });
  const S = ctx.S;
  eq(S.parseBotTaolus(["usage: gm bot <who> ..."]), [], "没有计数头：不成清单（旧版 world 的用法行）");
  eq(S.parseBotTaolus(["gm bot taolus: 0 个套路"]), [], "零套路的清单");
  eq(S.parseBotTaolus([
    ">gm bot taolus: 1 个套路",
    ">cs_wd_tjj|太极剑|1|2|CS_wd_tjj04:燕子掠波|CS_wd_tjj01::锁定技,CS_wd_tjj02:天马行空:无伤害包",
  ]), [{
    key: "cs_wd_tjj", name: "太极剑",
    usable: [{ id: "CS_wd_tjj04", name: "燕子掠波", reason: "" }],
    rest: [{ id: "CS_wd_tjj01", name: "", reason: "锁定技" }, { id: "CS_wd_tjj02", name: "天马行空", reason: "无伤害包" }],
    weapons: [],
  }], "gm bot taolus 行解析（旧版 world 的 6 列：带前导 >、空名、原因；没有武器类型列 → weapons 空）");
  // 第 7 列武器类型（world botconfig.go：各招使用限制声明的兵器归类，主武器在前，`/` 连接）
  const TAOLUS7 = S.parseBotTaolus([
    "gm bot taolus: 4 个套路",
    "cs_sl_djgq|太祖长拳|3|1|CS_sl_djgq02:拨草寻蛇|CS_sl_djgq01::锁定技|徒手",
    "cs_tm_jsc|金蛇刺|1|2|CS_tm_jsc01:金蛇吐信|CS_tm_jsc02::锁定技|匕首/暗器",
    "cs_wd_tjj|太极剑|1|2|CS_wd_tjj04:燕子掠波|CS_wd_tjj01::锁定技|单剑",
    "cs_x|没有限制表|1|0|CS_x01:甲||",
  ]);
  eq(TAOLUS7.map((t) => t.weapons), [["徒手"], ["匕首", "暗器"], ["单剑"], []], "第 7 列武器类型：`/` 连接、主武器在前；空列 → []");
  eq(TAOLUS7[2].usable, [{ id: "CS_wd_tjj04", name: "燕子掠波", reason: "" }], "多了第 7 列不影响前 6 列的位置");
  // 组序＝主武器的首见序（与 world 的清单排序、下拉的分组头同序）；只作副武器出现的类型排在后面
  eq(S.botWeaponGroups(TAOLUS7), [{ name: "徒手", count: 1 }, { name: "匕首", count: 1 }, { name: "单剑", count: 1 }, { name: "暗器", count: 1 }],
    "武器类型分组：按主武器序，多兵器的套路每类各记一次，只作副武器的暗器排最后");
  eq(S.botWeaponGroups([]), [], "空清单没有分组");
  eq(S.botWeaponGroups(S.parseBotTaolus(["gm bot taolus: 1 个套路", "cs_wd_tjj|太极剑|1|0|CS_wd_tjj04:燕子掠波|"])), [], "旧版 world 的 6 列清单没有分组");
  eq(S.parseBotList(["gm bot: no bots", "usage: gm bot ...", "echo 不可达"]), [], "非清单行不成行");
  eq(S.parseBotList(LIST), [
    { name: "太极剑客", mode: "follow", state: "stand", hp: 5200, maxHP: 5200, target: "0x0", pos: "(100,200)", skills: 4, taolu: "cs_wd_tjj", ngID: "ng_wd_001", ngName: "两仪护心功", ngLevel: "36/36", style: "defense" },
    { name: "打手二号", mode: "assist", state: "sit", hp: 300, maxHP: 5200, target: "0xe000200", pos: "(101,201)", skills: 1, taolu: "cs_jh_cqgf", ngID: "", ngName: "", ngLevel: "", style: "" },
  ], "gm bot list 十二列解析（没配内功的 - 解析成空串；旧版 world 的十一列没有分类 → 空串）");
}

/* ---- 1. 首读：清单静默重读；没有机器人时表里给空行提示 ---- */
{
  const w = botWorld();
  const { view } = await mount("bot", w, appDir, { target: "岳绮丝" });
  eq(gmPosts(w), ["gm bot 岳绮丝 list"], "落页只发一条清单读数（不进应答输出）");
  eq(tableRows(view), [
    ["太极剑客", "跟随", "站立", "5200 / 5200", "(100,200)", "4", "cs_wd_tjj", "两仪护心功 36/36", "主防御"],
    ["打手二号", "陪打", "打坐", "300 / 5200", "(101,201)", "1", "cs_jh_cqgf", "-", "不格挡"],
  ], "状态表（清单还没取时套路显示键；末列分类，旧版 world 没有这一列＝不格挡）");
  ok(!view.textContent.includes("no bots"), "有机器人时不给提示行");

  const w2 = botWorld();
  w2.list = ["gm bot: no bots"];
  const { view: v2 } = await mount("bot", w2, appDir, { target: "岳绮丝" });
  ok(tableRows(v2).length === 1 && v2.textContent.includes("（场上没有 AI 玩家）"), "没有机器人：空表提示");
  ok(!v2.textContent.includes("no bots"), "world 的 no bots 行不外露成提示");

  const w3 = botWorld();
  w3.list = ["echo 127.0.0.1:15001 不可达"];
  const { view: v3 } = await mount("bot", w3, appDir, { target: "岳绮丝" });
  ok(v3.textContent.includes("echo 127.0.0.1:15001 不可达"), "读不到清单：原因照给");
}

/* ---- 2. 套路下拉 + 生成命令行 ---- */
{
  const w = botWorld();
  const { view } = await mount("bot", w, appDir, { target: "岳绮丝" });
  const taoluIn = byPlaceholder(view, "选套路预设");
  const ngIn = byPlaceholder(view, "选内功");
  const skillsTa = view.collect("TEXTAREA")[0];
  const count = byPlaceholder(view, "数量");
  const nameIn = byPlaceholder(view, "名字");
  const level = byPlaceholder(view, "招式层数");
  const ngLevel = byPlaceholder(view, "内功层数");
  const hp = byPlaceholder(view, "血上限白板");
  const dmg = byPlaceholder(view, "每击伤害");
  const modeSel = view.collect("SELECT")[0];
  const styleSel = view.collect("SELECT")[1];
  for (const el of [taoluIn, ngIn, skillsTa, count, nameIn, level, ngLevel, hp, dmg, modeSel, styleSel]) ok(el, "表单控件齐备");
  eq(styleSel.value, "", "分类缺省不格挡（不带 style=）");

  eq(w.taoluCalls, 0, "没打开下拉不取清单");
  eq(w.posted.filter((l) => l === "gm ngbooks").length, 0, "没打开内功下拉不取目录");
  ok(!contentCard(view)._class.split(" ").includes("pop-out"), "弹层没开：内容卡照常裁剪");
  taoluIn.fire("focus");
  await settle();
  eq(w.taoluCalls, 1, "打开下拉才取清单（一次）");
  eq(optionLabels(taoluIn), TAOLU_OPTIONS, "下拉列清单：不配 / 随机 / 各套路");
  ok(comboMeta(taoluIn).textContent.includes("共 3 个套路"), "提示行（「不配 / 随机」不计进计数）：" + comboMeta(taoluIn).textContent);
  ok(contentCard(view)._class.split(" ").includes("pop-out") && comboPop(taoluIn).hidden === false, "弹层开着：内容卡放开裁剪");
  taoluIn.value = "cqgf";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["粗浅功夫（cs_jh_cqgf）"], "按键过滤");
  taoluIn.value = "太极";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), ["太极剑（cs_wd_tjj）"], "按名字过滤");
  taoluIn.value = "没有这套";
  taoluIn.fire("input");
  eq(optionLabels(taoluIn), [], "没匹配");
  ok(comboList(taoluIn).textContent.includes("没有匹配的套路"), "没匹配的提示语");

  // 选太极剑：可出的招按名字填进招式框；弹层收起、内容卡恢复裁剪
  await pick(taoluIn, "", 2);
  eq(taoluIn.value, "太极剑（cs_wd_tjj）", "选中后输入框显示名字（键）");
  eq(skillsTa.value, "燕子掠波, 蜻蜓点水, 太极剑舞, 燕子惊潭", "选中一套：可出的招填进招式框");
  ok(!contentCard(view)._class.split(" ").includes("pop-out") && comboPop(taoluIn).hidden === true, "选定收起：内容卡恢复裁剪");
  await click(view, "生成");
  eq(lastSpawn(w), "gm bot 岳绮丝 spawn mode=follow n=1 taolu=cs_wd_tjj skills=CS_wd_tjj04,CS_wd_tjj05,CS_wd_tjj07,CS_wd_tjj08", "生成命令行：套路键 + 可出招的 configID 串");
  eq(gmPosts(w).at(-1), "gm bot 岳绮丝 list", "生成后重读清单");
  ok(consoleHas(view, lastSpawn(w), SPAWN_REPLY), "命令与 world 的逐行应答进应答输出");
  taoluIn.fire("focus");
  await settle();
  eq(w.taoluCalls, 1, "再打开下拉用缓存");
  taoluIn.fire("blur");

  // 数量 / 名字 / 层数 / 内功 / 内功层数 / 血量 / 伤害 / 分类；招式框手改（全角逗号也认）
  count.value = "3";
  nameIn.value = "剑 客";
  level.value = "5";
  ngLevel.value = "12";
  hp.value = "5000";
  dmg.value = "7";
  modeSel.value = "assist";
  styleSel.value = "defense";
  skillsTa.value = "燕子掠波，太极剑舞";
  await pick(ngIn, "坐忘", 0);
  eq(ngIn.value, "坐忘功（ng_jh_001）", "内功下拉选中");
  ok(w.posted.includes("gm ngbooks"), "打开内功下拉取目录");
  await click(view, "生成");
  eq(lastSpawn(w), "gm bot 岳绮丝 spawn mode=assist style=defense n=3 name=剑_客 taolu=cs_wd_tjj skills=CS_wd_tjj04,CS_wd_tjj07 neigong=ng_jh_001 level=5 nglevel=12 hp=5000 dmg=7", "生成命令行：全选项（分类紧跟模式）");
  styleSel.value = ""; // 后面的用例不带分类

  // 非数值不发
  let before = gmPosts(w).length;
  level.value = "abc";
  await click(view, "生成");
  eq(gmPosts(w).length, before, "层数不是数值：不发");
  level.value = "";

  // 选江湖散手：里面的「燕子掠波」是另一招——重名招先在所选套路里找；认不得的片与
  // configID 原样发（world 回「无法识别」）
  await pick(taoluIn, "散手", 0);
  eq(skillsTa.value, "燕子掠波", "江湖散手可出的招");
  skillsTa.value = "燕子掠波, 没这一招, CS_x_01";
  await click(view, "生成");
  eq(lastSpawn(w), "gm bot 岳绮丝 spawn mode=assist n=3 name=剑_客 taolu=cs_jh_san skills=CS_jh_san01,没这一招,CS_x_01 neigong=ng_jh_001 nglevel=12 hp=5000 dmg=7", "重名招在所选套路里找；其余原样发");

  // 不配套路：重名招定不了，招式名原样交给 world 判
  await pick(taoluIn, "", 0);
  eq(taoluIn.value, "", "「不配」＝清空");
  skillsTa.value = "燕子掠波";
  await click(view, "生成");
  ok(lastSpawn(w).includes(" skills=燕子掠波 "), "不配套路时重名招原样发：" + lastSpawn(w));

  // 带空白又换不出 configID 的片发不出去（world 按空白切字段）：拦下
  skillsTa.value = "带 空白";
  before = gmPosts(w).length;
  await click(view, "生成");
  eq(gmPosts(w).length, before, "带空白的招式片：不发");

  // 随机套路；不留的可选项不带
  await pick(taoluIn, "", 1);
  eq(taoluIn.value, "随机套路（每只各摇一套）", "随机套路");
  await pick(ngIn, "", 0);
  eq(ngIn.value, "", "内功不配＝清空");
  for (const el of [skillsTa, ngLevel, hp, dmg]) el.value = "";
  await click(view, "生成");
  eq(lastSpawn(w), "gm bot 岳绮丝 spawn mode=assist n=3 name=剑_客 taolu=random", "随机套路；不留的可选项不带");

  /* 切模式 / 解散选中 / 清除全部（都跟一条清单重读） */
  await click(view, "切陪打");
  eq(gmPosts(w).slice(-2), ["gm bot 岳绮丝 assist", "gm bot 岳绮丝 list"], "切陪打 + 重读清单");
  await click(view, "切跟随");
  eq(gmPosts(w).at(-2), "gm bot 岳绮丝 follow", "切跟随");
  before = gmPosts(w).length;
  await click(view, "解散选中");
  eq(gmPosts(w).length, before, "没点行：解散不发");
  const second = view.find((n) => n.tagName === "TBODY").children[1];
  second.fire("click");
  ok(!second._class.split(" ").includes("picked") && view.find((n) => n.tagName === "TBODY").children[1]._class.split(" ").includes("picked"), "点行选中：重绘后的新行高亮");
  await click(view, "解散选中");
  eq(gmPosts(w).at(-2), "gm bot 岳绮丝 dismiss 打手二号", "解散选中");
  await click(view, "清除全部");
  eq(gmPosts(w).at(-2), "gm bot 岳绮丝 clear", "清除全部");

  // 套路清单取到后表格里的套路显示名字（键）
  await click(view, "刷新");
  const first = tableRows(view)[0];
  eq(first.slice(6), ["太极剑（cs_wd_tjj）", "两仪护心功 36/36", "主防御"], "状态表的套路 / 内功 / 分类列");
}

/* ---- 3. 无目标不发 ---- */
{
  const w = botWorld();
  const { view } = await mount("bot", w, appDir);
  const before = gmPosts(w).length;
  await click(view, "生成");
  await click(view, "清除全部");
  await click(view, "切陪打");
  await click(view, "解散选中");
  eq(gmPosts(w).slice(before), [], "无目标：四个动作都不发");
  ok(view.textContent.includes("未选择目标"), "提示未选择目标");
}

/* ---- 4. 清单的首应答为空（world 冷启动）补一趟；旧版 world 给原因、白板照常生成 ---- */
{
  const w = botWorld("empty");
  const { view } = await mount("bot", w, appDir, { target: "岳绮丝" });
  await pick(byPlaceholder(view, "选套路预设"), "", 0);
  eq(w.taoluCalls, 2, "头一趟空应答：自动补一趟");
  eq(byPlaceholder(view, "选套路预设").value, "", "补到清单后选「不配」");
}
{
  const w = botWorld("usage");
  const { view } = await mount("bot", w, appDir, { target: "岳绮丝" });
  const taoluIn = byPlaceholder(view, "选套路预设");
  taoluIn.fire("focus");
  await settle();
  ok(comboMeta(taoluIn).textContent.includes("world 不认 gm bot taolus"), "清单取不到：提示行给原因：" + comboMeta(taoluIn).textContent);
  eq(optionLabels(taoluIn), [], "没有可选项");
  ok(comboList(taoluIn).textContent.includes("（没有套路预设"), "空清单提示语");
  taoluIn.fire("blur");
  await click(view, "生成");
  eq(lastSpawn(w), "gm bot 岳绮丝 spawn mode=follow n=1", "没有清单也能生成白板（不带 taolu=）");
}

console.log("all assertions passed");
process.exit(0);
