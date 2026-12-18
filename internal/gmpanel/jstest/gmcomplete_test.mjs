// gmcomplete_test.mjs —— GM 命令补全的纯逻辑回归（由 Go 测试 jstest_test.go 在
// Node 可用时调起）：命令表 → 各参数位的候选（命令名 / 枚举 / 子动作分支 /
// 目标角色 / 场景 / 自由参数提示）、懒加载信号（need）、Tab 补全的行尾替换。
// 命令名集合与 world gmcmd.go 的 case 列表由 gmpanel/gmcatalog_test.go 钉对。
//
//	GM_JS_APP=<目录>      含 gmcomplete.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { installContext } from "./fakedom.mjs";
import { fail } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const ctx = installContext(appDir, { fetch: async () => fail() });
const G = ctx.window.GMComplete;
assert.ok(G && typeof G.suggest === "function", "GMComplete 挂在 window 上");
// vm 上下文里产生的数组是异 realm 的：比对前 JSON 归一
const plain = (v) => JSON.parse(JSON.stringify(v === undefined ? null : v));
const eq = (a, b, msg) => assert.deepEqual(plain(a), plain(b), msg);

const players = [
  { account: "lizy86", name: "沈青崖", state: "Online" },
  { account: "test001", name: "叶孤鸿", state: "Online" },
  { account: "zhangsan", name: "", state: "Queuing" }, // 未建角：只有账号
  { account: "test001", name: "叶孤鸿", state: "Online" }, // 重复行去重
];
const full = { players, scenes: ["city01", "school07"], sceneName: (k) => ({ city01: "燕京", school07: "武当" }[k] || "") };
// res("gm st") / vals("gm st")：补全结果 / 当前位的候选值
const res = (line, c = full) => G.suggest(line, c);
const vals = (line, c = full) => {
  const r = res(line, c);
  assert.ok(r.open, `应开补全：${JSON.stringify(line)}`);
  return r.items.map((i) => i.value);
};

/* ---- 1. 命令表 ---- */
assert.equal(G.COMMANDS.length, 64, "命令条数（world gmcmd.go 的 case + ratio / loot / items / taolu / ngbooks 五个无目标分流；world 加命令时前端命令表一起改）");
assert.equal(new Set(G.COMMANDS.map((c) => c.name)).size, G.COMMANDS.length, "命令名不重复");
assert.equal(G.COMMANDS[0].name, "ratio", "补全列表按表的语义序（ratio / 读状态 / 改属性打头），不按字典序");
for (const c of G.COMMANDS) {
  assert.ok(c.usage.startsWith("gm " + c.name), `${c.name} 的 usage 以命令名起头`);
  assert.ok(c.desc, `${c.name} 有说明`);
  if (c.target === false) assert.ok(!c.usage.includes("<who>"), `${c.name} 无目标`);
  else assert.equal(c.args[0].kind, "who", `${c.name} 第一参数位是目标`);
}
assert.equal(G.find("nope"), undefined, "表外命令");

/* ---- 2. 逐位候选 ---- */
eq(vals(""), ["gm"], "空行：只有 gm");
eq(vals("g"), ["gm"]);
assert.equal(res("x").open, false, "不以 gm 起头：不开补全");
assert.equal(res("hello").open, false);
assert.equal(res("gm ").open, true, "命令列表");
eq(vals("gm "), G.COMMANDS.map((c) => c.name), "裸 gm：列全部命令");
eq(vals("gm st"), ["state"], "命令名前缀过滤");
eq(vals("gm s"), ["state", "set", "skill", "shop", "scene", "switch", "school", "save"], "s 前缀：按表序");
assert.ok(res("gm state ").items.length === 3 && res("gm state ").items.every((i) => i.desc === undefined), "who 位列 3 人（去重），不带命令说明");
assert.equal(vals("gm zzz").length, 0, "没有这个前缀的命令：候选为空（弹层只剩用法行）");

// 目标角色位：名单过滤（名字 / 账号子串）、去重、未建角用账号、need 信号
eq(vals("gm state "), ["沈青崖", "叶孤鸿", "zhangsan"], "who 位列名单（去重）");
eq(vals("gm state 沈"), ["沈青崖"], "按名字过滤");
eq(vals("gm state lizy"), ["沈青崖"], "按账号过滤");
eq(vals("gm state test"), ["叶孤鸿"], "账号 test001 → 叶孤鸿");
eq(vals("gm state 侠"), [], "没匹配");
assert.equal(res("gm state ", { players: [], scenes: [] }).need, "players", "名单没给：要名单");
assert.equal(res("gm state ", full).need, "", "名单已给");
assert.equal(res("gm state ", full).items[0].state, "Online", "候选带状态（下拉徽标用）");

