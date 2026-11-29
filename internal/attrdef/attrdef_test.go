package attrdef

// attrdef_test.go 属性定义单测：协议表解析、大小写回退、别名表、X → XAdd
// 回退、内部属性、刻度、白板初值；以及三张表自身的守卫——别名目标存在且
// 不与已有名字冲突由 New 的 panic 保证，白板键都能解析成协议属性在这里守。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

func TestResolve(t *testing.T) {
	tab := Default()
	if tab.ProtocolCount() != clientdata.OfficialProtocolCount {
		t.Fatalf("协议属性个数 %d，应为 %d", tab.ProtocolCount(), clientdata.OfficialProtocolCount)
	}
	cases := []struct {
		name string
		slot Slot
		via  Via
		unit Unit
	}{
		{"Str", 487, ViaExact, UnitPoints},
		{"StrAdd", 492, ViaExact, UnitPoints},
		{"StrMul", 497, ViaExact, UnitRatio},
		{"MaxHPAdd", 583, ViaExact, UnitPoints},
		{"PhyDamageMul", 520, ViaExact, UnitRatio},
		{"PhyDefProb", 592, ViaExact, UnitPercent},
		{"PhyDefProbAdd", 604, ViaExact, UnitPercent},
		{"PhyVaProbAdd", 569, ViaExact, UnitPercent},
		{"PhyParryDamRes", 545, ViaExact, UnitPercent},
		{"PhyVaDamageAdd", 570, ViaExact, UnitPercent},
		{"PhyHit", 558, ViaExact, UnitPoints},
		{" MaxHPAdd ", 583, ViaExact, UnitPoints},
		{"stradd", 492, ViaCase, UnitPoints},
		{"STR", 487, ViaCase, UnitPoints},
		{"MelePowerAdd", 505, ViaAlias, UnitPoints},
		{"SqiAdd", 495, ViaAlias, UnitPoints}, // 罡气，不是臂力
		{"SraAdd", 496, ViaAlias, UnitPoints}, // 体魄，不是臂力
		{"SpeedRadio", 392, ViaAlias, UnitPoints},
		{"PhyDamgeMul", 520, ViaAlias, UnitRatio},
		{"PhyVaProb", 569, ViaAddOnly, UnitPercent},
		{"MagicVaDamage", 574, ViaAddOnly, UnitPercent},
		{"MPConsumeMul", InternalBase, ViaInternal, UnitRatio},
		{"CantUseSkill", InternalBase + 5, ViaInternal, UnitPoints},
		{"IgnoreSheild", InternalBase + 15, ViaInternal, UnitPercent},
	}
	for _, c := range cases {
		ref, ok := tab.Resolve(c.name)
		if !ok {
			t.Errorf("Resolve(%q) 应命中", c.name)
			continue
		}
		if ref.Def.Slot != c.slot || ref.Via != c.via || ref.Def.Unit != c.unit {
			t.Errorf("Resolve(%q) = %s/%s/%s，应为槽 %d/%s/%s", c.name, ref.Def, ref.Via, ref.Def.Unit, c.slot, c.via, c.unit)
		}
	}
	// 形近不同义的旧名与不存在的名字不解析。
	for _, unknown := range []string{"", "   ", "PhyParryAdd", "MagicParryAdd", "MagicDefAdd", "NoSuchProp", "None", "PhyVaProbAddAdd"} {
		if ref, ok := tab.Resolve(unknown); ok {
			t.Errorf("Resolve(%q) 不应命中，得到 %s/%s", unknown, ref.Def, ref.Via)
		}
	}
	// 包级入口与表方法一致。
	if ref, ok := Resolve("Str"); !ok || ref.Def.Slot != 487 {
		t.Errorf("包级 Resolve 异常: %+v %v", ref, ok)
	}
	if def, ok := BySlot(583); !ok || def.Name != "MaxHPAdd" {
		t.Errorf("包级 BySlot 异常: %+v %v", def, ok)
	}
}

