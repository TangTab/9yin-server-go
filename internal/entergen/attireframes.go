package entergen

// attireframes.go 梳妆阁图纸相关的帧：玩家记录表 blend_collect_rec 的整推（一张图纸
// 一行：图纸可用与否的数据源，客户端 AttireItemActive / GetAttireItemConfigList 读它）。
//
// 官方 0x0A 表：blend_collect_rec＝下标 179，列型 [7 3 3 1]（窄串 / int32 / int32 /
// byte）＝ConfigID / OWNNUM / USEDNUM / ACTIVE（参考服真机跑通的填法；官服无帧样本）。
// 全解锁口径：OWN=1 / USED=0 / ACTIVE=1，只推本性别的那一半（Tab_b_ 男 / Tab_g_ 女）。

import (
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// BlendCollectIDsFunc 图纸目录取面：某性别可用的图纸 ConfigID 列表——blend_collect_rec
// 整推的数据源（顺序即行序，宿主给确定性顺序）。
type BlendCollectIDsFunc func(sex int) []string

var blendCollectIDs atomic.Pointer[BlendCollectIDsFunc]

// SetBlendCollectIDs 登记图纸目录取面（nil＝撤销＝没有图纸目录，登录 / 重入不推这张表）。
func SetBlendCollectIDs(fn BlendCollectIDsFunc) {
	if fn == nil {
		blendCollectIDs.Store(nil)
		return
	}
	blendCollectIDs.Store(&fn)
}

// blendCollectRowsPerFrame 一帧 0x11 多行整行加最多带多少行（身份位图整表分片同款 64，
// server2 真机跑过的片宽；一行≈30B，64 行≈2KB）。
const blendCollectRowsPerFrame = 64

// BlendCollectFrames blend_collect_rec 整推帧组（零图纸零帧）：configIDs 一行一张，
// (ConfigID, 1, 0, 1)，按官方 schema 列型写满；每帧至多 64 行、行号接续。只往刚建好的
// 玩家对象上推（登录 / 0x0C 清场之后）；活对象上重放要先 BlendCollectClearFrames。
func BlendCollectFrames(objectID, ownerID uint32, configIDs []string) ([][]byte, error) {
	record := clientdata.MustRecordIndexByName("blend_collect_rec")
	frames := make([][]byte, 0, (len(configIDs)+blendCollectRowsPerFrame-1)/blendCollectRowsPerFrame)
	rows := make([][]RecordCell, 0, blendCollectRowsPerFrame)
	for start := 0; start < len(configIDs); start += blendCollectRowsPerFrame {
		rows = rows[:0]
		for _, id := range configIDs[start:min(start+blendCollectRowsPerFrame, len(configIDs))] {
			rows = append(rows, []RecordCell{RecordString(id), RecordInt(1), RecordInt(0), RecordByte(1)})
		}
		frame, err := RecordAddCellsRowsFrame(objectID, ownerID, record, start, rows)
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// BlendCollectClearFrames 活对象上重放就绪簇（gm flush）之前清掉上次推的 blend_collect_rec
// 行：0x11 加行是再插一遍，不先删表会翻倍（参考仓 clear-before-repush 同理）。rows＝上次
// 推的行数，从尾行倒序 0x12（行号重编号永不参与）；rows≤0 零帧。
func BlendCollectClearFrames(objectID, ownerID uint32, rows int) [][]byte {
	if rows <= 0 {
		return nil
	}
	if rows > 0xFFFF {
		rows = 0xFFFF
	}
	record := clientdata.MustRecordIndexByName("blend_collect_rec")
	frames := make([][]byte, 0, rows)
	for row := rows - 1; row >= 0; row-- {
		frames = append(frames, RecordDelRowFrame(objectID, ownerID, record, uint16(row)))
	}
	return frames
}

// BlendCollectFramesFor 就绪簇 / 切图重入用的整推：没有登记目录或本性别没有图纸
// 时零帧。
func BlendCollectFramesFor(identity Identity, sex int) ([][]byte, error) {
	fn := blendCollectIDs.Load()
	if fn == nil {
		return nil, nil
	}
	return BlendCollectFrames(identity.ObjectID, identity.OwnerID, (*fn)(sex))
}
