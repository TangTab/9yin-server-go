package entergen

// vipframes.go 名俊/精修（vip_info_rec）与梳妆阁套装槽（blend_collect_suit）
// 的记录行帧。
//
// 官方 0x0A 表（internal/clientdata/official_record_table.bin）：
//
//	vip_info_rec         下标 41，7 列 [1 1 4 2 3 4 3]
//	                     ＝byte/byte/int64/u16/int32/int64/int32
//	                     ＝VIR_TYPE/VIR_STATUS/VIR_VALID_TIME/VIR_FLAG/
//	                      VIR_TOTAL_TIME/VIR_PRIZE_TIME/引擎内部列（填 0）
//	blend_collect_suit   1 列 [7]（窄串）＝"图纸cfg,图纸cfg,…"
//
// 列义与时间单位（epoch 秒）由 util_vip.lua VIR_* 与 form_buyvip_confirm.lua
// `valid_time = 时长×次数 + now` 钉死；行值无官服抓包逐字节样本（设计书 §九
// 风险 1，真机以 VipModule 生效为准）。恒推两行（型 1 名俊 / 型 2 精修）——
// 引擎按型查行，缺行=非 VIP；恒推让运行期只改列值即可驱动 UI。
//
// blend_collect_suit 恒推 4 行（含空槽，行号恒在）：运行期保存套装只
// RecordGridFrame 改写 col0，不增删行（form_attire_jianghu.lua QueryRecord
// 按行读，下拉 5 项中第 0 项「当前」不落表，行 0..3 对应下拉 1..4）。

import (
	"errors"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// errVipSuitRowRange 套装槽下标越界（blend_collect_suit 行 0..3）。
var errVipSuitRowRange = errors.New("blend_collect_suit row outside 0..3")

// vipInfoRowCount vip_info_rec 恒推行数（名俊 + 精修各一行）。
const vipInfoRowCount = 2

// vipSuitRowCount blend_collect_suit 行数（套装槽 0..3）。
const vipSuitRowCount = 4

// VipInfoRowCells 一个 VIP 型的行值：status=在期 0/1（懒判 end>now）、
// validTime=到期 epoch 秒、totalTime=累计秒（int32 列封顶在 rolestate 侧）。
func VipInfoRowCells(st *rolestate.RoleState, vipType int32, now time.Time) []RecordCell {
	status := int32(0)
	if st.VipActiveAt(vipType, now) {
		status = 1
	}
	return []RecordCell{
		RecordByte(uint32(vipType)),        // VIR_TYPE
		RecordByte(uint32(status)),         // VIR_STATUS
		RecordInt64(st.VipEnd[vipType]),    // VIR_VALID_TIME（到期 epoch 秒；0=未开）
		RecordInt(0),                       // VIR_FLAG（自动寻路开关，未建模）
		RecordInt(uint32(st.VipTotal[vipType])), // VIR_TOTAL_TIME（累计秒）
		RecordInt64(0),                     // VIR_PRIZE_TIME（每周奖励，未建模）
		RecordInt(0),                       // 引擎内部列（官方列义未知）
	}
}

// VipInfoRowFrames vip_info_rec 两行（登录 / 切图重入——只往刚建好的玩家对象
// 上推；活对象上重放用 VipInfoRebuildFrames）。
func VipInfoRowFrames(id Identity, st *rolestate.RoleState) ([][]byte, error) {
	return VipInfoRowFramesAt(id, st, time.Now())
}

// VipInfoRowFramesAt VipInfoRowFrames 的定时刻（测试缝）。
func VipInfoRowFramesAt(id Identity, st *rolestate.RoleState, now time.Time) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName("vip_info_rec")
	frames := make([][]byte, 0, vipInfoRowCount)
	for i, vipType := range []int32{rolestate.VipTypeNormal, rolestate.VipTypeJingXiu} {
		frame, err := RecordAddRowFrame(id.ObjectID, id.OwnerID, record, uint16(i), VipInfoRowCells(st, vipType, now))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// VipInfoRebuildFrames 活对象上重建 vip_info_rec 两行（VIP 变更点：倒序删两行
// → 整表重加；RecordRebuildFrames 同款语义）。
func VipInfoRebuildFrames(id Identity, st *rolestate.RoleState) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName("vip_info_rec")
	now := time.Now()
	rows := make([][]RecordCell, 0, vipInfoRowCount)
	for _, vipType := range []int32{rolestate.VipTypeNormal, rolestate.VipTypeJingXiu} {
		rows = append(rows, VipInfoRowCells(st, vipType, now))
	}
	return RecordRebuildFrames(id.ObjectID, id.OwnerID, record, vipInfoRowCount, rows)
}

// BlendCollectSuitFrames blend_collect_suit 整推（恒 4 行含空槽；登录簇 /
// 切图重入用——只往刚建好的玩家对象上推，活对象重放先 Clear）。
func BlendCollectSuitFrames(id Identity, st *rolestate.RoleState) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName("blend_collect_suit")
	rows := make([][]RecordCell, vipSuitRowCount)
	for i, list := range st.AttireSuits {
		rows[i] = []RecordCell{RecordString(list)}
	}
	return RecordAddRowsFrames(id.ObjectID, id.OwnerID, record, 0, rows)
}

// BlendCollectSuitClearFrames 活对象上重放就绪簇（gm flush）之前清掉上次推的
// blend_collect_suit 4 行（BlendCollectClearFrames 同款倒序删）。
func BlendCollectSuitClearFrames(objectID, ownerID uint32) [][]byte {
	return RecordClearFrames(objectID, ownerID, clientdata.MustRecordIndexByName("blend_collect_suit"), vipSuitRowCount)
}

// BlendCollectSuitGridFrame 保存套装时单槽改写（0x13 col0 窄串）。
func BlendCollectSuitGridFrame(id Identity, row int, list string) ([]byte, error) {
	if row < 0 || row >= vipSuitRowCount {
		return nil, errVipSuitRowRange
	}
	return RecordGridFrame(id.ObjectID, id.OwnerID,
		clientdata.MustRecordIndexByName("blend_collect_suit"), uint16(row), GridString(0, list))
}
