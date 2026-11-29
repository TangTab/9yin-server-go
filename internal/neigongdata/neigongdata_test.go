package neigongdata

// neigongdata_test.go 目录装载单测：夹具 share 树（五行/曲线/varprop
// 档/静态区间/buff StaticData）解析与查询面。

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCatalogQueries(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_wd_001]\nnWuXing=5\n[ng_jh_201]\nnWuXing=7\n",
		"share/faculty/wuxuelevelinfo.ini": "[ng_wd_001]\nr=1,200,100\nr=2,600,100\n",
		"share/skill/neigong/neigong_static.ini":   "[5459]\nMinVarPropNo=10\nMaxVarPropNo=12\n",
		"share/skill/neigong/neigong_varprop.ini":  "[10]\nLevel=1\nNeiGongLevel=3\n[11]\nLevel=2\nNeiGongLevel=6\nBufferID=buf_x\nBufferLevel=2\nStrAdd=4\n@PropModifyPackRec=20,21\n",
		"share/skill/buff_new.ini":                 "[buf_x]\nStaticData=1742\n",
		"share/modifypack/proppack.ini": "[20]\nr=,MaxHPAdd,1630,0\nr=,MinMagicDefAdd,45,0\nComment=x\n[21]\nr=,MaxMPAdd,10,0\nr=,StrAdd,3,0\n[30]\nr=someSkill,SomeName,5,0\nr=,MaxHPAdd,999,1\n",
	})
	catalog, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := catalog.WuXingOf("ng_wd_001"); got != 5 {
		t.Fatalf("WuXingOf(ng_wd_001)=%d, want 5", got)
	}
	if got := catalog.WuXingOf("ng_jh_201"); got != 7 {
		t.Fatalf("WuXingOf(ng_jh_201)=%d, want 7", got)
	}
	if got := catalog.WuXingOf("absent"); got != 0 {
		t.Fatalf("未收录应 0, got %d", got)
	}
	if total, ok := catalog.LevelTotal("ng_wd_001", 2); !ok || total != 600 {
		t.Fatalf("LevelTotal(l2)=%d,%v, want 600,true", total, ok)
	}
	if _, ok := catalog.LevelTotal("ng_wd_001", 9); ok {
		t.Fatal("曲线缺级应 ok=false")
	}
	row, ok := catalog.VarPropRow(5459, 2)
	if !ok || row.BufferID != "buf_x" || row.NeiGongLevel != 6 {
		t.Fatalf("VarPropRow(5459,2)=%+v,%v", row, ok)
	}
	// proppack 合并：直列 StrAdd=4 + pack 21 的 StrAdd=3；资源 Add 全由
	// pack 合成；技能形态行（30 节首位非数值）与 Mode≠0 行不入合并。
	if row.StrAdd != 7 || row.MaxHPAdd != 1630 || row.MaxMPAdd != 10 || row.MinMagicDefAdd != 45 {
		t.Fatalf("proppack 合并异常: %+v", row)
	}
	if row.MaxParryAdd != 0 {
		t.Fatalf("无 MaxParryAdd 包行应 0: %+v", row)
	}
	if _, ok := catalog.VarPropRow(5459, 3); ok {
		t.Fatal("档区间无该级应 ok=false")
	}
	if static, ok := catalog.BuffStaticData("buf_x"); !ok || static != 1742 {
		t.Fatalf("BuffStaticData(buf_x)=%d,%v", static, ok)
	}
}

func TestLoadRequiresWuXing(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[x]\nOtherKey=1\n",
	})
	if _, err := Load(root); err == nil {
		t.Fatal("无 nWuXing 行应整体报错")
	}
}

