// sections.go INI 按节成组的解析入口（ParseItems 的分组版）。
package fskit

// Section 一个节及其条目（官方方言：节名与键保留原文大小写，整行与键
// rtrim、值 ltrim，节内重复键全保留）。
type Section struct {
	Name string
	// Keys / Values 条目的键与值，平行切片，文件序。
	Keys   []string
	Values []string
}

// ParseSections 官方方言解析 data，条目按节成组返回——同名的重复节各自
// 成组（官方 CIniFile 按名查找只认首见，调用方需要看得到后面的重名节）。
// 节前的裸键落在 Name 为空的组里；注释与空行不入流。
func ParseSections(data []byte) []Section {
	f := NewIniFile("")
	f.LoadFromBytes(data)
	out := make([]Section, 0, len(f.sections))
	for _, sec := range f.sections {
		group := Section{Name: f.cstr(sec.nameOff)}
		if sec.itemCount > 0 {
			group.Keys = make([]string, 0, sec.itemCount)
			group.Values = make([]string, 0, sec.itemCount)
		}
		for i := uint32(0); i < sec.itemCount; i++ {
			it := f.items[sec.firstItem+i]
			group.Keys = append(group.Keys, f.cstr(it.keyOff))
			group.Values = append(group.Values, f.cstr(it.valueOff))
		}
		out = append(out, group)
	}
	return out
}
