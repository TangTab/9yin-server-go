package companiondata

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 内建档案＝参考服 data/bots.json 的伙伴条目：名字 / 回程点 / 装备 / 战斗数值。
func TestBuiltinProfile(t *testing.T) {
	p := Builtin()
	if err := p.Validate(); err != nil {
		t.Fatalf("内建档案不可用: %v", err)
	}
	if p.Key != "public-chengdu-companion-v1" || !p.Enabled || p.ID != 1 || p.Name != "江湖伙伴·与子偕老" {
		t.Errorf("标识 / 名字不对: %+v", p)
	}
	if p.Scene.Config != `ini\scene\city05_ChengDu` || p.Scene.Resource != "city05" || p.Scene.Instance != "public" {
		t.Errorf("回程点场景不对: %+v", p.Scene)
	}
	if p.Position.X != 911.41376 || p.Position.Y != 31.192 || p.Position.Z != 535.3792 || p.Position.Orient != 1.742 {
		t.Errorf("站位不对: %+v", p.Position)
	}
	want := []Equipped{
		{Slot: 3, Item: Item{ConfigID: "cloth_60604", ItemType: 141, EquipType: "Cloth"}},
		{Slot: 4, Item: Item{ConfigID: "pants_60604", ItemType: 142, EquipType: "Pants"}},
		{Slot: 8, Item: Item{ConfigID: "shoes_60604", ItemType: 143, EquipType: "Shoes"}},
	}
	if len(p.Equipment) != len(want) {
		t.Fatalf("装备件数 = %d, want %d", len(p.Equipment), len(want))
	}
	for i, w := range want {
		if p.Equipment[i] != w {
			t.Errorf("装备 %d = %+v, want %+v", i, p.Equipment[i], w)
		}
	}
	if p.Combat != (Combat{MaxHP: 1000, MaxMP: 1000, InnerPower: "ng_tm_002", InnerPowerLevel: 36}) {
		t.Errorf("战斗数值不对: %+v", p.Combat)
	}
	if len(p.Skills) != 11 || p.Skills["CS_jh_xfz01"] != 1 || p.Skills["CS_em_jdmz06"] != 1 {
		t.Errorf("技能表不对: %v", p.Skills)
	}
}

// LoadFile：字段名与参考服 bots.json 一致、取第一条启用的、多出来的字段忽略。
func TestLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bots.json")
	text := `{"revision": 9, "bots": [
		{"key": "off", "enabled": false, "name": "停用的", "position": {"X": 1, "Y": 2, "Z": 3}},
		{"key": "k", "enabled": true, "id": 7, "revision": 2, "name": "小青", "appearance": ["0", "1"],
		 "scene": {"config": "ini\\scene\\city05_ChengDu", "resource": "city05", "instance": "public"},
		 "position": {"X": 1.5, "Y": 2, "Z": 3.25, "Orient": 0.5},
		 "equipment": [{"slot": 3, "item": {"ConfigID": "cloth_1", "ItemType": 141, "EquipType": "Cloth", "seq": 9}}],
		 "skills": {"CS_a": 2}, "combat": {"max_hp": 120, "max_mp": 80, "inner_power": "ng_tm_001", "inner_power_level": 3},
		 "extra": "忽略"},
		{"key": "later", "enabled": true, "name": "排后面的"}
	]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "k" || p.ID != 7 || p.Revision != 2 || p.Name != "小青" || len(p.Appearance) != 2 {
		t.Errorf("取到的不是第一条启用的: %+v", p)
	}
	if p.Scene != (Scene{Config: `ini\scene\city05_ChengDu`, Resource: "city05", Instance: "public"}) {
		t.Errorf("场景: %+v", p.Scene)
	}
	if p.Position != (Position{X: 1.5, Y: 2, Z: 3.25, Orient: 0.5}) {
		t.Errorf("站位: %+v", p.Position)
	}
	if len(p.Equipment) != 1 || p.Equipment[0].Slot != 3 || p.Equipment[0].Item.ConfigID != "cloth_1" ||
		p.Equipment[0].Item.ItemType != 141 || p.Equipment[0].Item.EquipType != "Cloth" {
		t.Errorf("装备: %+v", p.Equipment)
	}
	if p.Skills["CS_a"] != 2 || p.Combat.MaxHP != 120 || p.Combat.MaxMP != 80 ||
		p.Combat.InnerPower != "ng_tm_001" || p.Combat.InnerPowerLevel != 3 {
		t.Errorf("技能 / 战斗数值: %v %+v", p.Skills, p.Combat)
	}
}

// 读不出来的几路：文件缺、不是 JSON、没有启用的、启用的那条不完整。
func TestLoadFileRejects(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, err := LoadFile(filepath.Join(dir, "none.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("文件缺: err = %v, want ErrNotExist", err)
	}
	for _, c := range []struct{ name, path, want string }{
		{"不是 JSON", write("bad.json", "{bots:"), "invalid character"},
		{"没有启用的", write("off.json", `{"bots":[{"key":"a","enabled":false,"name":"甲"}]}`), "没有启用的条目"},
		{"启用的不完整", write("hole.json", `{"bots":[{"key":"b","enabled":true,"name":"乙"}]}`), "缺回程点场景"},
	} {
		if _, err := LoadFile(c.path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want 含 %q", c.name, err, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := Builtin()
	if err := ok.Validate(); err != nil {
		t.Fatalf("内建档案: %v", err)
	}
	if err := (Profile{Scene: ok.Scene, Position: ok.Position}).Validate(); err == nil ||
		err.Error() != "伙伴档案缺名字" {
		t.Errorf("缺名字: %v", err)
	}
	if err := (Profile{Name: "甲", Position: ok.Position}).Validate(); err == nil ||
		err.Error() != "伙伴档案缺回程点场景" {
		t.Errorf("缺场景: %v", err)
	}
	if err := (Profile{Name: "甲", Scene: ok.Scene}).Validate(); err == nil ||
		err.Error() != "伙伴档案缺站位" {
		t.Errorf("缺站位: %v", err)
	}
	// 只有 resource 短名的场景也算有（解析时按短名找目录）。
	short := Profile{Name: "甲", Scene: Scene{Resource: "city05"}, Position: ok.Position}
	if err := short.Validate(); err != nil {
		t.Errorf("短名场景: %v", err)
	}
}
