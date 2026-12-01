package npcfeed

// logicclass.go NPC 逻辑类判定走九阴类树（internal/logicclass）：战斗类＝
// AttackNpc 族——BossNpc，加上数据上同签名的类（技能包 + 战斗 AI，且与
// AttackNpc / BossNpc 同在设计者的战斗分文件里：守宝、世界首领、千军战据点、
// 海盗入侵、骑战兵、化身、表演用埋伏怪…，见 testdata/logic_class.xml）。
//
// 三处用同一个判据，不能各写各的：注册闸门（join.eligible 的 SubSceneNo）、
// 巡逻互斥（BindPatrol：战斗类不绑路线）、世界服的战斗判定
// （fssoloworld.combatClass）。类树缺席、或类树缺 script / 缺 AttackNpc 族时
// 按原两个字面量回落——类树被手改缺了族，不能让整族 NPC 静默变成非战斗。

import (
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/logicclass"
)

var (
	// logicTreeOf 类树来源；combatTree 只在首次用到时调它一次（类树进程内
	// 静态）。测试用 SetLogicTreeOf 换来源并清缓存。
	logicTreeOf = logicclass.Resolve
	treeOnce    sync.Once
	treeCached  *logicclass.Tree
)

// combatTree 类树（进程内解析一次）。IsCombatScript 在热路径上——主动索敌
// 每秒对场景内每个 NPC 各判一次——不能每次都去 Resolve（读环境变量 + 加锁）。
func combatTree() *logicclass.Tree {
	treeOnce.Do(func() { treeCached = logicTreeOf() })
	return treeCached
}

// SetLogicTreeOf 换类树来源并清缓存（测试缝），返回还原函数。还原只换回来源、
// 再清一次缓存，下次用到时按原来源重新解析。
func SetLogicTreeOf(fn func() *logicclass.Tree) (restore func()) {
	old := logicTreeOf
	logicTreeOf = fn
	treeOnce, treeCached = sync.Once{}, nil
	return func() {
		logicTreeOf = old
		treeOnce, treeCached = sync.Once{}, nil
	}
}

// IsCombatScript 是否战斗类 NPC：AttackNpc 族（含 BossNpc 与并入的类）。
func IsCombatScript(script string) bool {
	script = strings.TrimSpace(script)
	if tree := combatTree(); tree != nil && tree.Has(script) && tree.Has("AttackNpc") {
		return tree.IsA(script, "AttackNpc")
	}
	switch strings.ToLower(script) {
	case "attacknpc", "bossnpc":
		return true
	}
	return false
}
