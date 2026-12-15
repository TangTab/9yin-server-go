package itemdata

// xml.go ini/Item 构建产物（tools/datagen item，黑金物品配置格式）的按需装载。
//
// 产物约 36MB/12.5 万行：装载期逐文件一遍扫描建「ConfigID → (文件, 元素
// 偏移, 长度)」索引后即丢弃文件字节（常驻约 10MB；整表解成 map 要数百
// MB），同 ID 首行胜出。行属性取用时按偏移回读文件解析——不长期持有文件
// 句柄，产物重生成期间不被服务端锁住——解析结果进有界缓存；回读用到的整档
// 字节按档留着复用（散文件的大小、修改时间没变就不再读盘，xmlFile.raw；只
// 留取用过的档，合计不超过产物总大小）。静态包
// （物品行以 ArtPack/LogicPack/FuncPack… 整型引用的小表）整表入内存。
//
// 文件清单取自 path_config.xml（黑金登记表：ID/Type/Path）；静态包文件名
// 固定（黑金运行时同样按名引用，不入登记表）。表头两行 ID="-1"/"0"（列
// 序/列宽头）跳过。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// 产物文件名（相对 ini/Item）。
const (
	filePathConfig = "path_config.xml"

	// 静态包：引用键 → 文件（tools/datagen/item/mapping.go packSpecs 同表）。
	packFunc       = "FuncPack"
	packLogic      = "LogicPack"
	packArt        = "ArtPack"
	packUseSkill   = "UseSkillPack"
	packLearnSkill = "LearnSkillPack"
	packTask       = "TaskPack"
	packIngredient = "IngredientPack"
	packPropModify = "PropModifyPack"
	packSeed       = "SeedPack"
)

var packFiles = map[string]string{
	packFunc:       "item_func_static.xml",
	packLogic:      "item_logic_pack.xml",
	packArt:        "ItemArtStatic.xml",
	packUseSkill:   "item_use_skill_static.xml",
	packLearnSkill: "item_learn_skill_static.xml",
	packTask:       "item_task_static.xml",
	packIngredient: "item_ingredient_static.xml",
	packPropModify: "item_prop_modify_static.xml",
	packSeed:       "item_seed_static.xml",
}

// defCacheCap 已解析模板行的缓存上限（每行约 1KB；玩家实际触达的是全集
// 的零头，封顶防长会话无界增长）。
const defCacheCap = 4096

// rowPos 一行在文件中的位置。
type rowPos struct {
	file *xmlFile
	off  int64
	n    int
}

// xmlFile 一个模板档（登记表一行）。整档字节按档留着复用（raw）。
type xmlFile struct {
	path string
	typ  string

	mu    sync.Mutex
	stamp fileStamp // 最近一次读盘时散文件的大小 / 修改时间
	data  []byte    // 那一次读到的整档字节（只读；读的不是散文件时为 nil）
}

// fileStamp 散文件的「大小＋修改时间」：与上次读盘时都相同就当文件没变。
// ok=false：这个路径上现在没有散文件（读的是层里的内容，或读不到）。
type fileStamp struct {
	size int64
	mod  int64 // 修改时间（UnixNano）
	ok   bool
}

// same 两枚印记是不是同一个文件状态。
func (s fileStamp) same(o fileStamp) bool {
	return s.ok == o.ok && s.size == o.size && s.mod == o.mod
}

// readShared 整档读入口（测试缝：数读盘次数）。
var readShared = res.ReadFileShared

// statLoose 取路径上散文件的大小 / 修改时间；没有散文件返回零值。
func statLoose(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fileStamp{}
	}
	return fileStamp{size: info.Size(), mod: info.ModTime().UnixNano(), ok: true}
}

