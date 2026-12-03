package script

// ext_test.go 扩展面（Phase 0）：5.0 兼容垫片、宿主回调里再入脚本调用不自锁、
// 脚本清单、临时数据 / 记录表 / 显式桩。

import (
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// TestLua50CompatShims table.getn / setn 在 5.1 方言 VM 上可用。
func TestLua50CompatShims(t *testing.T) {
	vm := New(nil, Options{})
	defer vm.Close()
	for _, expr := range []string{
		`return table.getn({1, 2, 3}) == 3`,
		`local t = {} table.setn(t, 5) return type(table.setn) == "function"`,
		`return table.getn({}) == 0`,
	} {
		if err := vm.l.DoString(expr); err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if !lua.LVAsBool(vm.l.Get(-1)) {
			t.Fatalf("%s: 假", expr)
		}
		vm.l.SetTop(0)
	}
}

// reenterWorld 宿主回调里再发起脚本调用的世界（模拟任务钩子里 nx_accept_task
// → 链式接取又发 Task_After_Accept）：Custom 回调经 *VM（非 Reentrant）再调
// 另一份脚本的函数。
type reenterWorld struct {
	*fakeWorld
	vm    *VM
	nests int
}

func (w *reenterWorld) Custom(self Handle, args ...Value) {
	w.customs = append(w.customs, args)
	// 回调语境里经 *VM（非 Reentrant）再调另一份脚本——修复前这里自锁。
	if out, ok, err := w.vm.Call("task/task2", "Task_After_Accept", Int(2)); err != nil || !ok || len(out) != 1 || out[0].IntValue() != 2 {
		return
	}
	w.nests++
}

// TestCallDoneSignal CallDone：调用外为 nil；宿主回调里非 nil；调用返回后已关闭
// （九阴侧 luaDefer 靠它把推迟的工作排到本次脚本调用之后）。
func TestCallDoneSignal(t *testing.T) {
	world := &extWorld{fake: &fakeWorld{objects: map[Handle]*fakeObject{}}, objs: map[Handle]Object{}}
	world.fake.scene = world.fake.add(KindScene, nil)
	var inside <-chan struct{}
	world.onCustom = func() { inside = world.vm.CallDone() }
	vm := newTestVM(t, world, map[string]string{"x/hook.lua": `function run(player) nx_custom(player, 700, "x") end`})
	world.vm = vm
	if vm.CallDone() != nil {
		t.Fatal("调用外 CallDone 应为 nil")
	}
	if _, _, err := vm.Call("x/hook", "run", Ref(Handle{Kind: KindPlayer, ID: 1})); err != nil {
		t.Fatal(err)
	}
	if inside == nil {
		t.Fatal("回调里 CallDone 应非 nil")
	}
	select {
	case <-inside:
	default:
		t.Fatal("调用返回后 CallDone 应已关闭")
	}
	if vm.CallDone() != nil {
		t.Fatal("调用返回后 CallDone 应复位为 nil")
	}
}

// TestHostCallbackMayReenterVM 宿主回调里用 *VM 调脚本不自锁（cbDepth）。
// 去掉 callback.go 的修复即 10 秒超时。
func TestHostCallbackMayReenterVM(t *testing.T) {
	world := &reenterWorld{fakeWorld: &fakeWorld{objects: map[Handle]*fakeObject{}}}
	world.scene = world.add(KindScene, nil)
	vm := newTestVM(t, world, map[string]string{
		"task/task1.lua": `function Task_After_Accept(player, taskid)
			nx_custom(player, 700, "outer")
			return 1
		end`,
		"task/task2.lua": `function Task_After_Accept(player, taskid)
			return 2
		end`,
	})
	world.vm = vm
	done := make(chan error, 1)
	go func() {
		_, _, err := vm.Call("task/task1", "Task_After_Accept", Ref(Handle{Kind: KindPlayer, ID: 1}), Int(1))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("外层钩子: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("自锁：宿主回调里 *VM.Call 没有跳过加锁")
	}
	if world.nests != 1 {
		t.Fatalf("嵌套调用次数 %d，要 1", world.nests)
	}
}

// TestScriptManifestHasScript 脚本清单：目录在脚本根里 → 按清单判存在。
func TestScriptManifestHasScript(t *testing.T) {
	vm := newTestVM(t, nil, map[string]string{
		"task/task.lua":                "return 1",
		"task/task10.lua":              "return 1",
		"task/task_s_24002.lua":        "return 1",
		"skill/jn_base/zs_zpdf_01.lua": "return 1",
	})
	for key, want := range map[string]bool{
		"task/task10": true, `task\task10.lua`: true, "task/task_s_24002": true,
		"task/task999999": false, "task/task_40": false,
		"skill/jn_base/zs_zpdf_01": true, "skill/jn_base/nope": false,
		"nodir/x": false,
	} {
		if got := vm.HasScript(key); got != want {
			t.Errorf("HasScript(%q) = %v，要 %v", key, got, want)
		}
	}
	if got := vm.Scripts("task"); len(got) != 3 {
		t.Fatalf("Scripts(task) = %v，要 3 份", got)
	}
	// 目录已知名、文件不在：装载缺席不留痕（trace 一次都不该有）。
	vm.opt.Logf = func(format string, args ...any) {
		t.Errorf("缺席不该留痕: "+format, args...)
	}
	if fn := vm.Function("task/task999999", "Task_After_Accept"); fn != nil {
		t.Fatal("缺席脚本不该有函数")
	}
}

// dataObject 带临时数据与可写记录表的对象。
type dataObject struct {
	fakeObject
	data    map[string]DataEntry
	records map[string][][]Value
}

func (o *dataObject) TempData() map[string]DataEntry {
	if o.data == nil {
		o.data = map[string]DataEntry{}
	}
	return o.data
}

func (o *dataObject) AddRecordRow(record string, values []Value) int {
	o.records[record] = append(o.records[record], values)
	return len(o.records[record]) - 1
}
func (o *dataObject) QueryRecord(record string, row, col int) (Value, bool) {
	rows := o.records[record]
	if row < 0 || row >= len(rows) || col < 0 || col >= len(rows[row]) {
		return Nil(), false
	}
	return rows[row][col], true
}
func (o *dataObject) RecordRows(record string) int { return len(o.records[record]) }
func (o *dataObject) HasRecord(record string) bool {
	_, ok := o.records[record]
	return ok
}
func (o *dataObject) FindRecordValue(record string, col int, v Value) int {
	for i, row := range o.records[record] {
		if col < len(row) && row[col] == v {
			return i
		}
	}
	return -1
}
func (o *dataObject) SetRecordValue(record string, row, col int, v Value) bool {
	rows := o.records[record]
	if row < 0 || row >= len(rows) {
		return false
	}
	for len(rows[row]) <= col {
		rows[row] = append(rows[row], Nil())
	}
	rows[row][col] = v
	return true
}
func (o *dataObject) RemoveRecordRow(record string, row int) bool {
	rows := o.records[record]
	if row < 0 || row >= len(rows) {
		return false
	}
	o.records[record] = append(rows[:row], rows[row+1:]...)
	return true
}
func (o *dataObject) ClearRecord(record string) bool {
	delete(o.records, record)
	return true
}
func (o *dataObject) RowValues(record string, row int) ([]Value, bool) {
	rows := o.records[record]
	if row < 0 || row >= len(rows) {
		return nil, false
	}
	return rows[row], true
}
func (o *dataObject) RecordCols(record string) int { return -1 }

// extWorld 对象表是接口类型的世界（能放 dataObject 这类自定义对象）。
type extWorld struct {
	fake *fakeWorld
	objs map[Handle]Object
	vm   *VM
	// onCustom 进回调时的钩子（TestCallDoneSignal 在这里读 VM.CallDone）。
	onCustom func()
}

func (w *extWorld) Lookup(h Handle) (Object, bool) {
	o, ok := w.objs[h]
	return o, ok
}
func (w *extWorld) Scene() Handle                                      { return w.fake.scene }
func (w *extWorld) CreateFromConfig(id string) (Handle, bool)          { return w.fake.CreateFromConfig(id) }
func (w *extWorld) Destroy(h Handle) bool                              { return w.fake.Destroy(h) }
func (w *extWorld) AddBuffer(t, c, b Handle) bool                      { return true }
func (w *extWorld) RemoveBuffer(t, b Handle) bool                      { return true }
func (w *extWorld) FindBuffer(t Handle, id string) (Handle, bool)      { return NullHandle, false }
func (w *extWorld) Damage(a, d Handle, dt int, amount float64) float64 { return amount }
func (w *extWorld) Custom(self Handle, args ...Value) {
	if w.onCustom != nil {
		w.onCustom()
	}
}
func (w *extWorld) SysInfo(self Handle, tipType int, args ...Value)       {}
func (w *extWorld) Around(c Handle, r float64, types, limit int) []Handle { return nil }

// TestDataAndRecordAPIs 临时数据五件与记录表扩展面的 Lua 侧契约。
func TestDataAndRecordAPIs(t *testing.T) {
	fake := &fakeWorld{objects: map[Handle]*fakeObject{}}
	fake.scene = fake.add(KindScene, nil)
	world := &extWorld{fake: fake, objs: map[Handle]Object{}}
	player := Handle{Kind: KindPlayer, ID: 7}
	world.objs[player] = &dataObject{fakeObject: fakeObject{kind: KindPlayer, props: map[string]Value{}},
		records: map[string][][]Value{}}
	vm := newTestVM(t, world, map[string]string{"x/api.lua": `
		VTYPE_INT, VTYPE_STRING = 2, 6
		function run(player)
			-- 临时数据
			local a1 = nx_add_data(player, "Gameing", VTYPE_INT)
			local a2 = nx_add_data(player, "Gameing", VTYPE_INT)
			local f1 = nx_find_data(player, "Gameing")
			local q0 = nx_query_data(player, "Gameing")
			nx_set_data(player, "Gameing", 1)
			local q1 = nx_query_data(player, "Gameing")
			nx_add_data(player, "Effect", VTYPE_STRING)
			local q2 = nx_query_data(player, "Effect")
			local r = nx_remove_data(player, "Gameing")
			local f2 = nx_find_data(player, "Gameing")
			-- 记录表
			local has0 = nx_find_record(player, "StateTaskRec")
			local row = nx_add_record_row_values(player, "StateTaskRec", 2102, 0, 1)
			local has1 = nx_find_record(player, "StateTaskRec")
			local found = nx_find_record_value(player, "StateTaskRec", 0, 2102)
			nx_set_record_value(player, "StateTaskRec", row, 1, 5)
			local cell = nx_query_record_value(player, "StateTaskRec", row, 1)
			nx_remove_record_row(player, "StateTaskRec", row)
			local n1 = nx_get_record_rows(player, "StateTaskRec")
			nx_add_record_row_values(player, "StateTaskRec", 1)
			nx_clear_record(player, "StateTaskRec")
			local n2 = nx_get_record_rows(player, "StateTaskRec")
			return a1, a2, f1, q0, q1, q2, r, f2, has0, has1, found, cell, n1, n2
		end
	`})
	out, ok, err := vm.Call("x/api", "run", Ref(player))
	if err != nil || !ok {
		t.Fatalf("call: ok=%v err=%v", ok, err)
	}
	want := []Value{Bool(true), Bool(false), Bool(true), Int(0), Int(1), String(""), Bool(true), Bool(false),
		Bool(false), Bool(true), Int(0), Int(5), Int(0), Int(0)}
	if len(out) != len(want) {
		t.Fatalf("返回 %d 个：%v", len(out), out)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("第 %d 个返回 %v，要 %v", i+1, out[i], want[i])
		}
	}
}

// TestExplicitStubsTracedOnce 显式桩按名字留痕一次、返回 false。
func TestExplicitStubsTracedOnce(t *testing.T) {
	vm := New(nil, Options{Logf: func(format string, args ...any) {
		t.Logf(format, args...)
	}})
	defer vm.Close()
	if err := vm.DoStringForTest(`nx_is_riding(nil); nx_is_riding(nil); nx_join_school(nil, 1)`); err != nil {
		t.Fatal(err)
	}
	if !vm.once["stub:nx_is_riding"] || !vm.once["stub:nx_join_school"] {
		t.Fatal("桩没留痕")
	}
}

// giverObject 带 ItemGiver 能力的假容器对象（测试 nx_container_cangive_items / give_items）。
type giverObject struct {
	fakeObject
	allow bool
	given []ItemGrant
}

func (o *giverObject) CanGiveItems(grants []ItemGrant) bool { return o.allow }
func (o *giverObject) GiveItems(grants []ItemGrant) bool {
	if !o.allow {
		return false
	}
	o.given = append(o.given, grants...)
	return true
}

// TestContainerItemGiverAPIs nx_container_cangive_items / give_items 的规格解析、
// 同物品合并、空清单拒收与能力缺席降级。
func TestContainerItemGiverAPIs(t *testing.T) {
	fake := &fakeWorld{objects: map[Handle]*fakeObject{}}
	fake.scene = fake.add(KindScene, nil)
	world := &extWorld{fake: fake, objs: map[Handle]Object{}}
	box := Handle{Kind: KindItem, ID: 11}
	giver := &giverObject{fakeObject: fakeObject{kind: KindItem, props: map[string]Value{}}, allow: true}
	plain := Handle{Kind: KindItem, ID: 12}
	world.objs[box] = giver
	world.objs[plain] = &fakeObject{kind: KindItem, props: map[string]Value{}}

	vm := newTestVM(t, world, map[string]string{"x/give.lua": `
		function run(box, plain)
			local empty = nx_container_cangive_items(box)
			local bad = nx_container_cangive_items(box, "", "onlyid")
			local ok = nx_container_cangive_items(box, "a 2", "b 3|a 1;c 0")
			local g = nx_container_give_items(box, "a 2", "b 3|a 1;c 0")
			local absent = nx_container_give_items(plain, "a 1")
			return empty, bad, ok, g, absent
		end
		function full(box)
			return nx_container_cangive_items(box, "a 1"), nx_container_give_items(box, "a 1")
		end
	`})
	out, ok, err := vm.Call("x/give", "run", Ref(box), Ref(plain))
	if err != nil || !ok {
		t.Fatalf("call: ok=%v err=%v", ok, err)
	}
	want := []Value{Int(0), Int(0), Int(1), Int(1), Int(0)}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("第 %d 个返回 %v，要 %v", i+1, out[i], want[i])
		}
	}
	wantGrants := []ItemGrant{{ConfigID: "a", Amount: 3}, {ConfigID: "b", Amount: 3}, {ConfigID: "c", Amount: 1}}
	if len(giver.given) != len(wantGrants) {
		t.Fatalf("合并后发放清单不对: %+v", giver.given)
	}
	for i := range wantGrants {
		if giver.given[i] != wantGrants[i] {
			t.Fatalf("第 %d 项 %+v，要 %+v", i, giver.given[i], wantGrants[i])
		}
	}
	giver.allow = false
	out, ok, err = vm.Call("x/give", "full", Ref(box))
	if err != nil || !ok || out[0] != Int(0) || out[1] != Int(0) {
		t.Fatalf("放不下时应返回 0/0: ok=%v err=%v out=%v", ok, err, out)
	}
}

