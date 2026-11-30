package entergen

// panelview.go 登录面板的数值视图——宿主战斗侧按属性名取值的来源（公式引擎、
// 技能脚本、生存态上限）。此前宿主是「编码 0x0D 与人物数据批两帧、再解码自己
// 发出的帧」；现在直接取两帧的属性表（appearanceProps / playerVitalBatchProps），
// 与发给客户端的值同源，不再经过线型解码。

// NumericPanel 登录面板的数值属性：0x0D 物化帧与人物数据批两帧里的数值属性
// （同名列 0x0D 优先；串 / 宽串 / 对象 / 裸字节串不收）。规则与旧的 wire 回读
// （decodePropertyFrame 对两帧的解码）一致——fssoloworld 的
// TestPlayerPanelMatchesWire 逐键对拍。
func NumericPanel(ctx Context) map[string]float64 {
	panel := make(map[string]float64, 256)
	collect := func(props []IndexedProperty, override bool) {
		for _, prop := range props {
			v, ok := numericValue(prop.Value)
			if !ok {
				continue
			}
			if _, dup := panel[prop.Name]; !dup || override {
				panel[prop.Name] = v
			}
		}
	}
	collect(playerVitalBatchProps(ctx), false)
	collect(appearanceProps(ctx), true)
	return panel
}

// CombatPanel 战斗侧面板（M5）：NumericPanel 之上再叠属性容器快照的全部协议位——
// 官服没推过、只进快照的位（爆伤加成、命中率 / 暴击率加成、五系 DamageAdd…）结算
// 时也要读得到。两边都有的位以帧为准（与客户端看到的一致）；只补帧里没有的。
func CombatPanel(ctx Context) map[string]float64 {
	panel := NumericPanel(ctx)
	sn := PanelOf(ctx.State, RunningBook(ctx.State)).Snapshot()
	for _, name := range sn.Names() {
		if _, inFrames := panel[name]; !inFrames {
			panel[name] = sn.Slot(name)
		}
	}
	return panel
}

// numericValue 按线型取数值（byte / word / int32 / int64 / f32 / f64）；串、宽
// 串、对象、裸字节串不是数值。
func numericValue(v PropertyValue) (float64, bool) {
	switch v.kind {
	case 1:
		return float64(v.Byte), true
	case 2:
		return float64(v.Word), true
	case 3:
		return float64(v.Int32), true
	case 4:
		return float64(v.Int64), true
	case 5:
		return float64(v.Float32), true
	case 6:
		return v.Float64, true
	}
	return 0, false
}
