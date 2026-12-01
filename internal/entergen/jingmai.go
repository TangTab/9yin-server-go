package entergen

// jingmai.go 经脉系统的帧面。规则与状态在 internal/jingmai（目录 internal/
// jingmaidata），这里只管编码。官服帧形出自「完整引导-女」「跳过引导-男」
// 两份抓包的逐帧：
//
//	0x18 View45 行        ConfigID/ItemType=1003/StaticData/VarPropNo/Level/…/
//	                      TotalFillValue（升下一层所需真气）[/CurFillValue]
//	0x18 View44 行        已打通的穴位：ConfigID/ItemType=1004/VarPropNo/
//	                      StaticData/Level=1/RonghuiLevel（官服大号登录簇同形）
//	0x10 [View45,行]      CurFillValue；升层帧另带 Level + TotalFillValue（mode=1）
//	0x11 [obj=45,own=行]  plug_record：("StaAdd", 4, "qizhen_0101")——挂在经脉行上
//	                      的珍宝记录，列型 [串, int32, 串]；帧头第二字节为 1（视图对象）
//	0x11 [玩家]           active_jingmai_rec：("jm_zutaiyang_jin")，列型 [串]
//	0x10 [玩家]           CurJingMai/LastJingMai/JingMaiTotalLevel/jmActCount/
//	                      ZhenQiDayValue/ZQPLValue/ZQActlValue/ZQUnUsedValue
//	0x10 [玩家]           加成位单帧族：激活足太阳经筋后 MaxHPAdd/StiDefAdd/
//	                      MagicHitAdd/MaxMPAdd/PhyHitAdd/VaDefAdd 逐值＝proppack[58001]
//	m1 [1,"8207",名]      经脉已激活；m1 [1,"8203",名] 开始修炼；m435 [2] 得真气；
//	m1 [1,"8214",钱]      食用奇珍花费；m1 [1,"82145",属性,值] 获得奇珍效果；m434 珍宝用后刷新
//
// 经脉给玩家的属性加成只有已激活的经脉给（jingmai.Bonus）；它只是各加成位的
// 包分量之一，下发值一律取统一面板的 XAdd 位（panel.go：五维加成位＝内功＋
// 经脉，资源四件＝书＋经脉，其余＝经脉），登录帧与运行时单帧同源。

