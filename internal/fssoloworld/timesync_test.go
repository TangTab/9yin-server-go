package fssoloworld

// timesync_test.go 对时心跳 C2S m924 → S2C m294（custom.go handleMsgDelay）：用户 2026-12-17
// 「游戏内的时间没走 固定在 00:00」——本服此前一条不应答，客户端 MessageDelay 的服务器时间
// 一直是 0，游戏时钟每秒算出 0 秒就原样返回。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// TestTimeSyncReply m294 的线形对官服样本（「时间与马车跨场景」7074 线 21:28:45：请求
// [924, 7735393] → [294, 7735393, 13441987725000, 1797514125, 46373.89496527778]）；m924 一条
// 应答一帧、回显客户端毫秒、三个时间取同一时刻；选角后不应答。
func TestTimeSyncReply(t *testing.T) {
	golden, err := entergen.CustomMessageFrame(entergen.MsgTimeSync, entergen.CustomInt64(7735393),
		entergen.CustomInt64(13441987725000), entergen.CustomInt64(1797514125), entergen.CustomFloat64(46373.89496527778))
	if err != nil {
		t.Fatal(err)
	}
	got, err := entergen.TimeSyncReplyFrame(7735393, time.Unix(1797514125, 0).In(time.FixedZone("CST", 8*3600)))
	if err != nil || !bytes.Equal(got, golden) {
		t.Fatalf("m294 线形 = %x（err=%v），want %x", got, err, golden)
	}

	s, alpha, _, _, _ := weatherFix(t)
	sent := captureWeatherSends(t)
	ask := entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomMsgDelay}, {Type: 3, Int64: 7735393}}}
	s.dispatchCustom(alpha, ask)
	if len(*sent) != 1 || (*sent)[0].pl != alpha {
		t.Fatalf("对时应答 = %d 帧（want 1，发给本人）", len(*sent))
	}
	// 头 3 字节后是 [int32 消息号][int64 ×3]，尾值是 double（本用例不读）。
	f := (*sent)[0].frame
	if len(f) < 3+1+4+3*(1+8) || f[0] != 0x1E || f[3] != 2 || int32(binary.LittleEndian.Uint32(f[4:])) != entergen.MsgTimeSync {
		t.Fatalf("应答不是 m294：%x", f[:min(len(f), 16)])
	}
	var vals [3]int64
	off := 8 // 消息号之后
	for i := range vals {
		if f[off] != 3 {
			t.Fatalf("第 %d 个 int64 的类型字节 = %d", i+1, f[off])
		}
		vals[i] = int64(binary.LittleEndian.Uint64(f[off+1:]))
		off += 9
	}
	echo, fileTime, unix := vals[0], vals[1], vals[2]
	if echo != 7735393 {
		t.Fatalf("回显的客户端毫秒 = %d，want 7735393", echo)
	}
	if ms := fileTime - 11644473600000 - unix*1000; ms < 0 || ms >= 1000 {
		t.Fatalf("FILETIME 毫秒 %d 与 unix 秒 %d 不是同一时刻（差 %d 毫秒）", fileTime, unix, ms)
	}

	// 退到选角后（selectreturn.go）不应答——官服离场簇开始后对时也没有应答。
	alpha.atSelect = true
	s.dispatchCustom(alpha, ask)
	if len(*sent) != 1 {
		t.Fatalf("选角后发了 %d 帧对时应答，want 0", len(*sent)-1)
	}
}
