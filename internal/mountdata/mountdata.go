// Package mountdata 新坐骑（NewRide）目录：share/ride/new_ride.ini 的坐骑
// 定义（四项品质 / 坐骑类型 / 骑乘 buff / 骑术技能清单 / 召唤条件）与
// new_ride_chest.ini 的宝箱表（CollectItem → MountItem）。
//
// 数据源（运行期读真实树，不落产物；设计书 docs/combat/坐骑系统模型设计书.md §三）：
//
//	<root>/share/ride/new_ride.ini       [坐骑号] MountType/ConditionID/MountName/
//	                                    SpeedQuality/JumpQuality/SwimQuality/FallQuality/
//	                                    MultiRide/RideBuffer/RideSkillID/SaddleRes/
//	                                    OpenMountShop/type
//	<root>/share/ride/new_ride_chest.ini [坐骑号] MountItem/CollectItem（宝箱坐骑）
//
// 坐骑号＝道具 ArtPack（share/item/tool_item.ini 的 IsNewRideItem=1 件）；
// 模型路径在 itemartstatic.ini（equipdata.Catalog.Look 已读，这里不重复）。
// 部署根的 new_ride.ini 比客户端树旧一代（缺 9506 与 9657–9668 七节）——
// 目录里查不到的坐骑号按「数据缺席」处理，不臆造。
package mountdata

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Permanent 永久坐骑的天数约定值（客户端 ride_util VALID_TIME_PERMANENT 同源）。
const Permanent int32 = -99

// Mount new_ride.ini 的一节：一头坐骑。
type Mount struct {
	ArtPack int32 // 节名（道具 ArtPack / NewRideRec 列 0）
	// MountType 坐骑类型（上马 CurRiderType 的值；客户端按它取坐骑页分组与
	// 预览镜头）。
	MountType int32
	// ConditionID 召唤条件（condition.ini 的条件号；部署根 condition.ini 里
	// 122041 一族不存在——数据缺席，服务端不做这道闸）。
	ConditionID int32
	// Name MountName（m1 提示与坐骑页显示名取这个文案键）。
	Name string
	// Speed/Jump/Swim/Fall 四项品质：上马帧组的四个 Mount*Speed 属性值。
	Speed float32
	Jump  float32
	Swim  float32
	Fall  float32
	// MultiRide 双人坐骑（本期不做双人，只保留标志）。
	MultiRide bool
	// RideBuffer 骑乘 buff（buf_riding_01 / _diao / _gui；上马挂的骑乘态）。
	RideBuffer string
	// RideSkills 骑术技能清单（RideSkillID 逗号拆；m961 只受理清单内的技能）。
	RideSkills []string
	// SaddleRes 马鞍模型（官服对本人从不下发，保留不读）。
	SaddleRes string
	// Shop OpenMountShop=1（坐骑页「购买」按钮）。
	Shop bool
	// Kind type 列（ht/cy/sm/xd/zl：坐骑页背景图）。
	Kind string
}

// Chest new_ride_chest.ini 的一节：宝箱坐骑（C2S 266 子令 3）。
type Chest struct {
	ArtPack     int32
	MountItem   string // 激活用的坐骑道具（读它的 ValidTime 定天数）
	CollectItem string // 消耗的钥匙 / 凭证
}

// Catalog 坐骑目录。
type Catalog struct {
	root  string
	byID  map[int32]Mount
	order []int32
	chest map[int32]Chest
}

