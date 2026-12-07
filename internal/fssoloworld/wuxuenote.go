package fssoloworld

// wuxuenote.go 九阴志·武学来历（note_wuxue_rec）。
//
// 官服样本（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng，2001 线；tools/pcapdump
// 转储后逐帧）：每学会一项武学，学会通知之后紧跟两帧——
//
//	招式（学书 #8819..#8834）  View40 追加行 → MaxLevel → m141[技,"Skill"] →
//	                          m1[2,"9491",技] → 0x11 note_wuxue_rec 行 → m98[860] → 扣件
//	内功（#8247..#8281）      View43 追加行 → MaxLevel → m141[内功,"NeiGong"] →
//	                          m1[2,"9491",内功] → 0x11 note_wuxue_rec 行 → m98[860] → …
//	轻功（#3011..#3020）      QingGongRec 行 → 0x11 note_wuxue_rec 行 → m98[860] →
//	                          m141[类别,"QingGong"] → m1[2,"9491",类别]
//
// 行号＝该表已有行数（#15 是第 7 行 row=6，登录批正好 7 行）；m98 860 每次学会都有，
// 不是引导提示的专用前导（此前只在带引导提示时发）。引导驱动的授予同形（#18..#21：
// m141 → m1 → 行 → m98 860）。行体六列见 rolestate.WuxueNote；内功 / 轻功簇里夹着的
// Cooldown_Kapai 行、m168、new_note_rec 行未接（只有内功 / 轻功样本带，招式簇没有）。
//
// 行在受理时落定（状态写只发生在事件循环上），帧并入调用方的帧序；存档随 roleState。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// note 类别列（官服行：内功 ng_*＝1，招式 / 套路阵法／坐骑类＝2，轻功 qinggong_*＝3）。
const (
	wuxueNoteNeiGong  int32 = 1
	wuxueNoteSkill    int32 = 2
	wuxueNoteQingGong int32 = 3
)

// wuxueNoteNow 笔记时间源（测试缝）。
var wuxueNoteNow = time.Now

// noteWuxueLearned 学会通知之后的两帧：note_wuxue_rec 追加一行 → m98 [860]。帧并入 b
// （排在 m1 之后、扣件之前）。
func (s *Server) noteWuxueLearned(pl *Player, kind int32, name string, b *frameBuilder) {
	if frame := s.recordWuxueNote(pl, kind, name, wuxueNoteNow()); frame != nil {
		b.frames = append(b.frames, frame)
	}
	b.custom(98, entergen.CustomInt(860))
}

// sendWuxueNote noteWuxueLearned 的直发形（不经帧簇的授予路径）：行帧 → m98 [860]。
func (s *Server) sendWuxueNote(pl *Player, kind int32, name string) {
	if frame := s.recordWuxueNote(pl, kind, name, wuxueNoteNow()); frame != nil {
		s.sendToClient(pl, frame)
	}
	if msg, err := entergen.CustomMessageFrame(98, entergen.CustomInt(860)); err == nil {
		s.sendToClient(pl, msg)
	}
}

// recordWuxueNote 记一行并给出 0x11 行帧（行号＝记前行数）；调用方在事件循环上。
// 表满（u16 行号）或帧编码失败：不记、零帧。
func (s *Server) recordWuxueNote(pl *Player, kind int32, name string, now time.Time) []byte {
	st := &pl.roleState
	if len(st.WuxueNotes) >= 0xFFFF {
		return nil
	}
	year, month, day := now.Date()
	note := rolestate.WuxueNote{
		Day:   int32(year*10000 + int(month)*100 + day),
		Time:  int32(now.Hour()*3600 + now.Minute()*60 + now.Second()),
		Scene: st.Scene, Kind: kind, Name: name,
	}
	ident := pl.wireIdent()
	frame, err := entergen.WuxueNoteRowFrame(ident.objectID, ident.ownerID, len(st.WuxueNotes), note)
	if err != nil {
		s.trace("九阴志笔记行帧编码失败 %s: %v", name, err)
		return nil
	}
	st.WuxueNotes = append(st.WuxueNotes, note)
	return frame
}
