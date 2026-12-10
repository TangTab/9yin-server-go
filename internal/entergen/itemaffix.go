// itemaffix.go 装备实例词条的 0x11 记录行（物品行 target=1 方言）。
//
// 词条对客户端是双通道：行属性 PropBuilt（"1,id;"/"2,id;" 串，tooltip 文案）
// 之外，每个词条还要在物品行上挂一条 ModifyPack 记录行——objectID=线视图、
// ownerID=背包/装备槽位、target=1（区别于玩家对象记录的 target=0）。形态取
// 自参考服（9yin-go-server2）真机跑通的 item_records：每条一行、行号 0、
// 单列 uint32 包 id，**倒序发射**（SERVER_RECORD_ADD 是插行 0 语义，倒序发
// 完内存序与源表序一致）。官服帧无样本（设计书 Q-E9 同源风险，真机核对）。
package entergen

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// SpecialWeaponPacks 特殊武器（镇派兵器 / 倚天剑——词条按角色实力等级分档）的模板面：
// Props 是 @PropModifyPackRec、Skills 是 @SkillModifyPackRec（源表序），EffectPack
// 是模板的 EffectPackID（0＝没有）。
type SpecialWeaponPacks struct {
	Props, Skills []string
	EffectPack    int
}

// SpecialWeaponPacksFunc 特殊武器的判定与模板包取面：宿主按数据认（模板的属性包里
// 有一个每一行都按实力等级分档的包——fssoloworld/specialweapon.go）。ok=false＝不是
// 特殊武器。
type SpecialWeaponPacksFunc func(configID string) (SpecialWeaponPacks, bool)

var specialWeaponPacks atomic.Pointer[SpecialWeaponPacksFunc]

// SetSpecialWeaponPacks 登记特殊武器模板包取面（nil＝撤销）。登记后，实例没有词条
// 的特殊武器行：模板包走与实例词条同一条记录行通道（PropModifyPackRec /
// SkillModifyPackRec，官服方言——官服装备行的词条只有这一条通道、不发 PropBuilt），
// 行上带模板的 EffectPackID（与 PropBuilt 互斥）。
func SetSpecialWeaponPacks(fn SpecialWeaponPacksFunc) {
	if fn == nil {
		specialWeaponPacks.Store(nil)
		return
	}
	specialWeaponPacks.Store(&fn)
}

// specialWeaponPacksOf 一件物品是不是特殊武器、模板包是什么；没登记 / 不是 → false。
func specialWeaponPacksOf(configID string) (SpecialWeaponPacks, bool) {
	fn := specialWeaponPacks.Load()
	if fn == nil {
		return SpecialWeaponPacks{}, false
	}
	return (*fn)(configID)
}

// recordPropModifyPack / recordSkillModifyPack 属性/招式词条记录行索引
// （schema 走 0x0A 全表自足，RuleModifyPack 单列 DWORD）。
var (
	recordPropModifyPack  = clientdata.MustRecordIndexByName("PropModifyPackRec")
	recordSkillModifyPack = clientdata.MustRecordIndexByName("SkillModifyPackRec")
)

// ItemAffixRecordFrames 一件物品的词条记录行集：属性词条逐条 PropModifyPackRec、
// 招式词条逐条 SkillModifyPackRec（都倒序发射）。objectID=线视图（装备页 121）、
// ownerID=槽位。空词条返回空集。入包/穿脱后紧跟行帧（0x18）补发。特殊武器的模板包
// （实例没有词条时）也走这里。
func ItemAffixRecordFrames(objectID uint32, slot uint16, props, skills []string) ([][]byte, error) {
	var frames [][]byte
	emit := func(record uint16, ids []string) error {
		// 倒序：记录行加是插行 0，倒序发完行序与 ids 一致。
		for i := len(ids) - 1; i >= 0; i-- {
			id, err := parseAffixPackID(ids[i])
			if err != nil {
				return err
			}
			frame, err := RecordAddCellsTargetFrame(1, objectID, uint32(slot), record, []RecordCell{RecordInt(id)})
			if err != nil {
				return err
			}
			frames = append(frames, frame)
		}
		return nil
	}
	if err := emit(recordPropModifyPack, props); err != nil {
		return nil, err
	}
	if err := emit(recordSkillModifyPack, skills); err != nil {
		return nil, err
	}
	return frames, nil
}

// parseAffixPackID 词条串里的包 id（ItemTraits.Props/Skills 元素是十进制串）。
func parseAffixPackID(id string) (uint32, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(id), 10, 32)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("entergen: 词条包 id 非十进制正整数: %q", id)
	}
	return uint32(v), nil
}
