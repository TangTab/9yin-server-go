package gmpanel

// nav_test.go 导航清单与页面注册表的一致性（新前端导航是单一来源，只剩两处
// 手写表）：
//   - app.js 的 NAV 分组引用的每个页面 id 都在 pages/*.js 里注册
//     （Pages.<id> =），每个注册页也都进了 NAV——防「页面在、路由通、菜单没
//     入口」（旧前端两次只加子页没加菜单的那类漏）；
//   - gm.js 的 SUBS（子页清单，驱动侧栏二级菜单）与子页分派表须同项同序；
//   - index.html 的 <script> 清单覆盖 web/static/assets/js 下的全部脚本，加载
//     序满足依赖（启动壳 app.js 排最后——它启动时就取 Pages 建导航）。
//
// 不依赖 Node：都是定形的对象字面量 / 标签，正则即可取。

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

var (
	pageDefineRe = regexp.MustCompile(`(?m)^\s*Pages\.([a-z]+)\s*=\s*\{`)
	navItemsRe   = regexp.MustCompile(`items: \[([^\]]*)\]`)
	quotedRe     = regexp.MustCompile(`"([a-z]+)"`)
	subsEntryRe  = regexp.MustCompile(`(?m)^\s*\{ id: "([a-z]+)", title: "([^"]*)", icon:`)
	dispatchRe   = regexp.MustCompile(`([a-z]+): sub[A-Z][A-Za-z]+`)
	scriptSrcRe  = regexp.MustCompile(`<script src="(/static/assets/js/[^"]+)"`)
)

func webFile(t *testing.T, rel string) string {
	t.Helper()
	content, err := assets.ReadFile("web/" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestNavListsEveryPage(t *testing.T) {
	defined := map[string]bool{}
	err := fs.WalkDir(assets, "web/static/assets/js/pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		for _, m := range pageDefineRe.FindAllStringSubmatch(webFile(t, strings.TrimPrefix(path, "web/")), -1) {
			defined[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(defined) < 8 {
		t.Fatalf("只找到 %d 个页面注册（正则与 pages/*.js 的写法对不上了？）", len(defined))
	}
	var nav []string
	for _, m := range navItemsRe.FindAllStringSubmatch(webFile(t, "static/assets/js/app.js"), -1) {
		for _, q := range quotedRe.FindAllStringSubmatch(m[1], -1) {
			nav = append(nav, q[1])
		}
	}
	seen := map[string]bool{}
	for _, id := range nav {
		if !defined[id] {
			t.Errorf("NAV 引用了未注册的页面 %q", id)
		}
		if seen[id] {
			t.Errorf("NAV 里 %q 重复", id)
		}
		seen[id] = true
	}
	for id := range defined {
		if !seen[id] {
			t.Errorf("页面 %q 已注册但不在 NAV 里（菜单没入口）", id)
		}
	}
}

func TestGmSubsMatchDispatch(t *testing.T) {
	gm := webFile(t, "static/assets/js/pages/gm.js")
	var subs []string
	for _, m := range subsEntryRe.FindAllStringSubmatch(gm, -1) {
		subs = append(subs, m[1])
	}
	if len(subs) == 0 {
		t.Fatal("gm.js 里取不到 SUBS 条目（清单格式变了？同步本测试的正则）")
	}
	// 分派表 = 含 `[sub](` 的那一行里的 `key: subXxx`
	var dispatch []string
	for _, line := range strings.Split(gm, "\n") {
		if !strings.Contains(line, "[sub])(") {
			continue
		}
		for _, m := range dispatchRe.FindAllStringSubmatch(line, -1) {
			dispatch = append(dispatch, m[1])
		}
	}
	if strings.Join(dispatch, "|") != strings.Join(subs, "|") {
		t.Errorf("GM 子页分派表与 SUBS 清单不一致（同项同序才算齐）:\n dispatch: %s\n subs: %s", dispatch, subs)
	}
	// 侧栏二级菜单由 SUBS 派生（单一来源，不再另有一份手写表）
	if !strings.Contains(gm, "children: SUBS.map(") {
		t.Error("Pages.gm.children 应由 SUBS 派生")
	}
}

func TestIndexScriptTags(t *testing.T) {
	index := webFile(t, "index.html")
	var srcs []string
	for _, m := range scriptSrcRe.FindAllStringSubmatch(index, -1) {
		srcs = append(srcs, m[1])
	}
	if len(srcs) == 0 {
		t.Fatal("index.html 里没有 /static/assets/js/ 脚本引用")
	}
	for _, p := range srcs {
		if _, err := fs.ReadFile(assets, "web/static"+strings.TrimPrefix(p, "/static")); err != nil {
			t.Errorf("index.html 引用的脚本不存在：%s", p)
		}
	}
	// js 目录下的全部脚本都得被引用（新加页面文件忘写 <script> = 页面注册不到）
	err := fs.WalkDir(assets, "web/static/assets/js", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		want := "/static/" + strings.TrimPrefix(path, "web/static/")
		found := false
		for _, p := range srcs {
			found = found || p == want
		}
		if !found {
			t.Errorf("脚本 %s 没在 index.html 里引用", want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// 依赖序：api / ui 先于 data，data 先于命令表与页面脚本，页面脚本先于 shared，
	// 启动壳 app.js 最后
	order := []string{"/static/assets/js/api.js", "/static/assets/js/ui.js", "/static/assets/js/data.js", "/static/assets/js/gmcomplete.js", "/static/assets/js/pages/ratio.js", "/static/assets/js/pages/gm.js", "/static/assets/js/shared.js", "/static/assets/js/app.js"}
	pos := map[string]int{}
	for i, p := range srcs {
		pos[p] = i
	}
	last := -1
	for _, p := range order {
		if pos[p] <= last {
			t.Fatalf("脚本加载序不满足依赖：%v（实际 %v）", order, srcs)
		}
		last = pos[p]
	}
	if srcs[len(srcs)-1] != "/static/assets/js/app.js" {
		t.Fatalf("启动壳 app.js 必须最后加载：%v", srcs)
	}
}
