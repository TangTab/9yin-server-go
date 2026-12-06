package itemdata

// column.go 模板行的按列名取值（Lua 宿主 nx_item_static_query /
// nx_query_property(item, "Skill1") 用）：先查行属性，再按列名查每一张静态
// 包行（ArtPack / LogicPack / FuncPack / UseSkillPack / LearnSkillPack …）。

// packRefs 静态包引用键的固定扫描序：d.packs 是 map（迭代序随机），按列名取值
// 要确定。
var packRefs = []string{packFunc, packUseSkill, packLearnSkill, packLogic, packArt,
	packTask, packIngredient, packPropModify, packSeed}

// ColumnOf 按列名取模板行属性或静态包列的原始串（没有 false）。静态包列只看
// **这一行引用到的**包行（引用键＝行属性，如 "PropModifyPack=3010"）——不能扫
// 整张包表：表里每行的列名相同，扫全表取到的是随便哪一行的值（丹药的
// PropValue 曾因此取成别的包的数）。
func ColumnOf(d *Definition, name string) (string, bool) {
	if d == nil {
		return "", false
	}
	if v, ok := d.attrs[name]; ok {
		return v, true
	}
	for _, ref := range packRefs {
		if row, ok := d.Pack(ref); ok {
			if v, ok := row[name]; ok {
				return v, true
			}
		}
	}
	return "", false
}

// Columns 模板行的全部列名（属性 + 各静态包列；去重，顺序不保证）。
func Columns(d *Definition) []string {
	if d == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for name := range d.attrs {
		add(name)
	}
	for _, table := range d.packs {
		for _, row := range table {
			for name := range row {
				add(name)
			}
		}
	}
	return out
}
