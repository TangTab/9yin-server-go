package fssoloworld

// rule_table_test.go 规则表 ↔ 代码对账：仓内 testdata/ini/rule 要跟 internal/rule 的注册表一致——
// 代码登记的键表里都有（否则悄悄走缺省）、表里没有解不动的值、生成的文件里没有代码不要的键。
// 改了代码里的登记之后跑 `go run ./tools/rulegen -write`（补键）/ `-desc`（刷说明）。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

func TestRuleTableMatchesCode(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "ini", "rule")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("仓内没有规则表目录：%v", err)
	}
	rep := rule.CheckDir(dir)
	var problems []string
	for _, e := range rep.Missing {
		problems = append(problems, "缺 "+e.Key()+" = "+rule.FormatValue(e.Kind, e.Default)+"（跑 go run ./tools/rulegen -write 补）")
	}
	for _, e := range rep.Bad {
		problems = append(problems, "坏 "+e.Key()+" = "+strconv.Quote(e.Bad)+"（走缺省 "+rule.FormatValue(e.Kind, e.Default)+"）")
	}
	problems = append(problems, rep.Stale...)
	if len(problems) > 0 {
		t.Fatalf("规则表与代码不一致（%d 处）：\n%s", len(problems), strings.Join(problems, "\n"))
	}
	if len(rep.Broken) > 0 {
		t.Logf("解不动的文件（官服原档、代码不读）：%v", rep.Broken)
	}
}

// TestTestsRunOnCodeDefaults 测试进程不读规则表（internal/rule 对 go test 编出的二进制关了候选序）：
// 表里的取值是给人调的，用例固定走代码缺省，调表不会让测试变红。显式设了 NINEYIN_DATA_ROOT 的
// 跑法（拿别的数据根对拍）除外。
func TestTestsRunOnCodeDefaults(t *testing.T) {
	if os.Getenv("NINEYIN_DATA_ROOT") != "" {
		t.Skipf("显式指定了数据根 %s，这个进程读的是那份表", os.Getenv("NINEYIN_DATA_ROOT"))
	}
	if rep := rule.Audit(); rep.Resolved != 0 {
		t.Fatalf("测试进程读到了规则表（%s，%d 个键取自表），用例会跟着表里的取值变红", rep.Root, rep.Resolved)
	}
}