type fakeLootWorld struct {
	*fakeWorld
	params    map[string]Value
	added     []LootEntry
	owners    []string
	allocMode int
	teamID    uint64
}

func (w *fakeLootWorld) LootRollTable(dropID string) ([]LootEntry, bool) {
	if dropID == "pack_1" {
		return []LootEntry{{ConfigID: "yaopin_00100", Amount: 2}}, true
	}
	return nil, false
}
func (w *fakeLootWorld) LootPickEquip(grade, colorLevel int) (string, bool) {
	if grade == 1 && colorLevel == 2 {
		return "blade_10102", true
	}
	return "", false
}
func (w *fakeLootWorld) LootPickMedicine(kind string, tier int) (string, bool) {
	if kind == "hp" && tier == 1 {
		return "yaopin_00100", true
	}
	return "", false
}
func (w *fakeLootWorld) LootItemValid(configID string) bool { return configID == "blade_10102" }
func (w *fakeLootWorld) LootGetParam(key string) (Value, bool) {
	v, ok := w.params[key]
	return v, ok
}
func (w *fakeLootWorld) LootAddItem(dropbox Handle, configID string, amount int) bool {
	if dropbox.Helper != HelperDropBox {
		return false
	}
	w.added = append(w.added, LootEntry{ConfigID: configID, Amount: amount})
	return true
}
func (w *fakeLootWorld) LootSetOwner(dropbox Handle, members []string, allocMode int, teamID uint64) bool {
	w.owners = append([]string(nil), members...)
	w.allocMode = allocMode
	w.teamID = teamID
	return true
}
func (w *fakeLootWorld) LootHasScript(key string) bool { return key == "drop/npc/boss1" }

