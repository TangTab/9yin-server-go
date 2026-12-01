// Package logicclass 九阴逻辑类树：数据根 logic_class.xml（黑金同构的类注册
// 表——嵌套 <class> 即继承，根节点带引擎类型 TYPE_PLAYER/TYPE_SCENE/
// TYPE_NPC/TYPE_ITEM；类名就是数据表里的 script / Script 值）。
//
// 黑金原档 logic_class.xml 登记的是黑金的对象类（能量盾 / 黑金 / 时装栏…），
// 九阴物品的 125 个 script 只有 6 个左右在上面，NPC / 场景 / 技能的类也对
// 不上——九阴线读的是自己的类树：物品按 script、NPC / 场景 / 技能按各自的
// 类型字段挂到族（Equipment / Box / Book / Consumable…）上。分派方
// （Registry）沿类的继承链找最近登记的处理，子类天然继承父类的处理。
//
// 解析复用 config.LoadLogicClass（UTF-8 / GBK 自适应）。解析序：
//
//	NINEYIN_LOGIC_CLASS  类树文件显式覆盖
//	数据根 logic_class.xml（NINEYIN_DATA_ROOT / 部署 Res / 仓内 testdata 候选，
//	                      rolestate.roleDataRoots 同款的自包含规则）
package logicclass

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// fileName 类树在数据根的文件名（黑金同名：部署根散文件，仓内 testdata 根）。
const fileName = "logic_class.xml"

// Tree 类树 + 根索引（config.LogicClassTree 之上的取值面）。
//
// 类名查找不分大小写：数据表里的 script 大小写并不统一（scenes.ini 的
// scene / Scene、CloneScene / cloneScene，技能的 ZhenFa / Zhenfa，NPC 的
// MineNpc / Minenpc）——先精确匹配，再按小写折叠匹配；类树里登记规范拼写。
type Tree struct {
	path   string
	inner  *config.LogicClassTree
	byRoot map[string]*config.LogicClass // 根 id → 根节点
	byFold map[string]*config.LogicClass // 小写类名 → 节点（首现胜出）
}

// Load 解析类树文件。
func Load(path string) (*Tree, error) {
	inner, err := config.LoadLogicClass(path)
	if err != nil {
		return nil, err
	}
	t := &Tree{path: path, inner: inner, byRoot: map[string]*config.LogicClass{}, byFold: map[string]*config.LogicClass{}}
	for _, root := range inner.Roots() {
		t.byRoot[root.ID] = root
	}
	var walk func(lc *config.LogicClass)
	walk = func(lc *config.LogicClass) {
		if _, dup := t.byFold[strings.ToLower(lc.ID)]; !dup {
			t.byFold[strings.ToLower(lc.ID)] = lc
		}
		for _, child := range lc.Children {
			walk(child)
		}
	}
	for _, root := range inner.Roots() {
		walk(root)
	}
	return t, nil
}

// Path 类树文件路径。
func (t *Tree) Path() string {
	if t == nil {
		return ""
	}
	return t.path
}

// Source 来源描述（"logic_class:<路径>"；缺档为空）。
func (t *Tree) Source() string {
	if t == nil {
		return ""
	}
	return "logic_class:" + t.path
}

// Len 类型总数（含全部层级）。
func (t *Tree) Len() int {
	if t == nil {
		return 0
	}
	return t.inner.Len()
}

// Class 按 id 取类型节点（先精确、后不分大小写）；未登记 → nil。
func (t *Tree) Class(id string) *config.LogicClass {
	if t == nil || id == "" {
		return nil
	}
	if lc := t.inner.Get(id); lc != nil {
		return lc
	}
	return t.byFold[strings.ToLower(id)]
}

// Has 是否登记。
func (t *Tree) Has(id string) bool { return t.Class(id) != nil }

