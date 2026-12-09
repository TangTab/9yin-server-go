// shell_test.mjs —— 启动壳与跨页组件的回归（由 Go 测试 jstest_test.go 在 Node
// 可用时调起；app.js 只在这里进沙箱——它要 index.html 的外壳骨架）：
//   - app.js：导航 / 路由 / 轮询发 Bus tick（详情抽屉的实时值只靠它刷）/
//     自动刷新开关（App.setAutoRefresh）/ 换页关抽屉；
//   - 详情抽屉：关闭摘干净 tick + svc 订阅、叠开替换走旧抽屉的 onClose、未建角
//     玩家底部不出 "null"；
//   - 目标下拉：刷新失败保留名单、迟到的失败不作数、「刷新 / 重试」链按下不抢
//     焦点；GM 页名单错误随拍更新；
//   - 日志中心「清屏」只显示之后新到的行（S.appendedSince）；
//   - 角色查询深链直入时的占位行随面板状态改；
//   - 补全弹层候选变少时高亮不悬空；Bus.emit 单个订阅者出错不拖垮同拍。
//
//	GM_JS_APP=<目录>      前端脚本（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import assert from "node:assert/strict";
import { installContext } from "./fakedom.mjs";
import { reply, fail, settle, byPlaceholder, consoleInput, consoleHas, makeWorld } from "./gmharness.mjs";

// vm 上下文里产生的对象 / 数组是异 realm 的，strict deepEqual 会因原型不同判不等：先 JSON 归一
const eq = (actual, expected, msg) => assert.deepEqual(JSON.parse(JSON.stringify(actual)), JSON.parse(JSON.stringify(expected)), msg);
const ok = (cond, msg) => assert.ok(cond, msg);

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

/* ================= 面板接口桩（/api 全套最小应答） ================= */
// makePanel() 可拨的面板：worldPid / players / playersError / logLines / overviewGate
//（overview 应答前先等它——深链直入时 overview 还没到的场景）。
function makePanel() {
  const p = {
    worldPid: 51001,
    players: [
      { account: "test001", name: "岳绮丝", state: "Online", scene: 12, loginAt: 1700000000, activeAt: 1700000000, sceneKey: "born01" },
      { account: "test002", name: "风清扬", state: "Online", scene: 12, loginAt: 1700000001, activeAt: 1700000001, sceneKey: "city02" },
    ],
    playersError: null,
    playerCalls: 0,
    logLines: { world: [], store: [] },
    overviewGate: null,
    rolesGate: {}, // 账号 → 应答前要等的 promise（慢查询用）
    gmGate: null, // /api/gm/raw 应答前要等的 promise（迟到应答用）
    posted: [],
  };
  const svc = (name, port, state) => ({
    name, title: name, exe: name + ".exe", args: "", probePort: port, state, canGrace: true,
    pid: state === "running" ? (name === "world" ? p.worldPid : 333) : 0,
    metrics: state === "running" ? { pid: name === "world" ? p.worldPid : 333, cpu: 1.5, workingSet: 1024, threads: 4, startTime: 1700000000, listen: [port] } : null,
  });
  p.fetch = async (url, init = {}) => {
    const u = new URL(url, "http://panel");
    const path = u.pathname;
    if (path === "/api/overview") {
      if (p.overviewGate) await p.overviewGate();
      return reply({
        mode: "cluster",
        services: [svc("world", 15001, "running"), svc("store", 15002, "external")],
        world: { alive: true, state: "game server state is Opened", counts: "player: 2, online: 2, offline: 0, active: 2, queuing: 0" },
        online: 2, db: true, dbMs: 3, dbConfigured: true,
        host: { hostname: "host", os: "Windows 10.0.26100", osName: "Windows 11 Pro", osDisplay: "26H2", cpuModel: "cpu", cores: 8, cpuPercent: 12.5, memTotal: 100, memAvail: 50, disks: [{ drive: "C:", total: 100, free: 50, used: 50 }], goVersion: "go1.27" },
        panel: { pid: 4242, addr: "127.0.0.1:19064", goVersion: "go1.27", startedAt: 1700000000, exe: "panel.exe", exeMtime: 1700000000, binDir: "bin", logDir: "logs" },
      });
    }
    if (path === "/api/logs/summary") return reply({ logs: Object.keys(p.logLines).map((name) => ({ name, size: 100, err: 0, recent: [], file: "logs/" + name + ".log" })) });
    if (path === "/api/onlinehist") return reply({ interval: 30, points: [{ t: 1, v: 1 }] });
    if (path === "/api/alerts") return reply({ alerts: [] });
    if (path === "/api/env") return reply({ file: "env.server", vars: [] });
    if (path === "/api/gm/scenes") return reply({ scenes: [] });
    if (path === "/api/roles") {
      const account = u.searchParams.get("account");
      if (p.rolesGate[account]) await p.rolesGate[account];
      return reply({ roles: [{ account, name: "角色_" + account, uid: 1, serverId: 1, online: false, deleted: false }] });
    }
    if (path === "/api/players") {
      p.playerCalls += 1;
      return p.playersError ? { ok: false, status: 503, json: async () => ({ error: p.playersError }) } : reply({ players: p.players });
    }
    if (path === "/api/logs") {
      const name = u.searchParams.get("name");
      return reply({ name, lines: p.logLines[name] || [], file: "logs/" + name + ".log", size: 100 });
    }
    if (path === "/api/gm/raw") {
      const line = JSON.parse(init.body || "{}").line;
      p.posted.push(line);
      if (p.gmGate) await p.gmGate;
      // gm state 方言＝world gmstate.go（内存实际值；面板位读数「总量(基础+加成)」）
      return reply({ lines: line.startsWith("gm state ") ? ["account=test001 name=岳绮丝 state=Online", "str=8(3+5) dex=3(3+0) ing=3(3+0) spi=3(3+0) sta=6(3+3)", "hp=150/162 mp=33/55 parry=98/100 rage=0/80 fp=0", "money=9999 official=0 gold=0 faculty=0 hold=0", "scene=born01 pos=1,2,3,4", "skills=27 neigong=6 cur=ng_wd_001 curLevel=1 facultySeed=0 buffs=0", "sex=2 pk=1 logic=0", "panel=MaxHP:162(122+40),PhyDef:18(18+0)"] : ["ok"] });
    }
    return fail(404);
  };
  return p;
}

