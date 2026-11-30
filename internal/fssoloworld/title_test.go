package fssoloworld

// 头衔链单测：295 佩戴/卸下（所有权/范围闸/幂等）、授予行帧+11812 播报、
// 登录到期核销、整表重放序（行们 → 佩戴位 0x10）、删行/清空、RST1 往返。
// 帧字节级断言在 entergen/titlerecords_test.go。

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// titleIdx362 TitleID 属性官方表位（2433 实测锚；按名解析自动跟随表）。
var titleIdx362 = entergen.NamedProperty("TitleID", entergen.Int32Value(0)).Index

// findTitleIDFrame 遍历 0x10 帧的属性区找 TitleID（i32）值；未找到 ok=false。
// 帧布局：[0]=0x10 [1]=isView [2:6]=obj [6:10]=own [10:12]=count，
// 随后每属性 [idx u16][值]。
func findTitleIDFrame(frames [][]byte) (int32, bool) {
	for _, f := range frames {
		if f[0] != 0x10 || len(f) < 14 {
			continue
		}
		count := int(binary.LittleEndian.Uint16(f[10:12]))
		pos := 12
		for i := 0; i < count && pos+2 <= len(f); i++ {
			idx := binary.LittleEndian.Uint16(f[pos : pos+2])
			if idx == uint16(titleIdx362) && pos+6 <= len(f) {
				return int32(binary.LittleEndian.Uint32(f[pos+2 : pos+6])), true
			}
			pos += 2 + 4 // 本测试只碰单属性帧；多属性帧按 i32 步进即可命中
		}
	}
	return 0, false
}

func titleFramesOf(frames [][]byte) (rows, dels, toasts int) {
	for _, f := range frames {
		switch f[0] {
		case 0x11:
			if recordIndexOf(f) == entergen.RecordTitle {
				rows++
			}
		case 0x12:
			if recordIndexOf(f) == entergen.RecordTitle {
				dels++
			}
		case 0x1E:
			if len(f) >= 4 && f[3] == 2 && int32(binary.LittleEndian.Uint32(f[4:8])) == titleNotifyMsg {
				toasts++
			}
		}
	}
	return
}

func seedTitleRows(pl *Player, rows ...rolestate.TitleRow) {
	pl.roleState.Titles = append(pl.roleState.Titles, rows...)
}

// TestSetTitleWearAndUnwear 295 佩戴：已拥有才可佩戴；幂等零帧；0 卸下只
// 清佩戴位；值经单属性 0x10（idx 362）下发。
func TestSetTitleWearAndUnwear(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	seedTitleRows(pl, rolestate.TitleRow{ID: 30021, Type: 2}, rolestate.TitleRow{ID: 1401, Type: 1})

	s.handleSetTitleCustom(pl, customMsg(clientCustomSetTitle, customInt(30021)))
	if pl.roleState.TitleID != 30021 {
		t.Fatalf("TitleID = %d, want 30021", pl.roleState.TitleID)
	}
	if v, ok := findTitleIDFrame(*frames); !ok || v != 30021 {
		t.Fatalf("0x10 TitleID frame = %d/%v, want 30021/true", v, ok)
	}
	// 幂等：同值再佩戴零帧。
	*frames = nil
	s.handleSetTitleCustom(pl, customMsg(clientCustomSetTitle, customInt(30021)))
	if len(*frames) != 0 {
		t.Fatalf("idempotent wear pushed %d frames, want 0", len(*frames))
	}
	// 卸下（0）：清佩戴位、拥有集合不动。
	*frames = nil
	s.handleSetTitleCustom(pl, customMsg(clientCustomSetTitle, customInt(0)))
	if pl.roleState.TitleID != 0 || len(pl.roleState.Titles) != 2 {
		t.Fatalf("unwear state: id=%d titles=%d", pl.roleState.TitleID, len(pl.roleState.Titles))
	}
	if v, ok := findTitleIDFrame(*frames); !ok || v != 0 {
		t.Fatalf("unwear 0x10 frame = %d/%v, want 0/true", v, ok)
	}
}

