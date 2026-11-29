package entergen

// powerlevel.go 实力点数帧面（玩家属性 PowerLevel@210 int32 / LevelTitle@803
// string）。官服 0x0D 登录形态带 LevelTitle、重进形态带 PowerLevel + LevelTitle
//（docs/combat/属性系统取证-官服0D与分层口径.md §4.2），运行期用单属性 0x10
// 推 PowerLevel（抓包值 1 / 2 / 7）。
//
// 取值在宿主（fssoloworld/powerlevel.go）：已学内功单门点数的最高值＋
// facultylevel.ini 称号键（2433 线 derivePowerLevel / titleForPowerLevel）；
// 这里只管编码。客户端人物面板的实力称号只读 LevelTitle
//（form_role_info refresh_LevelTitle → desc_<称号>）。

import "fmt"

// PowerLevelInfo 实力点数与称号键（title0NN）。
type PowerLevelInfo struct {
	Level int32
	Title string
}

// powerLevelProps 实力点数两件（0x0D 属性区，与单帧同一组、同序）。
func powerLevelProps(p PowerLevelInfo) []IndexedProperty {
	return []IndexedProperty{
		ap("PowerLevel", Int32Value(p.Level)),
		ap("LevelTitle", StringValue(p.Title)),
	}
}

// PowerLevelFrames 实力点数 / 称号各一帧 0x10（官服明文 0x10 全是单属性
// 帧）——内功层数变化后宿主逐帧推。
func PowerLevelFrames(id Identity, p PowerLevelInfo) ([][]byte, error) {
	frames := make([][]byte, 0, 2)
	for _, prop := range powerLevelProps(p) {
		frame, err := ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, []IndexedProperty{prop})
		if err != nil {
			return nil, fmt.Errorf("实力点数 %s: %w", prop.Name, err)
		}
		frames = append(frames, frame)
	}
	return frames, nil
}