// 枚举位
eq(vals("gm set 叶孤鸿 "), ["str", "dex", "ing", "spi", "sta", "hp", "mp", "parry", "money", "official", "gold"], "set 白名单");
eq(vals("gm set 叶孤鸿 st"), ["str", "sta"]);
eq(vals("gm view 叶孤鸿 "), ["40", "41", "43", "46"]);
eq(vals("gm view 叶孤鸿 武"), ["40"], "按说明文字过滤（武学）");
eq(vals("gm view 叶孤鸿 普"), ["41"], "按说明文字过滤（普攻）");
eq(vals("gm guide 叶孤鸿 "), ["start", "skip"]);
eq(vals("gm origin 叶孤鸿 "), ["list", "prize", "get", "show", "why", "refresh"], "origin 子动作含条件读数与全量重判");
eq(vals("gm task 叶孤鸿 "), ["why", "npc", "offerable", "accept", "done", "reset"], "task 子动作");
eq(vals("gm switch "), ["list", "open", "close"], "switch 无目标：子动作紧跟命令");
eq(vals("gm school 叶孤鸿 "), ["join", "leave", "guide", "mark", "rule"], "school 子动作（可省略＝读数）");
eq(vals("gm school 叶孤鸿 leave "), ["1", "2", "3"], "leave 的方式枚举");
eq(vals("gm ratio "), ["act", "livepoint", "faculty", "zhenqi", "respawn", "drop"], "ratio 全服键含 drop");
eq(vals("gm loot "), ["normal", "always", "off", "reset"], "loot 策略枚举");

// 自由参数位：没有候选，只给提示；用法行照常
let r = res("gm set 叶孤鸿 hp ");
assert.equal(r.items.length, 0);
assert.equal(r.hint, "数值 ≥ 0");
assert.equal(r.usage, "gm set <who> <prop> <value>");
r = res("gm faculty 叶孤鸿 ");
assert.equal(r.items.length, 0, "faculty 数量位：自由参数");
assert.equal(r.hint, "修为 1–2000000000");
assert.equal(r.usage, "gm faculty <who> [amount]");
eq(vals("gm fac"), ["faculty"], "fac 前缀：加修为命令在表里");
// gm ngbooks（内功点数计算器全目录）：无目标、无参数位——补全出命令名即整条
eq(vals("gm ngb"), ["ngbooks"], "ngbooks 无目标命令在表里");
r = res("gm ngbooks ");
assert.equal(r.items.length, 0, "ngbooks 没有参数位");
assert.equal(r.need, "", "ngbooks 不依赖名单 / 场景");
assert.equal(r.usage, "gm ngbooks");
// gm bag（背包）：列背包不带子动作；del 的视图位是线缆视图号（四个背包页 + 四个扩展页）
eq(vals("gm bag"), ["bag"], "bag 前缀：背包命令在表里");
eq(vals("gm bag 叶孤鸿 "), ["del"], "bag 第二位：子动作 del（省略＝列背包）");
eq(vals("gm bag 叶孤鸿 del "), ["2", "121", "123", "125", "3", "122", "124", "126"], "del 的视图号：背包页 + 扩展页");
eq(vals("gm bag 叶孤鸿 del 12"), ["121", "123", "125", "122", "124", "126"], "视图号按前缀过滤（125 / 126 也是 12 打头）");
r = res("gm bag 叶孤鸿 del 121 5 ");
assert.equal(r.hint.includes("缺省"), true, "件数位可省略：提示带「缺省＝整组」");
r = res("gm msg 叶孤鸿 ");
assert.equal(r.hint, "msgId 256–100000");
r = res("gm tp 叶孤鸿 1 2 3 ");
assert.equal(r.hint.includes("朝向"), true, "可省略位：提示带「可省略」");

