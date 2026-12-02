// Package gmpanel 自建 Web 运维面板（独立进程 cmd/panel，默认
// 127.0.0.1:19064）：服务启停、日志查看、在线玩家、GM 命令入口。
//
// 形态：supervisor 托管 + 观察双模式。
//   - 托管模式：面板按 server-cmd/start-cluster.bat 同序拉起集群子进程，
//     stdout/stderr 重定向 logs/<name>-<YYYYMMDD>.log（按天滚动）——
//     Go 集群原本日志只落在各自 start 窗口，窗口关即丢，面板顺带补上落盘；
//   - 观察模式：进程由 bat/手工启动时，面板经 echo/业务口 TCP 探活识别，
//     只读展示，停止单服降级 taskkill /PID（PID 由系统 TCP 监听表按探活口
//     对回，查不到再回落 netstat -ano 解析；taskkill 失败回落 /IM）。面板
//     自身退出不死集群（Windows 子进程无 job object），重启面板自动转观察
//     模式。
//
// 数据/控制通道复用既有设施，不侵入 fs* 各服：
//   - 各服 echo 维护口（world 15001 status/players/plist/kick、
//     monitor 15012 state/tables、quit 优雅停族）；
//   - MySQL 直连（fssolostore.OpenMySQLStore：nx_roles/dc_accounts/
//     nx_monitor 查询，SetAccountStatus 封号）；
//   - 主机 / 进程资源（internal/hostmetrics：整机 CPU、物理内存、磁盘卷，
//     各服进程的 CPU / 工作集 / 线程 / 启动时间 / 监听口，后台采样）。
//
// 前端 web/ 编译期内嵌（go:embed）：纯 HTML + CSS + JS，无框架、无构建
//（web/index.html 外壳 + web/static/assets/{app.css, js/}）。传统 <script>
// 非 ES 模块；页面往 window.Pages 注册、app.js 据此建导航（单一来源，
// nav_test.go 守）；data.js 是 /api 接线层与状态仓库，页面只读它。逻辑回归
// 在 jstest/*.mjs（jstest_test.go 在 Node 可用时调起）。
package gmpanel
