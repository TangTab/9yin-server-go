package dbconn

import "strings"

// RedactDSN 把 MySQL DSN 的口令段换成 ******，账号 / 地址 / 库名 / 参数保留：
// 日志里能认库，口令不进日志（面板把各服 stdout 收进日志，再经 /api/logs 可读，
// 启动行打全 DSN 等于把库口令贴到面板上）。
//
// 账号段按 go-sql-driver ParseDSN 的口径切：最后一个 '/' 之前的最后一个 '@'
// ——口令里可以带 '@'，按第一个 '@' 切会把口令尾巴漏出去。没有口令段或口令
// 为空的原样返回；不是 DSN 形态的串整值打码。
func RedactDSN(dsn string) string {
	if dsn == "" {
		return ""
	}
	slash := strings.LastIndex(dsn, "/")
	if slash < 0 {
		slash = len(dsn)
	}
	head := dsn[:slash]
	at := strings.LastIndex(head, "@")
	if at <= 0 {
		return "******"
	}
	c := strings.Index(head[:at], ":")
	if c < 0 || c+1 == at {
		return dsn
	}
	return dsn[:c+1] + "******" + dsn[at:]
}
