package entergen

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服 初始账号登陆-任务-入门3-跳过战斗引导.pcapng（2001 线，tools/pcapdump 转储）：
// 学 book_CS_xt_yjjx09 后的九阴志笔记行 #8827 整帧。官服抓包自带的记录表 344 项，
// note_wuxue_rec 在 158 号。
const officialWuxueNoteRow = "1100e64a000cda3f50009e000f0001005129350154d900001f000000696e695c7363656e655c7363686f6f6c32365f78696e677469616e62616f001c000000617265615f7363686f6f6c32365f6368616e6764696e676469616e00020000000d00000043535f78745f796a6a78303900"

// 官服登录批（#211，0x29/0x47，真 LZ 解批）首行体：20261126 / 104752 / born04_QianDengZhen /
// 空区域名 / 2 / taolu_zhenfa_wzyx——串列「u32 长度（含尾 NUL）＋字节＋NUL」，空串＝长度 1。
const officialWuxueNoteLoginRow = "06293501309901001e000000696e695c7363656e655c626f726e30345f5169616e44656e675a68656e00" +
	"0100000000020000001200000074616f6c755f7a68656e66615f777a797800"

var officialWuxueNote = rolestate.WuxueNote{
	Day: 20261201, Time: 55636, Scene: `ini\scene\school26_xingtianbao`,
	Area: "area_school26_changdingdian", Kind: 2, Name: "CS_xt_yjjx09",
}

// TestWuxueNoteRowMatchesOfficial 运行期追加行与官服整帧逐字节一致（只有记录号不同：本仓
// 记录表多 9 项，按名取号）。
func TestWuxueNoteRowMatchesOfficial(t *testing.T) {
	official := mustHex(t, officialWuxueNoteRow)
	if rec := binary.LittleEndian.Uint16(official[10:]); rec != 158 {
		t.Fatalf("官服样本的记录号应为 158，得 %d", rec)
	}
	frame, err := WuxueNoteRowFrame(0x0c004ae6, 0x00503fda, 15, officialWuxueNote)
	if err != nil {
		t.Fatal(err)
	}
	rec := clientdata.MustRecordIndexByName("note_wuxue_rec")
	want := append([]byte(nil), official...)
	binary.LittleEndian.PutUint16(want[10:], rec)
	if !bytes.Equal(frame, want) {
		t.Fatalf("九阴志笔记行与官服不符:\n got %x\nwant %x", frame, want)
	}
	// 行体（去 16B 帧头）与官服登录批里的同一行同形（官服 #15 行体＝批内第 7 行）。
	if body := frame[16:]; !bytes.Equal(body, mustHex(t, officialWuxueNoteRow)[16:]) {
		t.Fatalf("行体异常: %x", body)
	}
}

// TestWuxueNoteLoginBatchMatchesOfficial 登录整块是一张 0x11 多行帧，从第 0 行起按序；每行
// 行体与单行帧同形，首行对上官服登录批的行体。
func TestWuxueNoteLoginBatchMatchesOfficial(t *testing.T) {
	ctx := testContext(t)
	rec := clientdata.MustRecordIndexByName("note_wuxue_rec")
	if frames, err := wuxueNoteRows(ctx, rec); err != nil || len(frames) != 0 {
		t.Fatalf("没有笔记应零帧: %v %x", err, frames)
	}
	ctx.State.WuxueNotes = []rolestate.WuxueNote{
		{Day: 20261126, Time: 104752, Scene: `ini\scene\born04_QianDengZhen`, Kind: 2, Name: "taolu_zhenfa_wzyx"},
		officialWuxueNote,
		{Day: 20261201, Time: 55607, Scene: officialWuxueNote.Scene, Area: officialWuxueNote.Area, Kind: 1, Name: "ng_xt_001"},
	}
	frames, err := wuxueNoteRows(ctx, rec)
	if err != nil || len(frames) != 1 {
		t.Fatalf("三行应是一张多行帧: %v %d", err, len(frames))
	}
	frame := frames[0]
	if frame[0] != 0x11 || binary.LittleEndian.Uint16(frame[10:]) != rec ||
		binary.LittleEndian.Uint16(frame[12:]) != 0 || binary.LittleEndian.Uint16(frame[14:]) != 3 {
		t.Fatalf("多行帧头异常: %x", frame[:16])
	}
	if !bytes.Equal(frame[16:16+len(mustHex(t, officialWuxueNoteLoginRow))], mustHex(t, officialWuxueNoteLoginRow)) {
		t.Fatalf("首行行体与官服登录批不符: %x", frame[16:])
	}
	// 各行行体＝单行帧的行体（运行期追加与登录整块同一份行体）。
	body := frame[16:]
	for i, note := range ctx.State.WuxueNotes {
		single, err := WuxueNoteRowFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, i, note)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(body, single[16:]) {
			t.Fatalf("第 %d 行行体与单行帧不同形:\n batch %x\n single %x", i, body[:len(single)-16], single[16:])
		}
		body = body[len(single)-16:]
	}
	if len(body) != 0 {
		t.Fatalf("多行帧尾随字节: %x", body)
	}
	// 挂载序列里带着这张表（登录行推生效）。
	mounted, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !containsFrameBytes(mounted, frame) {
		t.Fatalf("挂载序列缺九阴志笔记整块")
	}
}