// 子动作分支：分支决定后续参数；分支后的位继续走自己的参数序列
eq(vals("gm equiptmpl 叶孤鸿 "), ["weapon", "armor", "wrist"]);
eq(vals("gm equiptmpl 叶孤鸿 weapon "), ["101", "102", "103", "104", "105", "106", "107", "108", "122"]);
eq(vals("gm equiptmpl 叶孤鸿 weapon 101 "), ["cook", "smith"]);
r = res("gm equiptmpl 叶孤鸿 weapon 101 smith ");
assert.equal(r.items.length, 0, "套路位是自由文本（清单在 gm taolu）");
assert.equal(r.hint.includes("gm taolu"), true, "套路位提示：用 gm taolu 列出");
eq(vals("gm taolu "), ["101", "102", "103", "104", "105", "106", "107", "108", "122"], "taolu 无目标：第一位就是武器类型");
eq(vals("gm taolu 10"), ["101", "102", "103", "104", "105", "106", "107", "108"]);
assert.equal(res("gm taolu 102 ").items.length, 0, "类型之后没有更多位");
assert.equal(res("gm equiptmpl 叶孤鸿 wrist ").items.length, 0, "wrist 无后续参数");
eq(vals("gm equiptmpl 叶孤鸿 armor "), ["helmet", "amulet", "cloth", "pants", "leg", "shoes", "ear", "ring"]);
assert.equal(res("gm equiptmpl 叶孤鸿 bogus ").open, false, "表外子动作：没有可补的");
eq(vals("gm jingmai 叶孤鸿 "), ["info", "list", "reset", "open", "cultivate", "activate", "deactivate", "xuewei", "level", "actlimit", "power", "zhenqi", "tonic", "item", "wujispent"]);
eq(vals("gm jingmai 叶孤鸿 power "), ["auto"], "anyOf：枚举（auto）+ 自由数值的提示");
assert.equal(res("gm jingmai 叶孤鸿 power ").hint.includes("实力等级"), true);
eq(vals("gm jingmai 叶孤鸿 tonic 叶孤鸿 "), ["suiyin", "yinzi"], "分支第三位");
eq(vals("gm title 叶孤鸿 grant t1 "), [], "grant 的第二参数是自由文本");
eq(vals("gm trigger 叶孤鸿 reset "), ["*"], "reset <号|*>：枚举 * + 数值提示");

// 名俊 / 精修：型与动作两位都可省（裸命令读数）；动作位 = off 枚举 + 天数提示
eq(vals("gm vip 叶孤鸿 "), ["mingjun", "jingxiu"], "vip 型别位");
eq(vals("gm vip 叶孤鸿 mingjun "), ["off"]);
assert.equal(res("gm vip 叶孤鸿 mingjun ").hint, "天数 1–3650");
assert.equal(res("gm vip 叶孤鸿 mingjun off ").open, true);
assert.equal(res("gm vip 叶孤鸿 mingjun off ").items.length, 0, "off 之后没有更多位");

// gm skill：list / cap / learn 三个子动作；learn 的套路位是自由文本（清单在 gm bot taolus），
// 层数位可省（留空＝满层）＝ max 枚举 + 数值提示
eq(vals("gm skill 叶孤鸿 "), ["list", "cap", "learn"], "skill 子动作");
eq(vals("gm skill 叶孤鸿 le"), ["learn"]);
r = res("gm skill 叶孤鸿 learn ");
assert.equal(r.items.length, 0, "learn 的套路位是自由文本");
assert.equal(r.hint.includes("gm bot taolus"), true, "套路位提示：用 gm bot taolus 列出");
eq(vals("gm skill 叶孤鸿 learn cs_jh_cqgf "), ["max"], "learn 的层数位：max 枚举 + 数值提示");
assert.equal(res("gm skill 叶孤鸿 learn cs_jh_cqgf ").hint, "层数 ≥ 1");
assert.equal(res("gm skill 叶孤鸿 learn cs_jh_cqgf max ").open, true);
assert.equal(res("gm skill 叶孤鸿 learn cs_jh_cqgf max ").items.length, 0, "max 之后没有更多位");
assert.equal(res("gm skill 叶孤鸿 learn cs_jh_cqgf 5 ").usage, "gm skill <who> list | cap <configID> <n> | learn <套路> [层数|max]", "用法行带 learn");
eq(vals("gm skill 叶孤鸿 cap "), [], "cap 的 configID 位是自由文本");

