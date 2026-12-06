package script

// api_cultivation_test.go 修炼族扩展面（api_cultivation.go）：nx_faculty_info 多返回值、
// 三个 nx_add_* 把（玩家, n）交给 CultivationHost 并回实入账；n 非正数 / 句柄不是
// 对象不调宿主；宿主没有这一面按 0 返回、不中断脚本。

import (
	"fmt"
	"strings"
	"testing"
)

// cultivationWorld 带 CultivationHost 的世界；Custom 把下行参数记下来给断言。
type cultivationWorld struct {
	*extWorld
	calls []string
	got   [][]Value
}

func (w *cultivationWorld) Custom(self Handle, args ...Value) { w.got = append(w.got, args) }

func (w *cultivationWorld) FacultyInfo(self Handle) (kind, level, fill, total, maxLevel int) {
	w.calls = append(w.calls, fmt.Sprintf("info %d", self.ID))
	return 2, 3, 120, 19950, 5
}

func (w *cultivationWorld) AddFaculty(self Handle, n int64) int64 {
	w.calls = append(w.calls, fmt.Sprintf("faculty %d %d", self.ID, n))
	return n - 1
}

func (w *cultivationWorld) AddFacultyFill(self Handle, n int64) int64 {
	w.calls = append(w.calls, fmt.Sprintf("fill %d %d", self.ID, n))
	return n / 2
}

func (w *cultivationWorld) AddZhenQi(self Handle, n int64, free bool) int64 {
	w.calls = append(w.calls, fmt.Sprintf("zhenqi %d %d %v", self.ID, n, free))
	return n
}

const cultivationScript = `
function run(player)
	local kind, level, fill, total, max_level = nx_faculty_info(player)
	nx_custom(player, 800, nx_string("info"), nx_int(kind), nx_int(level), nx_int(fill), nx_int(total), nx_int(max_level))
	nx_custom(player, 800, nx_string("faculty"), nx_int(nx_add_faculty(player, 500)))
	nx_custom(player, 800, nx_string("fill"), nx_int(nx_add_faculty_fill(player, 10000)))
	-- 真气：第三参按 Lua 真值——缺省 / nil / false＝占额度，true / 非 0 数＝不占
	nx_custom(player, 800, nx_string("zhenqi"), nx_int(nx_add_zhenqi(player, 50000)),
		nx_int(nx_add_zhenqi(player, 50000, false)), nx_int(nx_add_zhenqi(player, 50000, nil)),
		nx_int(nx_add_zhenqi(player, 50000, true)), nx_int(nx_add_zhenqi(player, 50000, 1)))
	-- 非正数 / 不是对象：不调宿主，回 0
	nx_custom(player, 800, nx_string("zero"), nx_int(nx_add_faculty(player, 0)), nx_int(nx_add_zhenqi(player, -5, true)),
		nx_int(nx_add_faculty_fill(nil, 5)), nx_int(nx_add_faculty(nil, 5)))
	return 0
end
`

func TestCultivationAPI(t *testing.T) {
	fake := &fakeWorld{objects: map[Handle]*fakeObject{}}
	fake.scene = fake.add(KindScene, nil)
	world := &cultivationWorld{extWorld: &extWorld{fake: fake, objs: map[Handle]Object{}}}
	vm := newTestVM(t, world, map[string]string{"x/dan.lua": cultivationScript})
	player := Handle{Kind: KindPlayer, ID: 7}
	if _, _, err := vm.Call("x/dan", "run", Ref(player)); err != nil {
		t.Fatal(err)
	}
	text := make([]string, 0, len(world.got))
	for _, args := range world.got {
		parts := make([]string, 0, len(args))
		for _, v := range args {
			if v.Kind == KindString || v.Kind == KindWide {
				parts = append(parts, v.Text)
				continue
			}
			parts = append(parts, fmt.Sprint(v.IntValue()))
		}
		text = append(text, strings.Join(parts, " "))
	}
	want := []string{"800 info 2 3 120 19950 5", "800 faculty 499", "800 fill 5000", "800 zhenqi 50000 50000 50000 50000 50000", "800 zero 0 0 0 0"}
	if strings.Join(text, " | ") != strings.Join(want, " | ") {
		t.Fatalf("下行参数不符:\n got: %v\nwant: %v", text, want)
	}
	if want := []string{"info 7", "faculty 7 500", "fill 7 10000",
		"zhenqi 7 50000 false", "zhenqi 7 50000 false", "zhenqi 7 50000 false",
		"zhenqi 7 50000 true", "zhenqi 7 50000 true"}; fmt.Sprint(world.calls) != fmt.Sprint(want) {
		t.Fatalf("宿主调用不符: %v，要 %v", world.calls, want)
	}
}

// 宿主没有 CultivationHost：四个函数按 0 返回（留痕一次），脚本不中断。
func TestCultivationAPIAbsentHost(t *testing.T) {
	fake := &fakeWorld{objects: map[Handle]*fakeObject{}}
	fake.scene = fake.add(KindScene, nil)
	world := &cultivationWorld{extWorld: &extWorld{fake: fake, objs: map[Handle]Object{}}}
	vm := newTestVM(t, world.extWorld, map[string]string{"x/dan.lua": cultivationScript})
	player := Handle{Kind: KindPlayer, ID: 7}
	if _, _, err := vm.Call("x/dan", "run", Ref(player)); err != nil {
		t.Fatalf("能力缺席不该让脚本出错: %v", err)
	}
	if len(world.calls) != 0 {
		t.Fatalf("宿主没有这一面不该有调用: %v", world.calls)
	}
	for _, key := range []string{"absent:CultivationHost:nx_faculty_info", "absent:CultivationHost:nx_add_faculty",
		"absent:CultivationHost:nx_add_faculty_fill", "absent:CultivationHost:nx_add_zhenqi"} {
		if !vm.once[key] {
			t.Errorf("没留痕 %s", key)
		}
	}
}