// TestLootHostAPIs 验证 nx_loot_* 原语的正常读写、能力缺席降级与异常隔离。
func TestLootHostAPIs(t *testing.T) {
	base := &fakeWorld{objects: map[Handle]*fakeObject{}}
	base.scene = base.add(KindScene, nil)
	world := &fakeLootWorld{
		fakeWorld: base,
		params:    map[string]Value{"mode": String("always"), "ratio": Float(1.5)},
	}
	box := Handle{Kind: KindHelper, Helper: HelperDropBox, ID: 99}
	vm := newTestVM(t, world, map[string]string{
		"drop/test.lua": `
			function run(box)
				local mode = nx_loot_get_param("mode")
				local ratio = nx_loot_get_param("ratio")
				local rows = nx_loot_roll_table("pack_1")
				local miss = nx_loot_roll_table("absent")
				local eq = nx_loot_pick_equip(1, 2)
				local med = nx_loot_pick_medicine("hp", 1)
				local valid = nx_loot_item_valid("blade_10102")
				local invalid = nx_loot_item_valid("bad")
				local has = nx_loot_has_script("drop/npc/boss1")
				nx_loot_set_owner(box, {"张三"}, 0, 0)
				nx_loot_add_item(box, rows[1].id, rows[1].amount)
				nx_loot_add_item(box, eq, 1)
				return mode, ratio, miss == nil, eq, med, valid, invalid, has
			end
		`,
	})
	out, ok, err := vm.Call("drop/test", "run", Ref(box))
	if err != nil || !ok {
		t.Fatalf("call failed: ok=%v err=%v", ok, err)
	}
	if len(out) != 8 || out[0].Text != "always" || out[1].Number() != 1.5 || !out[2].Flag ||
		out[3].Text != "blade_10102" || out[4].Text != "yaopin_00100" || !out[5].Flag || out[6].Flag || !out[7].Flag {
		t.Fatalf("unexpected outputs: %+v", out)
	}
	if len(world.owners) != 1 || world.owners[0] != "张三" {
		t.Fatalf("owners=%v", world.owners)
	}
	if len(world.added) != 2 || world.added[0] != (LootEntry{"yaopin_00100", 2}) || world.added[1] != (LootEntry{"blade_10102", 1}) {
		t.Fatalf("added=%+v", world.added)
	}

	// 能力缺席时返回零值且不禁用脚本。
	noLootVM := newTestVM(t, base, map[string]string{
		"drop/absent.lua": `
			function run(box)
				return nx_loot_roll_table("x") == nil,
					nx_loot_pick_equip(1, 1) == nil,
					nx_loot_pick_medicine("hp", 1) == nil,
					nx_loot_item_valid("x"),
					nx_loot_get_param("mode") == nil,
					nx_loot_add_item(box, "x", 1),
					nx_loot_set_owner(box, {"a"}),
					nx_loot_has_script("drop/x")
			end
		`,
	})
	out, ok, err = noLootVM.Call("drop/absent", "run", Ref(box))
	if err != nil || !ok || len(out) != 8 || !out[0].Flag || !out[1].Flag || !out[2].Flag || out[3].Flag || !out[4].Flag || out[5].Flag || out[6].Flag || out[7].Flag {
		t.Fatalf("absent fallback failed: ok=%v err=%v out=%+v", ok, err, out)
	}
}

// DoStringForTest 测试用：在全局环境执行一段源。
func (vm *VM) DoStringForTest(src string) error {
	vm.lock()
	defer vm.unlock()
	return vm.l.DoString(src)
}
