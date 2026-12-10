package entergen

// panel_qinggong_test.go 已学轻功的属性包来源（轻功心法逐层效果进面板）：合成树
// 上按层取包、多位累加、取面缺席回零；部署根（NINEYIN_QINGGONG_ROOT）上逐技能 /
// 逐层对数据表——此前 View46 卡面的效果行读的是这几张包，面板没有这一类来源，
// 学了、升了层速度都不变。

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// qgPackTree 写一棵只有 proppack 的树并装成进程级缺省包集（清理时还原）。
func qgPackTree(t *testing.T, proppack string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "share", "modifypack", "proppack.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(proppack), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks, prevFn := modifypack.Default(), qingGongPacks.Load()
	t.Cleanup(func() {
		modifypack.SetDefault(prevPacks)
		qingGongPacks.Store(prevFn)
	})
	modifypack.SetDefault(packs)
}

// qgSlot 面板某加成位的值。
func qgSlot(sources []QingGongPackSource, name string) float64 {
	SetQingGongPacks(func(rolestate.RoleState) []QingGongPackSource { return sources })
	return PanelOf(rolestate.RoleState{}, rolestate.NeiGongBook{}).Snapshot().Slot(name)
}

func TestPanelQingGongPacks(t *testing.T) {
	qgPackTree(t, ""+
		"[88001]\nr=,SndJumpSpeedAdd,1,0\n"+
		"[88002]\nr=,SndJumpSpeedAdd,1.5,0\n"+
		"[88003]\nr=,SndJumpSpeedAdd,2,0\nr=,RunSpeedAdd,0.2,0\n"+
		"[88011]\nr=,JumpSpeedAdd,1.2,0\nr=,AirRushSpeedAdd,0.5,0\n")
	if got := qgSlot([]QingGongPackSource{{ID: "QG_T_01", Packs: []string{"88001"}}}, "SndJumpSpeedAdd"); got != 1 {
		t.Fatalf("1 层 SndJumpSpeedAdd = %v, want 1", got)
	}
	// 升层换包：取值跟着层走。
	if got := qgSlot([]QingGongPackSource{{ID: "QG_T_01", Packs: []string{"88002"}}}, "SndJumpSpeedAdd"); got != 1.5 {
		t.Fatalf("2 层 SndJumpSpeedAdd = %v, want 1.5", got)
	}
	// 一层多包：两位都落。
	if got := qgSlot([]QingGongPackSource{{ID: "QG_T_01", Packs: []string{"88003"}}}, "RunSpeedAdd"); got != 0.2 {
		t.Fatalf("3 层 RunSpeedAdd = %v, want 0.2", got)
	}
	// 多个技能各是各的来源，加成位相加。
	sources := []QingGongPackSource{{ID: "QG_T_01", Packs: []string{"88003"}}, {ID: "QG_T_02", Packs: []string{"88011"}}}
	if got := qgSlot(sources, "JumpSpeedAdd"); got != 1.2 {
		t.Fatalf("JumpSpeedAdd = %v, want 1.2", got)
	}
	if got := qgSlot(sources, "AirRushSpeedAdd"); got != 0.5 {
		t.Fatalf("AirRushSpeedAdd = %v, want 0.5", got)
	}
	// 同一包重复引用按次数累加。
	if got := qgSlot([]QingGongPackSource{{ID: "QG_T_01", Packs: []string{"88001", "88001"}}}, "SndJumpSpeedAdd"); got != 2 {
		t.Fatalf("重复引用 SndJumpSpeedAdd = %v, want 2", got)
	}
	// 包集里查不到的包跳过，不废整张来源。
	if got := qgSlot([]QingGongPackSource{{ID: "QG_T_01", Packs: []string{"99999", "88001"}}}, "SndJumpSpeedAdd"); got != 1 {
		t.Fatalf("查不到的包应跳过: SndJumpSpeedAdd = %v, want 1", got)
	}
	// 没学（取面给空）/ 取面撤销：回零。
	if got := qgSlot(nil, "SndJumpSpeedAdd"); got != 0 {
		t.Fatalf("没学应回零: SndJumpSpeedAdd = %v", got)
	}
	SetQingGongPacks(nil)
	if got := PanelOf(rolestate.RoleState{}, rolestate.NeiGongBook{}).Snapshot().Slot("JumpSpeedAdd"); got != 0 {
		t.Fatalf("取面撤销应回零: JumpSpeedAdd = %v", got)
	}
}