// 官服登录批 7 行的行体首尾相接（#211 去批帧头 15 字节；fxnet2 真 LZ 解批）：
// 两套阵法、三招 CS_jh_cqgf、一本内功、一招带 _sky 后缀的变体，字段值见下表。
const officialWuxueNoteLoginBodies = "06293501309901001e000000696e695c7363656e655c626f726e30345f5169616e44656e675a68656e000100000000020000001200000074616f6c755f7a68656e66615f777a79780006293501309901001e000000696e695c7363656e655c626f726e30345f5169616e44656e675a68656e000100000000020000001200000074616f6c755f7a68656e66615f6366787a00062935013199010019000000696e695c7363656e655c626f726e5f73696e676c655f30310006000000686574616e00020000000d00000043535f6a685f63716766303100062935013199010019000000696e695c7363656e655c626f726e5f73696e676c655f30310006000000686574616e00020000000d00000043535f6a685f63716766303400062935013199010019000000696e695c7363656e655c626f726e5f73696e676c655f30310006000000686574616e00020000000d00000043535f6a685f63716766303600062935016c99010019000000696e695c7363656e655c626f726e5f73696e676c655f30310006000000686574616e00010000000a0000006e675f6a685f303031005129350177d600001a000000696e695c7363656e655c626f726e30315f4d6f48655a68656e0015000000617265615f626f726e30315f6a696d696e67796900020000001100000043535f6a685f6371676630345f736b7900"

// 官服运行期行整帧：轻功 qinggong_4（#2854，类别 3）、内功 ng_xt_001（#8267，类别 1）。
const (
	officialWuxueNoteQingGongRow = "110074aa01047d597a009e000b00010051293501eed600001a000000696e695c7363656e655c626f726e30315f4d6f48655a68656e0015000000617265615f626f726e30315f6a696d696e67796900030000000b00000071696e67676f6e675f3400"
	officialWuxueNoteNeiGongRow  = "1100e64a000cda3f50009e000e0001005129350137d900001f000000696e695c7363656e655c7363686f6f6c32365f78696e677469616e62616f001c000000617265615f7363686f6f6c32365f6368616e6764696e676469616e00010000000a0000006e675f78745f30303100"
)

// officialWuxueNoteLogin 官服登录批 7 行的字段值（解码值；行序即学会序）。
var officialWuxueNoteLogin = []rolestate.WuxueNote{
	{Day: 20261126, Time: 104752, Scene: `ini\scene\born04_QianDengZhen`, Kind: 2, Name: "taolu_zhenfa_wzyx"},
	{Day: 20261126, Time: 104752, Scene: `ini\scene\born04_QianDengZhen`, Kind: 2, Name: "taolu_zhenfa_cfxz"},
	{Day: 20261126, Time: 104753, Scene: `ini\scene\born_single_01`, Area: "hetan", Kind: 2, Name: "CS_jh_cqgf01"},
	{Day: 20261126, Time: 104753, Scene: `ini\scene\born_single_01`, Area: "hetan", Kind: 2, Name: "CS_jh_cqgf04"},
	{Day: 20261126, Time: 104753, Scene: `ini\scene\born_single_01`, Area: "hetan", Kind: 2, Name: "CS_jh_cqgf06"},
	{Day: 20261126, Time: 104812, Scene: `ini\scene\born_single_01`, Area: "hetan", Kind: 1, Name: "ng_jh_001"},
	{Day: 20261201, Time: 54903, Scene: `ini\scene\born01_MoHeZhen`, Area: "area_born01_jimingyi", Kind: 2, Name: "CS_jh_cqgf04_sky"},
}