import (
	"fmt"
	"math"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 记录表名（官方 447 schema：plug_record=419、active_jingmai_rec=162）。
const (
	recordPlugRecord    = "plug_record"        // 经脉行上的珍宝记录 [串, int32, 串]
	recordActiveJingMai = "active_jingmai_rec" // 已激活经脉 [串]
)

// S2C 自定义消息号（fxgamelogic 分发表）。
const (
	// ServerCustomJingmaiMsg custom_jingmai_msg：子令 2 得真气（客户端播动画）；
	// 3 修到当前上限（弹「是否更换经脉」，带经脉 ID 与层数）。
	ServerCustomJingmaiMsg int32 = 435
	// ServerCustomUseTonic on_use_tonic：珍宝用后刷新经脉界面（零参）。
	ServerCustomUseTonic int32 = 434
	// ServerCustomEffect 对象特效（[24, 对象, 40, 特效名]）。
	ServerCustomEffect int32 = 24
)

// m435 子令。
const (
	jingmaiSubGotZhenQi = 2
	jingmaiSubMaxLevel  = 3
)

// jingMaiStateProps 玩家经脉八件套属性（0x0D 与人物数据批内嵌的同一组、同序）。
func jingMaiStateProps(state rolestate.RoleState) []IndexedProperty {
	p := jingmai.PropsOf(&state)
	return []IndexedProperty{
		ap("CurJingMai", StringValue(p.Cur)),
		ap("LastJingMai", StringValue(p.Last)),
		ap("JingMaiTotalLevel", Int32Value(p.TotalLevel)),
		ap("jmActCount", Int32Value(p.ActLimit)),
		ap("ZhenQiDayValue", Int32Value(int32(p.DayValue))),
		ap("ZQPLValue", Int32Value(int32(p.PLValue))),
		ap("ZQActlValue", Int32Value(int32(p.ActValue))),
		ap("ZQUnUsedValue", Int32Value(int32(p.UnUsedValue))),
	}
}

// bonusInt 经脉加成值取整：四舍五入到最近整数。平值包的值本来就是整数；
// 跷脉 / 隐脉的公式行（威力 = P1 + P2·点数 + P3·点数）带小数，截断会
// 系统性低估。
func bonusInt(v float64) int32 {
	return int32(math.Round(v))
}

// NeiGongPoints 内功点数（属性表 251 YinLevel / 252 YangLevel / 253 TaijiLevel，
// int32）。内功等级 PhaseNeiGongLevel（901）官服 0x0D 不带、白名单也没有，
// 只在服务端算（gm ngpoint），不下发。
type NeiGongPoints struct {
	// Yin / Yang / Taiji 分阵营点数（经脉公式 YinLevel / YangLevel /
	// TaijiLevel）。
	Yin, Yang, Taiji int32
}

// neiGongPointProps 三才等级属性（登录簇白名单 §11.1-11；官服时间线：学会
// 1 级坐忘功只推 YinLevel=1，大号 0x0D 带 1089/623/299）。与经脉八件套
// 相邻下发；内功层数变化时逐项单帧推。
func neiGongPointProps(p NeiGongPoints) []IndexedProperty {
	return []IndexedProperty{
		ap("YinLevel", Int32Value(p.Yin)),
		ap("YangLevel", Int32Value(p.Yang)),
		ap("TaijiLevel", Int32Value(p.Taiji)),
	}
}

// NeiGongPointProps 三才等级属性（与登录帧同一组、同序）——内功层数变化后
// 宿主逐项单帧推。
func NeiGongPointProps(p NeiGongPoints) []IndexedProperty {
	return neiGongPointProps(p)
}

// NeiGongPointPropsNonZero 三才等级里非零的项——学会第一门内功时官服只推
// 有值的那项（完整引导-女 t=456.7：学会 1 级坐忘功后只有 YinLevel=1）。
func NeiGongPointPropsNonZero(p NeiGongPoints) []IndexedProperty {
	var out []IndexedProperty
	if p.Yin != 0 {
		out = append(out, ap("YinLevel", Int32Value(p.Yin)))
	}
	if p.Yang != 0 {
		out = append(out, ap("YangLevel", Int32Value(p.Yang)))
	}
	if p.Taiji != 0 {
		out = append(out, ap("TaijiLevel", Int32Value(p.Taiji)))
	}
	return out
}

// JingMaiBonusNames 当前有经脉加成的协议属性名（协议表序）。
func JingMaiBonusNames(state rolestate.RoleState) []string {
	return jingmai.BonusOf(&state).Names()
}

// JingMaiXueWeiViewFrames View44：建视图（容量 128）＋已打通穴位行。
func JingMaiXueWeiViewFrames(state rolestate.RoleState) ([][]byte, error) {
	frames := [][]byte{mustCreateView(ViewportXueWei, 128)}
	rows, err := JingMaiXueWeiRows(state)
	if err != nil {
		return nil, err
	}
	return append(frames, rows...), nil
}

// JingMaiXueWeiRows View44 穴位行（容器已由登录簇的空容器族建好时用）。
func JingMaiXueWeiRows(state rolestate.RoleState) ([][]byte, error) {
	var frames [][]byte
	for index, id := range state.JingMaiState.XueWei {
		frame, err := JingMaiXueWeiRowFrame(index, &state, id)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// JingMaiXueWeiRowsRemoveFrames View44 穴位行从后往前删（gm jingmai reset）：
// before＝复位前的穴位数＝客户端上的行数；零穴位零帧。容器不动。
func JingMaiXueWeiRowsRemoveFrames(before int) [][]byte {
	frames := make([][]byte, 0, max(before, 0))
	for i := before; i >= 1; i-- {
		frames = append(frames, ViewRemoveFrame(ViewportXueWei, uint16(i)))
	}
	return frames
}

// JingMaiXueWeiRowFrame View44 追加一行穴位——官服大号登录簇逐帧的形状
// （A-切换武器与招架 16.454：`18 2c 00 01 00 05 00 … "xw_0801" 1004
// 1010167 67 1`）：
//
//	ConfigID → ItemType=1004 → VarPropNo → StaticData → Level=1 [→ RonghuiLevel]
//
// 行号＝在已打通穴位里的 0 基下标＋1。VarPropNo 取 xuewei_static 的穴位档号
// （目录没登记发 0）；RonghuiLevel（融汇等级，已打通至少 1）按存档升段取值，
// 官服新冲开的穴位行都带它、早年开的老行不带——这里一律带。
func JingMaiXueWeiRowFrame(index int, st *rolestate.RoleState, id string) ([]byte, error) {
	static, varProp := int32(0), int32(0)
	if sys := jingmai.Default(); sys != nil {
		if a, ok := sys.Cat.Acupoint(id); ok {
			static, varProp = a.StaticData, a.VarPropNo
		}
	}
	ronghui := int32(1)
	if st != nil {
		if level := jingmai.RonghuiLevelOf(st, id); level > 0 {
			ronghui = level
		}
	}
	return ViewAddFrame(ViewportXueWei, uint16(index+1), []ViewProperty{
		{playerIdx("ConfigID"), StringValue(id)},
		{playerIdx("ItemType"), Int32Value(1004)},
		{playerIdx("VarPropNo"), Int32Value(varProp)},
		{playerIdx("StaticData"), Int32Value(static)},
		{playerIdx("Level"), ByteValue(1)},
		{playerIdx("RonghuiLevel"), WordValue(uint16(ronghui))},
	})
}

// JingMaiXueWeiRonghuiFrame 0x10 [View44, 行] RonghuiLevel：穴位融汇升段后
// 刷新该行的融汇等级。
func JingMaiXueWeiRonghuiFrame(row int, level int32) ([]byte, error) {
	return ObjectPropertyFrame(uint32(ViewportXueWei), uint32(row), 1,
		[]IndexedProperty{NamedProperty("RonghuiLevel", WordValue(uint16(level)))})
}

// JingMaiWuJiFrames 武技点两帧：MaxWuJiPoint（已冲开各穴的奖励之和）→
// WuJiPoint（还没花掉的）。官服大号登录就绪簇里是相邻的两个单属性帧
// （A-切换武器与招架 16.454：MaxWuJiPoint=95 → WuJiPoint=81）；新号两项都是 0
// 时官服不发，这里同样零帧。登录就绪簇、切图重入、开穴后推。
func JingMaiWuJiFrames(id Identity, state rolestate.RoleState) ([][]byte, error) {
	max, cur := jingmai.WuJiPoints(&state)
	if max <= 0 {
		return nil, nil
	}
	frames := make([][]byte, 0, 2)
	for _, prop := range []IndexedProperty{
		NamedProperty("MaxWuJiPoint", Int32Value(max)),
		NamedProperty("WuJiPoint", Int32Value(cur)),
	} {
		frame, err := ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, []IndexedProperty{prop})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", prop.Name, err)
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// JingMaiRecordFrames 经脉记录：每条经脉行的珍宝记录（plug_record，挂在
// View45 行对象上）＋玩家的已激活经脉表（active_jingmai_rec）。登录 / 切图
// 重入整推（对象随 0x0C 清掉后重建，无需先清表）。
func JingMaiRecordFrames(id Identity, state rolestate.RoleState) ([][]byte, error) {
	var frames [][]byte
	plug := clientdata.MustRecordIndexByName(recordPlugRecord)
	for i := range state.JingMai {
		frames = append(frames, plugRecordAddFrames(plug, uint32(i+1), tonicsOf(&state, state.JingMai[i].ConfigID), 0)...)
	}
	active := clientdata.MustRecordIndexByName(recordActiveJingMai)
	for row, name := range state.JingMaiState.Active {
		frame, err := RecordAddRowFrame(id.ObjectID, id.OwnerID, active, uint16(row), []RecordCell{RecordString(name)})
		if err != nil {
			return nil, fmt.Errorf("active_jingmai_rec 行 %d: %w", row, err)
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// tonicsOf 某经脉的珍宝记录（存档序）。
func tonicsOf(state *rolestate.RoleState, jingmaiID string) []rolestate.TonicRecord {
	var out []rolestate.TonicRecord
	for _, rec := range state.JingMaiState.Tonics {
		if rec.JingMai == jingmaiID {
			out = append(out, rec)
		}
	}
	return out
}

// plugRecordAddFrames 经脉行上的珍宝记录加行帧（行号＝在表内的 0 基下标）。
func plugRecordAddFrames(record uint16, row uint32, records []rolestate.TonicRecord, from int) [][]byte {
	var frames [][]byte
	for i := from; i < len(records); i++ {
		rec := records[i]
		frame, err := recordViewAddRowFrame(uint32(ViewportJingMai), row, record, uint16(i), []RecordCell{
			RecordString(rec.Prop), RecordInt(uint32(rec.Value)), RecordString(rec.Item),
		})
		if err != nil {
			continue
		}
		frames = append(frames, frame)
	}
	return frames
}

// PlugRecordRewriteFrames 重写某条经脉行的珍宝记录表：先删 before 行（倒序）
// 再按存档序整表重加。before＝本次变化前该经脉的记录条数。
func PlugRecordRewriteFrames(jingmaiID string, row uint32, before int, state rolestate.RoleState) [][]byte {
	record := clientdata.MustRecordIndexByName(recordPlugRecord)
	var frames [][]byte
	for i := before - 1; i >= 0; i-- {
		frames = append(frames, recordViewDelRowFrame(uint32(ViewportJingMai), row, record, uint16(i)))
	}
	return append(frames, plugRecordAddFrames(record, row, tonicsOf(&state, jingmaiID), 0)...)
}

// ActiveRewriteFrames 重写玩家的已激活经脉表：倒序删 before 行，再整表重加。
// before＝本次变化前表里的行数。
func ActiveRewriteFrames(id Identity, before int, state rolestate.RoleState) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName(recordActiveJingMai)
	var frames [][]byte
	for i := before - 1; i >= 0; i-- {
		frames = append(frames, RecordDelRowFrame(id.ObjectID, id.OwnerID, record, uint16(i)))
	}
	for row, name := range state.JingMaiState.Active {
		frame, err := RecordAddRowFrame(id.ObjectID, id.OwnerID, record, uint16(row), []RecordCell{RecordString(name)})
		if err != nil {
			return nil, fmt.Errorf("active_jingmai_rec 行 %d: %w", row, err)
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// JingMaiRowUpdateFrame 0x10 [View45, 行] 单帧（mode=1）：修炼进度 / 升层。
func JingMaiRowUpdateFrame(row int, props ...IndexedProperty) ([]byte, error) {
	return ObjectPropertyFrame(uint32(ViewportJingMai), uint32(row), 1, props)
}

// JingMaiProgressFrame 进度帧：CurFillValue。
func JingMaiProgressFrame(row int, fill int32) ([]byte, error) {
	return JingMaiRowUpdateFrame(row, NamedProperty("CurFillValue", Int32Value(fill)))
}

// JingMaiLevelUpFrame 升层帧：CurFillValue + Level + TotalFillValue（下一层
// 所需真气）。
func JingMaiLevelUpFrame(row int, fill, level, total int32) ([]byte, error) {
	return JingMaiRowUpdateFrame(row,
		NamedProperty("CurFillValue", Int32Value(fill)),
		NamedProperty("Level", ByteValue(byte(clampU8(int(level))))),
		NamedProperty("TotalFillValue", Int32Value(total)))
}

// JingMaiRowsRestoreFrames 把客户端的 View45 行集从 before 复位成 target（gm
// jingmai reset）。按行号对齐：ConfigID 相同的行里内容变了的整行重发（0x19
// 预清 + 登录形 0x18 行——与登录整推同形，MaxLevel 在行内；入包三元组同款的
// 预清方言），没变的不发；多出来的旧行从后往前删（0x19）；target 比 before
// 长的部分按开通形补（行 → MaxLevel 帧，同 GM 开通）。客户端的 View45 变更
// 回调对删行是空操作（form_wuxue_jingmai.lua on_jingmai_viewport_change：
// 取不到行对象即返回）。
func JingMaiRowsRestoreFrames(before, target []rolestate.Meridian) ([][]byte, error) {
	same := 0
	for same < len(before) && same < len(target) && before[same].ConfigID == target[same].ConfigID {
		same++
	}
	builders := make([]func() ([]byte, error), 0, 2*len(target)+len(before))
	for i := 0; i < same; i++ {
		if before[i] == target[i] {
			continue
		}
		index, row := uint16(i+1), target[i]
		builders = append(builders,
			func() ([]byte, error) { return ViewRemoveFrame(ViewportJingMai, index), nil },
			func() ([]byte, error) { return ViewAddFrame(ViewportJingMai, index, jingMaiLoginViewRow(row)) })
	}
	for i := len(before) - 1; i >= same; i-- {
		index := uint16(i + 1)
		builders = append(builders, func() ([]byte, error) { return ViewRemoveFrame(ViewportJingMai, index), nil })
	}
	for i := same; i < len(target); i++ {
		row := target[i]
		builders = append(builders,
			func() ([]byte, error) { return JingMaiRowFrame(i, row) },
			func() ([]byte, error) { return JingMaiMaxLevelFrame(i, row) })
	}
	return buildFrames(builders...)
}

// JingMaiPropsFrame 八件套属性帧（0x10 多属性）。
func JingMaiPropsFrame(id Identity, state rolestate.RoleState) ([]byte, error) {
	return ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, jingMaiStateProps(state))
}

// JingMaiNotifyFrames 真气入账后的通知帧——官服事件序（完整引导-女 t=602.674
// 起逐帧）的后半：
//
//	[View45,行] CurFillValue                （调用方先发，JingMaiProgressFrame / LevelUp）
//	m1 [2, "8065", 经脉ID, 点数]            「<经脉>获得 N 点真气」（systeminfo 8065）
//	0x10 ZhenQiDayValue / ZhenQiDayLast     （有变化才发）
//	m435 [2]                                客户端播真气动画
//
// 官服同一击里另有一段 m1 [2,"8095",4,经脉,点数]（「九阴志 N 内阶段额外获得」）
// 是新手期战斗得气的加成，不在修炼入账这条路上。gained ≤ 0 不发提示与动画。
func JingMaiNotifyFrames(id Identity, state rolestate.RoleState, meridian string, gained, dayValue, dayLast int64) ([][]byte, error) {
	var frames [][]byte
	if gained > 0 {
		tip, err := CustomMessageFrame(1, CustomInt(2), CustomString("8065"),
			CustomString(meridian), CustomInt(int32(gained)))
		if err != nil {
			return nil, err
		}
		frames = append(frames, tip)
	}
	var props []IndexedProperty
	p := jingmai.PropsOf(&state)
	if p.DayValue != dayValue {
		props = append(props, NamedProperty("ZhenQiDayValue", Int32Value(int32(p.DayValue))))
	}
	if p.DayLast != dayLast {
		props = append(props, NamedProperty("ZhenQiDayLast", Int32Value(int32(p.DayLast))))
	}
	if len(props) > 0 {
		frame, err := ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, props)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	if gained > 0 {
		frame, err := CustomMessageFrame(serverCustomJingmaiMsg, CustomInt(jingmaiSubGotZhenQi))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// recordViewAddRowFrame 0x11 视图对象上的记录加行：与 RecordAddRowFrame 同形，
// 帧头第二字节为 1（obj＝视图号、own＝行号——官服 plug_record 帧
// `11 01 2d…`）。
func recordViewAddRowFrame(viewID, rowIndex uint32, recordIndex uint16, row uint16, cells []RecordCell) ([]byte, error) {
	frame, err := RecordAddRowFrame(viewID, rowIndex, recordIndex, row, cells)
	if err != nil {
		return nil, err
	}
	frame[1] = 1
	return frame, nil
}

func recordViewDelRowFrame(viewID, rowIndex uint32, recordIndex uint16, row uint16) []byte {
	frame := RecordDelRowFrame(viewID, rowIndex, recordIndex, row)
	frame[1] = 1
	return frame
}
