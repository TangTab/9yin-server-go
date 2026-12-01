package script

// manifest.go 脚本清单：按目录懒扫脚本根（散文件 > 高层 > 低层，res.WalkDir
// 的合并视图），得到「这个目录下有哪些脚本键」。用途：
//
//   - HasScript：按号推脚本名（task/task<id>.lua）时先查清单，不再对 15435
//     个任务号逐个 res.ReadFile 探测；
//   - 装载缺席时不留痕：目录在清单里而文件不在，就是「这份没有脚本」的正常
//     形态，不算异常。
//
// 清单按 VM 缓存（脚本根在运行期不变）。

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// HasScript 脚本键（"task/task10"）是否存在。目录清单未建起来（目录不在
// 脚本根里）时退回直接读文件。
func (vm *VM) HasScript(script string) bool {
	key := scriptPath(script)
	dir, _ := cutSlash(key)
	if vm.scanDir(dir) {
		return vm.scriptListed(key)
	}
	return vm.Has(key)
}

// Scripts 某目录下的全部脚本键（去 .lua、小写、斜杠分隔）。
func (vm *VM) Scripts(dir string) []string {
	dir = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(dir), "\\", "/"))
	dir = strings.Trim(dir, "/")
	vm.scanDir(dir)
	vm.manifestMu.Lock()
	defer vm.manifestMu.Unlock()
	var out []string
	prefix := dir + "/"
	if dir == "" {
		prefix = ""
	}
	for key := range vm.manifest {
		if strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out
}

// knownDir 目录是否在脚本根里存在（已扫到）。
func (vm *VM) knownDir(dir string) bool {
	vm.manifestMu.Lock()
	defer vm.manifestMu.Unlock()
	return vm.scanned[dir]
}

func (vm *VM) scriptListed(key string) bool {
	vm.manifestMu.Lock()
	defer vm.manifestMu.Unlock()
	return vm.manifest[key]
}

// scanDir 扫一个顶层目录（含子目录）进清单；每目录只扫一次。返回目录是否
// 在脚本根里存在。
func (vm *VM) scanDir(dir string) bool {
	if dir == "" || vm.opt.LuaDir == "" {
		return false
	}
	if vm.knownDir(dir) {
		return true
	}
	root := filepath.Join(vm.opt.LuaDir, filepath.FromSlash(dir))
	found := false
	_ = res.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if filepath.Clean(path) == filepath.Clean(root) {
				found = true
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".lua") {
			return nil
		}
		rel, rerr := filepath.Rel(vm.opt.LuaDir, path)
		if rerr != nil {
			return nil
		}
		key := strings.TrimSuffix(strings.ToLower(filepath.ToSlash(rel)), ".lua")
		vm.manifestMu.Lock()
		vm.manifest[key] = true
		vm.manifestMu.Unlock()
		return nil
	})
	vm.manifestMu.Lock()
	if found {
		vm.scanned[dir] = true
	}
	vm.manifestMu.Unlock()
	return found
}

// cutSlash 键的首段目录与其余部分。
func cutSlash(key string) (string, string) {
	if i := strings.Index(key, "/"); i >= 0 {
		return key[:i], key[i+1:]
	}
	return key, ""
}