const boot = async (panel, hash) => {
  const ctx = installContext(appDir, { shell: true, fetch: panel.fetch, location: { hash: hash || "" } });
  await settle(60); // boot：首页挂载 + 首批取数
  return ctx;
};
const buttonIn = (root, label) => root.collect("BUTTON").find((b) => b.textContent === label);

/* ================= 一、启动壳：导航 / 轮询发 tick / 自动刷新 / 路由 ================= */
{
  const panel = makePanel();
  const ctx = await boot(panel);
  const { S, Bus, UI, App, Shared, document } = ctx;
  const view = document.getElementById("view");
  const drawer = document.getElementById("drawer");

  // 导航与首页：NAV 的页全部注册、首页总览挂上（没有「页面加载失败」）
  const navItems = document.getElementById("nav").querySelectorAll(".nav-item");
  ok(navItems.length >= 10, "导航项：页面 + GM 子页，得到 " + navItems.length);
  ok(navItems.every((a) => a.dataset.target), "导航项都带 data-target");
  eq(document.getElementById("page-title").textContent, "总览");
  ok(!view.textContent.includes("页面加载失败"), "总览页挂载：" + view.textContent.slice(0, 200));
  ok(typeof App.setAutoRefresh === "function", "App.setAutoRefresh 存在（总览页的自动刷新开关调它）");
  ok(view.textContent.includes("2"), "总览页出数");
  ok(document.getElementById("pill-online").querySelector(".v").textContent === "2", "顶栏在线数");

  // 轮询发 tick：详情抽屉的实时值靠它刷
  let ticks = 0;
  Bus.on("tick", () => {
    ticks += 1;
  });
  const svcBase = Bus._m.svc.length; // app.js 自己挂的那一个
  Shared.serviceDrawer("world");
  ok(UI.isDrawerOpen(), "抽屉打开");
  eq(Bus._m.tick.length, 2, "服务抽屉挂 1 个 tick 订阅");
  await App.tick();
  ok(ticks >= 1, "App.tick 发 Bus tick");
  const kvValue = (root, k) => {
    const dl = root.find((n) => n._class === "kv" && n.children.some((c) => c.tagName === "DT" && c.textContent === k));
    const i = dl.children.findIndex((c) => c.tagName === "DT" && c.textContent === k);
    return dl.children[i + 1].textContent;
  };
  eq(kvValue(drawer, "PID"), "51001", "tick 后抽屉显示 world PID");
  panel.worldPid = 51002;
  await App.tick();
  eq(kvValue(drawer, "PID"), "51002", "再一拍抽屉跟着刷成新 PID");

  // 关闭：tick + svc 订阅都摘干净
  UI.closeDrawer();
  ok(!UI.isDrawerOpen(), "抽屉关闭");
  eq(Bus._m.tick.length, 1, "关闭后只剩测试自己的 tick 订阅");
  eq(Bus._m.svc.length, svcBase, "关闭后 svc 订阅摘干净");

  // 叠开替换：旧抽屉走 onClose，订阅不累积
  Shared.serviceDrawer("world");
  eq(Bus._m.tick.length, 2);
  Shared.serviceDrawer("store");
  eq(Bus._m.tick.length, 2, "替换时旧抽屉的 tick 订阅被摘掉");
  eq(Bus._m.svc.length, svcBase + 1, "替换后只剩新抽屉的 svc 订阅");
  ok(drawer.textContent.includes("store"), "新抽屉内容");
  UI.closeDrawer();
  eq(Bus._m.tick.length, 1);
  eq(Bus._m.svc.length, svcBase);

  // 未建角玩家（没有角色名）：底部不出 "null"，只有关闭 / 踢下线
  const footBtns = () => drawer.find((n) => n._class === "drawer-ft").collect("BUTTON").map((b) => b.textContent);
  Shared.roleDrawer({ account: "acc1", state: "Logging" });
  ok(!drawer.textContent.includes("null"), "未建角抽屉没有 null 文本：" + drawer.textContent);
  eq(footBtns(), ["关闭", "踢下线"]);
  ok(drawer.textContent.includes("未建角"), "未建角给说明");
  // 有角色名：多一个 GM 控制台；快照来自 gm state；关掉订阅归位
  eq(Bus._m.tick.length, 2, "角色抽屉挂 1 个 tick 订阅");
  Shared.roleDrawer({ account: "test001", name: "岳绮丝", state: "Online", loginAt: 1700000000, activeAt: 1700000000 });
  await settle(30);
  ok(!drawer.textContent.includes("null"), "角色抽屉没有 null 文本");
  eq(footBtns(), ["关闭", "GM 控制台", "踢下线"]);
  eq(panel.posted.at(-1), "gm state 岳绮丝");
  // 快照格（state-cell：.k 标签 + .v 值）的值
  const cellValue = (root, k) => {
    const cell = root.find((n) => (n._class || "").split(" ")[0] === "state-cell" && n.children[0] && n.children[0].textContent === k);
    return cell ? cell.children[1].textContent : undefined;
  };
  eq(cellValue(drawer, "碎银"), "9,999", "快照显示碎银（千分位）");
  eq(cellValue(drawer, "臂力"), "8(3+5)", "五维＝总量(基础+加成)，不是存档基础位");
  eq(cellValue(drawer, "气血"), "150/162", "血蓝是 当前 / 上限");
  UI.closeDrawer();
  eq(Bus._m.tick.length, 1, "角色抽屉关闭后订阅归位");

  // 自动刷新开关：翻 App.autoRefresh，状态栏「轮询」字样跟着改；总览页的开关走同一条
  await App.setAutoRefresh(false);
  ok(App.autoRefresh === false, "关自动刷新");
  ok(document.getElementById("sb-conn").textContent.includes("轮询 关"), "状态栏显示轮询关：" + document.getElementById("sb-conn").textContent);
  await App.setAutoRefresh(true);
  ok(App.autoRefresh === true && document.getElementById("sb-conn").textContent.includes("轮询 2.5s"), "开回自动刷新");
  const swRow = view.find((n) => n._class === "switch-row");
  ok(swRow, "总览页有自动刷新开关");
  swRow.fire("click");
  ok(App.autoRefresh === false, "点开关关自动刷新");
  ok(!swRow.children[0].classList.contains("on"), "开关样式跟着灭");
  await settle(30);
  swRow.fire("click");
  ok(App.autoRefresh === true, "再点开回来");

  // 路由：换页换标题 / 高亮；开着抽屉换页会关抽屉
  Shared.serviceDrawer("world");
  ctx.location.hash = "#/players";
  ctx.dispatchEvent({ type: "hashchange" });
  eq(document.getElementById("page-title").textContent, "在线角色");
  eq(document.title, "在线角色 · 九阴运维面板");
  ok(!UI.isDrawerOpen(), "换页关抽屉");
  eq(Bus._m.tick.length, 1, "换页后抽屉订阅摘掉");
  const active = document.getElementById("nav").querySelectorAll(".nav-item").filter((a) => a.classList.contains("active"));
  eq(active.map((a) => a.dataset.target), ["players"]);
  ctx.location.hash = "#/gm/jingmai";
  ctx.dispatchEvent({ type: "hashchange" });
  eq(document.getElementById("page-title").textContent, "GM 控制台");
  eq(document.getElementById("nav").querySelectorAll(".nav-item").filter((a) => a.classList.contains("active")).map((a) => a.dataset.target), ["gm/jingmai"]);
  ok(view.textContent.includes("重置经脉数据"), "GM 经脉子页挂上");
  ctx.location.hash = "#/no-such-page";
  ctx.dispatchEvent({ type: "hashchange" });
  eq(document.getElementById("page-title").textContent, "总览", "未知页回总览");

  // Bus.emit：单个订阅者出错不拖垮同拍的其它订阅者，App.tick 也不因此失败
  let seen = 0;
  Bus.on("tick", () => {
    throw new Error("坏订阅者");
  });
  Bus.on("tick", () => {
    seen += 1;
  });
  const before = ticks;
  await App.tick();
  ok(ticks > before && seen >= 1, "坏订阅者之后的好订阅者照常收到");
}

