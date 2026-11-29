package neigongdata

// bookmeta_test.go neigong.ini 书行收录：同一 QName 的门派行（[mind_<QName>]）
// 与江湖行（[<QName>]）并存时取江湖行——与节的先后、map 遍历序无关；只有
// 门派行的 QName 照收。真表锚点：坐忘功书行 StaticData=1（官服 View43 书行
// 发 1 不是 1001）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestBookMetaPrefersJianghuRow(t *testing.T) {
	const base = "share/faculty/wuxuebaseinfo.ini"
	sect := func(name, static, title string) string {
		return "[" + name + "]\nQName=ng_x\nName=" + title + "\nStaticData=" + static + "\n"
	}
	for _, order := range []struct{ name, ini string }{
		{"门派行在前", sect("mind_ng_x", "1001", "门派行") + sect("ng_x", "1", "江湖行")},
		{"江湖行在前", sect("ng_x", "1", "江湖行") + sect("mind_ng_x", "1001", "门派行")},
	} {
		root := writeTree(t, map[string]string{
			base: "[ng_x]\nnWuXing=6\n",
			"share/skill/neigong/neigong.ini": order.ini +
				"[mind_ng_only]\nQName=ng_only\nName=只有门派行\nStaticData=1042\n",
		})
		// 装多次：map 遍历序每次不同，结果必须稳定。
		for i := 0; i < 8; i++ {
			c, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}
			meta, ok := c.BookMetaOf("ng_x")
			if !ok || meta.Name != "江湖行" || meta.StaticData != 1 {
				t.Fatalf("%s（第 %d 次装载）：BookMetaOf(ng_x) = %+v ok=%t，want 江湖行/1", order.name, i, meta, ok)
			}
			if meta, ok := c.BookMetaOf("ng_only"); !ok || meta.StaticData != 1042 {
				t.Fatalf("%s：只有门派行的 QName 应照收: %+v ok=%t", order.name, meta, ok)
			}
		}
	}
}

func TestRealBookMetaRowsTakeJianghu(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	path := filepath.Join(root, "share", "skill", "neigong", "neigong.ini")
	if _, err := res.Stat(path); err != nil {
		t.Skipf("数据根没有 share/skill/neigong/neigong.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	// 官服锚点：再战江湖学坐忘功的 View43 书行 StaticData=1（抓包 #10）。
	if meta, ok := c.BookMetaOf("ng_jh_001"); !ok || meta.StaticData != 1 {
		t.Errorf("坐忘功书行应为江湖行 StaticData=1: %+v ok=%t", meta, ok)
	}
	// 逐节对账：无前缀节的 QName 一律取无前缀行的值。
	type row struct {
		name        string
		static      int32
		plain, seen bool
	}
	rows := map[string]row{}
	_ = parseINI(path, func(section, key, value string) error {
		r := rows[section]
		r.plain = !strings.HasPrefix(section, "mind_")
		switch key {
		case "QName":
			if q := strings.TrimSpace(value); q != "" {
				r.name, r.seen = q, true
			}
		case "StaticData":
			r.static, _ = parseInt32(value)
		}
		rows[section] = r
		return nil
	})
	checked, both := 0, 0
	for _, r := range rows {
		if !r.seen || r.static <= 0 {
			continue
		}
		meta, ok := c.BookMetaOf(r.name)
		if !ok {
			t.Errorf("%s：QName=%s StaticData=%d 未收录", r.name, r.name, r.static)
			continue
		}
		if r.plain {
			checked++
			if meta.StaticData != r.static {
				t.Errorf("%s：应取江湖行 StaticData=%d，得 %d", r.name, r.static, meta.StaticData)
			}
		}
	}
	for name := range rows {
		if strings.HasPrefix(name, "mind_") {
			if _, dup := rows[strings.TrimPrefix(name, "mind_")]; dup && rows[strings.TrimPrefix(name, "mind_")].seen {
				both++
			}
		}
	}
	if both == 0 || checked == 0 {
		t.Fatalf("真表形状变了（无前缀行 %d、并存的 QName %d）——去重规则的前提要复核", checked, both)
	}
	t.Logf("无前缀书行 %d 条逐条一致；门派/江湖并存的 QName %d 个", checked, both)
}
