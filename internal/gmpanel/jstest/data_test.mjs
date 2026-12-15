// data_test.mjs —— 接线层（api.js / data.js）回归（由 Go 测试 jstest_test.go 在
// Node 可用时调起）：world 应答行解析（players 计数行 / status / plist 场景键 /
// gm state）、日志行解析与级别判定（与服务端 api.go lineLevel 同口径）、告警
// 类型码、场景索引与回退，以及 /api 出错时的错误文本透传、服务操作的 busy
// 过渡、refresh 的落库与降级。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/gm.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { installContext } from "./fakedom.mjs";
import { makeWorld, reply, fail } from "./gmharness.mjs";

// vm 上下文里产生的对象 / 数组是异 realm 的，strict deepEqual 会因原型不同判不等：先 JSON 归一
const eq = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual)), JSON.parse(JSON.stringify(expected)), msg);

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

/* ================= 一、纯函数 ================= */
{
  const ctx = installContext(appDir, { fetch: async () => fail() });
  const S = ctx.S;

  // parseCounts：world echo players 计数行
  eq(S.parseCounts("player: 2, online: 1, offline: 0, active: 1, queuing: 0"), { player: 2, online: 1, offline: 0, active: 1, queuing: 0 });
  eq(S.parseCounts("player: 5, online: 0, offline: 5, active: 0, queuing: 0"), { player: 5, online: 0, offline: 5, active: 0, queuing: 0 });
  eq(S.parseCounts(""), { player: -1, online: -1, offline: -1, active: -1, queuing: -1 }, "空行全未知");
  eq(S.parseCounts(undefined), { player: -1, online: -1, offline: -1, active: -1, queuing: -1 });
  assert.equal(S.parseCounts("online: 3, bogus: 9").bogus, undefined, "表外键不收");
  assert.equal(S.parseCounts("online: 3, bogus: 9").online, 3);

  // worldShort：world echo status 行
  assert.equal(S.worldShort("game server state is Opened"), "Opened");
  assert.equal(S.worldShort("game server state is Closed"), "Closed");
  assert.equal(S.worldShort(""), "");
  assert.equal(S.worldShort(undefined), "");

  // alertTypeLabel：nx_monitor.type 码表（internal/fssolomonitor）
  assert.equal(S.alertTypeLabel({ type: 7, name: "甲" }), "上线资金检查异常");
  assert.equal(S.alertTypeLabel({ type: 15, name: "乙" }), "同机器同时登录过多");
  assert.equal(S.alertTypeLabel({ type: 0, name: "S" }), "系统告警", "type 0 + 对象 S = 监控服自身");
  assert.equal(S.alertTypeLabel({ type: 0, name: "丙" }), "资金增长超阀值");
  assert.equal(S.alertTypeLabel({ type: 99, name: "丁" }), "类型 99", "表外码回退");
  assert.equal(S.alertTypeLabel(null), "");

  // parseState：world gmstate.go 的九行 + 名俊 / 精修行（vipBrief：段内不带空格）
  const kv = S.parseState([
    "account=test001 name=岳绮丝 state=Online",
    "str=8(3+5) dex=3(3+0) ing=4(4+0) spi=5(5+0) sta=6(3+3)",
    "hp=150/162 mp=40/55 parry=98/100 rage=0/80 fp=0",
    "money=9999 official=12 gold=3 faculty=123456 hold=0",
    "scene=ini\\scene\\born03 pos=1.500,2.500,3.500,1.000 place=2水",
    "skills=27 neigong=6 cur=ng_wd_001 curLevel=1 facultySeed=0 buffs=2",
    "sex=2 pk=1 logic=0",
    "panel=MaxHP:162(122+40),PhyDef:18(18+0),StiDef:0(0+13)",
    "vip=名俊:剩30d0h(到2027-01-04_12:00:00);精修:未开启",
  ]);
  eq([kv.account, kv.name, kv.state, kv.str, kv.dex, kv.ing, kv.hp, kv.money, kv.official, kv.gold, kv.scene, kv.pos, kv.skills, kv.neigong, kv.cur, kv.vip],
    ["test001", "岳绮丝", "Online", "8(3+5)", "3(3+0)", "4(4+0)", "150/162", "9999", "12", "3", "ini\\scene\\born03", "1.500,2.500,3.500,1.000", "27", "6", "ng_wd_001", "名俊:剩30d0h(到2027-01-04_12:00:00);精修:未开启"]);
  eq(S.parseState([]), {});
  eq(S.parseState(['gm state: player "x" not found']), {}, "错误行没有 key=value 段");

  // 面板位读数「总量(基础+加成)」（world gmstate.go gmXAdd；负加成写成「基础-n」）
  eq(S.parseXAdd("104(99+5)"), { total: 104, base: 99, add: 5 });
  eq(S.parseXAdd("94(99-5)"), { total: 94, base: 99, add: -5 }, "负加成");
  eq(S.parseXAdd("1.17(3.9-2.73)"), { total: 1.17, base: 3.9, add: -2.73 }, "f32 槽");
  eq(S.parseXAdd("3"), { total: 3 }, "纯数值＝旧版 world 发的存档白板");
  eq(S.parseXAdd("-3"), { total: -3 });
  eq(S.parseXAdd(""), null);
  eq(S.parseXAdd(undefined), null);
  eq(S.parseXAdd("abc"), null);
  assert.equal(S.fmtXAdd("8(3+5)"), "8(3+5)");
  assert.equal(S.fmtXAdd("3(3+0)"), "3", "加成为 0 只显示总量");
  assert.equal(S.fmtXAdd(undefined), "-");
  // panel 段「属性:总量(基础+加成),…」；认不出的项跳过
  eq(S.parsePanel("MaxHP:162(122+40),PhyDef:18(18+0),坏项,:1"), [{ name: "MaxHP", total: 162, base: 122, add: 40 }, { name: "PhyDef", total: 18, base: 18, add: 0 }]);
  eq(S.parsePanel(undefined), []);
  // 战斗面板行：五维在前（str / dex / ing / spi / sta 键），其后是 panel 段
  eq(S.statePanelRows(kv).map((r) => r.name), ["Str", "Ing", "Dex", "Spi", "Sta", "MaxHP", "PhyDef", "StiDef"]);
  eq(S.statePanelRows({ str: "3" }), [{ name: "Str", total: 3 }], "旧版 world：只有白板");
  eq(S.statePanelRows(null), []);
  // 快照格（「角色状态」子页与在线角色抽屉共用）：读的是 world 内存里此刻生效的值
  const cells = Object.fromEntries(S.stateCells(kv).map(([k, v]) => [k, v]));
  eq([cells["臂力"], cells["身法"], cells["罡气"], cells["体魄"], cells["气血"], cells["内力"], cells["招架耐力"], cells["怒气"], cells["修为"], cells["当前内功"], cells["buff"], cells["攻击模式"], cells["逻辑态"], cells["宝地"]],
    ["8(3+5)", "3", "5", "6(3+3)", "150/162", "40/55", "98/100", "0/80", "123,456", "ng_wd_001 L1", "2", "1 和平", "0 常态", "2水"]);
  assert.equal(S.stateCells(kv).filter(([, , wide]) => wide).length, 2, "坐标与会员占整行");
  // 旧版 world（只回存档白板）：有的键照出，没有的键「-」
  const old = Object.fromEntries(S.stateCells(S.parseState(["account=a name=b state=Online", "str=3 dex=3 ing=3 spi=3 sta=3", "hp=70 mp=40 parry=100", "money=1 official=0 gold=0", "scene= pos=0,0,0,0", "skills=1 neigong=1 cur=x facultySeed=0"])).map(([k, v]) => [k, v]));
  eq([old["臂力"], old["气血"], old["怒气"], old["潜能"], old["buff"], old["逻辑态"], old["宝地"], old["场景"], old["坐标"]], ["3", "70", "-", "-", "-", "-", "-", "-", "0,0,0,0"], "旧方言照出；没有的键、未进场的空场景都显示「-」");

  // parseLogLine：internal/logline 前缀行 / 面板标记行 / 无前缀行
  const t = Date.parse("2026-12-02T14:02:11.482");
  const a = S.parseLogLine("2026-12-02 14:02:11.482 world (world)echo client 127.0.0.1:49399 connected", "store");
  eq(a, { t, svc: "world", msg: "(world)echo client 127.0.0.1:49399 connected", lv: "info" });
  const b = S.parseLogLine("2026-12-02 14:02:11.482 store dbconn: 连接被重置，退避重发 1/6（retry in 200ms）", "store");
  assert.equal(b.lv, "warn", "retry → WARN");
  assert.equal(b.svc, "store");
  const c = S.parseLogLine("2026-12-02 14:02:11.482 member0 frame error: write tcp 127.0.0.1:15200→15100: connection reset by peer", "member0");
  assert.equal(c.lv, "err", "error → ERROR");
  eq(S.parseLogLine('<info state="Opened" database="OK" db_err="0" tick="75" />', "world"),
    { t: null, svc: "world", msg: '<info state="Opened" database="OK" db_err="0" tick="75" />', lv: "info" }, "无前缀行整行作正文；db_err= 不算 ERROR");
  eq(S.parseLogLine("---- world started 2026-11-22 09:27:26 ----", "world"), { t: null, svc: "", msg: "---- world started 2026-11-22 09:27:26 ----", lv: "sys" });
  assert.equal(S.parseLogLine("2026-12-02 14:02:11.482 log (DiscoveryWatch)等待发现：entry0（已 3000ms）", "log").lv, "info", "等待发现不是 WARN");
  assert.equal(S.parseLogLine("2026-12-02 14:02:11.482 x echocli: quit 超时 3s，转强杀", "x").lv, "warn", "超时 → WARN");
  assert.equal(S.parseLogLine("2026-12-02 14:02:11.482 x role protect base = 0", "x").lv, "info");
  // 级别判定与服务端 api.go lineLevel 同口径（那边 TestLineLevel 同一张表）
  for (const msg of ["something failed", "FATAL: x", "panic: runtime error", "操作失败", "致命错误"]) assert.equal(S.levelOf(msg), "err", msg);
  for (const msg of ["warning: y", "Retry later", "timeout", "警告", "请求超时", "正在重试"]) assert.equal(S.levelOf(msg), "warn", msg);
  for (const msg of ["db_err=\"0\"", "errors=0", "role protect base = 0", "等待发现：entry0"]) assert.equal(S.levelOf(msg), "info", msg);
  // fmtLogDT 与日志行前缀同形
  assert.equal(S.fmtLogDT(t), "2026-12-02 14:02:11.482");
  assert.equal(S.fmtLogDT(new Date(2026, 0, 2, 3, 4, 5, 6).getTime()), "2026-01-02 03:04:05.006");

  // sceneKeyNorm / playerScene：gm state 的 config 路径与 plist 的 resource 短名都归到短名
  assert.equal(S.sceneKeyNorm("ini\\scene\\born03_YanYuZhuang"), "born03_yanyuzhuang");
  assert.equal(S.sceneKeyNorm("ini/scene/City01"), "city01");
  assert.equal(S.sceneKeyNorm(""), "");
  // 场景表未加载：静态预设供名
  assert.equal(S.sceneName("ini\\scene\\born03"), "烟雨庄");
  assert.equal(S.sceneName("city01"), "燕京");
  assert.equal(S.sceneName("nope"), "");
  assert.equal(S.playerScene({ sceneKey: "born03" }), "烟雨庄（born03）");
  assert.equal(S.playerScene({ sceneKey: "mystery" }), "mystery", "查不到中文名回退键本身");
  assert.equal(S.playerScene({ scene: 3 }), "#3", "旧 world 只发场景号");
  assert.equal(S.playerScene({}), "-");
}