// TestSetTitleRejects 未拥有/越界/缺参/坏型全部拒绝且零帧。
func TestSetTitleRejects(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	seedTitleRows(pl, rolestate.TitleRow{ID: 30021, Type: 2})

	for _, bad := range []int32{1401, -1, titleIDMax + 1} {
		s.handleSetTitleCustom(pl, customMsg(clientCustomSetTitle, customInt(bad)))
		if pl.roleState.TitleID != 0 {
			t.Fatalf("reject %d changed TitleID to %d", bad, pl.roleState.TitleID)
		}
	}
	s.handleSetTitleCustom(pl, customMsg(clientCustomSetTitle, customDouble(1.5)))                                                    // 带小数
	s.handleSetTitleCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomSetTitle}}}) // 缺参
	if len(*frames) != 0 {
		t.Fatalf("rejects pushed %d frames, want 0", len(*frames))
	}
}

// TestGrantTitle 入册（分类按目录）+ 单行 0x11 + 11812 播报；重复拥有拒绝。
func TestGrantTitle(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)

	if err := s.grantTitle(pl, 1401, 0, true); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if len(pl.roleState.Titles) != 1 {
		t.Fatalf("titles = %d, want 1", len(pl.roleState.Titles))
	}
	row := pl.roleState.Titles[0]
	if row.ID != 1401 || row.Type != 1 || row.ExpireMs != 0 {
		t.Fatalf("row = %+v", row)
	}
	rows, dels, toasts := titleFramesOf(*frames)
	if rows != 1 || dels != 0 || toasts != 1 {
		t.Fatalf("frames rows=%d dels=%d toasts=%d, want 1/0/1", rows, dels, toasts)
	}
	if def, ok := s.titleCatalogOf().Lookup(1401); !ok || def.Name != "初入武林" || def.Type != 1 {
		t.Fatalf("catalog 1401 = %+v ok=%v（目录锚漂移）", def, ok)
	}
	*frames = nil
	if err := s.grantTitle(pl, 1401, 0, true); !errors.Is(err, errTitleOwned) {
		t.Fatalf("dup grant err = %v, want errTitleOwned", err)
	}
	if rows, _, _ = titleFramesOf(*frames); rows != 0 {
		t.Fatalf("dup grant pushed %d rows, want 0", rows)
	}
	if err := s.grantTitle(pl, titleIDMax+1, 0, true); err == nil {
		t.Fatal("grant beyond titleIDMax should fail")
	}
}

// TestGrantTitleTimed 限时授予落 ExpireMs；目录外 ID 分类回落 1、播报名回
// role_title_<id> 键。
func TestGrantTitleTimed(t *testing.T) {
	s, pl := newCustomTestServer(t)
	expire := time.Now().Add(time.Hour).UnixMilli()
	if err := s.grantTitle(pl, 13610, expire, true); err != nil { // 目录最大 ID（type 5）
		t.Fatalf("grant: %v", err)
	}
	if got := pl.roleState.Titles[0]; got.ExpireMs != expire || got.Type == 0 {
		t.Fatalf("timed row = %+v", got)
	}
	if err := s.grantTitle(pl, 499999, 0, true); err != nil { // 目录外
		t.Fatalf("grant off-catalog: %v", err)
	}
	if got := pl.roleState.Titles[1]; got.Type != 1 {
		t.Fatalf("off-catalog type = %d, want fallback 1", got.Type)
	}
}

// TestTitleLoginPrepareExpire 到期行剔除（保留永久与未到期）；佩戴位指向
// 被剔行时落空；核销零帧（早于任何行下发）。
func TestTitleLoginPrepareExpire(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	now := time.Now().UnixMilli()
	seedTitleRows(pl,
		rolestate.TitleRow{ID: 30021, Type: 2},                                           // 永久
		rolestate.TitleRow{ID: 30022, Type: 1, ExpireMs: now - 1},                        // 已过期
		rolestate.TitleRow{ID: 30023, Type: 1, ExpireMs: now + time.Hour.Milliseconds()}, // 未到期
	)
	pl.roleState.TitleID = 30022

	if got := s.titleLoginPrepare(pl); got != 1 {
		t.Fatalf("expired = %d, want 1", got)
	}
	if len(pl.roleState.Titles) != 2 || pl.roleState.Titles[0].ID != 30021 ||
		pl.roleState.Titles[1].ID != 30023 {
		t.Fatalf("kept rows = %+v", pl.roleState.Titles)
	}
	if pl.roleState.TitleID != 0 {
		t.Fatalf("worn after sweep = %d, want 0", pl.roleState.TitleID)
	}
	if len(*frames) != 0 {
		t.Fatalf("prepare pushed %d frames, want 0", len(*frames))
	}
}