// TestPanelQingGongPacksRealRoot 部署根核对：逐技能、逐层、逐行——该层属性包里的每条
// 直加行，面板对应位恰好等于行的值（只有这一个技能在学时）；五个可修炼心法满层与
// 秘策的高阶池上限对数据表。真实树里解析不了的属性名只有 DropHeightAdd（官服属性
// 表没有，客户端本地量），多出别的名字要过目。
func TestPanelQingGongPacksRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	if root == "" {
		t.Skip("NINEYIN_QINGGONG_ROOT 未设置")
	}
	set, err := qinggong.LoadAll(root)
	if err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks, prevFn := modifypack.Default(), qingGongPacks.Load()
	t.Cleanup(func() {
		modifypack.SetDefault(prevPacks)
		qingGongPacks.Store(prevFn)
	})
	modifypack.SetDefault(packs)

	learned := func(id string, level int32) {
		skill, ok := set.Skill(id)
		if !ok {
			t.Fatalf("%s 应在目录", id)
		}
		SetQingGongPacks(func(rolestate.RoleState) []QingGongPackSource {
			return []QingGongPackSource{{ID: id, Packs: skill.ModifyPacksAt(level).Prop}}
		})
	}
	for _, skill := range set.Skills.All() {
		for _, level := range skill.Levels {
			var rows []modifypack.Row
			for _, pid := range level.Prop {
				pack, found := packs.Prop(pid)
				if !found {
					t.Errorf("%s L%d 的属性包 %s 不在 proppack", skill.ID, level.Level, pid)
					continue
				}
				rows = append(rows, pack.Rows...)
			}
			for _, row := range rows {
				if row.Mode != modifypack.ModeAdd || row.Expr != nil || row.Cond != "" {
					continue // 非直加行另有通路（百分比 / 公式 / 条件），这里只对直加
				}
				if _, ok := attrdef.Resolve(row.Prop); !ok {
					if row.Prop != "DropHeightAdd" {
						t.Errorf("%s L%d 包行 %s：属性表里没有这个名字，要过目", skill.ID, level.Level, row.Prop)
					}
					continue
				}
				learned(skill.ID, level.Level)
				if got := PanelOf(rolestate.RoleState{}, rolestate.NeiGongBook{}).Snapshot().Slot(row.Prop); math.Abs(got-row.Value) > 1e-9 {
					t.Errorf("%s L%d 包行 %s=%v，面板 = %v", skill.ID, level.Level, row.Prop, row.Value, got)
				}
			}
		}
	}
	// 满层锚点。
	for _, want := range []struct {
		id, prop string
		level    int32
		want     float64
	}{
		{"QG_JH_02_001", "DriftSpeedAdd", 5, 2.5},
		{"QG_JH_03_001", "DriftJumpSpeedAdd", 5, 3},
		{"QG_JH_04_001", "SndJumpSpeedAdd", 5, 3},
		{"QG_JH_05_001", "ThdJumpSpeedAdd", 5, 3},
		{"QG_JH_06_001", "AirRushDistAdd", 5, 5},
		{"QG_JH_gjskill_001", "MaxGJQingGongPointAdd", 5, 100},
	} {
		learned(want.id, want.level)
		if got := PanelOf(rolestate.RoleState{}, rolestate.NeiGongBook{}).Snapshot().Slot(want.prop); got != want.want {
			t.Errorf("%s L%d %s = %v, want %v", want.id, want.level, want.prop, got, want.want)
		}
	}
}