// IsA id 是否继承自 ancestor（含自身）；未登记 → false。
func (t *Tree) IsA(id, ancestor string) bool {
	for lc := t.Class(id); lc != nil; lc = lc.Parent {
		if lc.ID == ancestor {
			return true
		}
	}
	return false
}

// Chain id 的继承链（自身→根）；未登记 → nil。
func (t *Tree) Chain(id string) []string {
	top := t.Class(id)
	if top == nil {
		return nil
	}
	var out []string
	for lc := top; lc != nil; lc = lc.Parent {
		out = append(out, lc.ID)
	}
	return out
}

// Family id 在 root 下的族（root 的直接子类）；未登记或不在 root 下 → ""。
// 例：Family("SkillPage", "item") == "Book"。
func (t *Tree) Family(id, root string) string {
	if t.Class(root) == nil {
		return ""
	}
	for lc := t.Class(id); lc != nil; lc = lc.Parent {
		if lc.Parent != nil && lc.Parent.ID == root {
			return lc.ID
		}
	}
	return ""
}

// Classes root 子树的全部类名（先序：父先子后）；root 未登记 → nil。
func (t *Tree) Classes(root string) []string {
	top := t.Class(root)
	if top == nil {
		return nil
	}
	var out []string
	var walk func(lc *config.LogicClass)
	walk = func(lc *config.LogicClass) {
		out = append(out, lc.ID)
		for _, child := range lc.Children {
			walk(child)
		}
	}
	walk(top)
	return out
}

// Roots 顶层类型（player / scene / npc / item…）。
func (t *Tree) Roots() []string {
	if t == nil {
		return nil
	}
	var out []string
	for _, root := range t.inner.Roots() {
		out = append(out, root.ID)
	}
	return out
}

// ---- 解析（进程级缓存） ----

var (
	mu      sync.Mutex
	tried   string
	cached  *Tree
	loadErr error // 最近一次解析的失败原因（有档但解不动；缺档 / 成功为 nil）
)

// Resolve 类树（进程级缓存）：NINEYIN_LOGIC_CLASS 显式覆盖 > 各数据根候选下
// 的 logic_class.xml（首个有档的胜出）。缺档负面缓存（类树静态，不重试）；
// 缓存键 = 两个环境变量。有档但解不动同样负面缓存并返回 nil——原因留给
// ResolveError，宿主启动期要记日志：nil 的后果是分派整套回落。
func Resolve() *Tree {
	explicit, dataRoot := env("NINEYIN_LOGIC_CLASS"), env("NINEYIN_DATA_ROOT")
	key := explicit + "\x00" + dataRoot
	mu.Lock()
	defer mu.Unlock()
	if key == tried {
		return cached
	}
	tried, cached, loadErr = key, nil, nil
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		for _, dir := range dataRoots() {
			candidates = append(candidates, filepath.Join(dir, fileName))
		}
	}
	for _, path := range candidates {
		if _, err := res.Stat(path); err != nil {
			continue
		}
		cached, loadErr = Load(path) // 有档但解不动：负面缓存，不逐次重读
		return cached
	}
	return nil
}

// ResolveError 最近一次 Resolve 的失败原因：类树文件在但解析失败时非 nil
// （已含路径）；缺档或解析成功为 nil。
func ResolveError() error {
	mu.Lock()
	defer mu.Unlock()
	return loadErr
}

// reset 清缓存（测试缝：换环境变量 / 夹具后强制重解析）。
func reset() {
	mu.Lock()
	tried, cached, loadErr = "", nil, nil
	mu.Unlock()
}

// dataRoots 数据根候选（按优先序；rolestate.roleDataRoots 同款）。
func dataRoots() []string {
	var out []string
	if v := env("NINEYIN_DATA_ROOT"); v != "" {
		out = append(out, v)
	}
	return append(out, "Res", "../Res", "../../Res", ".", "..", "../..",
		"testdata", "../testdata", "../../testdata")
}

func env(name string) string { return strings.TrimSpace(os.Getenv(name)) }