// raw 整档字节——按偏移回读行的来源。磁盘上的散文件没变（大小、修改时间
// 都与上次读盘时相同）就复用上次读到的那份：按偏移懒读的代价从「每行读一遍
// 整档」降到「每个档读一遍」（未命中行缓存的行各留一次 Stat）。散文件改了、
// 新出现或删掉都照常重读（改完即生效）。读的不是散文件（层里的内容）就不留：
// 层内容随资源仓 Reload / ResetPathCache 更新。只留字节、不持有文件句柄，
// 产物在服务运行期间可以原地重写（那之后要重新装载目录，偏移已不对；长度
// 不变、又落在同一个时钟节拍里的重写从大小 / 修改时间上看不出来）。
// stampNow 最近一次读盘时的文件印记（缓存行的来源比对）。
func (f *xmlFile) stampNow() fileStamp {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stamp
}

func (f *xmlFile) raw() ([]byte, error) {
	stamp := statLoose(f.path)
	f.mu.Lock()
	defer f.mu.Unlock()
	if stamp.same(f.stamp) && f.data != nil {
		return f.data, nil
	}
	data, err := readShared(f.path)
	if err != nil {
		return nil, err
	}
	if stamp.ok {
		f.stamp, f.data = stamp, data
	} else {
		f.stamp, f.data = fileStamp{}, nil
	}
	return data, nil
}

// xmlCatalog 构建产物的索引态。
type xmlCatalog struct {
	dir   string
	files []*xmlFile // path_config.xml 登记档（原序）
	mu    sync.RWMutex
	index map[string]rowPos // ConfigID → 行位置（首行胜出；mu 守护——运行期按档重建会改写）
	packs map[string]packTable
	cache defCache
	missing []string // 缺席的静态包文件（诊断面）
}

// packTable 一个静态包：行 ID → 属性。
type packTable map[string]map[string]string

// defCache 有界行缓存（环形淘汰）。条目带来源印记（散文件大小 / 修改时间）：
// 文件重写后缓存行按过期处理（lookup 里比对）。
type defCache struct {
	mu    sync.Mutex
	items map[string]cachedRow
	ring  []string
	next  int
}

type cachedRow struct {
	def   *Definition
	stamp fileStamp
}

func (c *defCache) get(id string) (*Definition, fileStamp, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row, ok := c.items[id]
	return row.def, row.stamp, ok
}

func (c *defCache) put(id string, def *Definition, stamp fileStamp) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= cap(c.ring) {
		delete(c.items, c.ring[c.next])
		c.ring[c.next] = id
		c.next = (c.next + 1) % cap(c.ring)
	} else {
		c.ring = append(c.ring, id)
	}
	c.items[id] = cachedRow{def: def, stamp: stamp}
}

// purge 清空行缓存（按档重建索引后调：旧偏移解析出的行——包括碰巧行 ID
// 对得上而内容已过期的——不能再留着）。
func (c *defCache) purge() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items, c.ring, c.next = map[string]cachedRow{}, c.ring[:0], 0
}

