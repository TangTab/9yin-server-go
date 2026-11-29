// pending.go 待证实的旧名 → 协议槽的候选映射。
//
// 这些名字在属性包里行数不少、语义也基本清楚，但协议表里没有同名属性，
// 对应关系是从包注释推出来的，还没有官服帧佐证。单独成一类：Resolve 不认
// 它们（严格口径），ResolvePending 才给出候选槽——是否采信由调用方定，
// 证实一条就可以把它挪进 alias.go（设计书 §2.4 第 4 条、§九-C K9）。
//
// 刻意不登记的同类名字：MagicParryProbAdd（102 行）与 PhyParryProbAdd（33 行）
// 的包注释是空的，「Prob」指什么没有依据；AIFightFreq / AIFightFreqAdd 的
// 符号方向不明（「攻速提升」既写 −500 也写 −75）。
package attrdef

type pendingDef struct {
	target string
	note   string
}

var pendingDefs = map[string]pendingDef{
	"PhyParryAdd":   {"PhyParryDamResAdd", "包注释「外功招架提升 1%」「招架率增加 50%」；字形最近的 AIPhyParryAdd 是招架忽视，不是它"},
	"MagicParryAdd": {"MagicParryDamResAdd", "与 PhyParryAdd 同包并列（「招架率增加 50%」），内功一侧"},
	"MagicDefAdd":   {"MinMagicDefAdd", "包注释「防御减少 50%」（狂风迅雷、血杀刀一类）"},
	"MagicDef":      {"MinMagicDef", "MagicDefAdd 的基础位写法，同包与 PhyDef 成对出现"},
}
