package jyzdata

import (
	"os"
	"reflect"
	"testing"
)

// realRoot 真数据根（NINEYIN_JYZ_TEST_ROOT）；没设返回空。
func realRoot() string { return os.Getenv("NINEYIN_JYZ_TEST_ROOT") }

// 文案档清点：每章开启条件 / 完成结果的连续前缀条数；乱序、带后缀的键、别的前缀都不算。
func TestParseCountsContiguousPrefix(t *testing.T) {
	data := "\xEF\xBB\xBF// 九阴志\r\n" +
		"ui_jiuyinzhi_sow_chapter_1_ep_1=a\r\n" +
		"ui_jiuyinzhi_sow_chapter_1_ep_2=b\r\n" +
		"ui_jiuyinzhi_sow_chapter_1_ep_2_title=c\r\n" +
		"ui_jiuyinzhi_sow_chapter_1_ep_4=d\r\n" + // 3 缺席：连续前缀只到 2
		"ui_jiuyinzhi_sow_chapter_1_er_3=x\r\n" + // 1 起没有：结果 0 条
		"ui_jiuyinzhi_sow_chapter_1_event_tips=y\r\n" +
		"text_jiuyinzhi_sow_chapter_1_close=z\r\n" +
		"ui_jiuyinzhi_sow_chapter_3_er_2=x\r\n" +
		"ui_jiuyinzhi_sow_chapter_3_er_1=x\r\n" +
		"jyz_sow_chapter_3_lock_4=x\r\n"
	c := Parse([]byte(data))
	want := []Chapter{
		{Index: 1, ResName: "sow_chapter_1", Events: 2, Results: 0},
		{Index: 3, ResName: "sow_chapter_3", Events: 0, Results: 2},
	}
	if c == nil || !reflect.DeepEqual(c.Chapters, want) {
		t.Fatalf("章节表 = %+v, want %+v", c, want)
	}
	if Parse([]byte("nothing here")) != nil {
		t.Fatal("一条都数不出应返回 nil（调用方回落内建表）")
	}
}

// 内建表八章；数据根下没有文案档时用它；Override 优先；越界取章安全。
func TestBuiltinAndCache(t *testing.T) {
	ResetCache()
	defer ResetCache()
	b := Builtin()
	if b.Len() != 8 || b.Chapters[0] != (Chapter{Index: 1, ResName: "sow_chapter_1", Events: 3, Results: 4}) ||
		b.Chapters[7] != (Chapter{Index: 8, ResName: "sow_chapter_8", Events: 4, Results: 3}) {
		t.Fatalf("内建表 = %+v", b.Chapters)
	}
	if got := LoadRoot(t.TempDir()); !reflect.DeepEqual(got.Chapters, b.Chapters) {
		t.Fatalf("缺档应回落内建表: %+v", got.Chapters)
	}
	root := t.TempDir()
	if got := Cached(root); got.Len() != 8 {
		t.Fatalf("Cached 缺档 = %d 章, want 8", got.Len())
	}
	Override(&Catalog{Chapters: []Chapter{{Index: 1, ResName: "x", Events: 1, Results: 1}}})
	got := Cached("whatever")
	if got.Len() != 1 {
		t.Fatalf("Override 应优先: %d 章", got.Len())
	}
	if _, ok := got.Chapter(0); ok {
		t.Fatal("第 0 章不该取到")
	}
	if _, ok := got.Chapter(2); ok {
		t.Fatal("越界的章不该取到")
	}
	var nilCatalog *Catalog
	if nilCatalog.Len() != 0 {
		t.Fatal("nil 目录章数应为 0")
	}
	if ch, ok := nilCatalog.Chapter(1); ok || ch != (Chapter{}) {
		t.Fatal("nil 目录取章应回零值")
	}
}

// 真档（NINEYIN_JYZ_TEST_ROOT＝带 text/chineses/jiuyinzhi.idres 的数据根）：八章、
// 条数与内建表一致。
func TestRealRoot(t *testing.T) {
	root := realRoot()
	if root == "" {
		t.Skip("set NINEYIN_JYZ_TEST_ROOT to run against the real data root")
	}
	c := LoadRoot(root)
	if !reflect.DeepEqual(c.Chapters, Builtin().Chapters) {
		t.Fatalf("真档章节表 = %+v\nwant 内建表 %+v", c.Chapters, Builtin().Chapters)
	}
}
