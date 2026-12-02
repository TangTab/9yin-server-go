package dbconn

import "testing"

func TestRedactDSN(t *testing.T) {
	cases := map[string]string{
		"root:s3cret@tcp(127.0.0.1:3306)/nx?charset=utf8mb4": "root:******@tcp(127.0.0.1:3306)/nx?charset=utf8mb4",
		// 口令里带 @ / /：按 go-sql-driver 的切法（最后一个 '/' 之前的最后一个 '@'）
		"root:p@ssw0rd@tcp(127.0.0.1:3306)/nx":                  "root:******@tcp(127.0.0.1:3306)/nx",
		"user:p@ss@w0rd@tcp(db:3306)/schema":                    "user:******@tcp(db:3306)/schema",
		"root:p/ss@w0rd@tcp(db)/schema":                         "root:******@tcp(db)/schema",
		"root:@tcp(127.0.0.1:3306)/nx":                          "root:@tcp(127.0.0.1:3306)/nx", // 空口令原样
		"user@tcp(127.0.0.1:3306)/nx":                           "user@tcp(127.0.0.1:3306)/nx",  // 没有口令段
		"tcp(127.0.0.1:3306)/nx?user=root&password=s3cret":      "******",                       // 无账号段（参数里带口令的形态整值打码）
		"plainsecret":                                           "******",
		"":                                                      "",
	}
	for in, want := range cases {
		if got := RedactDSN(in); got != want {
			t.Errorf("RedactDSN(%q) = %q，应为 %q", in, got, want)
		}
	}
}
