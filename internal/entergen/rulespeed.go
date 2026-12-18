package entergen

// rulespeed.go 角色速度族——规则表 RoleSpeed.xml（internal/rule）。缺省是接线前写死在三处的
// 值：0x0D 物化帧（appearance.go / playerdata.go）、面板白板的 X 位（panel.go speedWhiteBoard）、
// 登录物理流（physics.go）；三处同值的键共用一行，只有 WalkSpeed / JumpSpeed 的物理流值与
// 0x0D 不同，各占一行（WalkSpeedLogin / JumpSpeedLogin）。fssoloworld/skillrush.go 的冲锋
// 距离缺省（default*RushBase / default*RushAdd）与 GRushRange 族是同一批键。

import "github.com/lizhanyin/9yin-server-go/internal/rule"

const speedRuleFile = "RoleSpeed"

var (
	// 三处同值（0x0D 物化帧 / 面板白板 / 登录物理流）。
	runSpeed       = rule.Float(speedRuleFile, "RunSpeed", "Value", 3.9, "跑动速度（米/秒）")
	moveSpeed      = rule.Float(speedRuleFile, "MoveSpeed", "Value", 3.9, "合速度初值；运行期＝RunSpeed＋RunSpeedAdd")
	gravity        = rule.Float(speedRuleFile, "Gravity", "Value", 9.8, "下落重力")
	driftSpeed     = rule.Float(speedRuleFile, "DriftSpeed", "Value", 7.5, "水面漂移速度")
	driftJumpSpeed = rule.Float(speedRuleFile, "DriftJumpSpeed", "Value", 6.0, "水面跳跃速度")
	sndJumpSpeed   = rule.Float(speedRuleFile, "SndJumpSpeed", "Value", 6.0, "二段跳跃速度")
	thdJumpSpeed   = rule.Float(speedRuleFile, "ThdJumpSpeed", "Value", 6.0, "三段跳跃速度")
	airRushSpeed   = rule.Float(speedRuleFile, "AirRushSpeed", "Value", 15.0, "空中冲锋速度（米/秒）")
	airRushDist    = rule.Float(speedRuleFile, "AirRushDist", "Value", 12.0, "空中冲锋距离（米）")
	landRushSpeed  = rule.Float(speedRuleFile, "LandRushSpeed", "Value", 25.0, "地面冲锋速度（米/秒）")
	landRushDist   = rule.Float(speedRuleFile, "LandRushDist", "Value", 6.5, "地面冲锋距离（米）")
	waterRushSpeed = rule.Float(speedRuleFile, "WaterRushSpeed", "Value", 25.0, "水中冲锋速度（米/秒）")
	waterRushDist  = rule.Float(speedRuleFile, "WaterRushDist", "Value", 6.5, "水中冲锋距离（米）")
	climbSpeed     = rule.Float(speedRuleFile, "ClimbSpeed", "Value", 7.5, "攀爬速度")

	// 冲锋距离基数与加成基数（rush_range.ini 缺席时的回落，skillrush.go 同用）。
	gRushRange    = rule.Float(speedRuleFile, "GRushRange", "Value", 5.0, "地面冲锋距离基数（米；rush_range.ini 缺席时的回落）")
	aRushRange    = rule.Float(speedRuleFile, "ARushRange", "Value", 8.0, "空中冲锋距离基数（米）")
	wRushRange    = rule.Float(speedRuleFile, "WRushRange", "Value", 8.0, "水中冲锋距离基数（米）")
	gRushRangeAdd = rule.Float(speedRuleFile, "GRushRangeAdd", "Value", 1.5, "地面冲锋距离加成基数（米）")
	aRushRangeAdd = rule.Float(speedRuleFile, "ARushRangeAdd", "Value", 6.5, "空中冲锋距离加成基数（米）")
	wRushRangeAdd = rule.Float(speedRuleFile, "WRushRangeAdd", "Value", 6.5, "水中冲锋距离加成基数（米）")

	// 只在 0x0D 物化帧 / 面板白板。
	jumpSpeed = rule.Float(speedRuleFile, "JumpSpeed", "Value", 8.0, "跳跃速度（米/秒；0x0D 物化帧 / 面板）")
	walkSpeed = rule.Float(speedRuleFile, "WalkSpeed", "Value", 1.28, "行走速度（米/秒；0x0D 物化帧 / 面板）")

	// 只在登录物理流（0x10）。
	walkSpeedLogin        = rule.Float(speedRuleFile, "WalkSpeedLogin", "Value", 1.281, "行走速度（登录物理流）")
	jumpSpeedLogin        = rule.Float(speedRuleFile, "JumpSpeedLogin", "Value", 5.5, "跳跃速度（登录物理流）")
	underWaterSpeed       = rule.Float(speedRuleFile, "UnderWaterSpeed", "Value", 10.0, "水下速度（米/秒）")
	underWaterModifySpeed = rule.Float(speedRuleFile, "UnderWaterModifySpeed", "Value", 1.0, "水下速度倍率")
	actionSpeed           = rule.Float(speedRuleFile, "ActionSpeed", "Value", 1.0, "动作速度倍率")
	dropHeightPub         = rule.Float(speedRuleFile, "DropHeightPub", "Value", 10.0, "下落高度（米）")
	advancedJumpSpeed     = rule.Float(speedRuleFile, "AdvancedJumpSpeed", "Value", 23.0, "大轻功跳跃速度（米/秒）")
	advancedGlideSpeed    = rule.Float(speedRuleFile, "AdvancedGlideSpeed", "Value", 5.0, "大轻功滑翔速度（米/秒）")
	advancedFastfallSpeed = rule.Float(speedRuleFile, "AdvancedFastfallSpeed", "Value", 30.0, "大轻功急降速度（米/秒）")
	advancedFastfallDist  = rule.Float(speedRuleFile, "AdvancedFastfallDist", "Value", 40.0, "大轻功急降距离（米）")
	underSandSpeed        = rule.Float(speedRuleFile, "UnderSandSpeed", "Value", 5.8, "沙下速度（米/秒）")
)