func TestTableInvariants(t *testing.T) {
	tab := Default()
	// 协议属性下标即属性号；第 0 行是占位 None，不按名解析。
	entries := clientdata.OfficialProtocolEntries()
	if len(entries) != tab.ProtocolCount() {
		t.Fatalf("协议属性个数 %d，应为 %d", tab.ProtocolCount(), len(entries))
	}
	idx := 0
	tab.Each(func(def *Def) {
		if def.Internal {
			return
		}
		if int(def.Slot) != idx || def.Name != entries[idx].Name || def.TypeCode != entries[idx].TypeCode {
			t.Fatalf("协议属性下标 %d 与协议表不一致: %+v", idx, def)
		}
		if def.Wire != (def.TypeCode != 0 && def.TypeCode != 6) {
			t.Fatalf("%s 的 Wire 与线型码不符: %+v", def.Name, def)
		}
		idx++
	})
	if _, ok := tab.ByName("None"); ok {
		t.Fatal("占位名 None 不应按名解析")
	}
	// 内部属性：槽号连续、不下发、语义非空。
	for i, d := range internalDefs {
		def, ok := tab.ByName(d.name)
		if !ok || !def.Internal || def.Wire || def.Slot != InternalBase+Slot(i) || def.Note == "" {
			t.Fatalf("内部属性 %s 登记异常: %+v", d.name, def)
		}
	}
	if tab.InternalCount() != len(internalDefs) {
		t.Fatalf("InternalCount %d", tab.InternalCount())
	}
	// 待证实的候选映射：目标是协议属性、依据非空、与已有名字不冲突（后两条由
	// New 的 panic 保证），且 Resolve 的严格口径不认它。
	if tab.PendingCount() != len(pendingDefs) {
		t.Fatalf("PendingCount %d", tab.PendingCount())
	}
	want := map[string]Slot{"PhyParryAdd": 550, "MagicParryAdd": 551, "MagicDefAdd": 599, "MagicDef": 587}
	tab.EachPending(func(name string, p PendingRef) {
		slot, ok := want[name]
		if !ok || p.Def.Internal || p.Def.Slot != slot || p.Note == "" {
			t.Errorf("候选映射 %s 异常: %+v", name, p)
		}
		delete(want, name)
	})
	if len(want) != 0 {
		t.Errorf("缺少候选映射: %v", want)
	}
	for name := range pendingDefs {
		if _, ok := tab.Resolve(name); ok {
			t.Errorf("Resolve 的严格口径不应认待证实的 %s", name)
		}
		if p, ok := ResolvePending(name); !ok {
			t.Errorf("包级 ResolvePending(%s) 应命中: %+v", name, p)
		}
	}
	if _, ok := ResolvePending("MagicParryProbAdd"); ok {
		t.Error("注释为空、没有依据的名字不应有候选映射")
	}
	// 白板键都是协议属性（精确命中）。
	for name := range baseValues {
		ref, ok := tab.Resolve(name)
		if !ok || ref.Via != ViaExact {
			t.Errorf("白板键 %s 应精确命中协议表，得到 %+v %v", name, ref, ok)
		}
	}
	// 零值与越界访问安全。
	var empty *Table
	if _, ok := empty.Resolve("Str"); ok {
		t.Fatal("nil Table 不应解析")
	}
	if _, ok := empty.BySlot(487); ok {
		t.Fatal("nil Table 不应取到定义")
	}
	if _, ok := tab.BySlot(NoSlot); ok {
		t.Fatal("NoSlot 不应有定义")
	}
	empty.Each(func(*Def) { t.Fatal("nil Table 不应遍历") })
	if _, ok := empty.ResolvePending("PhyParryAdd"); ok {
		t.Fatal("nil Table 不应有候选映射")
	}
	empty.EachPending(func(string, PendingRef) { t.Fatal("nil Table 不应遍历候选映射") })
	if ViaPending.String() != "pending" {
		t.Fatal("ViaPending.String 异常")
	}
	if Via(9).String() != "Via(9)" || Unit(9).String() != "points" {
		t.Fatal("枚举 String 兜底异常")
	}
	def := &Def{Name: "X", Internal: true, Slot: InternalBase + 3}
	if !strings.Contains(def.String(), "internal#3") || (&Def{Name: "Y", Slot: 5}).String() != "Y#5" {
		t.Fatalf("Def.String 异常: %s", def)
	}
}

