// Package jyzdata 九阴志的章节表：客户端文案档 text/chineses/jiuyinzhi.idres 里
// ui_jiuyinzhi_sow_chapter_<章>_ep_<序>（开启条件）与 _er_<序>（完成结果）的条目数。
//
// 九阴志界面（form_9yinzhi_main.lua）的文案 / 贴图全由章节的键干 ResName
// （"sow_chapter_1"）与序号在客户端拼：ui_jiuyinzhi_<ResName>_ep_<序>、_er_<序>、
// text_jiuyinzhi_<ResName>_close / _open；服务端只在 S2C 416 里给章节数、每章的
// 键干与状态、开启条件的文案序号与完成结果条数。所以服务端要读的就只有「每章
// 几条开启条件、几条完成结果」。文案档缺席时用内建表（2026-12-09 按同一份档清点：
// 二内 / 三内 / 镇派 / 四内 / 六品装备 / 五内 / 新门派 / 六内 共八章）。
package jyzdata

import (
	"bytes"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// File 文案档相对数据根的路径。
const File = "text/chineses/jiuyinzhi.idres"

// Chapter 九阴志的一章。
type Chapter struct {
	Index   int    // 章（1 起＝文案档的 sow_chapter_<章>）
	ResName string // 文案 / 贴图键干："sow_chapter_1"
	Events  int    // 开启条件条数（ep_1..ep_n 连续前缀）
	Results int    // 完成结果条数（er_1..er_n 连续前缀）
}

// Catalog 章节表（按章升序）。
type Catalog struct {
	Chapters []Chapter
}

// builtin 内建章节表（文案档缺席时的回落）。第四章的档里另有一条孤立的 ep_12
// （前面没有 7..11），按连续前缀只数到 6。
func builtin() *Catalog {
	rows := []struct{ events, results int }{{3, 4}, {6, 4}, {7, 3}, {6, 5}, {4, 2}, {7, 7}, {5, 13}, {4, 3}}
	c := &Catalog{}
	for i, row := range rows {
		c.Chapters = append(c.Chapters, Chapter{Index: i + 1, ResName: "sow_chapter_" + strconv.Itoa(i+1), Events: row.events, Results: row.results})
	}
	return c
}

// Builtin 内建章节表（拷贝）。
func Builtin() *Catalog {
	c := builtin()
	return &Catalog{Chapters: append([]Chapter(nil), c.Chapters...)}
}

// Len 章数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.Chapters)
}

// Chapter 第 index 章（1 起）；越界返回零值与 false。
func (c *Catalog) Chapter(index int) (Chapter, bool) {
	if c == nil || index < 1 || index > len(c.Chapters) {
		return Chapter{}, false
	}
	return c.Chapters[index-1], true
}

// Parse 解析文案档：按 ui_jiuyinzhi_sow_chapter_<章>_{ep|er}_<序>= 清点连续前缀。
// UTF-8（带 BOM）或 GBK 都能数——只认 ASCII 前缀。一章都数不出返回 nil。
func Parse(data []byte) *Catalog {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	const prefix = "ui_jiuyinzhi_sow_chapter_"
	events, results := map[int]map[int]bool{}, map[int]map[int]bool{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte(prefix)) || !bytes.Contains(line, []byte("=")) {
			continue
		}
		key := string(bytes.SplitN(line, []byte("="), 2)[0])
		rest := key[len(prefix):]
		dot := -1
		for i := 0; i < len(rest); i++ {
			if rest[i] < '0' || rest[i] > '9' {
				dot = i
				break
			}
		}
		if dot <= 0 {
			continue
		}
		chapter, err := strconv.Atoi(rest[:dot])
		if err != nil || chapter < 1 {
			continue
		}
		var table map[int]map[int]bool
		switch {
		case len(rest) > dot+4 && rest[dot:dot+4] == "_ep_":
			table = events
		case len(rest) > dot+4 && rest[dot:dot+4] == "_er_":
			table = results
		default:
			continue
		}
		seq, err := strconv.Atoi(rest[dot+4:])
		if err != nil || seq < 1 {
			continue
		}
		if table[chapter] == nil {
			table[chapter] = map[int]bool{}
		}
		table[chapter][seq] = true
	}
	prefixLen := func(set map[int]bool) int {
		n := 0
		for set[n+1] {
			n++
		}
		return n
	}
	c := &Catalog{}
	for chapter := 1; chapter <= 64; chapter++ {
		if events[chapter] == nil && results[chapter] == nil {
			continue
		}
		c.Chapters = append(c.Chapters, Chapter{Index: chapter, ResName: "sow_chapter_" + strconv.Itoa(chapter),
			Events: prefixLen(events[chapter]), Results: prefixLen(results[chapter])})
	}
	if len(c.Chapters) == 0 {
		return nil
	}
	return c
}

// ---- 进程级缓存（数据根锚定；Override 优先） ----

var (
	mu        sync.Mutex
	rootTried string
	cached    *Catalog
	override  *Catalog
)

// LoadRoot 读数据根下的文案档——走 sharedata.ReadTextFile（部署根里这份档只在资源包
// 里，os.ReadFile 直读不到）；缺席或解析不出用内建表。
func LoadRoot(root string) *Catalog {
	data, err := sharedata.ReadTextFile(filepath.Join(root, filepath.FromSlash(File)))
	if err != nil {
		return builtin()
	}
	if c := Parse(data); c != nil {
		return c
	}
	return builtin()
}

// Cached 按数据根缓存一份（root 空时每次重读——数据根可能稍后才可解析）。
func Cached(root string) *Catalog {
	mu.Lock()
	defer mu.Unlock()
	if override != nil {
		return override
	}
	if root == "" || root != rootTried {
		cached = LoadRoot(root)
		rootTried = root
	}
	return cached
}

// Override 测试缝：非 nil 时目录直接用它。
func Override(c *Catalog) {
	mu.Lock()
	override = c
	mu.Unlock()
}

// ResetCache 清缓存与测试缝。
func ResetCache() {
	mu.Lock()
	rootTried, cached, override = "", nil, nil
	mu.Unlock()
}
