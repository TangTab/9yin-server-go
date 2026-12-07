package entergen

// wuxuenote.go 九阴志·武学来历（note_wuxue_rec）的行编码：登录整块与运行期追加
// 共用同一份行体（按官方表头 [i32,i32,串,串,i32,串] 写满）。
//
// 官服样本（资料\初始账号登陆-任务-入门3-跳过战斗引导.pcapng，2001 线；pcapdump →
// fxnet2 真 LZ 解批）：学会招式 / 内功 / 轻功后紧跟「0x11 note_wuxue_rec 追加一行（行号
// ＝已有行数）→ m98 [860]」，登录时该表是一张 0x29 批量帧、从第 0 行起整表（7 行）。
// 行体两种场合逐字节同形：日期、当日秒、场景路径、区域名、类别、武学名，串列都是
// 「u32 长度（含尾 NUL）＋字节＋NUL」。官服抓包自带的记录表（344 项）里这张表在
// 158 号；本仓表（447 项）在 167 号——序号一律按名取（clientdata），不写死。

import (
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// wuxueNoteChunk 登录整块每帧最多带多少行（行多时分帧续接，行号接着走）。
const wuxueNoteChunk = 128

// WuxueNoteCells note_wuxue_rec 一行的六列。
func WuxueNoteCells(note rolestate.WuxueNote) []RecordCell {
	return []RecordCell{
		RecordInt(uint32(note.Day)), RecordInt(uint32(note.Time)),
		RecordString(note.Scene), RecordString(note.Area),
		RecordInt(uint32(note.Kind)), RecordString(note.Name),
	}
}

// WuxueNoteRowFrame 运行期追加一行的 0x11 帧（row＝已有行数；与登录块行体同形）。
func WuxueNoteRowFrame(objectID, ownerID uint32, row int, note rolestate.WuxueNote) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, clientdata.MustRecordIndexByName("note_wuxue_rec"), uint16(row),
		WuxueNoteCells(note))
}

// wuxueNoteRows note_wuxue_rec 登录整块：0x11 多行帧从第 0 行起按学会序整表建
// （与 QingGongRec 同一通道；超过一帧的行数分帧续接）。没有行零帧。
func wuxueNoteRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	notes := ctx.State.WuxueNotes
	if len(notes) == 0 {
		return nil, nil
	}
	var frames [][]byte
	for start := 0; start < len(notes); start += wuxueNoteChunk {
		end := min(start+wuxueNoteChunk, len(notes))
		cells := make([][]RecordCell, 0, end-start)
		for _, note := range notes[start:end] {
			cells = append(cells, WuxueNoteCells(note))
		}
		frame, err := RecordAddCellsRowsFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, recordIndex, start, cells)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}
