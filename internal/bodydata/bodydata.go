package bodydata

// bodydata.go 小体格目录：share/rule/body_item.ini 与 share/rule/player_body.ini。
//
//	body_item.ini    [物品 configID]
//	    UseType=   1 维持体型 / 2 buff 体型 / 3 恢复体型
//	    Buff=      （buff 体型的 buff 号；本仓不做）
//	    BodyType=  3 萝莉 / 4 正太 / 5 御姐 / 6 壮汉
//	    Add=       体型改变数值（体型值往下减，越小越小）
//	player_body.ini  [体型号]
//	    Scale=     体型缩放比例（3 / 4＝0.75）
//	    Decay=     体型 size 衰减
//	    BornHat / BornCloth   出生头盔 / 衣服模型
//	    Action=    动作文件
//	    CurAnim / RevAnim     变身动作（常态→当前 / 当前→常态）
//	    Time=      变形时间（秒）
//	    FaceID=    脸型（必须从 51 开始）
//
// 散文件与 rep 层经 internal/mpq/res 路径式读取（weatherdata 同款：合法 UTF-8
// 直通，否则 GB18030 转码）。目录 nil 安全——缩放表缺席时 3 / 4 体型按内建
// 0.75，其余 1。

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 两张表在数据根下的相对路径。
const (
	BodyItemFile  = "share/rule/body_item.ini"
	BodyTableFile = "share/rule/player_body.ini"
)

// UseType（body_item.ini）。
const (
	UseTypeMaintain int32 = 1 // 维持体型：把体型变成 BodyType、体型值减 Add
	UseTypeBuff     int32 = 2 // buff 体型（本仓不做）
	UseTypeRestore  int32 = 3 // 恢复体型：回常服体型
)

// 常服 / 特殊体型号。
const (
	TypeFemale     int32 = 1 // 女（常服）
	TypeMale       int32 = 2 // 男（常服）
	TypeLoli       int32 = 3 // 萝莉
	TypeShota      int32 = 4 // 正太
	TypeMature     int32 = 5 // 御姐
	TypeBurly      int32 = 6 // 壮汉
	SizeFloor            = -100
	SizeDefaultAdd       = 10
)

// Item 一条体型药定义。
type Item struct {
	ConfigID string
	UseType  int32
	BodyType int32
	Add      int32
}

// Body 一种体型的表现参数（player_body.ini）。
type Body struct {
	Type      int32
	Scale     float32
	Decay     int32
	BornHat   string
	BornCloth string
	Action    string
	CurAnim   string
	RevAnim   string
	Time      float32
	FaceID    int32
}

// Catalog 小体格目录（装载一次，进程生命周期只读；nil 安全）。
type Catalog struct {
	items  map[string]Item
	bodies map[int32]Body
	Root   string
	// Missing 两张表各在不在（诊断面）。
	MissingItems  bool
	MissingBodies bool
}

// builtinScales 缩放表缺席时的兜底（参考服 body_size.go 同值）。
var builtinScales = map[int32]float32{TypeLoli: 0.75, TypeShota: 0.75}

// LoadRoot 数据根装载。表缺席不报错——体型药不可用 / 缩放走内建（表现层功能，
// 缺表不该挡启动）。
func LoadRoot(root string) *Catalog {
	c := &Catalog{Root: root}
	c.items = loadItems(readTable(root, BodyItemFile, &c.MissingItems))
	c.bodies = loadBodies(readTable(root, BodyTableFile, &c.MissingBodies))
	return c
}

// readTable 读一张表并转成 UTF-8（root 空或读不到置 missing）。
func readTable(root, name string, missing *bool) []byte {
	if strings.TrimSpace(root) == "" {
		*missing = true
		return nil
	}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		*missing = true
		return nil
	}
	if !utf8.Valid(raw) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); derr == nil {
			raw = decoded
		}
	}
	return raw
}

// loadItems 解析 body_item.ini。
func loadItems(data []byte) map[string]Item {
	items := map[string]Item{}
	for _, section := range fskit.ParseSections(data) {
		if section.Name == "" {
			continue
		}
		if _, dup := items[strings.ToLower(section.Name)]; dup {
			continue // 同名重复节只认首见（官方 CIniFile 口径）
		}
		item := Item{ConfigID: section.Name}
		for i, key := range section.Keys {
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "usetype":
				item.UseType = atoi32(section.Values[i])
			case "bodytype":
				item.BodyType = atoi32(section.Values[i])
			case "add":
				item.Add = atoi32(section.Values[i])
			}
		}
		items[strings.ToLower(section.Name)] = item
	}
	return items
}

