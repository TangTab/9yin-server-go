// protocol_table.go 官服协议表「官服行」的导出面。
//
// official_property_table_2433.txt 是「外服私服 7074 线 2433 项官方真表 +
// 61 行 fork 渲染尾追段」（见 property_table.go 头注释）。属性系统只认官服
// 行——属性名与属性号的权威是这 2433 行；尾追段是 fork 客户端渲染头行
// 通道，不是官服属性。本文件的入口不受 golden（真机镜像方言）开关影响。
package clientdata

// OfficialProtocolCount 官服协议表的官服行数。2433 是行数，不是版本号。
const OfficialProtocolCount = 2433

var officialProtocol = func() []PropertyEntry {
	entries := parsePropertyTable(officialPropertyTable2433Text, "official2433").entries
	if len(entries) < OfficialProtocolCount {
		panic("clientdata: official property table shorter than 2433 rows")
	}
	return entries[:OfficialProtocolCount:OfficialProtocolCount]
}()

// OfficialProtocolEntries 官服协议表的官服行，文件顺序，下标即属性号。
func OfficialProtocolEntries() []PropertyEntry {
	return officialProtocol
}