/* ================= 二、/api 访问层：错误透传 ================= */
{
  const w = makeWorld();
  w.rawError = "echo 127.0.0.1:15001 不可达: dial tcp 127.0.0.1:15001: connectex: No connection could be made";
  const ctx = installContext(appDir, { fetch: w.fetch });
  // rawError 非空 = /api/gm/raw 整体 503（world 不可达）
  await assert.rejects(ctx.API.post("/api/gm/raw", { line: "gm flush x" }), (e) => e.message === w.rawError, "非 2xx 抛服务端 error 文本");
  await assert.rejects(ctx.API.get("/api/nope"), /HTTP 404/, "无 error 字段按状态码报");
  w.rawError = null;
  const lines = await ctx.S.gmRaw("gm state 岳绮丝");
  assert.ok(lines[0].startsWith("account=test001"), "gmRaw 原样返回应答行");
  eq(await ctx.S.gmRaw("gm view 岳绮丝 40"), ["ok"]);
  // 网络层失败（fetch 抛）→ 「面板不可达」
  const off = installContext(appDir, { fetch: async () => { throw new Error("ECONNREFUSED"); } });
  eq(await off.S.loadAlerts(), [], "loadAlerts 自行兜住错误");
  assert.match(off.S.alertsError, /面板不可达/);
}