func TestBase(t *testing.T) {
	want := map[string]float64{
		"Str": 3, "Dex": 3, "Ing": 3, "Spi": 3, "Sta": 3,
		"MaxHP": 70, "MaxMP": 40, "MaxSP": 50, "MaxParry": 72,
		"PhyParryDamRes": 50, "MagicParryDamRes": 50, "ParryRatio": 100,
		"HPHeartSpeed": 5000, "MPHeartSpeed": 5000, "HPUpSpeed": 3, "MPUpSpeed": 3,
		"MaxQingGongPoint": 150, "MaxGJQingGongPoint": 150,
		"MinMeleeDamage": 3, "MaxMeleeDamage": 5, "MinShotDamage": 1, "MaxShotDamage": 1,
	}
	for name, value := range want {
		b, ok := BaseOf(name)
		if !ok || b.Value != value || !b.Official {
			t.Errorf("白板 %s 应为 %v（官服口径），得到 %+v %v", name, value, b, ok)
		}
	}
	// 威力、命中、闪避、暴击值、封劲、内防没有白板常数：纯新号官服帧就是五维推导值。
	for _, name := range []string{"MeleePower", "ShotPower", "MagicPower", "PhyHit", "MagicHit", "Dodge", "PhyVa", "MagicVa", "VaDef", "MinMagicDef", "PhyDef", "StiDef", "MaxHPAdd"} {
		if b, ok := BaseOf(name); ok {
			t.Errorf("%s 没有白板常数（官服新号帧是五维推导值 / 0），却得到 %+v", name, b)
		}
	}
	// 倍率槽：无加成即 1 倍。
	for _, name := range []string{"PhyDamageMul", "StiDamageMul", "HPResumeMul", "MPResumeOnceMul", "StrMul"} {
		if b, ok := BaseOf(name); !ok || b.Value != 1 {
			t.Errorf("倍率槽 %s 白板应为 1.0: %+v %v", name, b, ok)
		}
	}
	if _, ok := BaseOf("NoSuchProp"); ok {
		t.Error("未知属性不应有白板")
	}
	if _, ok := BaseOf("Mul"); ok {
		t.Error("协议表里没有的名字不应有白板")
	}
}

// TestDerivedOfficialAnchors X 位公式（白板 + 五维推导）对官服帧的回归锚点：
// 四个号逐个精确。add 是 0x10 推的五维加成位，基础位 3。
func TestDerivedOfficialAnchors(t *testing.T) {
	anchors := []struct {
		label string
		add   Five
		want  map[string]float64
	}{
		{"纯新号（建号-01 / 建号-03，两份抓包同值）", Five{},
			map[string]float64{"MaxHP": 97, "MaxMP": 55, "MeleePower": 3, "ShotPower": 3, "MagicPower": 3, "PhyHit": 3, "MagicHit": 3, "Dodge": 3, "PhyVa": 3, "MagicVa": 3, "VaDef": 2, "MinMagicDef": 1}},
		{"授坐忘功（初始账号登陆-2）", Five{Str: 3, Sta: 4, Ing: 3, Spi: 2, Dex: 2},
			map[string]float64{"MaxHP": 131, "MaxMP": 69, "MeleePower": 6, "ShotPower": 5, "MagicPower": 6, "PhyHit": 5, "MagicHit": 5, "Dodge": 5, "PhyVa": 6, "MagicVa": 5, "VaDef": 4, "MinMagicDef": 1}},
		{"授坐忘功（初始账号登陆-更改快捷键）", Five{Str: 2, Sta: 3, Ing: 2, Spi: 2, Dex: 2},
			map[string]float64{"MaxHP": 122, "MaxMP": 65, "MeleePower": 5, "ShotPower": 5, "MagicPower": 5, "PhyHit": 5, "MagicHit": 5, "Dodge": 5, "PhyVa": 5, "MagicVa": 5, "VaDef": 3, "MinMagicDef": 1}},
		{"大号（artifacts/登陆，五维加成上百）", Five{Str: 341, Sta: 483, Ing: 931, Spi: 254, Dex: 160},
			map[string]float64{"MaxHP": 4160, "MaxMP": 4033, "MeleePower": 344, "ShotPower": 163, "MagicPower": 934, "PhyHit": 163, "MagicHit": 257, "Dodge": 163, "PhyVa": 344, "MagicVa": 257, "VaDef": 243, "MinMagicDef": 51}},
	}
	for _, a := range anchors {
		five := Five{Str: 3 + a.add.Str, Ing: 3 + a.add.Ing, Dex: 3 + a.add.Dex, Spi: 3 + a.add.Spi, Sta: 3 + a.add.Sta}
		for target, want := range a.want {
			got, ok := Derived(target, five)
			if !ok || got != want {
				t.Errorf("%s：Derived(%s) = %v %v，官服帧是 %v", a.label, target, got, ok, want)
			}
		}
	}
	// 公式表覆盖全部推导槽，且目标都是协议属性。
	tab := Default()
	for _, d := range Derivations() {
		ref, ok := tab.Resolve(d.Target)
		if !ok || ref.Via != ViaExact {
			t.Errorf("推导目标 %s 应精确命中协议表: %+v %v", d.Target, ref, ok)
		}
		if got, ok := DerivationOf(d.Target); !ok || got.Target != d.Target {
			t.Errorf("DerivationOf(%s) 异常", d.Target)
		}
	}
	if _, ok := DerivationOf("MaxParry"); ok {
		t.Error("MaxParry 的推导规则未明，不应在公式表里")
	}
	if _, ok := Derived("NoSuchProp", Five{}); ok {
		t.Error("没有推导的槽不应有值")
	}
}

