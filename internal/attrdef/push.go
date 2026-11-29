// push.go 官服 0x10 可推面白名单。
//
// 官服确实用 S2C 0x10 属性帧推给玩家自己对象的属性名，由 16 份官服抓包统计
// 得来（docs/spec/attr-push-whitelist.md 有逐项出处）。「出现过」＝可以照推；
// 「没出现」不等于官服不推，只是没有样本——设计书裁决未知号只入面板不下发，
// 有样本后重新生成 push_whitelist.txt 即可。
package attrdef

import (
	_ "embed"
	"strings"
)

//go:embed push_whitelist.txt
var pushWhitelistText string

var pushable = func() map[string]bool {
	set := map[string]bool{}
	for _, line := range strings.Split(pushWhitelistText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		set[line] = true
	}
	return set
}()

// Pushable 官服是否用 0x10 属性帧推过这个属性（按协议名精确匹配）。
func Pushable(name string) bool {
	return pushable[strings.TrimSpace(name)]
}

// PushableCount 白名单的属性个数。
func PushableCount() int {
	return len(pushable)
}
