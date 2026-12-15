package fssoloworld

// gmitemsearch_test.go 物品检索单测：纯函数匹配/分页/限行、gm items
// echo 行协议（夹具 share/item 目录）。

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gmItemSearchRows() []gmItemRow {
	return []gmItemRow{
		{ConfigID: "additem_0011", Name: "初级止血药", ViewID: 1, MaxAmount: 99},
		{ConfigID: "material_ore_01", Name: "铁矿石", ViewID: 3, MaxAmount: 999},
		{ConfigID: "wuqi_dao_01", Name: "精钢刀", ViewID: 2, EquipType: "Blade"},
		{ConfigID: "task_letter_01", Name: "家书", ViewID: 4},
	}
}

// TestGMItemSearchPure 纯函数检索：名称/ID 子串（不分大小写）、页过滤、
// limit 钳位、空 query 全量。
func TestGMItemSearchPure(t *testing.T) {
	rows := gmItemSearchRows()
	if got := gmItemSearch(rows, "止血", 0, 50); len(got) != 1 || got[0].ConfigID != "additem_0011" {
		t.Fatalf("名称子串: %+v", got)
	}
	if got := gmItemSearch(rows, "wuqi", 0, 50); len(got) != 1 || got[0].ViewID != 2 {
		t.Fatalf("ID 子串: %+v", got)
	}
	if got := gmItemSearch(rows, "", 3, 50); len(got) != 1 || got[0].ConfigID != "material_ore_01" {
		t.Fatalf("页过滤: %+v", got)
	}
	if got := gmItemSearch(rows, "", 0, 2); len(got) != 2 {
		t.Fatalf("limit 截断: %d", len(got))
	}
	if got := gmItemSearch(rows, "", 0, 0); len(got) != 4 {
		t.Fatalf("limit<1 回退 50: %d", len(got))
	}
	if got := gmItemSearch(rows, "不存在", 0, 50); len(got) != 0 {
		t.Fatalf("无命中: %+v", got)
	}
}

