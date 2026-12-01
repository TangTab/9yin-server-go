// push.go 官服 0x10 可推面（realtime 标志）。
//
// 官服确实用 S2C 0x10 属性帧推给玩家自己对象的属性名，由 16 份官服抓包统计
// 得来（docs/spec/attr-push-whitelist.md 有逐项出处）。「出现过」＝可以照推；
// 「没出现」不等于官服不推，只是没有样本——设计书裁决未知号只入面板不下发，
// 有样本后重新生成 push_whitelist.txt 即可。
//
// 可推面是进程级一份：缺省＝内嵌白名单；数据根有属性同步标志文件
// （property_flags.xml，flags.go）时由宿主在启动期 UsePushable 换成文件里的
// realtime 标志——要推一个抓包里没出现过的属性，加一行 realtime="1" 即可，
// 不用重编。
package attrdef

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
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

// pushWhitelistSource 内嵌白名单作为可推面时的来源描述。
const pushWhitelistSource = "push_whitelist.txt（内嵌；官服 16 份抓包）"

var (
	pushMu     sync.RWMutex
	pushActive = pushable
	pushSource = pushWhitelistSource
)

// Pushable 这个属性是否 realtime（面板变了就推 0x10 单属性帧；按协议名精确匹配）。
func Pushable(name string) bool {
	pushMu.RLock()
	defer pushMu.RUnlock()
	return pushActive[strings.TrimSpace(name)]
}

// PushableCount 当前可推面的属性个数。
func PushableCount() int {
	pushMu.RLock()
	defer pushMu.RUnlock()
	return len(pushActive)
}

// PushableNames 当前可推面的属性名（排序拷贝；生成标志文件用）。
func PushableNames() []string {
	pushMu.RLock()
	names := make([]string, 0, len(pushActive))
	for name := range pushActive {
		names = append(names, name)
	}
	pushMu.RUnlock()
	sort.Strings(names)
	return names
}

// PushableSource 当前可推面的来源描述。
func PushableSource() string {
	pushMu.RLock()
	defer pushMu.RUnlock()
	return pushSource
}

// UsePushable 换掉当前可推面（set=nil 回落到内嵌白名单）。source 是来源描述
// （日志用）。宿主在启动期调一次；测试换完要换回。set 会拷一份——调用方之后
// 改动自己的 map 不影响可推面。
func UsePushable(set map[string]bool, source string) {
	pushMu.Lock()
	defer pushMu.Unlock()
	if set == nil {
		pushActive, pushSource = pushable, pushWhitelistSource
		return
	}
	active := make(map[string]bool, len(set))
	for name := range set {
		active[name] = true
	}
	pushActive, pushSource = active, source
}
