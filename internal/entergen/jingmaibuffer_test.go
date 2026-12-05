package entergen

// jingmaibuffer_test.go View45 登录行的经脉 buff 三列（BufferID/
// BufferCondition/BufferLevel）：官服大号登录逆脉行在 Level 之后、MaxLevel
// 之前原样下发（属性系统取证 §7.1）；没带 BufferID 的行整组省略（登录
// golden 不动），开通形无样本不带。

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 带全套三列的登录行（阳维 152 级：buff 档 2）。
func TestJingMaiRowBufferColumns(t *testing.T) {
	m := rolestate.Meridian{ConfigID: "jm_yangwei", StaticData: 16, Level: 152,
		Total: 15800, BufferID: "buf_jm_yangwei", BufferLevel: 2}
	frame, err := ViewAddFrame(ViewportJingMai, 1, jingMaiLoginViewRow(m))
	if err != nil {
		t.Fatal(err)
	}
	row := decodeViewRowProps(t, frame)
	for name, want := range map[string]string{
		"BufferID": "buf_jm_yangwei", "BufferLevel": "2",
	} {
		if row[name] != want {
			t.Errorf("%s = %q, want %q（行 = %v）", name, row[name], want, row)
		}
	}
	// 列序：Level → BufferID → BufferLevel → MaxLevel（取证 §7.1 的行内次序）。
	order := []string{"Level", "BufferID", "BufferLevel", "MaxLevel"}
	last := -1
	for _, name := range order {
		at := viewRowPropOffset(t, frame, name)
		if at < 0 {
			t.Fatalf("行缺 %s 列: %v", name, row)
		}
		if at <= last {
			t.Errorf("列序不符：%s 在前一列之前（%v）", name, order)
		}
		last = at
	}
}

// 逆脉顶档：带条件列、缺 BufferLevel 键（[123216] 形态）→ BufferLevel 省略。
func TestJingMaiRowBufferConditionColumn(t *testing.T) {
	m := rolestate.Meridian{ConfigID: "jm_shoutaiyin_ni", StaticData: 23, Level: 216,
		BufferID: "buff_shoutaiyin_ni", BufferCondition: "202462"}
	frame, err := ViewAddFrame(ViewportJingMai, 1, jingMaiLoginViewRow(m))
	if err != nil {
		t.Fatal(err)
	}
	row := decodeViewRowProps(t, frame)
	if row["BufferID"] != "buff_shoutaiyin_ni" || row["BufferCondition"] != "202462" {
		t.Errorf("逆脉行 buff 列不符: %v", row)
	}
	if _, has := row["BufferLevel"]; has {
		t.Errorf("缺 BufferLevel 键的档应省略该列: %v", row)
	}
}

// 没带 buff 位的登录行整组省略——登录 golden 的既有形状不变。
func TestJingMaiRowWithoutBuffer(t *testing.T) {
	frame, err := ViewAddFrame(ViewportJingMai, 1, jingMaiLoginViewRow(rolestate.GuideMeridians[0]))
	if err != nil {
		t.Fatal(err)
	}
	row := decodeViewRowProps(t, frame)
	for _, name := range []string{"BufferID", "BufferCondition", "BufferLevel"} {
		if _, has := row[name]; has {
			t.Errorf("无 buff 位的行不应带 %s 列: %v", name, row)
		}
	}
}

// viewRowPropOffset 一位列在帧内的字节偏移（缺席 -1）：按属性号小端找。
func viewRowPropOffset(t *testing.T, frame []byte, name string) int {
	t.Helper()
	idx := playerIdx(name)
	for at := 7; at+1 < len(frame); at++ {
		if int(frame[at])|int(frame[at+1])<<8 == int(idx) {
			return at
		}
	}
	return -1
}

// 存档往返：三字段 JSON 带 omitempty，空值不落键。
func TestMeridianBufferJSONRoundTrip(t *testing.T) {
	m := rolestate.Meridian{ConfigID: "jm_yinwei", StaticData: 15, Level: 9,
		BufferID: "buf_jm_yinwei", BufferCondition: "202468", BufferLevel: 3}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var back rolestate.Meridian
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back != m {
		t.Fatalf("往返不符:\n got %+v\nwant %+v", back, m)
	}
	empty, _ := json.Marshal(rolestate.Meridian{ConfigID: "jm_dantian", StaticData: 41})
	for _, key := range []string{`"bufferID"`, `"bufferCondition"`, `"bufferLevel"`} {
		if strings.Contains(string(empty), key) {
			t.Errorf("空 buff 位不应落键 %s: %s", key, empty)
		}
	}
}