// loadBodies 解析 player_body.ini（节名＝体型号）。
func loadBodies(data []byte) map[int32]Body {
	bodies := map[int32]Body{}
	for _, section := range fskit.ParseSections(data) {
		typ, err := strconv.Atoi(strings.TrimSpace(section.Name))
		if err != nil {
			continue
		}
		if _, dup := bodies[int32(typ)]; dup {
			continue
		}
		body := Body{Type: int32(typ), Scale: 1}
		for i, key := range section.Keys {
			value := strings.TrimSpace(section.Values[i])
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "scale":
				if v, err := strconv.ParseFloat(value, 32); err == nil && v > 0 {
					body.Scale = float32(v)
				}
			case "decay":
				body.Decay = atoi32(value)
			case "bornhat":
				body.BornHat = value
			case "borncloth":
				body.BornCloth = value
			case "action":
				body.Action = value
			case "curanim":
				body.CurAnim = value
			case "revanim":
				body.RevAnim = value
			case "time":
				if v, err := strconv.ParseFloat(value, 32); err == nil {
					body.Time = float32(v)
				}
			case "faceid":
				body.FaceID = atoi32(value)
			}
		}
		bodies[int32(typ)] = body
	}
	return bodies
}

// atoi32 十进制整数（非法按 0）。
func atoi32(value string) int32 {
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return int32(n)
}

// Item 按物品 configID 取体型药（大小写不敏感；nil 目录 / 非体型药 ok=false）。
func (c *Catalog) Item(configID string) (Item, bool) {
	if c == nil {
		return Item{}, false
	}
	item, ok := c.items[strings.ToLower(strings.TrimSpace(configID))]
	return item, ok
}

// Items 全部体型药（configID 升序；GM 列举用）。
func (c *Catalog) Items() []Item {
	if c == nil {
		return nil
	}
	out := make([]Item, 0, len(c.items))
	for _, item := range c.items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConfigID < out[j].ConfigID })
	return out
}

// Body 某体型号的表现参数（表里没有的体型：Scale 走内建兜底、其余零值）。
func (c *Catalog) Body(bodyType int32) Body {
	if c == nil {
		return Body{Type: bodyType, Scale: builtinScale(bodyType)}
	}
	if body, ok := c.bodies[bodyType]; ok {
		return body
	}
	return Body{Type: bodyType, Scale: builtinScale(bodyType)}
}

// Scale 某体型的缩放（player_body.ini；缺席时 3 / 4 按 0.75、其余 1）。
func (c *Catalog) Scale(bodyType int32) float32 {
	return c.Body(bodyType).Scale
}

// builtinScale 缩放表缺席时的兜底。
func builtinScale(bodyType int32) float32 {
	if scale, ok := builtinScales[bodyType]; ok {
		return scale
	}
	return 1
}

// Len 体型药条数。
func (c *Catalog) Len() int {
	if c == nil {
		return 0
	}
	return len(c.items)
}

// NormalType 常服体型号（按性别：女 1 / 男 2）。
func NormalType(sex byte) int32 {
	if sex == 1 {
		return TypeFemale
	}
	return TypeMale
}

// CompatibleWithSex 体型号与性别配不配（奇数女 / 偶数男）。
func CompatibleWithSex(bodyType int32, sex byte) bool {
	if bodyType < TypeFemale || bodyType > TypeBurly {
		return false
	}
	if sex == 1 {
		return bodyType%2 == 1
	}
	return bodyType%2 == 0
}

// Juvenile 是不是小体格（萝莉 / 正太）。
func Juvenile(bodyType int32) bool {
	return bodyType == TypeLoli || bodyType == TypeShota
}

// NewSuitConfig 小体格的新体型套装件（装备槽 40 NewSuit）：萝莉 s_jianghu_1_g /
// 正太 s_jianghu_1_b；其余体型没有。
func NewSuitConfig(bodyType int32) string {
	switch bodyType {
	case TypeLoli:
		return "s_jianghu_1_g"
	case TypeShota:
		return "s_jianghu_1_b"
	}
	return ""
}
