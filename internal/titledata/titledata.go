package titledata

// titledata.go 称号目录：数据根装载（唯一来源，无内嵌兜底）。
//
//	share/rule/title.ini   [称号ID] 节 TitleType=N（实测 3481 节，类型分布
//	                       {1:668, 2:1354, 3:200, 4:466, 6:793}）
//	text/chineses/{desc,desc3,interface}.idres  role_title_<id>=中文名 条目
//	                       （UTF-8；冲突取最长名，server2 gen_title_catalog.py
//	                       同口径）
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（与 itemdata 同款：合法
// UTF-8 直通，否则 GB18030 转码）——正式服 Res 直读、测试走 testdata 的
// b 层 rep（b006 打包了裁剪 idres；title.ini 在 b002）。两源都缺的 id：
// 分类回落 1（TypeOf）、名称空（调用方回落 role_title_<id> 键）。
// 分类语义：1=江湖 2=门派 3=生活 4=临时 6=其它（现行 title.ini 实际分布；
// server2 注释的 5..8 是旧提取源口径）。客户端称号 UI（form_new_title.lua）
// 按记录 col1==type 分页签、col0=称号ID；名称由客户端本地化——目录中文名
// 只服务 GM 回显与 11812 播报参数。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// nameSources 名称提取的 idres 文件（数据根 text/chineses/下）。
var nameSources = []string{"desc.idres", "desc3.idres", "interface.idres"}

// Catalog 称号目录（装载一次，进程生命周期只读；nil 安全——Lookup/TypeOf
// 回落）。
type Catalog struct {
	titles []Def
	byID   map[int32]Def
}

// Def 一条称号定义（Name 可空——idres 缺条目）。
type Def struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
	Type int32  `json:"type"`
}

// LoadRoot 数据根装载：title.ini 类型表 + idres 名录的并集。两源全缺返回
// 错误（调用方按目录不可用处理，nil Catalog 的 TypeOf/Lookup 仍可回落）。
func LoadRoot(root string) (*Catalog, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("titledata: empty root")
	}
	types, typeErr := loadTitleTypes(filepath.Join(root, "share", "rule", "title.ini"))
	names := loadTitleNames(root)
	if len(types) == 0 && len(names) == 0 {
		if typeErr != nil {
			return nil, fmt.Errorf("titledata: %s: %w", root, typeErr)
		}
		return nil, fmt.Errorf("titledata: %s 无称号源（title.ini/idres 全缺）", root)
	}
	byID := make(map[int32]Def, len(types)+len(names))
	for id, t := range types {
		byID[id] = Def{ID: id, Type: t}
	}
	for id, name := range names {
		d := byID[id]
		d.ID, d.Name = id, name
		byID[id] = d
	}
	titles := make([]Def, 0, len(byID))
	for _, d := range byID {
		titles = append(titles, d)
	}
	sort.Slice(titles, func(i, j int) bool { return titles[i].ID < titles[j].ID })
	return &Catalog{titles: titles, byID: byID}, nil
}

// loadTitleTypes share/rule/title.ini：[称号ID] 节 TitleType=N。
func loadTitleTypes(path string) (map[int32]int32, error) {
	raw, err := readText(path)
	if err != nil {
		return nil, err
	}
	types := map[int32]int32{}
	section := int64(-1)
	for line := range splitLines(raw) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			id, err := strconv.ParseInt(strings.TrimSpace(line[1:len(line)-1]), 10, 32)
			if err != nil {
				section = -1 // 非数字节（注释/保留节）跳过
				continue
			}
			section = id
			continue
		}
		if section < 0 {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != "TitleType" {
			continue
		}
		t, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
		if err != nil || t < 1 || t > 255 {
			continue
		}
		types[int32(section)] = int32(t)
	}
	if len(types) == 0 {
		return nil, fmt.Errorf("titledata: %s 无称号节", path)
	}
	return types, nil
}

// loadTitleNames idres 名录：role_title_<id>=中文名（冲突取最长名）。
func loadTitleNames(root string) map[int32]string {
	names := map[int32]string{}
	for _, name := range nameSources {
		raw, err := readText(filepath.Join(root, "text", "chineses", name))
		if err != nil {
			continue
		}
		raw = strings.TrimPrefix(raw, "\ufeff") // UTF-8 BOM
		for line := range splitLines(raw) {
			line = strings.TrimSpace(line)
			key, value, found := strings.Cut(line, "=")
			if !found || !strings.HasPrefix(key, "role_title_") {
				continue
			}
			id, err := strconv.ParseInt(strings.TrimPrefix(key, "role_title_"), 10, 32)
			if err != nil {
				continue
			}
			title := strings.TrimSpace(value)
			if title == "" {
				continue
			}
			if old, ok := names[int32(id)]; !ok || len([]rune(title)) > len([]rune(old)) {
				names[int32(id)] = title
			}
		}
	}
	return names
}

// readText res 路径式读取 + UTF-8/GBK 自适应（itemdata.LoadFile 同款）。
func readText(path string) (string, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return string(raw), nil
}

// Lookup 按称号 ID 查定义（nil 目录/未收录 ok=false）。
func (c *Catalog) Lookup(id int32) (Def, bool) {
	if c == nil {
		return Def{}, false
	}
	d, ok := c.byID[id]
	return d, ok
}

// TypeOf 称号分类；nil 目录/不在表回落 1（江湖页，server2 titleTypeFor
// 同口径）。
func (c *Catalog) TypeOf(id int32) int32 {
	if d, ok := c.Lookup(id); ok && d.Type > 0 {
		return d.Type
	}
	return 1
}

// Len 目录条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.titles)
}

// All 全量定义（GM 列举用；返回内部切片，调用方勿改）。
func (c *Catalog) All() []Def {
	if c == nil {
		return nil
	}
	return c.titles
}

// splitLines 按行迭代（\r\n/\n）。
func splitLines(s string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := strings.IndexByte(s, '\n')
			var line string
			if i < 0 {
				line, s = s, ""
			} else {
				line, s = s[:i], s[i+1:]
			}
			line = strings.TrimSuffix(line, "\r")
			if !yield(line) {
				return
			}
		}
	}
}
