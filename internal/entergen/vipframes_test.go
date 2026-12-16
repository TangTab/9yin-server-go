package entergen

// vipframes_test.go vip_info_rec（名俊 / 精修）帧：官方 schema、登录整推两行与官服
// 重入形态逐字节对拍、0x13 单格帧与官服首登形态逐字节对拍、运行期变更三格的次序、
// 挂载计划行源、0x0D 的在期位。官服字节取自 资料\初始账号登陆-跳过引导-男
//（64.556 首登形态 / 70.434 重入形态，tools/pcapdump 转储）。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服首登形态的玩家身份（初始账号登陆-跳过引导-男 64.556）。
const (
	vipOfficialObj  = 0x3d0000f3
	vipOfficialOwn  = 0x00000611
	vipOfficialTime = 1786727587 // 0x6a7f4ca3：非 VIP 号的到期秒（过去的时刻）
)

// vipHex 解官服帧明文（带空格的分字节写法）。
func vipHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVipInfoRecordSchema(t *testing.T) {
	cardSchema(t, "vip_info_rec", 41, []byte{1, 1, 4, 2, 3, 4, 3})
	if RecordVipInfo != 41 {
		t.Fatalf("RecordVipInfo = %d, want 41", RecordVipInfo)
	}
}

// 0x13 单格帧与官服首登形态逐字节一致：[r0 c0]=型（byte）、[r0 c2]=到期秒（int64）。
func TestVipInfoGridFrameMatchesOfficial(t *testing.T) {
	typeCell, err := RecordGridFrame(vipOfficialObj, vipOfficialOwn, RecordVipInfo, 0, GridByte(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if want := vipHex(t, "13 00 f3 00 00 3d 11 06 00 00 29 00 01 00 00 00 00 01"); !bytes.Equal(typeCell, want) {
		t.Fatalf("型格帧:\n got %x\nwant %x", typeCell, want)
	}
	timeCell, err := RecordGridFrame(vipOfficialObj, vipOfficialOwn, RecordVipInfo, 0, GridInt64(vipColValidTime, vipOfficialTime))
	if err != nil {
		t.Fatal(err)
	}
	if want := vipHex(t, "13 00 f3 00 00 3d 11 06 00 00 29 00 01 00 00 00 02 a3 4c 7f 6a 00 00 00 00"); !bytes.Equal(timeCell, want) {
		t.Fatalf("到期格帧:\n got %x\nwant %x", timeCell, want)
	}
}

// 登录整推与官服重入形态逐字节一致：一张 0x11 两行整值，非 VIP 两行在期位都是 0、
// 行 0＝型 1 名俊、行 1＝型 2 精修。
func TestVipInfoRowFramesMatchOfficial(t *testing.T) {
	var st rolestate.RoleState
	st.Vip.End[1] = vipOfficialTime
	st.Vip.End[2] = vipOfficialTime
	frames, err := VipInfoRowFrames(vipOfficialObj, vipOfficialOwn, &st, vipOfficialTime+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("应是一张 0x11 两行帧，得 %d 张", len(frames))
	}
	record, rowStart, rows := cardFrameHead(t, frames[0])
	if record != 41 || rowStart != 0 || rows != 2 {
		t.Fatalf("帧头 rec=%d rowStart=%d rows=%d, want 41/0/2", record, rowStart, rows)
	}
	body := frames[0][16:]
	// 每行 28 字节：byte 型 / byte 在期 / int64 到期 / u16 / int32 / int64 / int32（官服 70.434 的行体）。
	if want := vipHex(t, "01 00 a3 4c 7f 6a 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"+
		" 02 00 a3 4c 7f 6a 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00"); !bytes.Equal(body, want) {
		t.Fatalf("行体:\n got %x\nwant %x", body, want)
	}
	// 帧头的对象 / 归属位。
	if got := binary.LittleEndian.Uint32(frames[0][2:]); got != vipOfficialObj {
		t.Fatalf("obj = %x, want %x", got, vipOfficialObj)
	}
	if got := binary.LittleEndian.Uint32(frames[0][6:]); got != vipOfficialOwn {
		t.Fatalf("own = %x, want %x", got, vipOfficialOwn)
	}
}

// 在期行：在期位 1、到期秒 / 累计天各就各位；过期 / 未开通 0。累计列按官服口径
// 发天数（大号包样本 38；ui_vip_alltime 直接显示「N 天」）——存档 2592000s → 30。
func TestVipInfoRowCellsValues(t *testing.T) {
	var st rolestate.RoleState
	now := int64(1_800_000_000)
	st.Vip.End[1], st.Vip.Total[1] = now+86400, 2592000
	cells := VipInfoRowCells(&st, rolestate.VipTypeNormal, now)
	if len(cells) != 7 {
		t.Fatalf("列数 = %d, want 7", len(cells))
	}
	if *cells[0].Byte != 1 || *cells[1].Byte != 1 || *cells[2].Int64 != now+86400 || *cells[4].Int != 30 {
		t.Fatalf("名俊在期行 = %+v", cells)
	}
	expired := VipInfoRowCells(&st, rolestate.VipTypeNormal, now+86400)
	if *expired[1].Byte != 0 {
		t.Fatal("到期时刻起在期位应为 0")
	}
	cold := VipInfoRowCells(&st, rolestate.VipTypeJingXiu, now)
	if *cold[0].Byte != 2 || *cold[1].Byte != 0 || *cold[2].Int64 != 0 {
		t.Fatalf("未开通的精修行 = %+v", cold)
	}
	if got := VipInfoRowCells(&st, 7, now); slices.ContainsFunc(got, func(c RecordCell) bool { return c != (RecordCell{}) }) {
		t.Fatalf("型越界应给全零行: %+v", got)
	}
}

// 运行期变更：行号＝型－1，三格各一帧，次序 到期秒 → 累计天 → 在期标志（标志格最后，
// 客户端表绑定只认它刷 UI）。累计格发天数（存档 2592000s → 30 天）。
func TestVipInfoChangeFrames(t *testing.T) {
	var st rolestate.RoleState
	now := int64(1_800_000_000)
	st.Vip.End[1], st.Vip.Total[1] = now+30*86400, 2592000
	frames, err := VipInfoChangeFrames(1, 2, &st, rolestate.VipTypeNormal, now)
	if err != nil {
		t.Fatal(err)
	}
	type grid struct {
		row, col int
		value    int64
	}
	var got []grid
	for _, f := range frames {
		if f[0] != 0x13 || binary.LittleEndian.Uint16(f[10:]) != 41 || binary.LittleEndian.Uint16(f[12:]) != 1 {
			t.Fatalf("不是 vip_info_rec 的单格 0x13 帧: %x", f)
		}
		row, col := int(binary.LittleEndian.Uint16(f[14:])), int(f[16])
		raw := f[17:]
		var value int64
		switch len(raw) {
		case 1:
			value = int64(raw[0])
		case 4:
			value = int64(binary.LittleEndian.Uint32(raw))
		case 8:
			value = int64(binary.LittleEndian.Uint64(raw))
		default:
			t.Fatalf("格值宽 %d 未知: %x", len(raw), f)
		}
		got = append(got, grid{row, col, value})
	}
	want := []grid{{0, vipColValidTime, now + 30*86400}, {0, vipColTotalTime, 30}, {0, vipColStatus, 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("改格 = %+v, want %+v", got, want)
	}
	// 精修落在行 1；关闭后在期位 0。
	frames, err = VipInfoChangeFrames(1, 2, &st, rolestate.VipTypeJingXiu, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 || binary.LittleEndian.Uint16(frames[2][14:]) != 1 || frames[2][17] != 0 {
		t.Fatalf("精修改格应在行 1 且未开通时标志 0: %x", frames)
	}
	if frames, err = VipInfoChangeFrames(1, 2, &st, 9, now); err != nil || len(frames) != 0 {
		t.Fatalf("型越界应零帧: %v %x", err, frames)
	}
}

// 挂载计划行源：登录簇恒带一张 vip_info_rec 两行帧。
func TestMountSequenceCarriesVipRows(t *testing.T) {
	ctx := testContext(t)
	ctx.State.Vip.End[rolestate.VipTypeNormal] = time.Now().Add(time.Hour).Unix()
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range frames {
		if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:]) == RecordVipInfo {
			found++
			if rows := binary.LittleEndian.Uint16(f[14:]); rows != 2 {
				t.Fatalf("vip_info_rec 行数 = %d, want 2", rows)
			}
			// 行 0 的在期位（名俊在期）。
			if f[17] != 1 {
				t.Fatalf("名俊在期位 = %d, want 1", f[17])
			}
		}
	}
	if found != 1 {
		t.Fatalf("登录簇应恰有一张 vip_info_rec 行帧，得 %d", found)
	}
	_ = clientdata.MustRecordIndexByName // 官方表按名可解析（缺名 panic）
}

// 0x0D 在期位：名俊在期带 VipStatus=1，精修在期带 SuperVipStatus=1；都不在期不带。
func TestAppearancePropsVipStatus(t *testing.T) {
	ctx := testContext(t)
	has := func(name string) bool {
		return slices.ContainsFunc(appearanceProps(ctx), func(p IndexedProperty) bool { return p.Name == name })
	}
	if has("VipStatus") || has("SuperVipStatus") {
		t.Fatal("非 VIP 的 0x0D 不该带在期位")
	}
	ctx.State.Vip.End[rolestate.VipTypeNormal] = time.Now().Add(time.Hour).Unix()
	if !has("VipStatus") || has("SuperVipStatus") {
		t.Fatal("名俊在期应只带 VipStatus")
	}
	ctx.State.Vip.End[rolestate.VipTypeJingXiu] = time.Now().Add(time.Hour).Unix()
	props := VipActiveProps(&ctx.State, time.Now().Unix())
	if len(props) != 2 || props[0].Name != "VipStatus" || props[1].Name != "SuperVipStatus" {
		t.Fatalf("在期位 = %+v", props)
	}
	for _, p := range props {
		if p.Index != playerIdx(p.Name) {
			t.Fatalf("%s 的下标 = %d, want %d", p.Name, p.Index, playerIdx(p.Name))
		}
	}
	if VipStatusPropName(0) != "" || VipStatusPropName(3) != "" {
		t.Fatal("型越界应无属性名")
	}
}
