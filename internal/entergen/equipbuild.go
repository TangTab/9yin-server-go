// entergen/equipbuild.go 装备行的开光位与模板包记录行。
//
// 官服装备行（tmp/sys16/pcap 抓包逐行解，2026-12-16）：
//
//	不可开光的件       完全不带 MaxBuildCount / CurBuildCount（布衣、木武器、内功装、宝物都如此）
//	可开光的件         MaxBuildCount 必带；CurBuildCount 已开 >0 才带；还能开（没开满、没被
//	                   概率掐断）带 IsCanBuild=1 与链上当前这一步的 PropGetPack（池）/
//	                   RandomRulePack（当前规则的下一步）
//	直列属性           防具带 PhyDef、武器带 Min/MaxMeleeDamage、暗器带 Min/MaxShotDamage
//	                   （模板值；饰品没有）
//	套装               属于套装的带 TaoZhuangID（客户端认套装、数件数靠它）
//	模板包             记录行（PropModifyPackRec / SkillModifyPackRec）模板包在前、开光包在后；
//	                   行上的 PropBuilt 只列开光出来的（不含模板前缀）
package entergen

import (
	"strings"
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// EquipBuildRow 装备行的开光位（全零＝行上不带开光位：模板不可开光）。
type EquipBuildRow struct {
	Max      int  // MaxBuildCount（>0 才带）
	Count    int  // CurBuildCount（>0 才带）
	CanBuild bool // IsCanBuild=1：还能开
	Pool     int  // PropGetPack：链上当前这一步的池（>0 才带）
	NextRule int  // RandomRulePack：当前规则的下一步（>0 才带）
}

// EquipBuildFunc 装备行开光位的取面：宿主按模板（可不可开光、次数上限）与实例状态（链上
// 位置、已开次数、掐断）给出这一行要带的位。
type EquipBuildFunc func(configID string, traits rolestate.ItemTraits) EquipBuildRow

var equipBuild atomic.Pointer[EquipBuildFunc]

// SetEquipBuild 登记装备行开光位取面（nil＝撤销：装备行不带开光位）。
func SetEquipBuild(fn EquipBuildFunc) {
	if fn == nil {
		equipBuild.Store(nil)
		return
	}
	equipBuild.Store(&fn)
}

func equipBuildOf(configID string, traits rolestate.ItemTraits) EquipBuildRow {
	fn := equipBuild.Load()
	if fn == nil {
		return EquipBuildRow{}
	}
	return (*fn)(configID, traits)
}

// basePropNames 直列属性在行上的次序（官服行同序）。
var basePropNames = []string{"PhyDef", "MinMeleeDamage", "MaxMeleeDamage", "MinShotDamage", "MaxShotDamage"}

// equipStaticAttrs 一件装备的模板位：直列属性与套装号。ok=false＝没登记装备目录 / 目录里
// 没有这件（行上不带）。
func equipStaticAttrs(configID string) (props []ViewProperty, ok bool) {
	fn := equipItems.Load()
	if fn == nil {
		return nil, false
	}
	attrs, ok := (*fn)(configID)
	if !ok {
		return nil, false
	}
	for _, name := range basePropNames {
		if v := attrs.Direct[name]; v != 0 {
			props = append(props, ViewProperty{playerIdx(name), Int32Value(int32(v))})
		}
	}
	if id := atoiPositive(attrs.Taozhuang); id > 0 {
		props = append(props, ViewProperty{playerIdx("TaoZhuangID"), Int32Value(int32(id))})
	}
	return props, true
}

func atoiPositive(s string) int {
	s = strings.TrimSpace(s)
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' || n > 1<<24 {
			return 0
		}
		n = n*10 + int(s[i]-'0')
	}
	return n
}

// appendEquipBuildProps 装备行的开光位（MaxBuildCount / CurBuildCount / IsCanBuild /
// PropGetPack / RandomRulePack）。模板不可开光什么都不带。
func appendEquipBuildProps(props []ViewProperty, build EquipBuildRow) []ViewProperty {
	if build.Max <= 0 {
		return props
	}
	props = append(props, ViewProperty{playerIdx("MaxBuildCount"), Int32Value(int32(build.Max))})
	if build.Count > 0 {
		props = append(props, ViewProperty{playerIdx("CurBuildCount"), Int32Value(int32(build.Count))})
	}
	if build.CanBuild {
		props = append(props, ViewProperty{playerIdx("IsCanBuild"), Int32Value(1)})
	}
	if build.Pool > 0 {
		props = append(props, ViewProperty{playerIdx("PropGetPack"), Int32Value(int32(build.Pool))})
	}
	if build.NextRule > 0 {
		props = append(props, ViewProperty{playerIdx("RandomRulePack"), Int32Value(int32(build.NextRule))})
	}
	return props
}

// equipAffixes 一件装备挂在行上的词条：records 是记录行的包（模板包在前、实例词条在后），
// extra 是其中不属于模板前缀的部分（行上 PropBuilt 的来源）。
type equipAffixes struct {
	props, skills           []string // 记录行：模板包 + 实例词条
	extraProps, extraSkills []string // 实例词条里模板前缀之外的部分
}

// equipAffixesOf 实例词条生成时已含模板默认包（前缀）就只发实例这一份——模板包与开光包、
// 随机词条同一条记录行通道；实例为空或没带模板前缀的，模板包补在前头。没登记装备属性
// 取面、或取面不认的件（目录里没有）：原样给实例词条。
func equipAffixesOf(configID string, traits rolestate.ItemTraits) equipAffixes {
	out := equipAffixes{props: traits.Props, skills: traits.Skills,
		extraProps: traits.Props, extraSkills: traits.Skills}
	fn := equipItems.Load()
	if fn == nil {
		return out
	}
	attrs, ok := (*fn)(configID)
	if !ok {
		return out
	}
	out.props, out.extraProps = composeAffixes(attrs.Packs, traits.Props)
	out.skills, out.extraSkills = composeAffixes(attrs.SkillPacks, traits.Skills)
	return out
}

// composeAffixes 模板包在前、实例词条在后；实例已以模板包开头就只认实例这一份，余下的
// 是它自己的词条。
func composeAffixes(template, instance []string) (all, extra []string) {
	if HasAffixPrefix(instance, template) {
		return instance, instance[len(template):]
	}
	all = make([]string, 0, len(template)+len(instance))
	all = append(all, template...)
	return append(all, instance...), instance
}

// HasAffixPrefix 实例词条是不是以模板包开头（宿主开光第一步烙前缀前先看这一位）。
func HasAffixPrefix(instance, template []string) bool {
	if len(template) > len(instance) {
		return false
	}
	for i, id := range template {
		if instance[i] != id {
			return false
		}
	}
	return true
}
