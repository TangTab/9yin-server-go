package fskit

// sections_test.go ParseSections：按节成组、重复节各自成组、重复键保留、
// 注释与空行不入流、节前裸键落空名组。

import "testing"

func TestParseSections(t *testing.T) {
	data := []byte("; 注释\r\n// 注释2\n" +
		"loose=1\n" +
		"[a]\r\n" +
		"r=,StrAdd,1,0  \r\n" +
		"r=,StrAdd,2,0\r\n" +
		"\n" +
		"[b]\n" +
		"Comment=中文  \n" +
		"[a]\n" +
		"r=,StrAdd,3,0\n")
	groups := ParseSections(data)
	if len(groups) != 4 {
		t.Fatalf("应 4 组（裸键 + a + b + 重名 a），got %d: %+v", len(groups), groups)
	}
	if groups[0].Name != "" || len(groups[0].Keys) != 1 || groups[0].Keys[0] != "loose" || groups[0].Values[0] != "1" {
		t.Fatalf("节前裸键组异常: %+v", groups[0])
	}
	a := groups[1]
	if a.Name != "a" || len(a.Keys) != 2 || a.Values[0] != ",StrAdd,1,0" || a.Values[1] != ",StrAdd,2,0" {
		t.Fatalf("节 a 异常（重复键应全保留、值应 rtrim）: %+v", a)
	}
	if b := groups[2]; b.Name != "b" || b.Values[0] != "中文" {
		t.Fatalf("节 b 异常: %+v", b)
	}
	if dup := groups[3]; dup.Name != "a" || len(dup.Keys) != 1 || dup.Values[0] != ",StrAdd,3,0" {
		t.Fatalf("重名节应各自成组: %+v", dup)
	}
	if got := ParseSections(nil); len(got) != 0 {
		t.Fatalf("空输入应无组: %+v", got)
	}
}
