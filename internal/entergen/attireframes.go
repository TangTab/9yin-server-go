package entergen

// attireframes.go 梳妆阁图纸相关的帧：玩家记录表 blend_collect_rec 的整推（一张图纸
// 一行：图纸可用与否的数据源，客户端 AttireItemActive / GetAttireItemConfigList 读它）
// 与 blend_collect_suit（精修的四个套装槽，一行一套）。
//
// 官方 0x0A 表：blend_collect_rec＝下标 179，列型 [7 3 3 1]（窄串 / int32 / int32 /
// byte）＝ConfigID / OWNNUM / USEDNUM / ACTIVE（参考服真机跑通的填法；官服无帧样本）。
// 全解锁口径：OWN=1 / USED=0 / ACTIVE=1，只推本性别的那一半（Tab_b_ 男 / Tab_g_ 女）。
//
// blend_collect_suit＝下标 180，列型 [7]（窄串）＝"图纸cfg,图纸cfg,…"（客户端
// form_attire_jianghu.lua QueryRecord(row, 0) 按逗号拆；行 0..3 对应套装下拉 1..4）。
// 官服帧（初始账号登陆-完整引导-女 17.713 / 17.827）：恒推四行含空槽——首登逐行加四次，
// 重入一张 0x11 四整行（row=0 rows=4，四行各 01 00 00 00 00＝空窄串）；行号恒在，
// 运行期保存只 0x13 改第 0 格。本仓走挂载计划（MountPlan，登录 PreReadyFrames 与切图
// 重入推；gm flush 重放的 ReadyFrames 不含挂载计划行——重放前不要清这张表，清了不重推）。

import (
	"fmt"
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
	return RecordClearFrames(objectID, ownerID, clientdata.MustRecordIndexByName("blend_collect_rec"), rows)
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

// ---- blend_collect_suit 精修套装槽 ----

// BlendCollectSuitRows blend_collect_suit 恒推的行数（四个套装槽，含空槽：行号恒在，
// 运行期保存只改格不增删行）。
const BlendCollectSuitRows = 4

// RecordBlendCollectSuit blend_collect_suit 的记录下标（编码期 panic 暴露错绑）。
var RecordBlendCollectSuit = clientdata.MustRecordIndexByName("blend_collect_suit")

// BlendCollectSuitFrames blend_collect_suit 整推：一张 0x11 四整行（官服重入形），每行
// (suit)——列型 [7] 窄串，内容 "图纸cfg,图纸cfg,…"，空槽空串。只往刚建好的玩家对象上推
// （登录 / 0x0C 清场之后；挂载计划行源 mount.go blendCollectSuitRows）。
func BlendCollectSuitFrames(objectID, ownerID uint32, suits [4]string) ([][]byte, error) {
	rows := make([][]RecordCell, len(suits))
	for i, suit := range suits {
		rows[i] = []RecordCell{RecordString(suit)}
	}
	frame, err := RecordAddCellsRowsFrame(objectID, ownerID, RecordBlendCollectSuit, 0, rows)
	if err != nil {
		return nil, err
	}
	return [][]byte{frame}, nil
}

// BlendCollectSuitGridFrame 保存套装：第 row 行（0..3）的第 0 格改写为 suit。
func BlendCollectSuitGridFrame(objectID, ownerID uint32, row int, suit string) ([]byte, error) {
	if row < 0 || row >= BlendCollectSuitRows {
		return nil, fmt.Errorf("blend_collect_suit row %d outside 0..%d", row, BlendCollectSuitRows-1)
	}
	return RecordGridFrame(objectID, ownerID, RecordBlendCollectSuit, uint16(row), GridString(0, suit))
}

// blendCollectSuitRows 挂载计划的行推（mount.go rowGenerators 按名登记）：恒四行。
func blendCollectSuitRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	if recordIndex != RecordBlendCollectSuit {
		return nil, fmt.Errorf("blend_collect_suit generator bound to record %d, want %d", recordIndex, RecordBlendCollectSuit)
	}
	return BlendCollectSuitFrames(ctx.Identity.ObjectID, ctx.Identity.OwnerID, ctx.State.AttireSuits)
}
