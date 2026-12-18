package main

// main_test.go rulegen 原地改规则文件的三个函数：补行（UTF-8 / 黑金 GBK / 没有 </Object>）、刷说明。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestAppendRowsKeepsFileAndAddsBeforeObjectEnd(t *testing.T) {
	rows := []string{"\t<Property ID=\"B\" Value=\"2\"/>"}
	got, err := appendRows([]byte("<Object>\n\t<Property ID=\"A\" Value=\"1\"/>\n</Object>\n"), rows)
	if want := "<Object>\n\t<Property ID=\"A\" Value=\"1\"/>\n\t<Property ID=\"B\" Value=\"2\"/>\n</Object>\n"; err != nil || got != want {
		t.Errorf("UTF-8 LF 补行不对（err=%v）：%q", err, got)
	}
	// 黑金原档：GBK + CRLF，行尾保留，整份转成 UTF-8，行补在 </Object> 前。
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(
		"<?xml version=\"1.0\" encoding=\"GB2312\"?>\r\n<Object>\r\n\t<Property ID=\"甲\" Value=\"1\"/>\r\n</Object>"))
	if err != nil {
		t.Fatal(err)
	}
	got, err = appendRows(gbk, rows)
	if want := "<?xml version=\"1.0\" encoding=\"utf-8\"?>\r\n<Object>\r\n\t<Property ID=\"甲\" Value=\"1\"/>\r\n\t<Property ID=\"B\" Value=\"2\"/>\r\n</Object>"; err != nil || got != want {
		t.Errorf("GBK CRLF 补行不对（err=%v）：%q", err, got)
	}
	if _, err := appendRows([]byte("<Object>"), rows); err == nil {
		t.Error("没有 </Object> 的文件要报错，不能悄悄盖掉")
	}
}

func TestRefreshDescsRewritesOnlyGeneratedRows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Npc.xml")
	// 三行：生成行（带 desc、单键）要刷；一行多键的手写行不动；没有 desc 的行不动。
	before := "<Object>\n\t<Property ID=\"Keep\" MS=\"5000\" desc=\"旧说明\"/>\n" +
		"\t<Property ID=\"Hand\" Value=\"1\" MS=\"2\" desc=\"手写\"/>\n\t<Property ID=\"Bare\" Value=\"3\"/>\n</Object>\n"
	if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []rule.Entry{
		{File: "Npc", ID: "Keep", Attr: "MS", Desc: "尸体停留 $keep 秒"}, // 说明里的 $名字 不能被当成分组引用吞掉
		{File: "Npc", ID: "Hand", Attr: "Value", Desc: "不该出现"},
		{File: "Npc", ID: "Hand", Attr: "MS", Desc: "不该出现"},
	}
	if n := refreshDescs(dir, entries); n != 1 {
		t.Fatalf("只该刷 1 行，刷了 %d", n)
	}
	after, _ := os.ReadFile(path)
	for _, want := range []string{`desc="尸体停留 $keep 秒"`, `desc="手写"`, "Bare"} {
		if !strings.Contains(string(after), want) {
			t.Errorf("刷完少了 %s：%s", want, after)
		}
	}
}
