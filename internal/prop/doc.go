// Package prop 记录表运行时：行存储 + 行操作日志（官方 0x0A 记录表方言）。
//
// 原版语义（黑金引擎 Record 体系，struct XML 与明文 lua 还原）：
//   - Record 是对象上的二维表，行级增删改
//   - 行操作要同步给客户端（加行 / 写格 / 删行协议），不能整表重发
//
// 一张 Record 是官方 0x0A 记录表在服务端的行镜像：列型取自
// clientdata.RecordSchema（按表名取下标与列型），行是按列型编码的 Cell
// 序列；每次行变更写一条 RowOp，entergen.RecordOpFrames 把 RowOp 翻成协议
// 行帧。行下标就是客户端看到的行号：删行后后续行前移、插行后后续行后移，
// 与客户端「收到 0x12 即重编号」的语义一致。
//
// 写入即校验：列数须等于 schema 列数，格的载体须是列型读的那个字段——
// 错位的格（int32 列放了 Double）编码时会静默写零，这里在写入时就拒绝。
//
// Record 不做并发保护：随所属对象在事件循环里用。行操作日志要有人取
// （DrainOps → 成帧），没人取就只增不减——短生命周期的表用完即弃，长生命
// 周期的表每次变更后取走。
//
// 属性包（buff 加成等 Add 系字段的聚合）不在本包：见 modifypack / attrdef /
// attrspace / fivedim。
package prop