// LoadXML 装载 ini/Item 构建产物目录（不经进程级缓存）。path_config.xml
// 缺席即产物缺席（go run ./tools/datagen item 构建）；静态包缺席只记诊断。
func LoadXML(dir string) (*Catalog, error) {
	doc, err := config.LoadObjectFile(filepath.Join(dir, filePathConfig))
	if err != nil {
		return nil, fmt.Errorf("itemdata: 构建产物缺席 %s（go run ./tools/datagen item 构建）: %w", dir, err)
	}
	xc := &xmlCatalog{
		dir:   dir,
		index: map[string]rowPos{},
		packs: map[string]packTable{},
		cache: defCache{items: map[string]cachedRow{}, ring: make([]string, 0, defCacheCap)},
	}
	for _, row := range doc.Rows {
		path := strings.ReplaceAll(row.Str("Path", ""), `\`, string(filepath.Separator))
		if path == "" {
			continue
		}
		file := &xmlFile{path: filepath.Join(dir, path), typ: row.Str("Type", "")}
		if err := xc.indexFile(file); err != nil {
			return nil, err
		}
		xc.files = append(xc.files, file)
	}
	if len(xc.index) == 0 {
		return nil, fmt.Errorf("itemdata: %s 登记表下无物品行", dir)
	}
	for ref, name := range packFiles {
		table, err := loadPackTable(filepath.Join(dir, name))
		if err != nil {
			xc.missing = append(xc.missing, name)
			continue
		}
		xc.packs[ref] = table
	}
	return &Catalog{xml: xc, source: "xml:" + dir}, nil
}

// indexFile 一遍扫描建索引（文件字节用完即弃）。
func (x *xmlCatalog) indexFile(file *xmlFile) error {
	raw, err := res.ReadFile(file.path)
	if err != nil {
		return fmt.Errorf("itemdata: 模板档 %s: %w", file.path, err)
	}
	for offset := 0; ; {
		at := bytes.Index(raw[offset:], []byte("<Property"))
		if at < 0 {
			return nil
		}
		start := offset + at
		end, id := scanAttributes(raw, start+len("<Property"), nil)
		if end < 0 {
			break // 畸形元素：索引止于此（产物经 itemgen -verify 回读）
		}
		if id != "" {
			if _, duplicate := x.index[id]; !duplicate {
				x.index[id] = rowPos{file: file, off: int64(start), n: end - start}
			}
		}
		offset = end
	}
	return nil
}

// loadPackTable 静态包整表入内存（跳过表头两行）。
func loadPackTable(path string) (packTable, error) {
	doc, err := config.LoadObjectFile(path)
	if err != nil {
		return nil, err
	}
	table := packTable{}
	for _, row := range doc.Rows {
		id := row["ID"]
		if id == "" || id == "-1" || id == "0" {
			continue
		}
		if _, duplicate := table[id]; duplicate {
			continue // 同 ID 首行胜出（源表重复节见 itemgen 报告）
		}
		attrs := make(map[string]string, len(row))
		for key, value := range row {
			attrs[key] = value
		}
		table[id] = attrs
	}
	return table, nil
}

// lookup 按偏移回读并解析一行（有界缓存）。**行 ID 校验＋按档重建自愈**：
// 产物在服务运行期被原地重写后（raw 会照常读到新字节），索引里的偏移已过期
// ——按旧偏移解析出来的是别的行，且照样「成功」。不校验 ID 的旧实现里这
// 是静默错行：2026-12-14 真机 SkillBook.xml 运行期重写后 book_qinggong_27/28
// 拿到邻行的 ItemType=0/LogicPack=2，客户端看到 ItemType=0 的书不给用（连
// 使用请求都不发）。对不上时按档重建一次索引、用同一份字节再试，仍对不上
// 才算查无（并摘索引，防后续每次查询重扫整档）。文件读不到 / 偏移越界与旧
// 行为一致：直接查无，不触发重扫。
func (x *xmlCatalog) lookup(id string) (*Definition, bool) {
	pos, ok := x.indexAt(id)
	if !ok {
		return nil, false
	}
	// 缓存行带来源印记：散文件变了（大小 / 修改时间）就当缓存过期，回读重建
	// ——否则重写前查过的行会一直吃旧定义。层内容（无散文件）检测不了，照旧信任。
	if def, stamp, ok := x.cache.get(id); ok {
		if cur := statLoose(pos.file.path); !cur.ok || cur.same(stamp) {
			return def, true
		}
	}
	raw, err := pos.file.raw()
	if err != nil {
		return nil, false // 文件读不到：与旧行为一致，不触发重扫
	}
	if pos.off >= 0 && pos.off+int64(pos.n) <= int64(len(raw)) {
		if def, ok := parseRow(raw, pos, id, x.packs); ok {
			x.cache.put(id, def, pos.file.stampNow())
			return def, true
		}
	}
	// 偏移越界（文件变短）或行 ID 对不上（读到别的行）：产物被原地重写——
	// 按档重建一次索引、同一份字节再试。
	x.reindexFile(pos.file)
	pos, ok = x.indexAt(id)
	if !ok {
		return nil, false
	}
	if def, ok := parseRow(raw, pos, id, x.packs); ok {
		x.cache.put(id, def, pos.file.stampNow())
		return def, true
	}
	x.dropIndex(id) // 重写后这行已不在（字节在手、ID 仍对不上）：摘掉防反复重扫
	return nil, false
}

// parseRow 在整档字节上按偏移解析一行；ok=false：畸形元素或**行 ID 与请求
// 不符**（偏移过期读到了别的行）。buf 只被解析、不被改写。
func parseRow(raw []byte, pos rowPos, id string, packs map[string]packTable) (*Definition, bool) {
	buf := raw[pos.off : pos.off+int64(pos.n)]
	attrs := map[string]string{}
	if end, _ := scanAttributes(buf, len("<Property"), attrs); end < 0 {
		return nil, false
	}
	if attrs["ID"] != id {
		return nil, false
	}
	return &Definition{id: id, attrs: attrs, packs: packs}, true
}

// indexAt 索引查询（读锁：运行期按档重建会改写 index）。
func (x *xmlCatalog) indexAt(id string) (rowPos, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	pos, ok := x.index[id]
	return pos, ok
}

// indexCount / indexKeys 计数与键快照（读锁；Each 在快照上迭代，Lookup
// 期间别的协程按档重建也不崩）。
func (x *xmlCatalog) indexCount() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return len(x.index)
}

func (x *xmlCatalog) indexKeys() []string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	keys := make([]string, 0, len(x.index))
	for id := range x.index {
		keys = append(keys, id)
	}
	return keys
}

// dropIndex 墓碑：重写后行已不在这档里（重建后偏移仍解析不出这一 ID）——
// 从索引里摘掉，别让后续每次查询都白扫一遍整档。
func (x *xmlCatalog) dropIndex(id string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.index, id)
}

// reindexFile 按档重建索引（写锁内重扫该档全部行）。先摘掉本档持有的全部
// 条目再重扫——indexFile 的「同 ID 首行胜出」会跳过已在索引里的 ID，不清
// 的话旧偏移条目永远更新不了；别档（装载序更早）持有的 ID 不动，重扫照旧
// 让位，首行胜出语义不变。重建后清行缓存：旧偏移解析出的定义里可能有行 ID
// 碰巧对上、内容却已过期的残留。文件读不出来就只清缓存（索引留旧值，等文
// 件回来再触发）。
func (x *xmlCatalog) reindexFile(file *xmlFile) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, pos := range x.index {
		if pos.file == file {
			delete(x.index, id)
		}
	}
	if err := x.indexFile(file); err != nil {
		x.cache.purge()
		return
	}
	x.cache.purge()
}

// eachByType 按 path_config.xml 登记的 Type 顺序流式扫对应模板档，逐行回调
// 模板定义（不经 defCache，避免冲刷热缓存；同 ID 仍按索引首行胜出）。
func (x *xmlCatalog) eachByType(typ string, visit func(*Definition)) {
	for _, file := range x.files {
		if !strings.EqualFold(file.typ, typ) {
			continue
		}
		raw, err := file.raw()
		if err != nil {
			continue
		}
		for offset := 0; ; {
			at := bytes.Index(raw[offset:], []byte("<Property"))
			if at < 0 {
				break
			}
			start := offset + at
			attrs := map[string]string{}
			end, id := scanAttributes(raw, start+len("<Property"), attrs)
			if end < 0 {
				break
			}
			offset = end
			if id == "" || id == "-1" || id == "0" {
				continue
			}
			pos, ok := x.index[id]
			if !ok || pos.file != file || pos.off != int64(start) {
				continue
			}
			visit(&Definition{id: id, attrs: attrs, packs: x.packs})
		}
	}
}

// scanAttributes 自元素名之后扫描属性直至元素结束：attrs 非 nil 时收集
// 全部属性（值已反转义，同名首见胜出），nil 时只取 ID（建索引零分配）。
// 返回元素结束偏移与 ID 属性值，end<0 为畸形。方言 name="value"，容忍
// name = "value"（黑金档写法）。
func scanAttributes(raw []byte, i int, attrs map[string]string) (end int, id string) {
	for i < len(raw) {
		for i < len(raw) && isXMLSpace(raw[i]) {
			i++
		}
		if i >= len(raw) {
			return -1, ""
		}
		switch raw[i] {
		case '>':
			return i + 1, id
		case '/':
			if i+1 < len(raw) && raw[i+1] == '>' {
				return i + 2, id
			}
			return -1, ""
		}
		nameStart := i
		for i < len(raw) && raw[i] != '=' && raw[i] != '>' && raw[i] != '/' && !isXMLSpace(raw[i]) {
			i++
		}
		if i >= len(raw) {
			return -1, ""
		}
		rawName := raw[nameStart:i]
		for i < len(raw) && isXMLSpace(raw[i]) {
			i++
		}
		if i >= len(raw) || raw[i] != '=' {
			return -1, ""
		}
		i++
		for i < len(raw) && isXMLSpace(raw[i]) {
			i++
		}
		if i >= len(raw) || (raw[i] != '"' && raw[i] != '\'') {
			return -1, ""
		}
		quote := raw[i]
		i++
		valueStart := i
		for i < len(raw) && raw[i] != quote {
			i++
		}
		if i >= len(raw) {
			return -1, ""
		}
		if attrs == nil { // 建索引：只取 ID，其余属性零分配跳过
			if id == "" && string(rawName) == "ID" {
				id = unescapeAttr(string(raw[valueStart:i]))
			}
			i++
			continue
		}
		value := unescapeAttr(string(raw[valueStart:i]))
		if id == "" && string(rawName) == "ID" {
			id = value
		}
		if _, duplicate := attrs[string(rawName)]; !duplicate {
			attrs[string(rawName)] = value
		}
		i++
	}
	return -1, ""
}

func isXMLSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// unescapeAttr 属性值反转义（itemgen attrEscaper 的实体 + 十进制/十六进制
// 字符引用；无 & 时零分配直通）。
func unescapeAttr(value string) string {
	if !strings.Contains(value, "&") {
		return value
	}
	var sb strings.Builder
	sb.Grow(len(value))
	for i := 0; i < len(value); {
		if value[i] != '&' {
			j := strings.IndexByte(value[i:], '&')
			if j < 0 {
				sb.WriteString(value[i:])
				break
			}
			sb.WriteString(value[i : i+j])
			i += j
			continue
		}
		semi := strings.IndexByte(value[i:], ';')
		if semi < 0 {
			sb.WriteString(value[i:])
			break
		}
		entity := value[i+1 : i+semi]
		switch entity {
		case "amp":
			sb.WriteByte('&')
		case "lt":
			sb.WriteByte('<')
		case "gt":
			sb.WriteByte('>')
		case "quot":
			sb.WriteByte('"')
		case "apos":
			sb.WriteByte('\'')
		default:
			digits, base := "", 10
			switch {
			case strings.HasPrefix(entity, "#x"), strings.HasPrefix(entity, "#X"):
				digits, base = entity[2:], 16
			case len(entity) > 1 && entity[0] == '#':
				digits = entity[1:]
			default:
				sb.WriteString(value[i : i+semi+1]) // 未知实体原样保留
				i += semi + 1
				continue
			}
			if n, err := strconv.ParseUint(digits, base, 32); err == nil {
				sb.WriteRune(rune(n))
			}
		}
		i += semi + 1
	}
	return sb.String()
}