// TestPushTitleRowsReplay 整表重放：每行一条 0x11（行序=切片序）→ 佩戴位
// 0x10 收尾；空表且未佩戴零帧。
func TestPushTitleRowsReplay(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	seedTitleRows(pl,
		rolestate.TitleRow{ID: 30021, Type: 2},
		rolestate.TitleRow{ID: 30022, Type: 1},
	)
	pl.roleState.TitleID = 30022

	if got := s.pushTitleRows(pl); got != 3 {
		t.Fatalf("pushTitleRows = %d, want 3 (2 rows + 1 prop)", got)
	}
	var ids []uint32
	for _, f := range *frames {
		if f[0] == 0x11 && recordIndexOf(f) == entergen.RecordTitle {
			ids = append(ids, binary.LittleEndian.Uint32(f[16:20]))
		}
	}
	if len(ids) != 2 || ids[0] != 30021 || ids[1] != 30022 {
		t.Fatalf("replay ids = %v", ids)
	}
	last := (*frames)[len(*frames)-1]
	if v, ok := findTitleIDFrame([][]byte{last}); !ok || v != 30022 {
		t.Fatalf("last frame not TitleID 0x10 = %d/%v", v, ok)
	}

	// clientReady 重放窗口含头衔行与佩戴位。
	*frames = nil
	s.clientReady(pl)
	rows, _, _ := titleFramesOf(*frames)
	if rows != 2 {
		t.Fatalf("clientReady title rows = %d, want 2", rows)
	}
	if v, ok := findTitleIDFrame(*frames); !ok || v != 30022 {
		t.Fatalf("clientReady TitleID frame = %d/%v", v, ok)
	}

	// 空表未佩戴零帧。
	pl.roleState.Titles, pl.roleState.TitleID = nil, 0
	*frames = nil
	if got := s.pushTitleRows(pl); got != 0 || len(*frames) != 0 {
		t.Fatalf("empty replay = %d frames", len(*frames))
	}
}

// TestRemoveAndClearTitle 删行（佩戴中先卸）与清空（倒序 0x12）。
func TestRemoveAndClearTitle(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	seedTitleRows(pl,
		rolestate.TitleRow{ID: 30021, Type: 2},
		rolestate.TitleRow{ID: 30022, Type: 1},
	)
	pl.roleState.TitleID = 30021

	if err := s.removeTitle(pl, 30021); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(pl.roleState.Titles) != 1 || pl.roleState.Titles[0].ID != 30022 {
		t.Fatalf("rows after remove = %+v", pl.roleState.Titles)
	}
	if pl.roleState.TitleID != 0 {
		t.Fatalf("worn after remove = %d", pl.roleState.TitleID)
	}
	rows, dels, _ := titleFramesOf(*frames)
	if rows != 0 || dels != 1 {
		t.Fatalf("remove frames rows=%d dels=%d, want 0/1", rows, dels)
	}

	*frames = nil
	if got := s.clearTitles(pl); got != 1 {
		t.Fatalf("clear removed %d, want 1", got)
	}
	if _, dels, _ = titleFramesOf(*frames); dels != 1 {
		t.Fatalf("clear dels = %d, want 1", dels)
	}
	if pl.roleState.Titles != nil || pl.roleState.TitleID != 0 {
		t.Fatalf("clear state: %+v/%d", pl.roleState.Titles, pl.roleState.TitleID)
	}
}

// TestTitleDomainRST1RoundTrip 头衔域存档往返 + omitempty（旧档兼容）。
func TestTitleDomainRST1RoundTrip(t *testing.T) {
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	state.Titles = []rolestate.TitleRow{
		{ID: 30021, Type: 2},
		{ID: 30022, Type: 1, ExpireMs: 1700000000123},
	}
	state.TitleID = 30021
	raw, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(back.Titles) != 2 || back.Titles[1].ExpireMs != 1700000000123 || back.TitleID != 30021 {
		t.Fatalf("回读不一致: %+v id=%d", back.Titles, back.TitleID)
	}

	fresh, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	rawFresh, err := rolestate.MarshalRoleState(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawFresh, "titles") || strings.Contains(rawFresh, "titleID") {
		t.Fatalf("空头衔域应省略: %s", rawFresh)
	}
}