/* ================= 三、服务操作：busy 过渡 + 应答拼接 ================= */
{
  const calls = [];
  let release;
  const ctx = installContext(appDir, {
    fetch: async (url, init = {}) => {
      calls.push({ url, body: init.body ? JSON.parse(init.body) : null });
      if (url === "/api/svc/start") return new Promise((r) => { release = () => r(reply({ messages: ["world 已启动（PID 4242）"] })); });
      if (url === "/api/svc/startall") return reply({ messages: ["✔ a 已启动", "✔ b 已启动"] });
      return fail();
    },
  });
  const S = ctx.S;
  S.services = [{ name: "world", state: "stopped" }, { name: "log", state: "stopped" }, { name: "store", state: "running" }];
  const events = [];
  ctx.Bus.on("svc", () => events.push(Object.keys(S.busy).join()));
  const p = S.svcAction("start", "world");
  assert.equal(S.busy.world, "start", "进行中 = 过渡态");
  assert.equal(await S.svcAction("start", "world"), null, "同一服务不重复下发（忙时回 null，调用方不提示「完成」）");
  release();
  assert.equal(await p, "world 已启动（PID 4242）");
  assert.equal(S.busy.world, undefined, "落定即清");
  eq(calls[0], { url: "/api/svc/start", body: { name: "world" } });
  eq(events, ["world", ""], "busy 变化各发一次 svc 事件");
  const all = S.svcAll("start");
  eq(Object.keys(S.busy).sort(), ["log", "world"], "全拉：只标已停止的");
  assert.equal(await all, "✔ a 已启动\n✔ b 已启动", "批量应答按行拼接");
  eq(Object.keys(S.busy), []);
  const stopped = installContext(appDir, { fetch: async () => fail() });
  stopped.S.services = [{ name: "world", state: "stopped" }];
  assert.equal(await stopped.S.svcAll("stop"), "", "没有运行中的服务：不发请求");
}

