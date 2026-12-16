package entergen

// vipframes.go vip_info_rec 行（名俊 / 精修；官方 0x0A 表按名取下标 41，7 列
// [1,1,4,2,3,4,3] ＝ byte / byte / int64 / u16 / int32 / int64 / int32）。
//
// 列义（客户端 lua64/util_vip.lua 的 VIR_* 常量）：
//
//	0 VIR_TYPE        VIP 型：1 江湖名俊 VT_NORMAL、2 少侠精修 VT_JINGXIU
//	1 VIR_STATUS      0/1 在期标志（主面板名俊按钮 / 套装栏的表绑定只盯这列）
//	2 VIR_VALID_TIME  到期 epoch 秒
//	3 VIR_FLAG        标志位（自动寻路开关等；未建模，0）
//	4 VIR_TOTAL_TIME  累计 VIP 天数（客户端 ui_vip_alltime「累计时间：N 天」直接
//	                  显示本列；官服大号包样本＝38——2017 年到期的号，38 天。存档
//	                  rolestate.Vip.Total 仍是秒，下发前 VipTotalDays 折算）
//	5 VIR_PRIZE_TIME  每周奖励领取时间（未建模，0）
//	6 （无名）        官服大号包该列与 VIR_TOTAL_TIME 同值（38/38），列义未知，填 0
//
// 官服帧形（资料\初始账号登陆-完整引导-女 17.827 / 初始账号登陆-跳过引导-男 64.556 /
// 初始账号登陆-任务-入门 59.591 / 大号登陆 68.877，tools/pcapdump 取原始字节）：
//
//	整推（重入形态）  一张 0x11 两行整值：[型, 在期, 到期秒, 标志, 累计天, 领奖时刻, 0]
//	                      （大号行值：名俊 01 00 …2017-09-12 到期、累计 38；精修
//	                       02 00 …2026-08-21 到期、累计 0）
//	整推（首登形态）  每型：0x11 插零行 → 0x13 [r c0]=型 → 0x13 [r c2]=到期秒
//	运行期            0x13 单格原位写（官服每帧只写一格）
//
// 行序官服不固定（女号包行 0＝型 2、男号包行 0＝型 1）——客户端按 c0 的型查行；本仓
// 固定行 0＝江湖名俊、行 1＝少侠精修，运行期改格按这个行号。非 VIP 账号官服两行
// 在期位都是 0（到期秒是过去的时刻）。本仓取重入形态的整值两行做登录整推。

import (
	"fmt"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordVipInfo vip_info_rec 的官方表下标（导出供 fssoloworld 侧断言同源）。
var RecordVipInfo = clientdata.MustRecordIndexByName("vip_info_rec")

// vip_info_rec 的列号（util_vip.lua VIR_*）。
const (
	vipColStatus    = 1
	vipColValidTime = 2
	vipColTotalTime = 4
)

// VipInfoRowCells 一行 vip_info_rec：(型, 在期, 到期秒, 0, 累计天, 0, 0)。status 在期
// 才 1；型越界给全零行（不 panic——帧层是登录簇的必经点）。
func VipInfoRowCells(st *rolestate.RoleState, vipType int32, nowUnix int64) []RecordCell {
	if vipType <= 0 || vipType >= rolestate.VipTypeCount {
		return make([]RecordCell, 7)
	}
	status := uint32(0)
	if st.VipActive(vipType, nowUnix) {
		status = 1
	}
	return []RecordCell{
		RecordByte(uint32(vipType)),
		RecordByte(status),
		RecordInt64(st.Vip.End[vipType]),
		RecordInt(0),
		RecordInt(uint32(st.VipTotalDays(vipType))),
		RecordInt64(0),
		RecordInt(0),
	}
}

// VipInfoRows 两行（行 0＝江湖名俊、行 1＝少侠精修）。
func VipInfoRows(st *rolestate.RoleState, nowUnix int64) [][]RecordCell {
	rows := make([][]RecordCell, 0, rolestate.VipTypeCount-1)
	for vipType := int32(1); vipType < rolestate.VipTypeCount; vipType++ {
		rows = append(rows, VipInfoRowCells(st, vipType, nowUnix))
	}
	return rows
}

// VipInfoRowFrames vip_info_rec 两行整推（官服重入形态：一张 0x11 两行整值；登录簇 /
// 切图重入的行源）。
func VipInfoRowFrames(objectID, ownerID uint32, st *rolestate.RoleState, nowUnix int64) ([][]byte, error) {
	return RecordAddRowsFrames(objectID, ownerID, RecordVipInfo, 0, VipInfoRows(st, nowUnix))
}

// VipInfoChangeFrames 运行期某一型变更（开通 / 续期 / 关闭）：登录后两行恒在，只原位
// 改格——行号＝型－1，三格各一帧 0x13（官服冷却表 / 本表同款「每帧一格」方言）：到期秒 →
// 累计天 → 在期标志。标志格最后写：客户端各面板的表绑定（form_main_player /
// form_suit_bar / form_wuxue_faculty 的 on_vip_info_rec_change）只认这一格的变化刷
// UI，刷新时要能从 VipModule 读到新的到期时刻。型越界零帧。
func VipInfoChangeFrames(objectID, ownerID uint32, st *rolestate.RoleState, vipType int32, nowUnix int64) ([][]byte, error) {
	if vipType <= 0 || vipType >= rolestate.VipTypeCount {
		return nil, nil
	}
	row := uint16(vipType - 1)
	status := byte(0)
	if st.VipActive(vipType, nowUnix) {
		status = 1
	}
	var frames [][]byte
	for _, cell := range []RecordGridCell{
		GridInt64(vipColValidTime, st.Vip.End[vipType]),
		GridInt(vipColTotalTime, uint32(st.VipTotalDays(vipType))),
		GridByte(vipColStatus, status),
	} {
		frame, err := RecordGridFrame(objectID, ownerID, RecordVipInfo, row, cell)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// VipStatusPropName VIP 型 → 玩家对象上的在期属性名（官方属性表 170 VipStatus＝江湖
// 名俊、171 SuperVipStatus＝少侠精修，byte 0/1）：客户端一键换装栏、VIP 表情、聊天
// 脸都直接读这两位（form_main_shortcut_onestep / form_main_face / form_main_chat），
// 不经 VipModule。型越界给空串。
func VipStatusPropName(vipType int32) string {
	switch vipType {
	case rolestate.VipTypeNormal:
		return "VipStatus"
	case rolestate.VipTypeJingXiu:
		return "SuperVipStatus"
	}
	return ""
}

// VipActiveProps 0x0D 物化帧的 VIP 在期位：在期的型带 <属性>＝1；都不在期零项
// （官服非 VIP 号的 0x0D 没有这两项）。
func VipActiveProps(st *rolestate.RoleState, nowUnix int64) []IndexedProperty {
	var props []IndexedProperty
	for vipType := int32(1); vipType < rolestate.VipTypeCount; vipType++ {
		if name := VipStatusPropName(vipType); name != "" && st.VipActive(vipType, nowUnix) {
			props = append(props, ap(name, ByteValue(1)))
		}
	}
	return props
}

// vipRows 挂载计划的行推（mount.go rowGenerators 按名登记）：恒两行。
func vipRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordVipInfo {
		return nil, fmt.Errorf("vip generator bound to record %d, want %d", recordIndex, RecordVipInfo)
	}
	return VipInfoRowFrames(ctx.Identity.ObjectID, ctx.Identity.OwnerID, &ctx.State, time.Now().Unix())
}
