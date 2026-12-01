package attrdef

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

func writeFlags(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), PushFlagsFileName)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// 标志文件：realtime=1 入可推面；属性名须在官方表、线型须相符；f64 列不能标
// realtime（本仓无编码，推了就 panic）。
func TestLoadPushFlagsFile(t *testing.T) {
	path := writeFlags(t, `<Object>
	<Property name="PhyDef" type="3" realtime="1"/>
	<Property name="HP" realtime="1"/>
	<Property name="Str" type="3"/>
	<Property name="LastLoginDate" type="6" realtime="0"/>
</Object>`)
	set, err := LoadPushFlagsFile(path)
	if err != nil {
		t.Fatalf("LoadPushFlagsFile: %v", err)
	}
	if len(set) != 2 || !set["PhyDef"] || !set["HP"] || set["Str"] {
		t.Fatalf("可推面 = %v", set)
	}

	for name, body := range map[string]string{
		"属性不在官方表":          `<Object><Property name="NopeXYZ" realtime="1"/></Object>`,
		"线型不符":             `<Object><Property name="PhyDef" type="7" realtime="1"/></Object>`,
		"f64 列标了 realtime": `<Object><Property name="LastLoginDate" type="6" realtime="1"/></Object>`,
		"缺 name":           `<Object><Property type="3" realtime="1"/></Object>`,
		"同名重复":             `<Object><Property name="HP" realtime="1"/><Property name="HP"/></Object>`,
	} {
		if _, err := LoadPushFlagsFile(writeFlags(t, body)); err == nil {
			t.Errorf("%s：应报错", name)
		}
	}
}

// 生成 → 回读 = 内嵌白名单里玩家域可推的那部分（线型 6 的 7 个标 0）。
func TestFormatPushFlagsRoundTrip(t *testing.T) {
	text, err := FormatPushFlags(PushableNames())
	if err != nil {
		t.Fatal(err)
	}
	path := writeFlags(t, text)
	set, err := LoadPushFlagsFile(path)
	if err != nil {
		t.Fatalf("回读: %v", err)
	}
	want := 0
	for _, name := range PushableNames() {
		if EncodableName(name) {
			want++
			if !set[name] {
				t.Errorf("%s 应为 realtime", name)
			}
		} else if set[name] {
			t.Errorf("%s 不可编码，不该是 realtime", name)
		}
	}
	if len(set) != want {
		t.Fatalf("回读 %d 个，期望 %d", len(set), want)
	}
	if strings.Contains(text, "realtime=\"0\"") == false || !strings.Contains(text, "note=") {
		t.Fatal("线型 6 的行应标 0 并带备注")
	}
	if _, err := FormatPushFlags([]string{"NopeXYZ"}); err == nil {
		t.Fatal("不在官方表的属性应报错")
	}
	_, _ = clientdata.PlayerProperty("PhyDef")
}

// UsePushable 换可推面、换回内嵌白名单。
func TestUsePushable(t *testing.T) {
	t.Cleanup(func() { UsePushable(nil, "") })
	before, source := PushableCount(), PushableSource()
	UsePushable(map[string]bool{"PhyDef": true}, "test")
	if !Pushable("PhyDef") || Pushable("HP") || PushableCount() != 1 || PushableSource() != "test" {
		t.Fatalf("换后可推面异常：PhyDef=%v HP=%v n=%d src=%s", Pushable("PhyDef"), Pushable("HP"), PushableCount(), PushableSource())
	}
	if names := PushableNames(); len(names) != 1 || names[0] != "PhyDef" {
		t.Fatalf("PushableNames = %v", names)
	}
	UsePushable(nil, "")
	if PushableCount() != before || PushableSource() != source || !Pushable("HP") {
		t.Fatalf("换回后异常：n=%d src=%s", PushableCount(), PushableSource())
	}
}
