package script

// corpus_test.go 全语料编译：脚本根下全部 .lua 逐份装载（只编译）。语料是黑金
// 服务端脚本（testdata/lua 层，Res/lua 同构，361 份）：方言差异（5.0 的
// table.getn、GBK 编码、反斜杠 require）在这里一次照出来。脚本根缺席（干净
// 导出没带层）即跳过；NINEYIN_LUA_CORPUS 可指到别的脚本根（如 go2 的 Res/lua）。

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// corpusRoot 语料脚本根：环境变量优先，否则 testdata/lua（经 res 合并视图）。
func corpusRoot(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("NINEYIN_LUA_CORPUS"); dir != "" {
		return dir
	}
	for _, rel := range []string{filepath.Join("..", "..", "testdata", "lua"), filepath.Join("testdata", "lua")} {
		abs, err := filepath.Abs(rel)
		if err != nil {
			continue
		}
		if entries, err := res.ReadDir(abs); err == nil && len(entries) > 0 {
			return abs
		}
	}
	t.Skip("脚本语料根缺席（testdata/lua 层不在；或设 NINEYIN_LUA_CORPUS）")
	return ""
}

// corpusKnown 语料里明知装不上的脚本：键 → 原因。不在宿主装载面内（GM 命令走
// Go 的 gmcmd.go，不经这份脚本）。
var corpusKnown = map[string]string{
	"gm": "gm.lua:1240 `function goto(gm, ...)`——goto 在本 VM 是保留字（gopher-lua 按 5.2 保留、不实现语句）；GM 命令不走这份脚本",
}

// TestCorpusCompiles 全部脚本可编译。
func TestCorpusCompiles(t *testing.T) {
	root := corpusRoot(t)
	var names []string
	err := res.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".lua") {
			names = append(names, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("枚举 %s: %v", root, err)
	}
	if len(names) < 300 {
		t.Fatalf("语料只有 %d 份（要 ≥ 300：黑金 Res/lua 361 份）", len(names))
	}
	sort.Strings(names)
	vm := New(nil, Options{LuaDir: root, CallTimeout: time.Hour})
	defer vm.Close()
	var failed []string
	for _, path := range names {
		rel, _ := filepath.Rel(root, path)
		key := strings.TrimSuffix(strings.ToLower(filepath.ToSlash(rel)), ".lua")
		if reason, skip := corpusKnown[key]; skip {
			t.Logf("跳过 %s：%s", key, reason)
			continue
		}
		raw, err := vm.readScript(key)
		if err != nil {
			failed = append(failed, key+": 读 "+err.Error())
			continue
		}
		fn, err := vm.l.Load(strings.NewReader(string(raw)), key)
		if err != nil {
			failed = append(failed, key+": 编译 "+err.Error())
			continue
		}
		// 顶层执行也跑一遍（顶层的 require / 常量定义）；不设全局环境隔离——
		// 看的是「这份脚本自己能不能站起来」。
		vm.l.SetFEnv(fn, vm.l.GetGlobal("_G").(*lua.LTable))
		vm.l.Push(fn)
		if err := vm.l.PCall(0, 0, nil); err != nil {
			failed = append(failed, key+": 顶层执行 "+err.Error())
		}
		vm.l.SetTop(0)
	}
	if len(failed) > 0 {
		t.Fatalf("%d/%d 份装载失败：\n  %s", len(failed), len(names), strings.Join(failed, "\n  "))
	}
	t.Logf("语料 %d 份全部可装载（%s；跳过 %d 份已知）", len(names), root, len(corpusKnown))
}

// TestCorpusDefinesLoad 常量模块可执行到全局环境（钩子脚本 require 它们）。
func TestCorpusDefinesLoad(t *testing.T) {
	root := corpusRoot(t)
	vm := New(nil, Options{LuaDir: root, CallTimeout: time.Hour})
	defer vm.Close()
	for _, key := range []string{"define", "command_define", "logdefine", "share/skill_define", "share/logicstate_define",
		"share/view_define", "share/itemtype_define", "share/server_custom_define", "share/client_custom_define",
		"share/item_static_data_define", "share/skill_static_data_define", "share/static_data_type"} {
		if err := vm.RunFile(key); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
	if err := vm.l.DoString(`assert(TYPE_PLAYER == 2 and VTYPE_INT == 2 and COMMAND_SKILL_BEGIN == 600 and VIEWPORT_TOOL ~= nil)`); err != nil {
		t.Fatalf("常量: %v", err)
	}
	vm.l.SetTop(0)
}