// Load 读 <root>/share/ride/new_ride.ini 与 new_ride_chest.ini（宝箱表缺席
// 降级为空表，不阻塞目录）。
func Load(root string) (*Catalog, error) {
	data, err := sharedata.ReadTextFile(filepath.Join(root, "share", "ride", "new_ride.ini"))
	if err != nil {
		return nil, fmt.Errorf("mountdata: 读 share/ride/new_ride.ini: %w", err)
	}
	c := &Catalog{root: root, byID: map[int32]Mount{}, chest: map[int32]Chest{}}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		art, err := strconv.Atoi(strings.TrimSpace(section))
		if err != nil || art <= 0 {
			return nil // 头注释 / 非坐骑节
		}
		mount, ok := c.byID[int32(art)]
		if !ok {
			mount = Mount{ArtPack: int32(art)}
			c.byID[int32(art)] = mount
			c.order = append(c.order, int32(art))
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "MountType":
			mount.MountType = atoi(value)
		case "ConditionID":
			mount.ConditionID = atoi(value)
		case "MountName":
			mount.Name = value
		case "SpeedQuality":
			mount.Speed = atof(value)
		case "JumpQuality":
			mount.Jump = atof(value)
		case "SwimQuality":
			mount.Swim = atof(value)
		case "FallQuality":
			mount.Fall = atof(value)
		case "MultiRide":
			mount.MultiRide = atoi(value) == 1
		case "RideBuffer":
			mount.RideBuffer = value
		case "RideSkillID":
			mount.RideSkills = splitList(value)
		case "SaddleRes":
			mount.SaddleRes = value
		case "OpenMountShop":
			mount.Shop = atoi(value) == 1
		case "type":
			mount.Kind = value
		}
		c.byID[int32(art)] = mount
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("mountdata: share/ride/new_ride.ini: %w", err)
	}
	if len(c.byID) == 0 {
		return nil, fmt.Errorf("mountdata: %s 的 share/ride/new_ride.ini 没有坐骑节", root)
	}
	chestData, err := sharedata.ReadTextFile(filepath.Join(root, "share", "ride", "new_ride_chest.ini"))
	if err != nil {
		return c, nil // 宝箱表缺席：空表降级
	}
	_ = fskit.ParseItems(chestData, func(section, key, value string) error {
		art, err := strconv.Atoi(strings.TrimSpace(section))
		if err != nil || art <= 0 {
			return nil
		}
		entry := c.chest[int32(art)]
		entry.ArtPack = int32(art)
		switch strings.TrimSpace(key) {
		case "MountItem":
			entry.MountItem = strings.TrimSpace(value)
		case "CollectItem":
			entry.CollectItem = strings.TrimSpace(value)
		}
		c.chest[int32(art)] = entry
		return nil
	})
	return c, nil
}

// Source 数据根。
func (c *Catalog) Source() string {
	if c == nil {
		return ""
	}
	return c.root
}

// Count 坐骑节数。
func (c *Catalog) Count() int {
	if c == nil {
		return 0
	}
	return len(c.byID)
}

// ArtPacks 坐骑号清单（数值升序——NewRideRec 行序＝切片序的稳定口径）。
func (c *Catalog) ArtPacks() []int32 {
	if c == nil {
		return nil
	}
	out := append([]int32(nil), c.order...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Lookup 按坐骑号取定义。
func (c *Catalog) Lookup(artPack int32) (Mount, bool) {
	if c == nil {
		return Mount{}, false
	}
	mount, ok := c.byID[artPack]
	return mount, ok
}

// ChestOf 宝箱坐骑表。
func (c *Catalog) ChestOf(artPack int32) (Chest, bool) {
	if c == nil {
		return Chest{}, false
	}
	entry, ok := c.chest[artPack]
	return entry, ok
}

// HasSkill 技能是否在这头坐骑的骑术清单里。
func (m Mount) HasSkill(skill string) bool {
	for _, id := range m.RideSkills {
		if id == skill {
			return true
		}
	}
	return false
}

// ---- 小工具 ----

func atoi(s string) int32 {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return int32(n)
}

func atof(s string) float32 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
	if err != nil {
		return 0
	}
	return float32(f)
}

// splitList 逗号清单（宽容空白）。
func splitList(value string) []string {
	var out []string
	for _, tok := range strings.Split(value, ",") {
		if tok = strings.TrimSpace(tok); tok != "" {
			out = append(out, tok)
		}
	}
	return out
}
