// Package companiondata 江湖伙伴的档案（参考服 data/bots.json 的伙伴条目同形）。
//
// 伙伴是进程级的单例文档实体：不登录、没有角色记录，只有一份档案——名字、外观、回程点
// （场景与站位）、装备、技能、战斗数值。本仓内建参考服那一条（江湖伙伴·与子偕老，成都）；
// NINEYIN_COMPANION 指向一份 bots.json 时取其中第一条启用的覆盖（字段名与参考服一致，
// 多出来的字段忽略）。
package companiondata

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Scene 回程点所在场景。
type Scene struct {
	Config   string `json:"config"`   // ini\scene\city05_ChengDu
	Resource string `json:"resource"` // city05
	Instance string `json:"instance"` // public（私密本是 clone:<会话>:<代>）
}

// Position 站位。
type Position struct {
	X      float64 `json:"X"`
	Y      float64 `json:"Y"`
	Z      float64 `json:"Z"`
	Orient float64 `json:"Orient"`
}

// Item 一件装备（只取外观要用的三列）。
type Item struct {
	ConfigID  string `json:"ConfigID"`
	ItemType  int    `json:"ItemType"`
	EquipType string `json:"EquipType"`
}

// Equipped 穿在一个槽位上的装备。
type Equipped struct {
	Slot int  `json:"slot"`
	Item Item `json:"item"`
}

// Combat 战斗数值。
type Combat struct {
	MaxHP           int    `json:"max_hp"`
	MaxMP           int    `json:"max_mp"`
	InnerPower      string `json:"inner_power"`
	InnerPowerLevel int    `json:"inner_power_level"`
}

// Profile 一条伙伴档案。
type Profile struct {
	Key        string         `json:"key"`
	Enabled    bool           `json:"enabled"`
	ID         int            `json:"id"`
	Revision   int            `json:"revision"`
	Name       string         `json:"name"`
	Appearance []string       `json:"appearance"`
	Scene      Scene          `json:"scene"`
	Position   Position       `json:"position"`
	Equipment  []Equipped     `json:"equipment"`
	Skills     map[string]int `json:"skills"`
	Combat     Combat         `json:"combat"`
}

// Builtin 参考服 data/bots.json 的伙伴条目（2026-12 取数：revision 83）。
func Builtin() Profile {
	return Profile{
		Key:        "public-chengdu-companion-v1",
		Enabled:    true,
		ID:         1,
		Revision:   83,
		Name:       "江湖伙伴·与子偕老",
		Appearance: []string{"0"},
		Scene:      Scene{Config: `ini\scene\city05_ChengDu`, Resource: "city05", Instance: "public"},
		Position:   Position{X: 911.41376, Y: 31.192, Z: 535.3792, Orient: 1.742},
		Equipment: []Equipped{
			{Slot: 3, Item: Item{ConfigID: "cloth_60604", ItemType: 141, EquipType: "Cloth"}},
			{Slot: 4, Item: Item{ConfigID: "pants_60604", ItemType: 142, EquipType: "Pants"}},
			{Slot: 8, Item: Item{ConfigID: "shoes_60604", ItemType: 143, EquipType: "Shoes"}},
		},
		Skills: map[string]int{
			"CS_em_jdmz06": 1, "CS_jh_cqgf02": 1, "CS_jh_xfz01": 1, "CS_jh_xfz02": 1, "CS_jh_xfz03": 1,
			"CS_jh_xfz04": 1, "CS_jh_xfz05": 1, "CS_jh_xfz06": 1, "CS_jh_xfz07": 1, "CS_jz_wyjf06": 1,
			"CS_sj_syxz08": 1,
		},
		Combat: Combat{MaxHP: 1000, MaxMP: 1000, InnerPower: "ng_tm_002", InnerPowerLevel: 36},
	}
}

// Validate 档案能不能用：名字、回程点场景、站位缺一不可。
func (p Profile) Validate() error {
	if p.Name == "" {
		return errors.New("伙伴档案缺名字")
	}
	if p.Scene.Config == "" && p.Scene.Resource == "" {
		return errors.New("伙伴档案缺回程点场景")
	}
	if p.Position.X == 0 && p.Position.Y == 0 && p.Position.Z == 0 {
		return errors.New("伙伴档案缺站位")
	}
	return nil
}

// file bots.json 的外壳。
type file struct {
	Bots []Profile `json:"bots"`
}

// LoadFile 从 bots.json 取第一条启用且完整的伙伴档案。
func LoadFile(path string) (Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Profile{}, fmt.Errorf("伙伴档案 %s: %w", path, err)
	}
	for _, p := range f.Bots {
		if !p.Enabled {
			continue
		}
		if err := p.Validate(); err != nil {
			return Profile{}, fmt.Errorf("伙伴档案 %s: %w", path, err)
		}
		return p, nil
	}
	return Profile{}, fmt.Errorf("伙伴档案 %s 里没有启用的条目", path)
}
