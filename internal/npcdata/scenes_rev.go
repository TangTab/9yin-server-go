package npcdata

// scenes_rev.go scenes.ini 的反查：场景号 → Config 基名 / resource（Lua 宿主
// nx_switch_locate(player, scene_id, …) / nx_get_scene_config(scene_id) /
// nx_find_scene_id(config) 用；scenes.go 的 byIndex 表）。

import "strings"

// SceneBaseOfIndex 场景号（scenes.ini 段号）→ Config 基名（= ini\Scene 下摆放
// 目录名）。scenes.ini 缺席或段号未收录返回 false。
func SceneBaseOfIndex(root string, index int) (string, bool) {
	if index < 0 {
		return "", false
	}
	sceneIndexMu.Lock()
	defer sceneIndexMu.Unlock()
	table := sceneIndexTablesOf(root)
	if table == nil {
		return "", false
	}
	base, ok := table.byIndex[uint32(index)]
	return base, ok
}

// SceneResourceOfIndex 场景号 → 地形 resource 键（SceneResourceOfBase 口径）。
func SceneResourceOfIndex(root string, index int) (string, bool) {
	base, ok := SceneBaseOfIndex(root, index)
	if !ok {
		return "", false
	}
	return SceneResourceOfBase(base), true
}

// FindSceneIndex Config 基名或 resource → 场景号（-1＝没有）。先按摆放目录
// 名精确查，再按 resource 键查。
func FindSceneIndex(root, config string) int {
	key := strings.ToLower(strings.TrimSpace(config))
	if key == "" {
		return -1
	}
	if index, ok := SceneIndexOfDir(root, key); ok {
		return int(index)
	}
	if index, ok := SceneGlobalIndex(root, key); ok {
		return int(index)
	}
	return -1
}