func TestPushable(t *testing.T) {
	tab := Default()
	for _, name := range []string{"MaxHPAdd", "StrAdd", "PhyDef", "MeleePower", "PhyDamageMul", "BufferInfo4", "HP", "DodgeAdd", "DodgeProbAdd"} {
		if !Pushable(name) {
			t.Errorf("%s 官服推过，应在白名单里", name)
		}
	}
	// 五维基础位在 0x0D 里，官服没用 0x10 推过；其余这些战斗属性在抓包里没有样本
	// （清单按 push-whitelist-raw.json 核对过，别凭过滤输出的缺项下结论）。
	for _, name := range []string{
		"Str", "Ing", "Dex", "Spi", "Sta", "StrMul", "MaxSPAdd", "PhyHitProbAdd", "MagicHitProbAdd", "PhyVaProbAdd", "VaDefProbAdd",
		"PhyVaDamageAdd", "StiDef", "JujDef", "NegDef", "MasDef", "PhyDefProb", "PhyDefProbAdd", "MinMagicDefProbAdd", "PhyDamageAdd",
		"RangeDamageMul", "MeleePowerProbAdd", "DamageReduce", "DamageReduceAdd", "AINegDefAdd", "AIMasDefAdd", "PIMagicDefAdd",
		"HPResumeOnceAdd", "HPHeartSpeedAdd", "MustLock", "Dead", "Chaos", "MoraleLevel", "AirSkillPoint", "AirAdd", "", "   ", "NoSuchProp",
	} {
		if Pushable(name) {
			t.Errorf("%q 不应在白名单里", name)
		}
	}
	if n := PushableCount(); n < 300 {
		t.Errorf("白名单应有三百多项，得到 %d", n)
	}
	// 白名单里的名字都应能在协议表精确解析（下标无关：各线属性表可能不同）。
	for _, line := range strings.Split(pushWhitelistText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if ref, ok := tab.Resolve(line); !ok || ref.Via != ViaExact || ref.Def.Internal {
			t.Errorf("白名单里的 %s 应精确命中协议属性: %+v %v", line, ref, ok)
		}
	}
}

func TestUnitOf(t *testing.T) {
	cases := map[string]Unit{
		"Str": UnitPoints, "StrMul": UnitRatio, "PhyDamageMul": UnitRatio, "HPResumeMul": UnitRatio,
		"PhyDefProb": UnitPercent, "DodgeProbAdd": UnitPercent, "MagicParryDamResAdd": UnitPercent,
		"PhyVaDamageAdd": UnitPercent, "ParryRatio": UnitPoints, "HPRatio": UnitPoints, "MaxHPAdd": UnitPoints,
	}
	for name, want := range cases {
		if got := unitOf(name); got != want {
			t.Errorf("unitOf(%s) = %s，应为 %s", name, got, want)
		}
	}
}