/* ================= 四、refresh：落库、分档、面板不可达降级 ================= */
{
  const seen = [];
  const ov = {
    mode: "single",
    services: [{ name: "world", title: "合一服", state: "external", pid: 0, probePort: 15001, metrics: { pid: 8801, cpu: 1.5, workingSet: 1048576, threads: 9, startTime: Math.floor(Date.now() / 1000) - 90, listen: [15001] } }],
    world: { alive: true, state: "game server state is Opened", counts: "player: 2, online: 1, offline: 0, active: 1, queuing: 0" },
    online: 1, db: true, dbMs: 3, dbConfigured: true,
    host: { hostname: "h", cpuPercent: 12, memTotal: 100, memAvail: 25, disks: [] }, panel: { pid: 7, startedAt: 1 },
  };
  let up = true;
  const ctx = installContext(appDir, {
    fetch: async (url) => {
      seen.push(url);
      if (url === "/api/overview") {
        if (up) return reply(ov);
        throw new Error("ECONNREFUSED");
      }
      if (url === "/api/players") return reply({ players: [{ account: "a", name: "甲", state: "Online", scene: 3, sceneKey: "born03", loginAt: 1700000000, activeAt: 1700000500 }, { account: "b", name: "", state: "Logging", scene: 0, loginAt: 1700000100, activeAt: 1700000100 }] });
      if (url === "/api/logs/summary") return reply({ logs: [{ name: "world", file: "x.log", size: 3, err: 1, warn: 0, recent: ["frame error: x"] }] });
      return fail();
    },
  });
  const S = ctx.S;
  const playersCalls = () => seen.filter((u) => u === "/api/players").length;
  await S.refresh(); // tick 1：overview + 日志概况
  assert.equal(S.mode, "single");
  assert.equal(S.worldShort(S.world.state), "Opened");
  eq(S.counts(), { player: 2, online: 1, offline: 0, active: 1, queuing: 0 });
  assert.equal(S.online, 1);
  eq(S.db, { ok: true, ms: 3, configured: true });
  assert.equal(S.players.length, 0, "名单不随全局轮询（懒加载）");
  assert.equal(S.logSummary[0].err, 1);
  assert.equal(S.liveHist.length, 1, "KPI 迷你曲线记一点");
  assert.equal(S.cpuHist.length, 1);
  const uptime = S.svcUpSec(S.services[0]);
  assert.ok(uptime >= 90 && uptime <= 91, "运行时长 = now - 进程创建时间：" + uptime);
  assert.equal(S.svcPid(S.services[0]), 8801, "外部进程：取采样器按监听口对回的 PID");
  await S.refresh(); // tick 2：只取 overview
  eq(seen.slice(-1), ["/api/overview"]);
  await S.refresh(); // tick 3
  eq(seen.slice(-1), ["/api/overview"], "名单与日志概况都不在每拍里");
  assert.equal(S.liveHist.length, 3);
  assert.equal(S.down, false);

  // 名单按需取：首次取、并发合并成一次、maxAge 内用缓存、force 无视缓存
  assert.equal(playersCalls(), 0, "没人要名单就不请求");
  const [a, b] = await Promise.all([S.loadPlayers(), S.loadPlayers()]); // 同时要：合并
  assert.equal(a, b, "并发调用拿到同一份");
  assert.equal(playersCalls(), 1, "并发合并成一次请求");
  assert.equal(S.players.length, 2);
  assert.equal(S.players[0].sceneKey, "born03", "plist 第 7 字段");
  assert.equal(S.players[1].sceneKey, undefined, "6 字段的旧行没有 sceneKey");
  assert.equal(S.playersAt > 0, true);
  await S.loadPlayers();
  assert.equal(playersCalls(), 2, "没给 maxAge：每次都重取（要就是最新的）");
  await S.loadPlayers(false, 60000);
  assert.equal(playersCalls(), 2, "maxAge 内用缓存");
  await S.loadPlayers(true);
  assert.equal(playersCalls(), 3, "force 无视缓存");
  // 取失败：记错误文本，缓存名单保留；出错后 maxAge 内也会重试（错误不算新鲜）
  let broken = false;
  let calls2 = 0;
  const ctx2 = installContext(appDir, {
    fetch: async (url) => {
      if (url === "/api/players") {
        calls2 += 1;
        return broken ? { ok: false, status: 503, json: async () => ({ error: "echo 不可达" }) } : reply({ players: [{ account: "a", name: "甲", state: "Online" }] });
      }
      return fail();
    },
  });
  const S2 = ctx2.S;
  await S2.loadPlayers();
  eq(S2.players.length, 1);
  broken = true;
  await S2.loadPlayers(true);
  assert.equal(S2.playersError, "echo 不可达");
  eq(S2.players.length, 1, "失败保留上一份名单");
  await S2.loadPlayers(false, 60000);
  assert.equal(calls2, 3, "出错后 maxAge 内也会重试");
  assert.equal(S2.playersError, "echo 不可达", "还是失败：错误文本保持");
  broken = false;
  await S2.loadPlayers(false, 60000);
  assert.equal(S2.playersError, "", "恢复后清错误");
  eq(S2.players.length, 1);

  up = false; // 面板进程没了
  await S.refresh();
  assert.equal(S.down, true);
  assert.match(S.error, /面板不可达/);
  assert.equal(S.services.length, 1, "不可达时保留上一份数据");
  assert.equal(S.liveHist.length, 3, "不可达不记曲线点");
}

