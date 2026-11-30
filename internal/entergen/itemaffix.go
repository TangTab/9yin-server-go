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

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// recordPropModifyPack / recordSkillModifyPack 属性/招式词条记录行索引
// （schema 走 0x0A 全表自足，RuleModifyPack 单列 DWORD）。
var (
	recordPropModifyPack  = clientdata.MustRecordIndexByName("PropModifyPackRec")
	recordSkillModifyPack = clientdata.MustRecordIndexByName("SkillModifyPackRec")
)

// ItemAffixRecordFrames 一件物品的词条记录行集：属性词条逐条 PropModifyPackRec、
// 招式词条逐条 SkillModifyPackRec（都倒序发射）。objectID=线视图（装备页 121）、
// ownerID=槽位。空词条返回空集。入包/穿脱后紧跟行帧（0x18）补发。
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
