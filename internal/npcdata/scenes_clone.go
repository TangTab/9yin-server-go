package npcdata

// scenes_clone.go scenes.ini 的副本难度变体节反查：同一副本配置
// （ini\scene\clone003）在 scenes.ini 里有多个 Script=CloneScene 的变体节
// ——clone003 是 [29]/[205]/[206]/[207]，难度 N → 按节号升序的第 N 个变体节
// （暮色抓包 0x0B SourceID=206＝难度 3 的第 3 节，单点实证）。客户端
// form_die_clone.lua 拿场景 SourceID 查 share\relive\sencerelive.ini 的复活点，
// 所以 0x0B / clone_rec_save c0 都要按难度取变体节号。

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

var (
	cloneVariantMu    sync.Mutex
	cloneVariantRoots = map[string]map[string][]int{} // root → 配置基名小写 → 变体节号升序
)

// CloneVariantIndexes scenes.ini 里该配置（摆放目录名 / Config 基名）的全部
// Script=CloneScene 变体节号，升序。scenes.ini 缺席或无变体返回空。
func CloneVariantIndexes(root, dir string) []int {
	key := strings.ToLower(strings.TrimSpace(dir))
	if key == "" {
		return nil
	}
	cloneVariantMu.Lock()
	defer cloneVariantMu.Unlock()
	table, ok := cloneVariantRoots[root]
	if !ok {
		table = loadCloneVariants(filepath.Join(root, "ini", "scenes.ini"))
		cloneVariantRoots[root] = table
	}
	return table[key]
}

// loadCloneVariants 解析 [节] Script=CloneScene + Config=ini\scene\<基名> 的
// 变体节（同节取首个出现的键；文件缺失 / 解码失败缓存 nil）。
func loadCloneVariants(path string) map[string][]int {
	data, err := res.ReadFile(path)
	if err != nil {
		return nil
	}
	decoded, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), data)
	if err != nil {
		return nil
	}
	out := map[string][]int{}
	section := -1
	var config string
	var script string
	flush := func() {
		if section > 0 && strings.EqualFold(strings.TrimSpace(script), "CloneScene") {
			base := strings.ToLower(strings.TrimSpace(config))
			if base != "" {
				out[base] = append(out[base], section)
			}
		}
	}
	for _, line := range strings.Split(string(decoded), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			section, config, script = -1, "", ""
			if id, err := strconv.Atoi(line[1 : len(line)-1]); err == nil {
				section = id
			}
			continue
		}
		if section < 0 {
			continue
		}
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "config="):
			config = strings.ReplaceAll(strings.TrimSpace(line[len("config="):]), "/", `\`)
			if base := filepath.Base(config); base != "" {
				config = strings.TrimSuffix(base, filepath.Ext(base))
			}
		case strings.HasPrefix(lower, "script="):
			script = strings.TrimSpace(line[len("script="):])
		}
	}
	flush()
	for key := range out {
		sort.Ints(out[key])
	}
	return out
}
