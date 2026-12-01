package fssoloworld

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
)

// 启动期读属性同步标志：仓内 testdata 的 property_flags.xml 接管 0x10 可推面
// （与内嵌白名单的玩家域部分一致）；数据根另放一份就以它为准；不合法的文件
// 退回内嵌白名单。
func TestLoadPushFlags(t *testing.T) {
	t.Cleanup(func() { attrdef.UsePushable(nil, "") })

	newNpcTestServer(t)
	if !strings.Contains(attrdef.PushableSource(), attrdef.PushFlagsFileName) {
		t.Fatalf("仓内数据根有 %s，启动后应接管可推面，得 %q", attrdef.PushFlagsFileName, attrdef.PushableSource())
	}
	for _, name := range attrdef.PushableNames() {
		if attrdef.EncodableName(name) && !attrdef.Pushable(name) {
			t.Fatalf("标志文件生效后 %s 应仍可推", name)
		}
	}

	root := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(root, attrdef.PushFlagsFileName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	write(`<Object><Property name="PhyDef" type="3" realtime="1"/><Property name="HP" realtime="0"/></Object>`)
	newNpcTestServer(t)
	if !attrdef.Pushable("PhyDef") || attrdef.Pushable("HP") || attrdef.PushableCount() != 1 {
		t.Fatalf("数据根的标志文件应接管可推面：PhyDef=%v HP=%v n=%d src=%s",
			attrdef.Pushable("PhyDef"), attrdef.Pushable("HP"), attrdef.PushableCount(), attrdef.PushableSource())
	}

	write(`<Object><Property name="NopeXYZ" realtime="1"/></Object>`)
	newNpcTestServer(t)
	if strings.Contains(attrdef.PushableSource(), attrdef.PushFlagsFileName) || !attrdef.Pushable("HP") {
		t.Fatalf("不合法的标志文件应退回内嵌白名单：src=%s HP=%v", attrdef.PushableSource(), attrdef.Pushable("HP"))
	}
}

// tracePanelSkipped 每个属性名只记一次（进程级去重表：测试里先清，整包并跑时
// 别的用例可能已经记过同名属性）。
func TestTracePanelSkippedOnce(t *testing.T) {
	s := newNpcTestServer(t)
	// 进程级去重表：用本测试独占的名字，前后清掉，整包并跑不受别处影响。
	const a, b = "ZzTestSkippedA", "ZzTestSkippedB"
	panelSkippedTraced.Delete(a)
	panelSkippedTraced.Delete(b)
	t.Cleanup(func() {
		panelSkippedTraced.Delete(a)
		panelSkippedTraced.Delete(b)
	})
	var lines []string
	quiet := s.opt.Logf
	s.opt.Logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	s.tracePanelSkipped([]string{a, a, b})
	s.tracePanelSkipped([]string{a})
	s.opt.Logf = quiet
	if len(lines) != 2 {
		t.Fatalf("应记 2 条（去重），得 %d: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], a) || !strings.Contains(lines[1], b) {
		t.Fatalf("提示内容错：%v", lines)
	}
}
