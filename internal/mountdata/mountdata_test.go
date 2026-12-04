package mountdata

// mountdata_test.go 合成 UTF-8 树装载 + 部署根核对（NINEYIN_MOUNT_ROOT）。

import (
	"os"
	"path/filepath"
	"testing"
)

const sampleRide = `
//[模型id]
//MountType	坐骑类型

[9513]
ConditionID=122041
FallQuality=18
JumpQuality=7
MountName=new_MOUNT_6_009
MountType=4
MultiRide=1
OpenMountShop=1
PosInfo=0,1.68,-7
RideBuffer=buf_riding_01
RideSkillID=riding_dismount,riding_jiben,riding_chongci,riding_chongfeng
SaddleRes=obj\mount\ride_horse_0501\ride_horse_0501_02.xmod
SpeedQuality=10.5
SwimQuality=7
type=cy

[9584]
FallQuality=15
JumpQuality=5
MountName=new_MOUNT_3_001
MountType=16
RideBuffer=buf_riding_01
RideSkillID=riding_dismount
SpeedQuality=9.6
SwimQuality=5
type=zl
`

const sampleChest = `
// 玄机仙轮
[9568]
MountItem=ride_wheelchair_0101
CollectItem=baibaoxiang_key_ride_wheelchair_0101
`

func writeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "ride")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new_ride.ini"), []byte(sampleRide), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new_ride_chest.ini"), []byte(sampleChest), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoadSynthetic(t *testing.T) {
	c, err := Load(writeTree(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Count() != 2 {
		t.Fatalf("坐骑节数 %d，要 2", c.Count())
	}
	if packs := c.ArtPacks(); len(packs) != 2 || packs[0] != 9513 || packs[1] != 9584 {
		t.Fatalf("坐骑号清单 %v，要 [9513 9584]（升序）", packs)
	}
	mount, ok := c.Lookup(9513)
	if !ok {
		t.Fatal("9513 不在目录里")
	}
	if mount.MountType != 4 || mount.Name != "new_MOUNT_6_009" || mount.Kind != "cy" {
		t.Fatalf("9513 头部字段 %+v", mount)
	}
	if mount.Speed != 10.5 || mount.Jump != 7 || mount.Swim != 7 || mount.Fall != 18 {
		t.Fatalf("9513 四品质 %v %v %v %v，要 10.5/7/7/18", mount.Speed, mount.Jump, mount.Swim, mount.Fall)
	}
	if !mount.MultiRide || !mount.Shop || mount.ConditionID != 122041 {
		t.Fatalf("9513 标志位 MultiRide=%v Shop=%v ConditionID=%d", mount.MultiRide, mount.Shop, mount.ConditionID)
	}
	if mount.RideBuffer != "buf_riding_01" {
		t.Fatalf("9513 RideBuffer %q", mount.RideBuffer)
	}
	want := []string{"riding_dismount", "riding_jiben", "riding_chongci", "riding_chongfeng"}
	if len(mount.RideSkills) != len(want) {
		t.Fatalf("9513 RideSkills %v", mount.RideSkills)
	}
	for i, skill := range want {
		if mount.RideSkills[i] != skill || !mount.HasSkill(skill) {
			t.Fatalf("9513 RideSkills %v", mount.RideSkills)
		}
	}
	simple, _ := c.Lookup(9584)
	if simple.MountType != 16 || !simple.HasSkill("riding_dismount") || simple.HasSkill("riding_jiben") {
		t.Fatalf("9584 %+v", simple)
	}
	chest, ok := c.ChestOf(9568)
	if !ok || chest.MountItem != "ride_wheelchair_0101" ||
		chest.CollectItem != "baibaoxiang_key_ride_wheelchair_0101" {
		t.Fatalf("宝箱表 9568 %+v ok=%v", chest, ok)
	}
	if _, ok := c.ChestOf(9513); ok {
		t.Fatal("9513 不是宝箱坐骑")
	}
}

func TestLoadWithoutChest(t *testing.T) {
	root := writeTree(t)
	if err := os.Remove(filepath.Join(root, "share", "ride", "new_ride_chest.ini")); err != nil {
		t.Fatal(err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatalf("宝箱表缺席应降级，不报错: %v", err)
	}
	if c.Count() != 2 {
		t.Fatalf("坐骑节数 %d", c.Count())
	}
	if _, ok := c.ChestOf(9568); ok {
		t.Fatal("宝箱表缺席应查不到")
	}
}

func TestLoadMissingRoot(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("缺 new_ride.ini 应报错")
	}
}

// TestLoadRealRoot 部署根核对（NINEYIN_MOUNT_ROOT 缺根 skip）：
// 部署根 48 节、9513 四速 10.5/7/7/18、宝箱表 14 节（设计书 §三）。
func TestLoadRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_MOUNT_ROOT")
	if root == "" {
		t.Skip("NINEYIN_MOUNT_ROOT 未设，跳过部署根核对")
	}
	c, err := Load(root)
	if err != nil {
		t.Fatalf("Load(%s): %v", root, err)
	}
	if c.Count() != 48 {
		t.Errorf("部署根坐骑节数 %d，要 48（客户端树是 55——部署根旧一代，要铺）", c.Count())
	}
	mount, ok := c.Lookup(9513)
	if !ok {
		t.Fatal("9513 不在部署根目录里")
	}
	if mount.MountType != 4 || mount.Speed != 10.5 || mount.Jump != 7 || mount.Swim != 7 || mount.Fall != 18 {
		t.Errorf("9513 %+v", mount)
	}
	if len(mount.RideSkills) != 4 {
		t.Errorf("9513 RideSkills %v，要四个", mount.RideSkills)
	}
	if _, ok := c.ChestOf(9568); !ok {
		t.Error("宝箱表缺 9568")
	}
}