// gm neigong：list / learn 两个子动作；learn 的书位是自由文本（清单在 gm ngbooks），层数位可省
// （留空＝满层）＝ max 枚举 + 数值提示——与 gm skill learn 同形
eq(vals("gm n"), ["neigong", "ngpoint", "ngbooks"], "n 前缀：按表序（neigong 紧跟 skill，ngpoint 随后，ngbooks 在表尾的无目标段）");
eq(vals("gm nei"), ["neigong"], "neigong 命令在表里");
eq(vals("gm neigong 叶孤鸿 "), ["list", "learn"], "neigong 子动作");
eq(vals("gm neigong 叶孤鸿 li"), ["list"]);
r = res("gm neigong 叶孤鸿 learn ");
assert.equal(r.items.length, 0, "learn 的书位是自由文本");
assert.equal(r.hint.includes("gm ngbooks"), true, "书位提示：用 gm ngbooks 列出");
eq(vals("gm neigong 叶孤鸿 learn ng_wd_001 "), ["max"], "learn 的层数位：max 枚举 + 数值提示");
assert.equal(res("gm neigong 叶孤鸿 learn ng_wd_001 ").hint, "层数 ≥ 1");
assert.equal(res("gm neigong 叶孤鸿 learn ng_wd_001 max ").open, true);
assert.equal(res("gm neigong 叶孤鸿 learn ng_wd_001 max ").items.length, 0, "max 之后没有更多位");
assert.equal(res("gm neigong 叶孤鸿 learn ng_wd_001 30 ").usage, "gm neigong <who> list | learn <configID|书名> [层数|max]", "用法行");
assert.equal(res("gm neigong 叶孤鸿 list ").items.length, 0, "list 没有后续位");

// anyOf：倍率位 = reset 枚举 + 数值提示
eq(vals("gm ratio "), ["act", "livepoint", "faculty", "zhenqi", "respawn", "drop"], "ratio 无目标：第二位就是键");
eq(vals("gm ratio livepoint "), ["reset"]);
assert.equal(res("gm ratio livepoint ").hint, "倍率 0.001–1000");
assert.equal(res("gm ratio livepoint reset ").open, true);
assert.equal(res("gm ratio livepoint reset ").items.length, 0, "reset 之后没有更多位");

// 场景位：need 信号 + 中文名参与过滤
eq(vals("gm scene 叶孤鸿 ", full), ["city01", "school07"]);
eq(vals("gm scene 叶孤鸿 燕", full), ["city01"], "按场景中文名过滤");
assert.equal(res("gm scene 叶孤鸿 ", { players, scenes: [] }).need, "scenes", "场景表没给：要场景表");

// 已输完所有位：不再有候选、用法行照给
assert.equal(res("gm save 叶孤鸿 ").items.length, 0);
assert.equal(res("gm five 叶孤鸿 ").usage, "gm five <who>");

// 攻击模式：模式位可省（裸命令读数）＝和平 / 江湖 枚举；选完没有更多位
eq(vals("gm pk 叶孤鸿 "), ["和平", "江湖"], "pk 模式位（可省）");
assert.equal(res("gm pk 叶孤鸿 ").usage, "gm pk <who> [和平|江湖]");
assert.equal(res("gm pk 叶孤鸿 江湖 ").items.length, 0, "江湖之后没有更多位");

// 风水宝地：位号位可省（裸命令读数）＝ 0..6 / auto；填进去的是位号（不带中文名）
eq(vals("gm place 叶孤鸿 "), ["0", "1", "2", "3", "4", "5", "6", "auto"], "place 位号位（可省）");
assert.equal(res("gm place 叶孤鸿 ").usage, "gm place <who> [0-6|auto]");
assert.equal(res("gm place 叶孤鸿 auto ").items.length, 0, "auto 之后没有更多位");

/* ---- 3. Tab 补全的行尾替换 ---- */
assert.equal(G.replaceTail("gm st", "state"), "gm state ");
assert.equal(G.replaceTail("gm state ", "叶孤鸿"), "gm state 叶孤鸿 ");
assert.equal(G.replaceTail("gm equiptmpl 叶孤鸿 weapon 10", "101"), "gm equiptmpl 叶孤鸿 weapon 101 ");
assert.equal(G.replaceTail("", "gm"), "gm ");
assert.equal(G.replaceTail("gm   ", "state"), "gm   state ", "行尾空白：原样保留只追加");

console.log("all assertions passed");
process.exit(0);
