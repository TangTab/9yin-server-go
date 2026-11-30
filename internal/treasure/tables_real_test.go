package treasure

// tables_real_test.go 真实数据根的装载核验：设 NINEYIN_TREASURE_ROOT 指向带 share 的
// 数据根（客户端全量解包树或 go2 的 Res）才跑。验证「按 propstore PropName 扫真实
// proppack 建值→包表」在现网数据上的覆盖面——参考服的硬编码区段有 8 族在真实
// proppack 里并不存在，这里逐族给出可用值个数。

import (
	"os"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
)

func TestLoadRealRoot(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_TREASURE_ROOT"))
	if root == "" {
		t.Skip("设 NINEYIN_TREASURE_ROOT 指向带 share 的数据根")
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Skipf("数据根装不了 proppack: %v", err)
	}
	skillPacks, err := modifypack.Load(root, modifypack.Skill)
	if err != nil {
		t.Skipf("数据根装不了 skillpack: %v", err)
	}
	tables := Load(root, packs, skillPacks)
	if len(tables.Missing) > 0 {
		t.Errorf("规则表缺席: %v", tables.Missing)
	}
	if tables.store == nil || len(tables.store.Rows) < 1000 {
		t.Fatalf("skillstore 行数 = %d", len(tables.store.Rows))
	}
	if len(tables.limitList) == 0 || len(tables.taoluRowsByNum) == 0 || tables.addTaolu == nil || len(tables.upgrade) == 0 {
		t.Fatalf("规则表装载不全: limit=%d taolu=%d add=%v upgrade=%d",
			len(tables.limitList), len(tables.taoluRowsByNum), tables.addTaolu != nil, len(tables.upgrade))
	}
	withPacks, total := 0, 0
	for _, f := range families {
		n := len(tables.familyValue[f.propID])
		if n > 0 {
			withPacks++
		}
		total += n
		t.Logf("%-10s propstore[%d] %-18s 可掷值 %d 个", f.label, f.propID, f.propName, n)
	}
	subSkills := 0
	for _, row := range tables.store.Rows {
		subSkills += len(row.SubSkills)
	}
	t.Logf("技能洗炼池 %d 个；skillstore 招式 %d 节 / SubSkill %d 条；精炼档 %d 个", len(tables.refreshPools), len(tables.store.Rows), subSkills, len(tables.upgrade))
	if withPacks < 20 {
		t.Errorf("有战斗包的词条族只有 %d/32（显示即生效的覆盖面）", withPacks)
	}
	if total == 0 {
		t.Fatal("没有任何显示值能映射到真实 proppack")
	}
	if _, ok := tables.upgrade[64]; !ok {
		t.Errorf("精炼规则缺 64 档: %v", tables.upgrade)
	}
}
