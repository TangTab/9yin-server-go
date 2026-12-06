package gmpanel

// clonelist_test.go 副本页基名下拉的数据源钉对：前端 S.parseCloneList（web/
// static/assets/js/data.js）按 world echo `gm clone <任意> list` 的应答行方言解析
// （internal/fssoloworld/clonescene.go gmCloneCommand 的 list 分支）。方言两头各写
// 一份，world 改了行形这里即红——不然面板上的表现只是下拉悄悄空掉 / 难度档全显示
// 「关」。只钉行形字面量；解析取值由 jstest 的 data_test.mjs 守。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloneListDialectPinned(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "fssoloworld", "clonescene.go"))
	if err != nil {
		t.Fatalf("clonescene.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, p := range []struct{ lit, what string }{
		{`line := def.Dir`, "配置头：基名打头"},
		{`line += " " + def.Desc`, "配置头：基名后空格接名称"},
		{`line += " [无入口门]"`, "配置头尾注：没有入口门"},
		{`">  档%d 门槛%d 关数%d → %s\r"`, "难度档行：档N 门槛P 关数C → 开放标记"},
		{`mark := "开"`, "开放标记"},
		{`mark = "关:" + why`, "不开放标记带原因"},
		{`">（实例表：gm clone <who> insts）\r"`, "页脚（只在有配置时发，前端以它为界）"},
		{`">clone configs: (none`, "表缺席提示"},
	} {
		if !strings.Contains(src, p.lit) {
			t.Errorf("clonescene.go 的 list 分支找不到「%s」：%s\n行形变了要同步前端 S.parseCloneList（data.js）与 jstest 的方言桩", p.what, p.lit)
		}
	}
}
