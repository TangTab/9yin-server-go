package neigongdata

// skillvarpacks_test.go 档行 @SkillModifyPackRec 的记录面（RunningSkillPacks）：只记包号、
// 不并进 RunningPacks——落点判别（skillpack.ini 有此节＝技能参数包）与进面板在宿主
// （fssoloworld/attrformula.go；用户 2026-12-02 裁决「接进」）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestRunningSkillPacksFixture(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_x]\nnWuXing=6\n",
		"share/skill/neigong/neigong_static.ini":  "[1]\nMinVarPropNo=101\nMaxVarPropNo=103\n",
		"share/skill/neigong/neigong_varprop.ini": "[101]\nLevel=1\nStrAdd=2\n@PropModifyPackRec=1504\n@SkillModifyPackRec=2894\n[102]\nLevel=2\n@PropModifyPackRec=1505\n@SkillModifyPackRec=2893 , 2895\n[103]\nLevel=3\n",
		"share/modifypack/proppack.ini":           "[2894]\nr=,StiDamageAdd,970,0\nComment=刚伤害+970\n",
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		level int32
		want  []string
	}{
		{"1 级：档行一个技能包号", 1, []string{"2894"}},
		{"2 级：两个包号，逗号两侧空白去掉、源表序", 2, []string{"2893", "2895"}},
		{"3 级：档行没带", 3, nil},
		{"层越界", 4, nil},
	} {
		if got := c.RunningSkillPacks(1, tc.level); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s：RunningSkillPacks = %v, want %v", tc.name, got, tc.want)
		}
	}
	// 技能包号不混进属性包面（并进档行包是宿主的事）。
	if row, _, ok := c.RunningPacks(1, 1); !ok || !reflect.DeepEqual(row, []string{"1504"}) {
		t.Errorf("RunningPacks(1, 1) = %v / %t, want [1504] / true", row, ok)
	}
	// 落在 proppack 的那一行照常进属性包面（五维 / 资源合并不看它，但包集里有行）。
	if rows := c.propPacks[2894]; len(rows) != 1 || rows[0].name != "StiDamageAdd" || rows[0].value != 970 || rows[0].mode != 0 {
		t.Errorf("proppack[2894] = %+v, want StiDamageAdd 970 mode 0", rows)
	}
	var nilCat *Catalog
	if got := nilCat.RunningSkillPacks(1, 1); got != nil {
		t.Errorf("nil 目录应返回 nil，got %v", got)
	}
}

// TestRunningSkillPacksRealData 真实 share 树：内功档带 @SkillModifyPackRec 的每一层只有
// 2893 / 2894 / 2895 三个包号，落在 proppack 的「刚伤害」阶梯包末三档（2701–2895，+5 递增）。
func TestRunningSkillPacksRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "neigong", "neigong_varprop.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/neigong/neigong_varprop.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int32{"2893": 965, "2894": 970, "2895": 975}
	rows := 0
	for q, meta := range c.books {
		for level := int32(1); level <= c.MaxLevelOf(meta.StaticData); level++ {
			for _, id := range c.RunningSkillPacks(meta.StaticData, level) {
				rows++
				value, known := want[id]
				if !known {
					t.Errorf("%s L%d：@SkillModifyPackRec=%s 不在 2893 / 2894 / 2895 之内", q, level, id)
					continue
				}
				number, err := strconv.Atoi(id)
				if err != nil {
					t.Fatalf("包号不是数字：%v", err)
				}
				got := int32(-1)
				for _, row := range c.propPacks[int32(number)] {
					if row.name == "StiDamageAdd" && row.mode == 0 {
						got = row.value
					}
				}
				if got != value {
					t.Errorf("proppack[%s] 的 StiDamageAdd = %d, want %d（刚伤害）", id, got, value)
				}
			}
		}
	}
	if rows == 0 {
		t.Fatal("真实树的内功档没有任何 @SkillModifyPackRec 行")
	}
}