/* ================= 二、角色查询深链直入：占位行随面板状态改 ================= */
{
  const panel = makePanel();
  // 一次性闸门：放行前所有 overview 都挂着（开页那一拍也挂），放行后不再拦
  let release = () => {};
  const gate = new Promise((r) => (release = r));
  panel.overviewGate = () => gate;
  const ctx = await boot(panel, "#/roles");
  const { App, document } = ctx;
  const view = document.getElementById("view");
  eq(document.getElementById("page-title").textContent, "角色查询");
  ok(view.textContent.includes("等待面板…"), "overview 未到时不说「未配置 MySQL」：" + view.textContent.slice(0, 160));
  const goBtn = buttonIn(view, "查询");
  ok(goBtn.disabled, "没到位前查询按钮禁用");
  release();
  await settle(30);
  await App.tick();
  ok(view.textContent.includes("输入账号名后回车查询"), "overview 到了改口：" + view.textContent.slice(0, 160));
  ok(!goBtn.disabled, "配置了 MySQL 后按钮放开");
}

/* ================= 三、日志中心「清屏」：只显示之后新到的行 ================= */
{
  const panel = makePanel();
  panel.logLines = { world: ["a", "b", "c"], store: ["s1"] };
  const ctx = await boot(panel, "#/logs/world");
  const { App, S, document } = ctx;
  const view = document.getElementById("view");
  eq(document.getElementById("page-title").textContent, "日志中心");
  const box = view.find((n) => n._class === "logbox");
  const shown = () => box.collect("DIV").filter((n) => n._class.split(" ").includes("log-line")).map((n) => n.find((c) => c._class === "log-msg").textContent);
  eq(shown(), ["a", "b", "c"], "深链 #/logs/world 直接显示 world 日志");

  buttonIn(view, "清屏").fire("click");
  eq(shown(), [], "清屏后隐藏现有行");
  ok(box.textContent.includes("已清屏"), "清屏后给说明");
  panel.logLines.world = ["b", "c", "d"];
  await App.tick();
  eq(shown(), ["d"], "尾窗前进 1 行：只显示新到的 d");
  panel.logLines.world = ["c", "d", "e"];
  await App.tick();
  eq(shown(), ["d", "e"], "新行累积");
  panel.logLines.world = ["x", "y"];
  await App.tick();
  eq(shown(), ["d", "e", "x", "y"], "涨过一整窗对不上：整窗都算新行");
  // 切服务：清屏状态不带过去
  view.find((n) => (n._class || "").split(" ")[0] === "log-svc" && n.textContent.includes("store")).fire("click");
  await settle(30);
  eq(shown(), ["s1"], "切到 store 显示它的尾窗");
  // 纯函数口径（重复行取最小位移对齐，新行算得最少）
  eq(S.appendedSince(["x", "x", "x"], ["x", "x", "x", "y"]), ["y"]);
  eq(S.appendedSince(["a", "b"], ["a", "b"]), []);
  eq(S.appendedSince([], ["a"]), ["a"]);
  eq(S.appendedSince(["a", "b"], ["c"]), ["c"]);
}

