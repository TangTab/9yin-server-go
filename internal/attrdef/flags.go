package attrdef

// flags.go 属性同步标志文件：数据根 property_flags.xml（Object/Property 方言，
// config.LoadObjectFile）。黑金 struct 给每个属性标 public / private / save /
// realtime；九阴线的属性名来自官方 0x09 表，没有这样一张标志表——本文件先落
// realtime 一项（其余标志有消费方时再加列）。
//
//	<Property name="PhyDef" type="3" realtime="1"/>
//
//	name      官方 0x09 表的属性名（按玩家域解析；不在表里报错——拼错在装载期暴露）
//	type      官方线型码（生成自官方表，只读；与官方表不符报错）
//	realtime  1 = 面板变了就推（S2C 0x10 单属性帧）；缺省 0
//	note      备注（可选，不参与判定）
//
// 文件由 go run ./tools/datagen propflag 生成：realtime 初值＝内嵌白名单
// （官服 16 份抓包里实际推过的属性）。没出现在抓包里不等于官服不推——要推
// 就把那一行改成 realtime="1"。
//
// 官方表里线型 6（f64）的列本仓没有编码（clientdata 玩家域不解析），抓包里
// 出现过的 7 个日期 / 时长属性属于这种：文件里照登记、realtime 标 0——面板
// 里也没有这些位，标 1 只会在推的时候 panic。

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/config"
)

// PushFlagsFileName 标志文件在数据根的文件名。
const PushFlagsFileName = "property_flags.xml"

// unencodableNote 官方表列为 f64（线型 6）的属性的备注。
const unencodableNote = "官方表列为 f64（线型 6），本仓无编码，不可推"

// LoadPushFlagsFile 解析并校验属性同步标志文件，返回 realtime=1 的属性名集合。
// 任一行不合法（含同名重复——两行标志不同时无从判定该听谁的）整体报错，不
// 半份生效。
func LoadPushFlagsFile(path string) (map[string]bool, error) {
	doc, err := config.LoadObjectFile(path)
	if err != nil {
		return nil, err
	}
	set, seen := map[string]bool{}, map[string]bool{}
	for i, row := range doc.Rows {
		name := strings.TrimSpace(row.Str("name", ""))
		if name == "" {
			return nil, fmt.Errorf("%s: 第 %d 行缺 name", path, i+1)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: 第 %d 行属性 %q 重复", path, i+1, name)
		}
		seen[name] = true
		code, ok := propertyTypeCode(name)
		if !ok {
			return nil, fmt.Errorf("%s: 第 %d 行属性 %q 不在官方 0x09 表", path, i+1, name)
		}
		if typ := strings.TrimSpace(row.Str("type", "")); typ != "" && row.Int("type", 0) != code {
			return nil, fmt.Errorf("%s: 第 %d 行属性 %q 的 type=%s 与官方表 %d 不符", path, i+1, name, typ, code)
		}
		if !row.Bool("realtime", false) {
			continue
		}
		if _, ok := clientdata.PlayerProperty(name); !ok {
			return nil, fmt.Errorf("%s: 第 %d 行属性 %q %s，不能标 realtime", path, i+1, name, unencodableNote)
		}
		set[name] = true
	}
	return set, nil
}

// FormatPushFlags 生成标志文件内容：names 一行一个，type 取官方表；玩家域可
// 推的标 realtime=1，线型 6 的标 0 并加备注。生成器（tools/datagen propflag）
// 与测试共用。
func FormatPushFlags(names []string) (string, error) {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	b.WriteString("<!--属性同步标志（九阴线；黑金 struct 的 realtime 标志位落到官方 0x09 属性名上）\n")
	b.WriteString("    name      官方 0x09 表的属性名\n")
	b.WriteString("    type      官方线型码（1 byte 2 word 3 int32 4 int64 5 f32 6 f64 7 串 8 宽串 9 对象）——生成自官方表，只读\n")
	b.WriteString("    realtime  1 = 面板变了就推（S2C 0x10 单属性帧）。初值＝官服 16 份抓包里实际推过的属性\n")
	b.WriteString("              （attrdef/push_whitelist.txt）；没出现在抓包里不等于官服不推——要推就把那一行\n")
	b.WriteString("              加进来并标 realtime=\"1\"，不用重编。服务端启动时读数据根的本文件（缺省回落内嵌白名单）。\n")
	b.WriteString("    线型 6（f64）的列本仓无编码：照登记、realtime 标 0（见行内 note）。\n")
	b.WriteString("    由 go run ./tools/datagen propflag 生成初值；手改后不要重新生成覆盖。-->\n")
	b.WriteString("<Object>\n")
	for _, name := range sorted {
		code, ok := propertyTypeCode(name)
		if !ok {
			return "", fmt.Errorf("属性 %q 不在官方 0x09 表", name)
		}
		if _, ok := clientdata.PlayerProperty(name); ok {
			fmt.Fprintf(&b, "\t<Property name=%q type=\"%d\" realtime=\"1\"/>\n", name, code)
			continue
		}
		fmt.Fprintf(&b, "\t<Property name=%q type=\"%d\" realtime=\"0\" note=%q/>\n", name, code, unencodableNote)
	}
	b.WriteString("</Object>\n")
	return b.String(), nil
}

// propertyTypeCode 属性在官方 0x09 表的线型码：玩家域（末次出现）优先，否则
// 全表首现（线型 6 的列两个域都不解析，只能查原表）。
func propertyTypeCode(name string) (int, bool) {
	if entry, ok := clientdata.PlayerProperty(name); ok {
		return entry.TypeCode, true
	}
	for _, entry := range clientdata.OfficialPropertyEntries() {
		if entry.Name == name {
			return entry.TypeCode, true
		}
	}
	return 0, false
}

// EncodableName 属性是否在官方 0x09 表的玩家域可解析（线型 6 的列不可推）。
func EncodableName(name string) bool {
	_, ok := clientdata.PlayerProperty(name)
	return ok
}
