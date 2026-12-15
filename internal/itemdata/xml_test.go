package itemdata

// xml_test.go 构建产物装载单测：登记表驱动索引、表头行跳过、同 ID 首行
// 胜出、反转义、分类页缺省/越界归一、静态包联查、文件不被长期占用；整档字节
// 按档复用（散文件没变不重读，变了 / 删了 / 层内容换了照常重读）；以及对仓库产物
// testdata/ini/Item 的实档抽检。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeProduct(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixtureProduct(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeProduct(t, dir, "path_config.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="1" Type="ItemUse" Path="ItemUse.xml"/>
	<Property ID="2" Type="SkillBook" Path="SkillBook.xml"/>
</Object>
`)
	writeProduct(t, dir, "ItemUse.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="yaopin_01" script="ToolItem" ItemType="1" Name="回血&#10;药" FuncPack="1" UseSkillPack="11" LogicPack="23" ArtPack="9583" MaxAmount="99"/>
	<Property ID="dup_item" script="ToolItem" ItemType="1" Name="首行"/>
	<Property ID="dup_item" script="ToolItem" ItemType="2" Name="次行"/>
	<Property ID="inner_cloth" script="Equipment" ItemType="171" ViewID="11" EquipType="InnerCloth" Name="内功衣"/>
	<Property ID="no_view" script="ToolItem" ItemType="2093" Name="制鞋录"/>
	<Property ID="no_pack" script="ToolItem" ItemType="1" FuncPack="9999"/>
</Object>
`)
	writeProduct(t, dir, "SkillBook.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="book_01" script="SkillBook" ItemType="23" ViewID="1" Name="招式书 &amp; 秘籍" FuncPack="118" LearnSkillPack="3837"/>
</Object>
`)
	writeProduct(t, dir, "item_func_static.xml", `<Object>
	<Property ID="-1" LuaScript="0" PrepareAction="1" PrepareTime="2"/>
	<Property ID="0" LuaScript="6" PrepareAction="6" PrepareTime="2"/>
	<Property ID="1" PrepareTime="1000"/>
	<Property ID="118" LuaScript="item\useitem_leitai.lua" PrepareAction="life_ss_01" PrepareTime="1500"/>
</Object>
`)
	writeProduct(t, dir, "item_use_skill_static.xml", `<Object><Property ID="11" SkillID="yaoshihp" SkillLevel="3"/></Object>`)
	writeProduct(t, dir, "item_learn_skill_static.xml", `<Object><Property ID="3837" TragetID="CS_base_pgd01"/></Object>`)
	writeProduct(t, dir, "ItemArtStatic.xml", `<Object><Property ID="9583" Photo="icon\prop\ride.png" MaleModel="m" FemaleModel="f"/></Object>`)
	writeProduct(t, dir, "item_logic_pack.xml", `<Object><Property ID="23" BindType="1" CantSell="1"/></Object>`)
	return dir
}

func TestLoadXMLLookupAndPacks(t *testing.T) {
	dir := fixtureProduct(t)
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !catalog.FromXML() || catalog.Count() != 6 || len(catalog.MissingPacks()) != 4 || catalog.Source() != "xml:"+dir {
		t.Fatalf("来源/条目/缺席包不符: %+v missing=%v", catalog, catalog.MissingPacks())
	}
	entry, ok := catalog.Lookup("yaopin_01")
	if !ok || entry.ItemType != 1 || entry.ViewID != 1 || entry.MaxAmount != 99 || entry.Name != "回血\n药" || entry.Script != "ToolItem" {
		t.Fatalf("yaopin_01 异常: %+v ok=%v", entry, ok)
	}
	// 分类页归一：越界页标（11 内功装备页）→ 装备页；未标页标 → 道具页。
	if e, _ := catalog.Lookup("inner_cloth"); e.ViewID != 2 || e.EquipType != "InnerCloth" {
		t.Errorf("越界页标应归装备页: %+v", e)
	}
	if e, _ := catalog.Lookup("no_view"); e.ViewID != 1 {
		t.Errorf("未标页标应归道具页: %+v", e)
	}
	// 同 ID 首行胜出。
	if e, _ := catalog.Lookup("dup_item"); e.Name != "首行" {
		t.Errorf("同 ID 应首行胜出: %+v", e)
	}
	if _, ok := catalog.Lookup("absent"); ok {
		t.Error("不存在的 ID 不应命中")
	}

	def, ok := catalog.Definition("yaopin_01")
	if !ok || def.Script() != "ToolItem" || def.Int("ItemType") != 1 || !def.Has("FuncPack") {
		t.Fatalf("模板行异常: %+v ok=%v", def, ok)
	}
	fp, ok := def.FuncPack()
	if !ok || fp.ID != 1 || fp.PrepareTimeMS != 1000 || fp.PrepareAction != "" || fp.LuaScript != "" {
		t.Errorf("功能包联查异常: %+v ok=%v", fp, ok)
	}
	us, ok := def.UseSkill()
	if !ok || us.SkillID != "yaoshihp" || us.SkillLevel != 3 {
		t.Errorf("使用技能包联查异常: %+v ok=%v", us, ok)
	}
	art, ok := def.Art()
	if !ok || art.Photo != `icon\prop\ride.png` || art.MaleModel != "m" || art.ActionSet != "" {
		t.Errorf("美术包联查异常: %+v ok=%v", art, ok)
	}
	logic, ok := def.Logic()
	if !ok || logic.ID != 23 || logic.BindType != 1 || logic.CantSell != 1 || logic.CantDepot != 0 {
		t.Errorf("逻辑包联查异常: %+v ok=%v", logic, ok)
	}
	if targets := def.LearnTargets(); targets != nil {
		t.Errorf("未引用学习包不应有目标: %v", targets)
	}

	book, _ := catalog.Definition("book_01")
	if book.Str("Name") != "招式书 & 秘籍" {
		t.Errorf("反转义异常: %q", book.Str("Name"))
	}
	if targets := book.LearnTargets(); len(targets) != 1 || targets[0] != "CS_base_pgd01" {
		t.Errorf("学习目标异常: %v", targets)
	}
	if fp, ok := book.FuncPack(); !ok || fp.PrepareTimeMS != 1500 || fp.PrepareAction != "life_ss_01" || fp.LuaScript != `item\useitem_leitai.lua` {
		t.Errorf("功能包 118 应对上官服读条（1500ms life_ss_01）: %+v ok=%v", fp, ok)
	}
	// 包内无行的引用：联查为 false 而非崩溃。
	lost, _ := catalog.Definition("no_pack")
	if _, ok := lost.FuncPack(); ok {
		t.Error("包内无行的引用不应联查成功")
	}

	// 装载后不持有文件句柄：产物可原地重写（服务运行期间重生成）。
	var useIDs []string
	catalog.EachByType("ItemUse", func(def *Definition) {
		useIDs = append(useIDs, def.ID())
	})
	if len(useIDs) != 5 {
		t.Fatalf("EachByType(ItemUse) 应跳过重复行并返 5 条，got %v", useIDs)
	}
	writeProduct(t, dir, "ItemUse.xml", `<Object><Property ID="rewritten" script="ToolItem" ItemType="1"/></Object>`)
}

func TestLoadXMLMissingProduct(t *testing.T) {
	if _, err := LoadXML(t.TempDir()); err == nil {
		t.Fatal("无登记表应报产物缺席")
	}
	var nilCatalog *Catalog
	if _, ok := nilCatalog.Lookup("x"); ok || nilCatalog.FromXML() || nilCatalog.Count() != 0 || nilCatalog.Source() != "" {
		t.Error("nil 目录应零值安全")
	}
	if _, ok := nilCatalog.Definition("x"); ok {
		t.Error("nil 目录不应有模板行")
	}
}

// ini 回退来源：只有目录面、无模板行；行内 ViewID 优先于逻辑类推断。
func TestINIFallbackHasNoDefinition(t *testing.T) {
	dir := t.TempDir()
	writeProduct(t, dir, "tool_item.ini", "[x_1]\nItemType=5\nViewID=4\nscript=Equipment\nName=任务装备\n")
	catalog, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := catalog.Lookup("x_1")
	if !ok || entry.ViewID != 4 || entry.Name != "任务装备" || entry.Script != "Equipment" {
		t.Fatalf("x_1 异常: %+v", entry)
	}
	if catalog.FromXML() {
		t.Error("ini 来源不应判为 XML")
	}
	if _, ok := catalog.Definition("x_1"); ok {
		t.Error("ini 来源无模板行")
	}
}

// 实档抽检：仓库产物（缺席跳过）。官服抓包里用过的三类物品（武学书/
// 菜肴/坐骑）须能按使用链取值面联查到底。
func TestRepositoryProduct(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "ini", "Item")
	if info, err := res.Stat(filepath.Join(dir, filePathConfig)); err != nil || info.IsDir() {
		t.Skipf("仓库产物缺席（go run ./tools/datagen item 构建）: %v", err)
	}
	start := time.Now()
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("装载 %d 行 %s（缺席包 %v）", catalog.Count(), time.Since(start), catalog.MissingPacks())
	if n := catalog.Count(); n < 100000 {
		t.Errorf("条目数 %d 偏少（应约 10.5 万）", n)
	}
	book, ok := catalog.Definition("book_CS_base_pgd01")
	if !ok || book.Script() != "SkillBook" || book.Int("FuncPack") != 118 || book.Int("ItemType") != 23 {
		t.Fatalf("武学书异常: %+v ok=%v", book, ok)
	}
	if targets := book.LearnTargets(); len(targets) != 1 || targets[0] != "CS_base_pgd01" {
		t.Errorf("学习目标 %v", targets)
	}
	if fp, _ := book.FuncPack(); fp.PrepareTimeMS != 1500 || fp.PrepareAction != "life_ss_01" {
		t.Errorf("书类读条应为 1500ms life_ss_01（官服抓包 m31 #1 实测）: %+v", fp)
	}
	medicine, _ := catalog.Definition("caiyao10001")
	if us, ok := medicine.UseSkill(); !ok || us.SkillID != "csmanzu" {
		t.Errorf("菜肴使用技能异常: %+v ok=%v", us, ok)
	}
	if fp, ok := medicine.FuncPack(); !ok || fp.PrepareTimeMS != 3000 || fp.PrepareAction != "interact053" {
		t.Errorf("菜肴读条异常: %+v ok=%v", fp, ok)
	}
	entry, _ := catalog.Lookup("ride_jh_whz_0001")
	if entry.Script != "Mount" || entry.ViewID != 1 || entry.MaxAmount != 1 {
		t.Errorf("坐骑目录面异常: %+v", entry)
	}
	if e, _ := catalog.Lookup("taskitem_wujuling_passwordfree"); e.ViewID != 4 {
		t.Errorf("任务页物品应落第 4 页（旧目录面按文件归道具页）: %+v", e)
	}
	if !strings.HasPrefix(catalog.Source(), "xml:") {
		t.Errorf("来源 %q", catalog.Source())
	}
}

// -- 整档字节按档复用 ----------------------------------------------------------

// fixtureMemoProduct 四行一个档的微型产物：改 b 行的内容不动 a 行的位置；b 行
// 之后各行的偏移只在 b 行没变长度时才可信（索引是装载时建的）。
func fixtureMemoProduct(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeProduct(t, dir, "path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	writeMemoRows(t, dir, "乙", "丙", "戊")
	return dir
}

// writeMemoRows 写 ItemUse.xml：a / b / c / d 四行，b / c / d 行的名字由参数给。
func writeMemoRows(t *testing.T, dir, b, c, d string) {
	t.Helper()
	writeProduct(t, dir, "ItemUse.xml", `<Object>
	<Property ID="a" script="ToolItem" ItemType="1" Name="甲"/>
	<Property ID="b" script="ToolItem" ItemType="1" Name="`+b+`"/>
	<Property ID="c" script="ToolItem" ItemType="1" Name="`+c+`"/>
	<Property ID="d" script="ToolItem" ItemType="1" Name="`+d+`"/>
</Object>`)
}

// setMTime 把文件的修改时间定到给定时刻。两次写落在同一个时钟节拍里时修改
// 时间分不出来（Windows 的系统时间不是连续走的），单测里显式拨开。
func setMTime(t *testing.T, path string, mod time.Time) {
	t.Helper()
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// countSharedReads 把整档读入口换成计数的（测试缝）；返回至今读盘次数。
func countSharedReads(t *testing.T) func() int {
	t.Helper()
	reads := 0
	prev := readShared
	readShared = func(path string) ([]byte, error) {
		reads++
		return res.ReadFileShared(path)
	}
	t.Cleanup(func() { readShared = prev })
	return func() int { return reads }
}

// memoName 查一行的显示名；查不到给「?」。
func memoName(catalog *Catalog, id string) string {
	entry, ok := catalog.Lookup(id)
	if !ok {
		return "?"
	}
	return entry.Name
}

// TestXMLEntryBytesMemoLoose 散文件按偏移回读：没变就复用整档字节，变了才重读。
// 行缓存只有 defCacheCap 格、全表十万行——未命中的行每次都把整档读一遍的话，
// 全目录遍历是「行数 × 档大小」（12-11 夜 SkillBook.xml 33,312 行 / 11MB，
// 扫一遍 6 分钟）。
func TestXMLEntryBytesMemoLoose(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	dir := fixtureMemoProduct(t)
	path := filepath.Join(dir, "ItemUse.xml")
	reads := countSharedReads(t)
	// prime 每一段都重新装一个目录（行缓存是空的，索引偏移与当时的文件对得上），
	// 文件定在 t0 时刻的状态，再查一次 a 行让整档进缓存（a 行在 b 行之前，b 行
	// 怎么改都不动它的偏移）。返回目录与这一段的读盘起算点。
	prime := func() (*Catalog, int) {
		writeMemoRows(t, dir, "乙", "丙", "戊")
		setMTime(t, path, t0)
		catalog, err := LoadXML(dir)
		if err != nil {
			t.Fatal(err)
		}
		base := reads()
		if got := memoName(catalog, "a"); got != "甲" || reads()-base != 1 {
			t.Fatalf("第一行应读盘一次：名字 %q 读了 %d 次", got, reads()-base)
		}
		return catalog, base
	}

	// 没变：同一档里别的行（都不在行缓存里）不再读盘；按类型流式扫也复用。
	catalog, base := prime()
	if b, c := memoName(catalog, "b"), memoName(catalog, "c"); b != "乙" || c != "丙" || reads()-base != 1 {
		t.Fatalf("散文件没变应复用整档字节：b=%q c=%q 多读了 %d 次", b, c, reads()-base-1)
	}
	n := 0
	catalog.EachByType("ItemUse", func(*Definition) { n++ })
	if d := memoName(catalog, "d"); n != 4 || d != "戊" || reads()-base != 1 {
		t.Fatalf("散文件没变，按类型扫与后面的行也应复用：扫到 %d 行、d=%q 多读了 %d 次", n, d, reads()-base-1)
	}

	// 改了内容、修改时间变了（长度没变）：重读，看到新内容。
	catalog, base = prime()
	writeMemoRows(t, dir, "丁", "丙", "戊")
	setMTime(t, path, t0.Add(500*time.Millisecond)) // 不到 1 秒：修改时间要比到毫秒以内
	if b := memoName(catalog, "b"); b != "丁" || reads()-base != 2 {
		t.Fatalf("内容改了应重读：b=%q 多读了 %d 次", b, reads()-base-1)
	}

	// 修改时间没变、长度变了（b 行短 2 字节）：也重读。
	catalog, base = prime()
	writeMemoRows(t, dir, "E", "丙", "戊")
	setMTime(t, path, t0)
	if b := memoName(catalog, "b"); b != "E" || reads()-base != 2 {
		t.Fatalf("长度变了应重读：b=%q 多读了 %d 次", b, reads()-base-1)
	}

	// 删了：照常去读（读不到），这一行查不到——与不留字节时一样。
	catalog, base = prime()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Lookup("c"); ok || reads()-base != 2 {
		t.Fatalf("散文件删了应读不到：ok=%t 多读了 %d 次", ok, reads()-base-1)
	}

	// 又出现了：读到它，并且从这一份起重新复用。
	writeMemoRows(t, dir, "乙", "丙", "戊")
	if c := memoName(catalog, "c"); c != "丙" || reads()-base != 3 {
		t.Fatalf("散文件又出现应读到它：c=%q 多读了 %d 次", c, reads()-base-1)
	}
	if d := memoName(catalog, "d"); d != "戊" || reads()-base != 3 {
		t.Fatalf("散文件回来之后没变应复用：d=%q 多读了 %d 次", d, reads()-base-1)
	}
}

// TestXMLEntryBytesMemoLayer 读的是层里的内容时不留整档字节：层内容随资源仓
// 重新打开而更新，留了就是旧的；散文件冒出来压过层。
func TestXMLEntryBytesMemoLayer(t *testing.T) {
	dir := fixtureMemoProduct(t)
	t.Cleanup(res.ResetPathCache) // 层文件开着占句柄，临时目录删不掉：先关
	// 散文件并进第 1 层、删掉散文件。
	if _, err := res.BuildLayer(dir, res.BuildOptions{Prefix: res.PrefixTest, Prune: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ItemUse.xml")); !os.IsNotExist(err) {
		t.Fatalf("并层后散文件应已删除：%v", err)
	}
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	reads := countSharedReads(t)
	if a, b := memoName(catalog, "a"), memoName(catalog, "b"); a != "甲" || b != "乙" || reads() != 2 {
		t.Fatalf("层里的内容每行都重读：a=%q b=%q 读了 %d 次", a, b, reads())
	}

	// 更高的层换掉这个档（c 行等长改名）：不重新装载目录也能看到——没留旧字节。
	// （索引里记的行长是装载时的：行变长会被截断、解析不出来，所以都等长替换。）
	source := t.TempDir()
	writeMemoRows(t, source, "乙", "丁", "戊")
	if _, err := res.BuildLayer(dir, res.BuildOptions{Prefix: res.PrefixTest, Source: source}); err != nil {
		t.Fatal(err)
	}
	if c := memoName(catalog, "c"); c != "丁" || reads() != 3 {
		t.Fatalf("换了更高的层应读到新内容：c=%q 读了 %d 次", c, reads())
	}

	// 散文件冒出来（d 行改名）：压过层，并且从这一份起开始复用。
	writeMemoRows(t, dir, "乙", "丁", "己")
	if d := memoName(catalog, "d"); d != "己" || reads() != 4 {
		t.Fatalf("散文件应压过层：d=%q 读了 %d 次", d, reads())
	}
	n := 0
	catalog.EachByType("ItemUse", func(*Definition) { n++ })
	if n != 4 || reads() != 4 {
		t.Fatalf("散文件在位后按类型扫应复用整档字节：扫到 %d 行、读了 %d 次（应仍是 4）", n, reads())
	}
}

// TestRepositoryProductEachReadsEachFileOnce 仓库产物全目录 Each：读盘次数＝用到的档数，
// 不是行数（行缓存只有 4096 格，十万行扫下来几乎每行都未命中）。产物不在散
// 文件上（在层里）时不留整档字节，这项不核。
func TestRepositoryProductEachReadsEachFileOnce(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "ini", "Item")
	if info, err := res.Stat(filepath.Join(dir, filePathConfig)); err != nil || info.IsDir() {
		t.Skipf("仓库产物缺席（go run ./tools/datagen item 构建）: %v", err)
	}
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	used := map[*xmlFile]bool{}
	for _, pos := range catalog.xml.index {
		used[pos.file] = true
	}
	loose := 0
	for file := range used {
		if st, err := os.Stat(file.path); err == nil && !st.IsDir() {
			loose++
		}
	}
	if loose != len(used) {
		t.Skipf("产物不是散文件（%d/%d 个档在磁盘上），整档字节不留", loose, len(used))
	}
	// 先拿同一个档里的两行快查一遍：整档字节没复用的话，全目录 Each 是十几分钟
	// （每行读一遍整档），按这里报出来，不去跑那个大的。
	reads := countSharedReads(t)
	pair := map[*xmlFile][]string{}
	for id, pos := range catalog.xml.index {
		if len(pair[pos.file]) < 2 {
			pair[pos.file] = append(pair[pos.file], id)
		}
	}
	for _, ids := range pair {
		if len(ids) != 2 {
			continue
		}
		catalog.Lookup(ids[0])
		catalog.Lookup(ids[1])
		break
	}
	if got := reads(); got != 1 {
		t.Fatalf("同一个档里的两行应只读盘一次：读了 %d 次——整档字节没复用", got)
	}
	rows := 0
	start := time.Now()
	catalog.Each(func(Entry) { rows++ })
	t.Logf("Each %d 行 / %d 个档：读盘 %d 次，%s", rows, len(used), reads(), time.Since(start))
	if rows != catalog.Count() {
		t.Errorf("Each 应走完全部条目：%d / %d", rows, catalog.Count())
	}
	if got := reads(); got != len(used) {
		t.Errorf("Each 应每个档只读盘一次：读了 %d 次（档 %d 个、行 %d）", got, len(used), rows)
	}
}

// TestXMLRuntimeRewriteSelfHeals 产物在服务运行期被原地重写：索引偏移过期后，
// lookup 必须按档重建自愈——按旧偏移解析出的是邻行（2026-12-14 真机
// book_qinggong_27/28 拿到邻行 ItemType=0/LogicPack=2、客户端不给用），
// 而不是静默把错行当成功；重写后行 ID 消失的查无、别档行不受牵连。
func TestXMLRuntimeRewriteSelfHeals(t *testing.T) {
	dir := fixtureProduct(t)
	catalog, err := LoadXML(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := catalog.Lookup("book_01"); !ok || e.ItemType != 23 {
		t.Fatalf("重写前 book_01 应可查: %+v ok=%v", e, ok)
	}
	// 运行期重写：在 book_01 之前插进一行更长的（book_01 偏移整体后移），
	// 且内容改成 ItemType=77——旧偏移落在插入行上、行 ID 对不上。
	writeProduct(t, dir, "SkillBook.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="book_00" script="SkillBook" ItemType="11" ViewID="1" Name="插进来的长行——把后面行的偏移整体后移" FuncPack="118" LearnSkillPack="3837"/>
	<Property ID="book_01" script="SkillBook" ItemType="77" ViewID="1" Name="重写后的招式书" FuncPack="118" LearnSkillPack="3837"/>
</Object>
`)
	e, ok := catalog.Lookup("book_01")
	if !ok || e.ItemType != 77 || e.Name != "重写后的招式书" {
		t.Fatalf("重写后 book_01 应按档重建拿到新行: %+v ok=%v", e, ok)
	}
	if e, ok := catalog.Lookup("yaopin_01"); !ok || e.ItemType != 1 {
		t.Fatalf("别档行不受牵连: %+v ok=%v", e, ok)
	}
	// 再重写一次：行 book_01 从档里删掉——查无（且不返回插入行 / 旧行）。
	writeProduct(t, dir, "SkillBook.xml", `<?xml version="1.0" encoding="utf-8"?>
<Object>
	<Property ID="book_00" script="SkillBook" ItemType="11" ViewID="1" Name="只剩这一行" FuncPack="118" LearnSkillPack="3837"/>
</Object>
`)
	if _, ok := catalog.Lookup("book_01"); ok {
		t.Fatal("行已删：应查无")
	}
	if e, ok := catalog.Lookup("book_00"); !ok || e.ItemType != 11 {
		t.Fatalf("删行后 book_00 仍应可查: %+v ok=%v", e, ok)
	}
}