// TestGMItemsCommand 行协议：gm items <query>——结果行
// `>configID|name|view|equipType|maxAmount` + 回执行 + >end。
func TestGMItemsCommand(t *testing.T) {
	s, _ := newCustomTestServer(t)
	root := t.TempDir()
	itemDir := filepath.Join(root, "share", "item")
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ini := "[additem_0011]\nName=初级止血药\nItemType=8\nMaxAmount=99\n" +
		"[wuqi_dao_01]\nscript=Equipment\nEquipType=Blade\nName=精钢刀\n"
	if err := os.WriteFile(filepath.Join(itemDir, "item_static.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetGMItemSearch()
	t.Cleanup(resetGMItemSearch)

	got := echoGMItems(t, s, "刀")
	if !strings.Contains(got, ">wuqi_dao_01|精钢刀|2|Blade|0\r") {
		t.Fatalf("装备行协议异常: %q", got)
	}
	if !strings.Contains(got, "gm items: 1 行") || !strings.HasSuffix(got, ">end\r") {
		t.Fatalf("回执/收尾异常: %q", got)
	}
	// 页过滤 + 空命中。
	if got := echoGMItems(t, s, "刀 1"); strings.Contains(got, "wuqi_dao_01|") {
		t.Fatalf("页 1 过滤应无装备行: %q", got)
	}
	if got := echoGMItems(t, s, "铁矿石"); !strings.Contains(got, "gm items: 0 行") {
		t.Fatalf("空命中回执: %q", got)
	}
	// `-` = 全量（echo 行 token 不能为空——面板初始装载用）。
	if got := echoGMItems(t, s, "-"); !strings.Contains(got, ">additem_0011|") || !strings.Contains(got, ">wuqi_dao_01|") || !strings.Contains(got, "gm items: 2 行") {
		t.Fatalf("全量回执: %q", got)
	}
}

// TestGMItemsTemplateNameFilter 模板源表定界＋显示名字表：检索目录只收四
// 模板档（静态包 / 兑换表的节不是物品——数值 / 杂节不进检索），内联名不是
// 中文（码名 / 空名）的行查 text/chineses/stringname.idres 补显示名。
func TestGMItemsTemplateNameFilter(t *testing.T) {
	s, _ := newCustomTestServer(t)
	root := t.TempDir()
	itemDir := filepath.Join(root, "share", "item")
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// tool_item.ini（模板源表）：内联中文名 / 码名 / 无名各一行。
	ini := "[wanju_01]\nName=布偶\nMaxAmount=99\n" +
		"[gift_card_x]\nName=gift_card_x\nMaxAmount=10\n" +
		"[additem_0011]\nMaxAmount=99\n"
	if err := os.WriteFile(filepath.Join(itemDir, "tool_item.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	// exchangeitem.ini（非模板档）：节不是物品，全量检索不应出现。
	if err := os.WriteFile(filepath.Join(itemDir, "exchangeitem.ini"), []byte("[0]\nFoo=1\r\n[exchange_a]\nBar=2\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	textDir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(textDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(textDir, "stringname.idres"), []byte("gift_card_x=贺岁礼卡\r\nAdditem_0011=雪莲果\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetGMItemSearch()
	t.Cleanup(resetGMItemSearch)

	got := echoGMItems(t, s, "-")
	for _, want := range []string{
		">additem_0011|雪莲果|1||99\r", // 无名 → 字表（小写键混写回落）
		">gift_card_x|贺岁礼卡|1||10\r", // 码名 → 字表
		">wanju_01|布偶|1||99\r",      // 内联中文名原样
		"gm items: 3 行",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("缺 %q: %q", want, got)
		}
	}
	if strings.Contains(got, "exchange_a|") || strings.Contains(got, ">0|") {
		t.Fatalf("非模板档混入检索: %q", got)
	}
	// 补来的显示名也进匹配面：按中文名能搜到码名 / 无名行。
	if got := echoGMItems(t, s, "雪莲果"); !strings.Contains(got, ">additem_0011|雪莲果|") {
		t.Fatalf("字表名检索: %q", got)
	}
}

// TestGMItemsAliasSearch 客户端文案名当检索别名：显示名（内联名）与文案名
// 不一致的行（玲珑装备箱=机关箱这类），按客户端叫法也能搜到，行显示双名
// 「机关箱（玲珑装备箱）」（desc2 商城短名的规格尾缀剥掉）；同源只差尾缀的
// 不叠双名；desc2 的整段描述不进别名（免命中过宽）。
func TestGMItemsAliasSearch(t *testing.T) {
	s, _ := newCustomTestServer(t)
	root := t.TempDir()
	itemDir := filepath.Join(root, "share", "item")
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ini := "[EQUIPBAG_006]\nName=机关箱\nViewID=2\nMaxAmount=1\n" +
		"[STUFFBAG_005_hd]\nName=优质收藏箱（14天）\nViewID=3\nMaxAmount=1\n" +
		"[yao_wan_01]\nName=回气丹\nViewID=1\nMaxAmount=99\n"
	if err := os.WriteFile(filepath.Join(itemDir, "tool_item.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	textDir := filepath.Join(root, "text", "chineses")
	if err := os.MkdirAll(textDir, 0o755); err != nil {
		t.Fatal(err)
	}
	idres := "EQUIPBAG_006=玲珑装备箱(720时·玄)\r\n" + // desc2 的商城短名（带规格尾缀）
		"STUFFBAG_005_hd=优质收藏箱(720时·玄)\r\n" + // 与内联名同源只差尾缀 → 不叠双名
		"yao_wan_01=使用后恢复气血。江湖郎中的常备药。\r\n" // 整段描述（句号）
	if err := os.WriteFile(filepath.Join(textDir, "desc2.idres"), []byte(idres), 0o644); err != nil {
		t.Fatal(err)
	}
	// stringname 普通异名（真实根上 4.6 万行、混键值错位）：只进匹配面，不叠双名。
	if err := os.WriteFile(filepath.Join(textDir, "stringname.idres"), []byte("yao_wan_01=回春丹\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetGMItemSearch()
	t.Cleanup(resetGMItemSearch)

	// 按客户端叫法搜：命中，行显示双名（尾缀剥掉）。
	got := echoGMItems(t, s, "玲珑装备箱")
	if !strings.Contains(got, ">EQUIPBAG_006|机关箱（玲珑装备箱）|2||1\r") || !strings.Contains(got, "gm items: 1 行") {
		t.Fatalf("文案别名应命中且双名显示: %q", got)
	}
	// 同源只差规格尾缀的：不叠双名，显示原内联名；按剥尾纯名也命中。
	if got := echoGMItems(t, s, "优质收藏箱"); !strings.Contains(got, ">STUFFBAG_005_hd|优质收藏箱（14天）|3||1\r") {
		t.Fatalf("同源尾缀不叠双名: %q", got)
	}
	// 描述整段不进别名：搜描述里的词不应命中。
	if got := echoGMItems(t, s, "江湖郎中"); !strings.Contains(got, "gm items: 0 行") {
		t.Fatalf("描述段不应进别名: %q", got)
	}
	// 普通异名（stringname）只进匹配面：搜得到、显示不叠双名。
	if got := echoGMItems(t, s, "回春丹"); !strings.Contains(got, ">yao_wan_01|回气丹|1||99\r") {
		t.Fatalf("普通异名应命中且不叠双名: %q", got)
	}
	// 内联名照旧可搜。
	if got := echoGMItems(t, s, "机关箱"); !strings.Contains(got, "gm items: 1 行") {
		t.Fatalf("内联名检索: %q", got)
	}
}

// echoGMItems 直调 echo 分发器跑 gm items，回收全部应答行。
func echoGMItems(t *testing.T, s *Server, args string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan struct{})
	go func() {
		(&EchoConsole{srv: s}).command(server, "gm items "+args)
		server.Close()
		close(done)
	}()
	out := make([]byte, 0, 4096)
	buf := make([]byte, 512)
	for {
		n, err := client.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			break
		}
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("echo command timeout")
	}
	return string(out)
}
