package treasure

import (
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 常量口径（参考服 treasure_*.go 头注释；条数与数值带是参考服 2026-09-08
// 用户定稿，非官服帧）。
const (
	// ItemTypeTreasure 宝物的 ItemType（equipment.ini 宝物带）。
	ItemTypeTreasure = 146
	// 未辨识的宝物是箱（tool_item.ini script=BoxItem：ItemType 2102 GivenBoxItem /
	// 2103 BoxItem，DropID 指向开出的宝物包，如 treasure_hht_4 → treasure_31111..31159）。
	// 箱子不是宝物——入包不掷词条，开出来那件才掷。
	ItemTypeGivenBoxItem = 2102
	ItemTypeBoxItem      = 2103
	// FireWashConfigID 火浣台（精炼/洗炼/副套路的消耗材料）。
	FireWashConfigID = "gn_Procon_001"

	// AffixCount 每件宝物的属性行条数。
	AffixCount = 7
	// SkillMin / SkillMax 普通宝物的招式行条数区间。
	SkillMin = 3
	SkillMax = 5
	// jadeSkillMin / jadeSkillMax 翡翠墨玉璜（单套路）的招式行条数区间。
	jadeSkillMin = 3
	jadeSkillMax = 4
	// SkillMinValue / SkillMaxValue 「每击伤害+N」的全局随机区间（初掷）。
	SkillMinValue = 5
	SkillMaxValue = 80

	// AssignSkillRows 套路指定 / 副套路指定掷出的招式条数（不足给全部）。
	AssignSkillRows = 4
	// ValueResetCost 属性值重制一次消耗的碎银。
	ValueResetCost = 100
	// SecondTaoLuDefaultSlots 副套路槽数（tersureaddtaolu.ini 缺席时的缺省）。
	SecondTaoLuDefaultSlots = 4
	// starFallbackCap 凑不出三件套时的稀有度上限。
	starFallbackCap = 2

	// TempTypeSkill / TempTypeProp TempTersureRec 的行类型。
	TempTypeSkill = 0
	TempTypeProp  = 1

	// SkillTypeSchool / SkillTypeJiangHu 技能洗炼门类（688 sub=10 第 3 个参数）。
	SkillTypeSchool  = 0
	SkillTypeJiangHu = 1

	// FireWashPerSkillRecast 技能洗炼每次消耗火浣台。
	FireWashPerSkillRecast = 1
)

// C2S 688 子命令（客户端 custom_sender.lua）。
const (
	SubLock           = 0  // 放入表单
	SubUnlock         = 1  // 取出表单
	SubGetMaxValue    = 2  // 查询可重制最大值 → S2C 514
	SubRefresh        = 3  // 属性值重制（预览）→ 515 sub 0
	SubSave           = 4  // 属性值重制（确定）→ 515 sub 1
	SubUpgrade        = 5  // 精炼 / 升品 → 516
	SubPropLock       = 6  // 属性行锁定 → 515 sub 4
	SubPropUnlock     = 7  // 属性行解锁 → 515 sub 5
	SubLockRefresh    = 8  // 属性洗炼（预览）→ 515 sub 2
	SubSaveLockValue  = 9  // 属性洗炼（替换）→ 515 sub 7
	SubRefreshSkill   = 10 // 技能洗炼 → 515 sub 2
	SubSaveSkill      = 11 // 技能替换 → 515 sub 3
	SubRepair         = 22 // 修复（应答占位 → 515 sub 14）
	SubRecastTaolu    = 23 // 套路指定 → 515 sub 2
	SubAddTaolu       = 24 // 副套路开通 → 736
	SubSetSecondTaolu = 25 // 副套路指定 → 515 sub 15 arg 1
	SubSaveSecond     = 26 // 副套路替换 → 515 sub 15 arg 0
	SubChangeTaolu    = 27 // 副套路切换（无应答）
	SubStoreSecond    = 28 // 副套路封存 → 737
	SubRestoreSecond  = 29 // 副套路还原 → 737
	SubNorAddTaolu    = 30 // 普通副套路开通（应答占位 → 764）
	SubCopyTaolu      = 32 // 套路复制（应答占位 → 736）
	SubTargetLock     = 33 // 目标锁定（无应答）
	SubTargetUnlock   = 34 // 目标解锁（无应答）
)

// IsTreasure 宝物判定：ConfigID 前缀 treasure_ / EquipType=Treasure / ItemType=146
// 任一命中；未辨识的宝物箱（BoxItem 族 2102 / 2103，名字也是 treasure_hht_*）不算。
// 翡翠娃娃（NewTreasure，ItemType 193）是另一套系统，不算。
func IsTreasure(configID, equipType string, itemType int) bool {
	if itemType == ItemTypeGivenBoxItem || itemType == ItemTypeBoxItem {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(configID)), "treasure_") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(equipType), "treasure") {
		return true
	}
	return itemType == ItemTypeTreasure
}

// jadeTreasureName 翡翠墨玉璜的显示名（stringname.idres）。
const jadeTreasureName = "翡翠墨玉璜"

// 翡翠墨玉璜成品主区段（参考服用户定稿）。
const (
	jadeNumericMin = 31111
	jadeNumericMax = 31159
)

// IsJade 是否翡翠墨玉璜：原料 treasure_hht_4 / 数值区段 31111..31159 / 显示名。
// 只有它享受两条特殊规则（固定前两条气血+招架、技能单套路）。
func (t *Tables) IsJade(configID string) bool {
	id := strings.TrimSpace(configID)
	if id == "" {
		return false
	}
	if strings.EqualFold(id, "treasure_hht_4") {
		return true
	}
	if num, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(id), "treasure_")); err == nil {
		if num >= jadeNumericMin && num <= jadeNumericMax {
			return true
		}
	}
	return t.names[id] == jadeTreasureName
}

// TempSkillFlag TempTersureRec 第 8 列（col7）：只有副套路指定的招式行（Type=0
// 且 Flag>0）带槽号，其余一律 0——客户端两个界面用互补区间筛同一张表。
func TempSkillFlag(row rolestate.TreasureTemp) uint32 {
	if row.Type == TempTypeSkill && row.Flag > 0 {
		return uint32(row.Flag)
	}
	return 0
}

// IsMainTaoluSkillRow 技能行是否主套路行（客户端最大值/重制只处理这类）。
func IsMainTaoluSkillRow(row rolestate.TreasureSkill) bool {
	return row.SkillID == 0 && row.TaoLuType == 0
}

// MainSkillRowCount 主套路技能行条数。
func MainSkillRowCount(skills []rolestate.TreasureSkill) int32 {
	var n int32
	for _, row := range skills {
		if IsMainTaoluSkillRow(row) {
			n++
		}
	}
	return n
}