/* ================= 四、目标下拉：失败保留名单 / 迟到的失败不作数 / 链接不抢焦点 ================= */
{
  const ctx = await boot(makePanel(), "#/gm/role");
  const { UI, document } = ctx;
  let failNext = false;
  let gate = null;
  let calls = 0;
  const c = UI.combo({
    onLoad: async () => {
      calls += 1;
      if (gate) await gate;
      if (failNext) throw new Error("boom");
      return [{ value: "a", label: "A" }, { value: "b", label: "B" }];
    },
  });
  const list = c.el.find((n) => n._class === "combo-list");
  const meta = c.el.find((n) => n._class === "combo-meta");
  const opts = () => list.collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt").map((n) => n.children[0].textContent);
  const link = () => meta.collect("SPAN").find((n) => n._class === "link");
  c.input.fire("focus");
  await settle(30);
  eq(opts(), ["A", "B"]);
  ok(meta.textContent.includes("共 2 人"), "提示行：" + meta.textContent);

  // 刷新失败：名单保留，提示行换成错误 + 重试
  failNext = true;
  link().fire("click");
  await settle(30);
  eq(opts(), ["A", "B"], "刷新失败保留手里的名单");
  ok(meta.textContent.includes("boom") && meta.textContent.includes("重试"), "提示行给错误与重试：" + meta.textContent);

  // 链接按下不抢焦点（真浏览器里抢了焦点 → blur 收起弹层 → click 落空）
  let prevented = false;
  link().dispatchEvent({ type: "pointerdown", preventDefault: () => (prevented = true) });
  ok(prevented, "重试链 pointerdown preventDefault");

  // 迟到的失败不作数：慢请求（将失败）之后又发了一次快请求（成功），慢的回来不覆盖
  let release = () => {};
  gate = new Promise((r) => (release = r));
  const slow = c.reload();
  gate = null;
  failNext = false;
  await c.reload();
  eq(opts(), ["A", "B"]);
  ok(meta.textContent.includes("共 2 人"), "快请求成功后的提示行");
  release();
  await slow;
  await settle(10);
  eq(opts(), ["A", "B"], "迟到的失败不清名单");
  ok(meta.textContent.includes("共 2 人") && !meta.textContent.includes("boom"), "迟到的失败不改提示行：" + meta.textContent);

  // GM 页：名单取不到时目标条上的错误随拍更新（关着下拉也看得见）
  const panel = makePanel();
  panel.playersError = "echo 127.0.0.1:15001 不可达";
  const ctx2 = await boot(panel, "#/gm/role");
  const view2 = ctx2.document.getElementById("view");
  ok(!view2.textContent.includes("不可达"), "还没取名单时不显示错误");
  buttonIn(view2, "刷新名单").fire("click");
  await settle(30);
  await ctx2.App.tick();
  ok(view2.textContent.includes("echo 127.0.0.1:15001 不可达"), "取名单失败后目标条显示原因");
}

