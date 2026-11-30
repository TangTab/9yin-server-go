package fssoloworld

// equiplook_test.go 外观按外观数据下发的宿主端到端：穿 / 脱武器与帽子时 op10 外观帧里的
// Weapon / ActionSet / Hat（装备系统模型设计书 E5；真实 share 树）。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestWearAppearanceFromLooks 穿上新手木刀：外观帧 Weapon=外观行的模型、ActionSet=
// 外观行的动作集；脱下：Weapon 清空、ActionSet 回 1h。帽子有真实帽模型时推 Hat。
func TestWearAppearanceFromLooks(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Sex = 1
	pl.roleState.Equips = rolestate.StarterEquips(1, "ROLE", 1000)
	s.markPanelSynced(pl)
	give := func(configID, equipType string, slot int) rolestate.BagItem {
		item, _, err := s.grantBagItem(pl, configID, 1, 2)
		if err != nil {
			t.Fatalf("发放 %s: %v", configID, err)
		}
		if item.EquipType == "" {
			item.EquipType = equipType
			for i := range pl.roleState.BagItems {
				if pl.roleState.BagItems[i].UID == item.UID {
					pl.roleState.BagItems[i].EquipType = equipType
				}
			}
		}
		buffText(f)
		return item
	}
	// 新手木刀（外观行：模型 blade_00013、动作集 1h）。
	blade := give("blade_10101", "Weapon", 22)
	s.moveEquip(pl, int32(entergen.BagWireViewOf(blade.ViewID)), int32(blade.Slot), 0)
	got := strings.Join(buffText(f), " | ")
	if !strings.Contains(got, "me:Weapon=blade_00013") || !strings.Contains(got, "me:ActionSet=1h") {
		t.Fatalf("穿上新手刀的外观帧 = %v", got)
	}
	if !strings.Contains(got, "me:PhyDef=18") && !strings.Contains(got, "me:MinMeleeDamage=21") {
		t.Errorf("穿刀应推武器区间（基线 20 + 直列 1）: %v", got)
	}
	s.moveUnequip(pl, 22, 121, 7)
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:Weapon=") || strings.Contains(got, "me:Weapon=blade") {
		t.Errorf("脱下武器应清 Weapon: %v", got)
	}
	// 帽子：真实帽模型（helmet_60501 要穿戴条件，这里只验外观取面）。
	pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 1, ConfigID: "helmet_60501", EquipType: "Hat"})
	if got := entergen.EquipSlotModel(&pl.roleState, 1); !strings.Contains(got, "b_FBhelmet020") {
		t.Errorf("帽模型 = %q, want FBhelmet020", got)
	}
}
