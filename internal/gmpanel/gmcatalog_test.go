package gmpanel

// gmcatalog_test.go 前端 GM 命令表（web/static/assets/js/gmcomplete.js，补全与
// 表单页的词表来源）与 world echo gm 族（internal/fssoloworld/gmcmd.go）的
// case 列表双向钉对：world 加了命令前端没补，或前端列了 world 不认的命令，
// 这里即红。只看名字（用法 / 参数另行由 jstest 的方言回归守）。

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	// gmcmdCase gmCommand 主 switch 里的 `case "xxx":`（单命令名；带条件的
	// rage / actratio 等写成独立 case，也在其中）。
	gmcmdCase = regexp.MustCompile(`(?m)^\tcase "([a-z]+)":\s*$`)
	// catalogName gmcomplete.js `const COMMANDS = [ … ];` 段内的 `{ name: "xxx", …`。
	catalogBlock = regexp.MustCompile(`(?s)const COMMANDS = \[(.*?)\n\s*\];`)
	catalogName  = regexp.MustCompile(`\{ name: "([a-z]+)"`)
)

// gmWorldCommandNames world echo gm 族的命令名：gmcmd.go 主 switch 的 case 标签
// ＋ 分流在目标解析之前的（"gm xxx" 无目标命令：items / ratio）。
func gmWorldCommandNames(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "fssoloworld", "gmcmd.go"))
	if err != nil {
		t.Fatalf("gmcmd.go: %v", err)
	}
	src := string(raw)
	names := map[string]bool{}
	for _, m := range gmcmdCase.FindAllStringSubmatch(src, -1) {
		names[m[1]] = true
	}
	if len(names) < 20 {
		t.Fatalf("gmcmd.go 只取到 %d 个 case（写法变了？同步正则）", len(names))
	}
	// 无目标命令：`fields[0] == "xxx"` / `sub == "xxx"` 的分流
	for _, m := range regexp.MustCompile(`fields\[0\] == "([a-z]+)"|sub == "([a-z]+)"`).FindAllStringSubmatch(src, -1) {
		for _, n := range m[1:] {
			if n != "" {
				names[n] = true
			}
		}
	}
	return names
}

func catalogCommandNames(t *testing.T) []string {
	t.Helper()
	raw, err := assets.ReadFile("web/static/assets/js/gmcomplete.js")
	if err != nil {
		t.Fatal(err)
	}
	block := catalogBlock.FindSubmatch(raw)
	if block == nil {
		t.Fatal("gmcomplete.js 里找不到 const COMMANDS = […];")
	}
	var out []string
	for _, m := range catalogName.FindAllSubmatch(block[1], -1) {
		out = append(out, string(m[1]))
	}
	if len(out) < 20 {
		t.Fatalf("命令表只取到 %d 条（写法变了？同步正则）", len(out))
	}
	return out
}

func TestGmCatalogMatchesWorldCommands(t *testing.T) {
	world := gmWorldCommandNames(t)
	front := map[string]bool{}
	for _, n := range catalogCommandNames(t) {
		if front[n] {
			t.Errorf("前端命令表里 %q 重复", n)
		}
		front[n] = true
	}
	var missing, extra []string
	for n := range world {
		if !front[n] {
			missing = append(missing, n)
		}
	}
	for n := range front {
		if !world[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("world 有、前端命令表没有（补全不出这些命令）: %s", strings.Join(missing, " "))
	}
	if len(extra) > 0 {
		t.Errorf("前端命令表有、world 的 gm 族没有: %s", strings.Join(extra, " "))
	}
}
