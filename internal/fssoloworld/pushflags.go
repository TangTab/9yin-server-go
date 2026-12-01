package fssoloworld

// pushflags.go 属性同步标志（数据根 property_flags.xml，attrdef/flags.go）：
// 启动时读一次，有文件就把 0x10 可推面换成文件里的 realtime 标志
// （attrdef.UsePushable），没有回落内嵌白名单（官服 16 份抓包的可推面）。
// 文件不合法（属性名不在官方表 / 线型不符 / 给 f64 列标了 realtime）时保留
// 白名单并 trace——不让一份手改坏的标志文件挡住启动。
//
// 「变了但没推」的位（面板里有、标志里没标 realtime）每次面板差量都记一笔
// trace（每个属性名进程内只记一次）：照提示在标志文件里加一行即可推，不用
// 重编——这是标志外置成数据的直接用途。

import (
	"path/filepath"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// loadPushFlags 启动期读属性同步标志（New 调一次；进程级可推面随之切换）：
// 数据根有合法的标志文件 → 可推面＝文件里的 realtime 标志；没有或不合法 →
// 内嵌白名单。
func (s *Server) loadPushFlags() {
	for _, dir := range skillDataRoots() {
		path := filepath.Join(dir, attrdef.PushFlagsFileName)
		if _, err := res.Stat(path); err != nil {
			continue
		}
		set, err := attrdef.LoadPushFlagsFile(path)
		if err != nil {
			attrdef.UsePushable(nil, "")
			s.trace("property flags: %s 不合法，改用内嵌白名单: %v", path, err)
			return
		}
		attrdef.UsePushable(set, path)
		s.trace("property flags: 0x10 可推面 %d 个属性 ← %s", len(set), path)
		return
	}
	attrdef.UsePushable(nil, "")
	s.trace("property flags: 数据根无 %s，可推面用内嵌白名单（%d 个）", attrdef.PushFlagsFileName, attrdef.PushableCount())
}

// panelSkippedTraced 已提示过的「变了但没推」属性名（进程内每个只记一次）。
var panelSkippedTraced sync.Map

// tracePanelSkipped 面板变了、因未标 realtime 没推的位：提示去标志文件加行。
func (s *Server) tracePanelSkipped(names []string) {
	for _, name := range names {
		if _, loaded := panelSkippedTraced.LoadOrStore(name, true); loaded {
			continue
		}
		s.trace("panel delta: %s 变了但没推（%s 未标 realtime；要推就加一行 realtime=\"1\"）",
			name, attrdef.PushFlagsFileName)
	}
}