/* ================= 四b、全服倍率 / 经脉读数的行解析 ================= */
{
  const ctx = installContext(appDir, { fetch: async () => fail() });
  const S = ctx.S;
  const ratios = S.parseRatioLines([
    "gm ratio: 4 项（全服热值，重启回 env）",
    "act=2.5 演武收益倍率 env=NINEYIN_ACT_RATIO:1 每张卡收益与等额修为消耗，费用不变",
    "livepoint=1 历练转化速度倍率 env=NINEYIN_LIVEPOINT_RATIO:1 每 100s 一步的历练转化量（修为 / 潜能同比例）",
    "usage: gm ratio …",
  ]);
  assert.equal(ratios.length, 2, "计数头 / 用法行不进结果");
  eq(ratios[0], { key: "act", value: "2.5", label: "演武收益倍率", env: "NINEYIN_ACT_RATIO", envDefault: "1", note: "每张卡收益与等额修为消耗，费用不变" });
  assert.equal(ratios[1].note, "每 100s 一步的历练转化量（修为 / 潜能同比例）", "说明里带空格 / 斜杠也整段取到");
  eq(S.parseRatioLines([]), []);
  eq(S.parseRatioLines(undefined), []);

  // gm taolu 清单（world equiptaolu.go 方言 `>键|名|实n 虚n 怒n`；>end / usage 行跳过）
  const taolu = S.parseTaoluLines([">cs_wd_tjj|太极剑|实8 虚2 怒2", ">cs_by_xyjj|两仪剑法|实6 虚2 怒2", ">end"]);
  eq(taolu, [
    { key: "cs_wd_tjj", name: "太极剑", shi: 8, xu: 2, nu: 2 },
    { key: "cs_by_xyjj", name: "两仪剑法", shi: 6, xu: 2, nu: 2 },
  ]);
  eq(S.parseTaoluLines([">usage: gm taolu <101|102>", ">end"]), []);
  eq(S.parseTaoluLines([]), []);

  const info = S.parseJingmaiInfo([
    "gm jingmai 岳绮丝: cur=jm_a active=[jm_a,jm_b]/3 totalLevel=5 zhenqi=today 120/500 last 380 extra 20 bank 0 xuewei=7 tonics=2 wuji=81/95 bonus=StaAdd,MaxHPAdd",
  ]);
  eq(info, {
    cur: "jm_a", active: ["jm_a", "jm_b"], actLimit: 3, totalLevel: 5, zhenqiToday: 120, zhenqiCap: 500, zhenqiLast: 380,
    extra: 20, bank: 0, xuewei: 7, tonics: 2, wuji: 81, wujiMax: 95, bonus: ["StaAdd", "MaxHPAdd"],
  });
  // 未设修炼 / 没激活 / 没加成：空串与空列表
  const empty = S.parseJingmaiInfo(["gm jingmai 甲: cur= active=[]/3 totalLevel=0 zhenqi=today 0/500 last 0 extra 0 bank 0 xuewei=0 tonics=0 wuji=0/0 bonus="]);
  eq([empty.cur, empty.active, empty.bonus], ["", [], []]);
  assert.equal(S.parseJingmaiInfo(["gm jingmai 甲: 没有经脉目录（数据根缺 jingmai.ini）"]), null, "无读数行 → null");
  assert.equal(S.parseJingmaiInfo([]), null);

  // parseCloneList：gm clone list 的应答行（world clonescene.go list 分支方言；echocli 已剥
  // 前导 >）。页脚「（实例表：…）」为界，界前的才算清单；按基名排序（桩里故意倒序）
  const cloneList = S.parseCloneList([
    "prison01 死牢 [无入口门]",
    "clone021 青云堡",
    "  档1 门槛36 关数3 → 关:关 clone021_231 的 Boss bossclone021001 无来处（不在摆放、无补位行）",
    "  档3 门槛56 关数7 → 开",
    "clone003 暮色之村",
    "  档1 门槛11 关数5 → 开",
    "  档2 门槛200 关数5 → 关:该档未开放（cloneinfo 门槛 200）",
    "clone004_qb 雁门关",
    "（实例表：gm clone <who> insts）",
  ]);
  eq(cloneList, [
    { dir: "clone003", desc: "暮色之村", noEntry: false, levels: [
      { n: 1, power: 11, cols: 5, open: true, why: "" },
      { n: 2, power: 200, cols: 5, open: false, why: "该档未开放（cloneinfo 门槛 200）" },
    ] },
    { dir: "clone004_qb", desc: "雁门关", noEntry: false, levels: [] },
    { dir: "clone021", desc: "青云堡", noEntry: false, levels: [
      { n: 1, power: 36, cols: 3, open: false, why: "关 clone021_231 的 Boss bossclone021001 无来处（不在摆放、无补位行）" },
      { n: 3, power: 56, cols: 7, open: true, why: "" },
    ] },
    { dir: "prison01", desc: "死牢", noEntry: true, levels: [] },
  ]);
  // 带 > 的原方言；没有名称的配置；第 4 档门槛 0；页脚之后的行不算
  eq(S.parseCloneList([">clone003", ">  档4 门槛0 关数6 → 开", ">（实例表：gm clone <who> insts）", ">clone099 页脚后的"]), [
    { dir: "clone003", desc: "", noEntry: false, levels: [{ n: 4, power: 0, cols: 6, open: true, why: "" }] },
  ], "带 > / 无名称 / 页脚后的行不算");
  eq(S.parseCloneList([">prison01 [无入口门]", ">（实例表：gm clone <who> insts）"]), [{ dir: "prison01", desc: "", noEntry: true, levels: [] }], "只有尾注没有名称");
  // 没有页脚 = 没有清单：表缺席提示、world 的回执 / 用法行、面板的错误文本都不是配置
  eq(S.parseCloneList(["clone configs: (none——share\\clone 表缺席？)"]), [], "表缺席");
  eq(S.parseCloneList(['gm clone: unknown sub "list"']), [], "旧 world 的回执");
  eq(S.parseCloneList(["usage: gm clone <who> <enter|leave|destroy|info|list> …"]), [], "用法行");
  eq(S.parseCloneList(["echo 127.0.0.1:15001 不可达: dial tcp : connection refused"]), [], "面板错误文本");
  eq(S.parseCloneList(["ok"]), [], "随便一行");
  eq(S.parseCloneList(["  档1 门槛1 关数1 → 开"]), [], "没有配置头的档行丢弃");
  eq(S.parseCloneList([]), []);
  eq(S.parseCloneList(undefined), []);

  // parseNgBookLines：gm ngbooks 的应答行（world gmngbooks.go 方言；echocli 已剥前导 >）
  const ng = S.parseNgBookLines([
    "gm ngbooks: 4 门（江湖×2=major）",
    "ng_em_001|气桩功|ng_em|峨眉|门派|阴|3|0|7,8,9",
    ">ng_jh_201|无妄神功|ng_jh|江湖|江湖|阳|86|1|33,x,122",
    "ng_zz_001|ng_zz_001|ng_zz|ng_zz|势力|-|3|0|1,2,3",
    "ng_task_001|造化功|ng_jh|江湖|江湖|-|2|0|0,x",
    "usage: gm <state|set|money|tp|msg|view|flush|item|equiptmpl|treasure> <who> [args]", // 旧 world 的用法行
    "gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）",
  ]);
  assert.equal(ng.mode, "major", "计数头带翻倍开关现值");
  eq(ng.books.map((b) => b.id), ["ng_em_001", "ng_jh_201", "ng_zz_001", "ng_task_001"], "逐书行；用法行 / 错误文本不成行");
  eq(ng.books[0], { id: "ng_em_001", name: "气桩功", school: "ng_em", schoolName: "峨眉", kind: "门派", camp: "阴", max: 3, doubled: false, points: [7, 8, 9] }, "目录行字段");
  eq([ng.books[1].doubled, ng.books[1].camp, ng.books[1].points], [true, "阳", [33, null, 122]], "翻倍位；曲线有洞的层 → null");
  assert.equal(ng.books[2].name, "ng_zz_001", "没有中文名的书回代码");
  eq(S.parseNgBookLines(["gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）"]).books, [], "无目录：零行");
  eq(S.parseNgBookLines([]), { mode: "", books: [] });

  // groupNgBooks：按行序分组（门派 → 势力 → 江湖），同门派并一张卡
  eq(S.groupNgBooks(ng.books).map((s) => [s.kind, s.schools.map((sc) => [sc.school, sc.name, sc.books.map((b) => b.id)])]), [
    ["门派", [["ng_em", "峨眉", ["ng_em_001"]]]],
    ["江湖", [["ng_jh", "江湖", ["ng_jh_201", "ng_task_001"]]]],
    ["势力", [["ng_zz", "ng_zz", ["ng_zz_001"]]]],
  ]);
  eq(S.groupNgBooks([]), []);
  eq(S.groupNgBooks(undefined), []);

  // ngLevelState：文本框原样输入 → 层与单门点数（口径同 world PointOf）
  const qi = ng.books[0]; // 3 层 7 / 8 / 9
  eq(S.ngLevelState(qi, ""), { set: false, level: 0, point: null, bad: false }, "空＝没修");
  eq(S.ngLevelState(qi, " 0 "), { set: false, level: 0, point: null, bad: false }, "0＝没修");
  eq(S.ngLevelState(qi, undefined), { set: false, level: 0, point: null, bad: false });
  eq(S.ngLevelState(qi, "2"), { set: true, level: 2, point: 8, bad: false }, "L2 → 8");
  eq(S.ngLevelState(qi, "99"), { set: true, level: 3, point: 9, bad: false }, "超满层钳到满层");
  eq(S.ngLevelState(qi, "x"), { set: true, level: 0, point: null, bad: true }, "非数字：填错");
  eq(S.ngLevelState(qi, "1.5"), { set: true, level: 0, point: null, bad: true }, "小数：填错");
  eq(S.ngLevelState(qi, "-1"), { set: true, level: 0, point: null, bad: true }, "负数：填错");
  eq(S.ngLevelState(ng.books[1], "2"), { set: true, level: 2, point: null, bad: false }, "曲线有洞的层：入算但点数缺");
  eq(S.ngLevelState(ng.books[3], "1"), { set: true, level: 1, point: 0, bad: false }, "0 点的层照常入算");

  // ngAggregate：total 单倍 Σ；翻倍的只把三才口径的点数 ×2；洞 / 没修不入算；
  // 未归类单列；填错只计数
  const ZERO = { total: 0, yin: 0, yang: 0, taiji: 0, none: 0, count: 0, doubled: 0, bad: 0 };
  eq(S.ngAggregate(ng.books, {}), ZERO, "全空");
  eq(S.ngAggregate(ng.books, undefined), ZERO);
  eq(S.ngAggregate(ng.books, { ng_em_001: "3", ng_jh_201: "3", ng_task_001: "1", ng_zz_001: "0" }), { total: 131, yin: 9, yang: 244, taiji: 0, none: 0, count: 3, doubled: 1, bad: 0 }, "无妄 122 翻倍 → 阳 244，total 仍计单倍");
  eq(S.ngAggregate(ng.books, { ng_em_001: "2", ng_jh_201: "2", ng_zz_001: "3", ng_task_001: "abc" }), { total: 11, yin: 8, yang: 0, taiji: 0, none: 3, count: 2, doubled: 0, bad: 1 }, "洞不入算；未归类进 none");

  // parseNgLearned：gm ngpoint <who> 逐书汇总的应答行（world neigonguse.go 方言）
  eq(S.parseNgLearned([
    ">ng_em_001 气桩功 L30/36 阴 36",
    ">ng_jh_201 无妄神功 L75/86 阳 122 ×2",
    ">ng_ghost L5/0 - ？（varprop 档缺）",
    ">gm ngpoint 岳绮丝: 内功等级 158（单倍 Σ）；三才等级（下发值，江湖×2=major）阴 36 + 阳 244 + 太极 0（未归类 0；翻倍 1 门）",
    ">gm ngpoint 岳绮丝: 未学任何内功（总点数 0）",
  ]), [{ id: "ng_em_001", level: 30 }, { id: "ng_jh_201", level: 75 }, { id: "ng_ghost", level: 5 }], "逐书行取 configID 与层；汇总行 / 回执跳过");
  eq(S.parseNgLearned(["echo 127.0.0.1:15001 不可达"]), []);
  eq(S.parseNgLearned([]), []);
  eq(S.parseNgLearned(undefined), []);

  // loadRatios / setRatio：经 gmRaw 透传
  const calls = [];
  const ctx3 = installContext(appDir, {
    fetch: async (url, init = {}) => {
      const line = JSON.parse(init.body || "{}").line;
      calls.push(line);
      return reply({ lines: line === "gm ratio" ? ["act=1 演武收益倍率 env=NINEYIN_ACT_RATIO:1 n"] : ["gm ratio act: 演武收益倍率=10"] });
    },
  });
  eq(await ctx3.S.loadRatios(), [{ key: "act", value: "1", label: "演武收益倍率", env: "NINEYIN_ACT_RATIO", envDefault: "1", note: "n" }]);
  assert.equal(ctx3.S.ratiosError, "");
  eq(await ctx3.S.setRatio("act", "10"), ["gm ratio act: 演武收益倍率=10"]);
  eq(calls, ["gm ratio", "gm ratio act 10"]);
  const off = installContext(appDir, { fetch: async () => { throw new Error("ECONNREFUSED"); } });
  eq(await off.S.loadRatios(), []);
  assert.match(off.S.ratiosError, /面板不可达/);

  // loadNgBooks：目录整份取一次常驻；空应答（world 冷启动现场装载目录，首行没赶上
  // 面板空闲窗口）自动补一趟；失败回 null 记 ngBooksError，下次调用再试
  const NG_LINES = ["gm ngbooks: 1 门（江湖×2=none）", "ng_em_001|气桩功|ng_em|峨眉|门派|阴|3|0|7,8,9"];
  {
    const calls = [];
    let n = 0;
    const ctx = installContext(appDir, {
      fetch: async (url, init = {}) => {
        calls.push(JSON.parse(init.body || "{}").line);
        return reply({ lines: ++n === 1 ? [] : NG_LINES });
      },
    });
    const cat = await ctx.S.loadNgBooks();
    eq([cat.mode, cat.books.map((b) => b.id)], ["none", ["ng_em_001"]]);
    eq(calls, ["gm ngbooks", "gm ngbooks"], "空应答自动补一趟");
    await ctx.S.loadNgBooks();
    assert.equal(calls.length, 2, "目录常驻：不再请求");
    assert.equal(ctx.S.ngBooksError, "");
  }
  {
    let fail = true;
    const ctx = installContext(appDir, { fetch: async () => (fail ? { ok: false, status: 503, json: async () => ({ error: "echo 不可达" }) } : reply({ lines: NG_LINES })) });
    eq(await ctx.S.loadNgBooks(), null, "失败回 null，不抛");
    assert.equal(ctx.S.ngBooksError, "echo 不可达");
    assert.equal(ctx.S.ngBooks, null, "失败不留半份目录");
    fail = false;
    assert.equal((await ctx.S.loadNgBooks()).books.length, 1, "下次调用重试");
    assert.equal(ctx.S.ngBooksError, "");
  }
  {
    const ctx = installContext(appDir, { fetch: async () => reply({ lines: ["usage: gm <state|set|money|tp|msg|view|flush|item|equiptmpl|treasure> <who> [args]"] }) });
    eq(await ctx.S.loadNgBooks(), null, "旧 world 回用法行：不算目录");
    assert.match(ctx.S.ngBooksError, /gm ngbooks/, "报旧版 world");
  }
  {
    const ctx = installContext(appDir, { fetch: async () => reply({ lines: ["gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）"] }) });
    eq(await ctx.S.loadNgBooks(), null);
    assert.match(ctx.S.ngBooksError, /没有内功目录/, "world 的回执原样带出");
  }
}