// TestNeiGongPoint 内功点数查表面（docs/combat/内功点数计算.md 定式：
// 单门点数 = varprop[MinVarPropNo+Level-1].NeiGongLevel，按行号索引而非
// Level 列匹配）＋书行元数据（neigong.ini QName→Name/StaticData）与
// 阵营（neigong_static BelongType）。
func TestNeiGongPoint(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_em_001]\nnWuXing=6\n",
		"share/skill/neigong/neigong.ini": "[mind_ng_em_001]\nQName=ng_em_001\nName=气桩功\nStaticData=1008\n" +
			"[mind_ng_jh_001]\nQName=ng_jh_001\nName=无妄神功\nStaticData=2001\n" +
			"[mind_ng_bad]\nQName=ng_bad\nName=缺静态位\n",
		"share/skill/neigong/neigong_static.ini": "[1008]\nMinVarPropNo=101\nMaxVarPropNo=103\nBelongType=ng_mp_yr\n" +
			"[2001]\nMinVarPropNo=300\nMaxVarPropNo=305\nBelongType=ng_jh\n",
		// 101-103 带 Level 列；300 故意不带——点数按行号取，不依赖 Level
		// 列（VarPropRow 会查不到，NeiGongPoint 仍命中）。
		"share/skill/neigong/neigong_varprop.ini": "[101]\nLevel=1\nNeiGongLevel=7\n" +
			"[102]\nLevel=2\nNeiGongLevel=14\n[103]\nLevel=3\nNeiGongLevel=21\n" +
			"[300]\nNeiGongLevel=33\n",
	})
	catalog, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if point, ok := catalog.NeiGongPoint(1008, 1); !ok || point != 7 {
		t.Fatalf("NeiGongPoint(1008,1)=%d,%v, want 7,true", point, ok)
	}
	if point, ok := catalog.NeiGongPoint(1008, 3); !ok || point != 21 {
		t.Fatalf("NeiGongPoint(1008,3)=%d,%v, want 21,true", point, ok)
	}
	if point, ok := catalog.NeiGongPoint(2001, 1); !ok || point != 33 {
		t.Fatalf("varprop 行缺 Level 列仍应按行号取点: %d,%v, want 33,true", point, ok)
	}
	if _, ok := catalog.NeiGongPoint(1008, 4); ok {
		t.Fatal("越区间（行号 > MaxVarPropNo）应 false")
	}
	if _, ok := catalog.NeiGongPoint(1008, 0); ok {
		t.Fatal("level<1 应 false")
	}
	if _, ok := catalog.NeiGongPoint(9999, 1); ok {
		t.Fatal("未收录 StaticData 应 false")
	}
	if _, ok := catalog.VarPropRow(2001, 1); ok {
		t.Fatal("对照组：VarPropRow 按 Level 列匹配，缺列行应 false")
	}
	if got := catalog.MaxLevelOf(1008); got != 3 {
		t.Fatalf("MaxLevelOf(1008)=%d, want 3", got)
	}
	if got := catalog.MaxLevelOf(9999); got != 0 {
		t.Fatalf("未收录 MaxLevelOf 应 0, got %d", got)
	}
	if got := catalog.BelongTypeOf(1008); got != "ng_mp_yr" {
		t.Fatalf("BelongTypeOf(1008)=%q, want ng_mp_yr", got)
	}
	if got := catalog.BelongTypeOf(9999); got != "" {
		t.Fatalf("未收录 BelongTypeOf 应空, got %q", got)
	}
	meta, ok := catalog.BookMetaOf("ng_em_001")
	if !ok || meta.Name != "气桩功" || meta.StaticData != 1008 {
		t.Fatalf("BookMetaOf(ng_em_001)=%+v,%v", meta, ok)
	}
	if _, ok := catalog.BookMetaOf("ng_bad"); ok {
		t.Fatal("缺 StaticData 的书行不应收录")
	}
	if _, ok := catalog.BookMetaOf("absent"); ok {
		t.Fatal("未收录书应 false")
	}
}

func TestNeiGongPointNilCatalog(t *testing.T) {
	var catalog *Catalog
	if _, ok := catalog.NeiGongPoint(1008, 1); ok {
		t.Fatal("nil 目录 NeiGongPoint 应 false")
	}
	if got := catalog.MaxLevelOf(1008); got != 0 {
		t.Fatalf("nil 目录 MaxLevelOf 应 0, got %d", got)
	}
	if got := catalog.BelongTypeOf(1008); got != "" {
		t.Fatalf("nil 目录 BelongTypeOf 应空, got %q", got)
	}
	if _, ok := catalog.BookMetaOf("ng_em_001"); ok {
		t.Fatal("nil 目录 BookMetaOf 应 false")
	}
}

func TestNilCatalogDegraded(t *testing.T) {
	var catalog *Catalog
	if got := catalog.WuXingOf("ng_wd_001"); got != 0 {
		t.Fatalf("nil 目录 WuXingOf=%d, want 0", got)
	}
	if _, ok := catalog.VarPropRow(1, 1); ok {
		t.Fatal("nil 目录 VarPropRow 应 false")
	}
}
