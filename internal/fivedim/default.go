// default.go 进程级缺省经脉档目录。
//
// 进场帧（entergen）取 View45 行的 MaxLevel 等数据时只认这一份缺省目录；宿主
// （fssoloworld）装载后登记。它只是「档 → 属性行」的目录，不含玩法状态——
// 五维的经脉分量另经 MeridianSource 从经脉系统（internal/jingmai）取。
package fivedim

import "sync/atomic"

var defaultCatalog atomic.Pointer[Catalog]

// SetDefault 登记进程级缺省经脉档目录（nil＝撤销）。目录装载后只读，重复登记
// 同一份无副作用。
func SetDefault(cat *Catalog) { defaultCatalog.Store(cat) }

// Default 进程级缺省经脉档目录；未登记为 nil。
func Default() *Catalog { return defaultCatalog.Load() }