/* ================= 五、场景表：接口数据 / 回退 / 名称索引 ================= */
{
  const w = makeWorld({
    scenes: [
      { key: "city01", name: "燕京", category: "city", categoryName: "主城", config: "ini\\scene\\city01", waypoints: [{ name: "a", title: "东门", x: 1, y: 2, z: 3, orient: 0 }] },
      { key: "born03", name: "烟雨庄", category: "born", categoryName: "出生镇", config: "ini\\scene\\born03_YanYuZhuang", waypoints: [] },
    ],
  });
  const ctx = installContext(appDir, { fetch: w.fetch });
  const S = ctx.S;
  assert.equal(S.sceneSource, "", "未加载");
  await S.loadScenes();
  assert.equal(S.sceneSource, "api");
  assert.equal(S.sceneName("ini\\scene\\born03_YanYuZhuang"), "烟雨庄", "config 路径归一后按 resource 查名");
  assert.equal(S.sceneName("CITY01"), "燕京", "大小写不敏感");
  assert.equal(S.sceneName("born01"), "鸡鸣驿", "表外键仍由静态预设供名");
  const groups = S.sceneGroups;
  eq(groups.map((g) => g.label), ["主城", "出生镇", "其它"], "接口序 + 表外预设殿后");
  assert.equal(groups[2].options.length, 21, "表外的 21 项静态预设全部进「其它」");
  assert.ok(groups[2].options.some((o) => o.value === "born_single_01"), "含新手引导 born_single_01");
  await S.loadScenes();
  assert.equal(S.sceneSource, "api", "模块级缓存：不重复请求");

  w.scenesAvailable = false;
  const fb = installContext(appDir, { fetch: w.fetch });
  await fb.S.loadScenes();
  assert.equal(fb.S.sceneSource, "fallback");
  assert.match(fb.S.scenesError, /HTTP 404/);
  assert.equal(fb.S.sceneGroups.reduce((n, g) => n + g.options.length, 0), 23, "回退静态预设 23 项");
  eq(fb.S.sceneGroups.map((g) => g.label), ["出生地", "城市", "门派", "江湖", "其它"]);
  assert.equal(fb.S.sceneName("school09"), "移花宫");
}

console.log("all assertions passed");
process.exit(0);
