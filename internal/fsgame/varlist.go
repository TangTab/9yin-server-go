package fsgame

import "github.com/lizhanyin/9yin-server-go/internal/eventbus"

// PersistID / Var / VarList 已迁入 internal/eventbus（2026-12-01 总线与宿主
// 解耦）；这里留别名，模块与测试的引用面不变。语义见 eventbus/varlist.go：
// PersistID 复刻官方 UPERSISTID（低 32 位 id + 高 32 位 serial 防悬挂，
// 0 = NullPersistID）；Var 是 IVar 的联合面；VarList 是 TVarList<8> 参数列。
type (
	PersistID = eventbus.PersistID
	Var        = eventbus.Var
	VarList    = eventbus.VarList
)

// NullPersistID 空 ID（官方 PERSISTID() 默认构造）。
const NullPersistID = eventbus.NullPersistID

// MakePersistID 由编号与序号组装。
func MakePersistID(id, serial uint32) PersistID { return eventbus.MakePersistID(id, serial) }