// 官服运行期轻功行 #2854、内功行 #8267 的字段值。
var (
	officialWuxueNoteQingGong = rolestate.WuxueNote{Day: 20261201, Time: 55022, Scene: `ini\scene\born01_MoHeZhen`, Area: "area_born01_jimingyi", Kind: 3, Name: "qinggong_4"}
	officialWuxueNoteNeiGong  = rolestate.WuxueNote{Day: 20261201, Time: 55607, Scene: `ini\scene\school26_xingtianbao`, Area: "area_school26_changdingdian", Kind: 1, Name: "ng_xt_001"}
)

// TestWuxueNoteKindsMatchOfficial 类别列三个取值（内功 1 / 招式 2 / 轻功 3）都对官服字节：
// 登录整块 7 行的行体逐字节等于官服批内行体；运行期轻功 / 内功两行的行体等于官服整帧的行体。
func TestWuxueNoteKindsMatchOfficial(t *testing.T) {
	ctx := testContext(t)
	ctx.State.WuxueNotes = officialWuxueNoteLogin
	frames, err := wuxueNoteRows(ctx, clientdata.MustRecordIndexByName("note_wuxue_rec"))
	if err != nil || len(frames) != 1 {
		t.Fatalf("7 行应是一张多行帧: %v %d", err, len(frames))
	}
	if !bytes.Equal(frames[0][16:], mustHex(t, officialWuxueNoteLoginBodies)) {
		t.Fatalf("登录整块 7 行行体与官服登录批不符:\n got %x\nwant %s", frames[0][16:], officialWuxueNoteLoginBodies)
	}
	for _, c := range []struct {
		hex  string
		note rolestate.WuxueNote
	}{
		{officialWuxueNoteQingGongRow, rolestate.WuxueNote{Day: 20261201, Time: 55022, Scene: `ini\scene\born01_MoHeZhen`, Area: "area_born01_jimingyi", Kind: 3, Name: "qinggong_4"}},
		{officialWuxueNoteNeiGongRow, officialWuxueNoteNeiGong},
	} {
		official := mustHex(t, c.hex)
		frame, err := WuxueNoteRowFrame(0, 0, 0, c.note)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(frame[16:], official[16:]) {
			t.Fatalf("%s 的笔记行与官服不符:\n got %x\nwant %x", c.note.Name, frame[16:], official[16:])
		}
	}
}

// TestWuxueNoteRowsChunk 行数超过一帧时分帧续接，行号接着走。
func TestWuxueNoteRowsChunk(t *testing.T) {
	ctx := testContext(t)
	rec := clientdata.MustRecordIndexByName("note_wuxue_rec")
	for i := 0; i < wuxueNoteChunk+5; i++ {
		ctx.State.WuxueNotes = append(ctx.State.WuxueNotes,
			rolestate.WuxueNote{Day: 20261201, Time: 55636, Scene: "ini\\scene\\s", Kind: 2, Name: "CS_x"})
	}
	frames, err := wuxueNoteRows(ctx, rec)
	if err != nil || len(frames) != 2 {
		t.Fatalf("%d 行应分两帧: %v %d", len(ctx.State.WuxueNotes), err, len(frames))
	}
	if start, count := binary.LittleEndian.Uint16(frames[0][12:]), binary.LittleEndian.Uint16(frames[0][14:]); start != 0 || count != wuxueNoteChunk {
		t.Fatalf("首帧应从 0 起 %d 行: %d %d", wuxueNoteChunk, start, count)
	}
	if start, count := binary.LittleEndian.Uint16(frames[1][12:]), binary.LittleEndian.Uint16(frames[1][14:]); start != wuxueNoteChunk || count != 5 {
		t.Fatalf("续帧应从 %d 起 5 行: %d %d", wuxueNoteChunk, start, count)
	}
}

func containsFrameBytes(frames [][]byte, want []byte) bool {
	for _, frame := range frames {
		if bytes.Equal(frame, want) {
			return true
		}
	}
	return false
}
