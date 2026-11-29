package attrdef

// realdata_test.go 用真实 proppack 的全部属性名检验解析面：数据根取 env
// NINEYIN_DATA_ROOT，否则仓内 testdata；没有修改包时跳过。输出各解析途径
// 的种类数与行数、未解析清单；并以「未解析种类数不回退」作守卫——数据根换
// 版本后未解析变多，说明有新的属性名写法要归类（别名 / 内部属性）。

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func realRoot(t *testing.T) string {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "modifypack", "proppack.ini")); err != nil {
		t.Skipf("数据根没有 share/modifypack/proppack.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	return root
}

// unresolvedCeiling 未解析属性名种类的上限（当前两棵树是 70 / 68，留出余量）；
// 明显超出即有新的写法要归类。未解析的几乎都是 1~2 行的长尾；行数较多的几个
// 是没有依据登记候选的老名字（MagicParryProbAdd、AIFightFreqAdd 等，设计书 K9）。
const unresolvedCeiling = 76

func TestRealProppackNames(t *testing.T) {
	set, err := modifypack.Load(realRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	tab := Default()
	names := map[string]int{} // 属性行的目标名 → 行数
	refs := map[string]bool{} // 值表达式引用的属性名
	set.Each(modifypack.Prop, func(pack *modifypack.Pack) bool {
		for _, row := range pack.Rows {
			names[row.Prop]++
			if row.Expr == nil {
				continue
			}
			for _, name := range row.Expr.Refs {
				refs[name] = true
			}
		}
		return true
	})

	var viaKinds [viaCount]int
	var viaRows [viaCount]int
	var unresolved []string
	unresolvedRows := map[string]int{}
	for name, n := range names {
		via := ViaPending
		if ref, ok := tab.Resolve(name); ok {
			via = ref.Via
		} else if _, ok := tab.ResolvePending(name); !ok {
			unresolved = append(unresolved, name)
			unresolvedRows[name] = n
			continue
		}
		viaKinds[int(via)]++
		viaRows[int(via)] += n
	}
	sort.Strings(unresolved)
	var unresolvedRefs []string
	for name := range refs {
		if _, ok := tab.Resolve(name); !ok {
			unresolvedRefs = append(unresolvedRefs, name)
		}
	}
	sort.Strings(unresolvedRefs)
	total, dropped := 0, 0
	for _, n := range names {
		total += n
	}
	for _, n := range unresolvedRows {
		dropped += n
	}
	t.Logf("数据根 %s：属性行 %d 行、目标名 %d 种——精确 %d 种 %d 行，大小写 %d/%d，别名 %d/%d，落 Add 槽 %d/%d，内部属性 %d/%d，待证实 %d/%d；未解析 %d 种 %d 行；表达式引用名 %d 种，其中未解析 %d 种",
		set.Source, total, len(names),
		viaKinds[ViaExact], viaRows[ViaExact], viaKinds[ViaCase], viaRows[ViaCase],
		viaKinds[ViaAlias], viaRows[ViaAlias], viaKinds[ViaAddOnly], viaRows[ViaAddOnly],
		viaKinds[ViaInternal], viaRows[ViaInternal], viaKinds[ViaPending], viaRows[ViaPending],
		len(unresolved), dropped, len(refs), len(unresolvedRefs))
	shown := make([]string, len(unresolved))
	for i, name := range unresolved {
		shown[i] = fmt.Sprintf("%s×%d", name, unresolvedRows[name])
	}
	t.Logf("未解析的目标名（名×行数）: %s", strings.Join(shown, " "))
	t.Logf("未解析的表达式引用名: %s", strings.Join(unresolvedRefs, " "))

	if len(unresolved) > unresolvedCeiling {
		t.Errorf("未解析属性名 %d 种，超过上限 %d——有新的写法要归类（别名表或内部属性登记表）", len(unresolved), unresolvedCeiling)
	}
	if dropped*100 > total {
		t.Errorf("未解析属性名的行数 %d / %d 超过 1%%", dropped, total)
	}
	if len(unresolvedRefs) != 0 {
		t.Errorf("值表达式引用了未解析的属性名: %s", strings.Join(unresolvedRefs, " "))
	}
	// 归类面必须在真实数据上真的起作用：别名表、落 Add 槽、内部属性都要有命中。
	if viaKinds[ViaAlias] < 10 || viaKinds[ViaAddOnly] < 3 || viaKinds[ViaInternal] < 10 {
		t.Errorf("归类面命中偏少: 别名 %d，落 Add 槽 %d，内部属性 %d", viaKinds[ViaAlias], viaKinds[ViaAddOnly], viaKinds[ViaInternal])
	}

	// NPC 实力包与人物属性包同体系，应全部可解析。
	set.Each(modifypack.NpcInit, func(pack *modifypack.Pack) bool {
		for _, row := range pack.Rows {
			if _, ok := tab.Resolve(row.Prop); !ok {
				t.Errorf("NPC 实力包 %s 的属性 %s 未解析", pack.ID, row.Prop)
			}
		}
		return true
	})
}