/* ================= 五、补全弹层：候选变少时高亮不悬空 ================= */
{
  const ctx = await boot(makePanel(), "#/gm/role");
  const { document } = ctx;
  const view = document.getElementById("view");
  const acPop = view.find((n) => n._class === "ac-pop");
  const acItems = () => acPop.find((n) => n._class === "ac-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "ac-item");
  const acVals = () => acItems().map((n) => n.children[0].textContent);
  const input = consoleInput(view);
  ok(input, "控制台输入框");
  input.value = "gm state ";
  input.fire("input");
  await settle(30);
  eq(acVals(), ["岳绮丝", "风清扬"], "目标位候选 = 名单");
  input.fire("keydown", { key: "ArrowDown" });
  ok(acItems()[1].classList.contains("on"), "↓ 高亮第二项");
  input.value = "gm state 风";
  input.fire("input");
  eq(acVals(), ["风清扬"]);
  ok(acItems()[0].classList.contains("on"), "候选变少：高亮收回第一项");
  input.fire("keydown", { key: "Enter" });
  eq(input.value, "gm state 风清扬 ", "Enter 在半个词上先补全，不抛错");
  // 属性白名单与补全词表同源：下拉里是 gm complete 的 11 项
  const propSel = view.collect("SELECT").find((s) => s.options.some((o) => o.value === "str"));
  eq(propSel.options.map((o) => o.value), ["str", "dex", "ing", "spi", "sta", "hp", "mp", "parry", "money", "official", "gold"]);
  ok(propSel.options.every((o) => o.textContent.includes("（" + o.value + "）")), "选项文案带键名");
}

/* ================= 六、GM 页：目标下拉无高亮时 Enter 不换人；状态读数换目标后旧应答丢弃 ================= */
{
  const panel = makePanel();
  const ctx = await boot(panel, "#/gm/role");
  const { document } = ctx;
  const view = document.getElementById("view");
  // 目标不在名单里（已下线）：打开下拉没有高亮项，Enter 只收起、保留原目标
  //（状态快照在「角色状态」子页——2026-12-07 起「货币与物品」不再带快照）
  ctx.App.gmTarget = "已下线的人";
  ctx.location.hash = "#/gm/role";
  ctx.dispatchEvent({ type: "hashchange" });
  const input = byPlaceholder(view, "选择目标角色");
  eq(input.value, "已下线的人", "带进来的目标");
  input.fire("focus");
  await settle(30);
  const rows = () => input.parent.find((n) => n._class === "combo-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt");
  eq(rows().length, 2, "名单两项");
  ok(!rows().some((r) => r.classList.contains("on")), "当前目标不在名单里：没有高亮项");
  input.fire("keydown", { key: "Enter" });
  eq(input.value, "已下线的人", "Enter 只收起弹层，目标不变");
  ok(input.parent.find((n) => n._class === "combo-pop").hidden, "弹层收起");
  // ↓ 从无高亮出发落到第一项，再 Enter 才选
  input.fire("focus");
  await settle(30);
  input.fire("keydown", { key: "ArrowDown" });
  ok(rows()[0].classList.contains("on"), "↓ 高亮第一项");
  input.fire("keydown", { key: "Enter" });
  ok(input.value.startsWith("岳绮丝"), "有高亮时 Enter 选中：" + input.value);
  await settle(30);
  eq(panel.posted.filter((l) => l.startsWith("gm state ")).at(-1), "gm state 岳绮丝", "换目标后自动读状态");

  // 状态读数：目标 A 的读数挂着没回，切到 B（回「不存在」）后 A 的迟到应答不覆盖
  const w = makeWorld();
  const ctx2 = installContext(appDir, { shell: true, fetch: w.fetch, location: { hash: "#/gm/role" } });
  await settle(60);
  ctx2.App.gmTarget = "岳绮丝";
  ctx2.location.hash = "#/gm/role";
  ctx2.dispatchEvent({ type: "hashchange" });
  const view2 = ctx2.document.getElementById("view");
  const stateBox = () => view2.find((n) => n._class === "state-grid");
  await settle(30);
  ok(stateBox().textContent.includes("9,999"), "首读显示 A 的状态");
  w.holdNext = true;
  buttonIn(view2, "读状态").fire("click"); // 「角色状态」子页的读状态按钮
  await settle(20);
  eq(w.held.length, 1, "A 的第二次读数被挂起");
  w.stateError = "玩家不存在";
  const input2 = byPlaceholder(view2, "选择目标角色");
  input2.fire("focus");
  await settle(30);
  input2.parent.find((n) => n._class === "combo-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "combo-opt")[1].fire("click");
  await settle(30);
  ok(input2.value.startsWith("风清扬"), "切到 B：" + input2.value);
  ok(stateBox().textContent.includes("玩家不存在"), "B 的读数：" + stateBox().textContent.slice(0, 80));
  w.held[0]();
  await settle(30);
  ok(stateBox().textContent.includes("玩家不存在") && !stateBox().textContent.includes("9,999"), "A 的迟到读数被丢弃");
}

/* ================= 七、补全弹层：名单取失败不自激励重试；候选超 60 只列前 60 ================= */
{
  const w = makeWorld();
  w.playersAvailable = false;
  const ctx = installContext(appDir, { shell: true, fetch: w.fetch, location: { hash: "#/gm/role" } });
  await settle(60);
  const view = ctx.document.getElementById("view");
  const input = consoleInput(view);
  input.value = "gm state ";
  input.fire("input");
  await settle(150);
  eq(w.playersCalls, 1, "名单取失败：一次弹层会话只发起一次（否则加载完成→重算→又加载成了环）");
  input.fire("keydown", { key: "Escape" });
  input.fire("focus"); // 关掉再进来 = 新的一次会话，才再试
  await settle(30);
  eq(w.playersCalls, 2, "重开弹层再试一次");

  const panel = makePanel();
  panel.players = Array.from({ length: 70 }, (_, i) => ({ account: "acc" + i, name: "玩家" + String(i).padStart(2, "0"), state: "Online" }));
  const ctx2 = await boot(panel, "#/gm/role");
  const view2 = ctx2.document.getElementById("view");
  const acPop = view2.find((n) => n._class === "ac-pop");
  const acItems = () => acPop.find((n) => n._class === "ac-list").collect("DIV").filter((n) => n._class.split(" ")[0] === "ac-item");
  const input2 = consoleInput(view2);
  input2.value = "gm state ";
  input2.fire("input");
  await settle(30);
  eq(acItems().length, 60, "只列前 60 项");
  ok(acPop.textContent.includes("候选 70 项只列前 60 项"), "提示还有更多：" + acPop.textContent.slice(-60));
  input2.fire("keydown", { key: "ArrowUp" });
  ok(acItems()[59].classList.contains("on"), "↑ 从第一项绕到最后一个已渲染项");
  input2.fire("keydown", { key: "Tab" });
  eq(input2.value, "gm state 玩家59 ", "Tab 补全的是已渲染的那项");
  // 没有可补的（空输入以外的普通文本）时 Tab 不被拦，焦点照常移走
  input2.value = "";
  input2.fire("input");
  input2.fire("keydown", { key: "Tab" });
}

/* ================= 八、角色查询：先查的慢应答不覆盖后查的 ================= */
{
  const panel = makePanel();
  let release = () => {};
  panel.rolesGate.alpha = new Promise((r) => (release = r));
  const ctx = await boot(panel, "#/roles");
  const view = ctx.document.getElementById("view");
  const input = byPlaceholder(view, "账号名");
  const goBtn = buttonIn(view, "查询");
  input.value = "alpha";
  goBtn.fire("click");
  input.value = "beta";
  goBtn.fire("click");
  await settle(30);
  ok(view.textContent.includes("角色_beta") && !view.textContent.includes("角色_alpha"), "后查的先回：显示 beta");
  ok(view.textContent.includes("「beta」共 1 条"), "统计是 beta 的");
  release();
  await settle(30);
  ok(view.textContent.includes("角色_beta") && !view.textContent.includes("角色_alpha"), "先查的迟到：不覆盖");
}

/* ================= 九、命令发出后切页再回来：迟到应答写进新的控制台 ================= */
{
  const panel = makePanel();
  let release = () => {};
  panel.gmGate = new Promise((r) => (release = r));
  const ctx = await boot(panel, "#/gm/role");
  const { document } = ctx;
  const input0 = consoleInput(document.getElementById("view"));
  input0.value = "gm ratio";
  input0.fire("keydown", { key: "Enter" });
  eq(panel.posted, ["gm ratio"], "命令已发出");
  ctx.location.hash = "#/players";
  ctx.dispatchEvent({ type: "hashchange" });
  ctx.location.hash = "#/gm/role";
  ctx.dispatchEvent({ type: "hashchange" });
  release();
  await settle(30);
  ok(consoleHas(document.getElementById("view"), "gm ratio", ["ok"]), "迟到应答进重建后的控制台");
  panel.gmGate = null;
  const input1 = consoleInput(document.getElementById("view"));
  input1.value = "gm ratio act";
  input1.fire("keydown", { key: "Enter" });
  await settle(30);
  eq(panel.posted.at(-1), "gm ratio act", "完整的词上 Enter 直接发送（不被候选截住）");
}

console.log("shell_test: all assertions passed");
