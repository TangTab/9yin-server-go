// rulegen 规则表对账 / 补键：拿代码登记的规则键（internal/rule 注册表）对数据根 ini/rule。
//
//	go run ./tools/rulegen          # 对账：缺的键 / 坏值 / 生成的文件里多出来的键 / 表值≠代码缺省的键；前三种有问题 exit 1
//	go run ./tools/rulegen -write   # 把缺的键补进 testdata/ini/rule（只追加行，不改已有取值）
//
// 规则键目前都登记在 entergen / fssoloworld（fssoloworld 传递导入 entergen）；别的包加了键要在这里
// 补一行导入，否则对账看不到。官服原档（没带 rule.GeneratedMark 的）只补行、不加记号——那些文件里
// 还有代码不读的官服行；黑金 GBK 原档第一次补行时按本目录约定整份转成 UTF-8。
package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	_ "github.com/lizhanyin/9yin-server-go/internal/fssoloworld"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func main() {
	write := flag.Bool("write", false, "把缺的键补进规则表（只追加，不改已有取值）")
	desc := flag.Bool("desc", false, "把生成行里的说明刷成代码里现在的说法（只动 desc，不动取值）")
	dir := flag.String("dir", "", "规则表目录（缺省：仓内 testdata/ini/rule）")
	flag.Parse()
	if *desc {
		d := *dir
		if d == "" {
			var err error
			if d, err = defaultDir(); err != nil {
				fmt.Println(err)
				os.Exit(2)
			}
		}
		fmt.Printf("刷新了 %d 行说明\n", refreshDescs(d, rule.Entries()))
		return
	}
	os.Exit(run(*write, *dir))
}

var (
	rowRe  = regexp.MustCompile(`<Property\b[^>]*>`)
	idRe   = regexp.MustCompile(`(?i)\bID\s*=\s*"([^"]*)"`)
	descRe = regexp.MustCompile(`(?i)\bdesc\s*=\s*"[^"]*"`)
)

// refreshDescs 生成行（带 desc 的）里，ID 与列正好对上一个登记键的，说明换成代码里的。一行里有好几个键的
// 手写行（chat 的 Limit、post 的 Post）不动。
func refreshDescs(dir string, entries []rule.Entry) int {
	byFile := map[string]map[string][]rule.Entry{}
	for _, e := range entries {
		ids := byFile[e.File]
		if ids == nil {
			ids = map[string][]rule.Entry{}
			byFile[e.File] = ids
		}
		ids[strings.ToLower(e.ID)] = append(ids[strings.ToLower(e.ID)], e)
	}
	n := 0
	for file, ids := range byFile {
		path := filepath.Join(dir, file+".xml")
		raw, err := os.ReadFile(path)
		if err != nil || !utf8.Valid(raw) {
			continue
		}
		text := rowRe.ReplaceAllStringFunc(string(raw), func(row string) string {
			m := idRe.FindStringSubmatch(row)
			if m == nil || !descRe.MatchString(row) {
				return row
			}
			var hit rule.Entry
			hits := 0
			for _, e := range ids[strings.ToLower(m[1])] {
				attrRe := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(e.Attr) + `\s*=`)
				if attrRe.MatchString(row) {
					hit, hits = e, hits+1
				}
			}
			if hits != 1 {
				return row
			}
			n++
			// 不用 ReplaceAllString：说明里的 $ 会被当成分组引用。
			return descRe.ReplaceAllStringFunc(row, func(string) string { return "desc=" + xmlAttr(hit.Desc) })
		})
		if text != string(raw) {
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				fmt.Println("[ERROR] " + err.Error())
			}
		}
	}
	return n
}

func run(write bool, dir string) int {
	if dir == "" {
		var err error
		if dir, err = defaultDir(); err != nil {
			fmt.Println(err)
			return 2
		}
	}
	rep := rule.CheckDir(dir)
	for _, line := range rep.Lines() {
		fmt.Println(line)
	}
	if rep.Clean() {
		return 0
	}
	if !write {
		return 1
	}
	added, err := writeMissing(dir, rule.Entries(), rep.Missing)
	if err != nil {
		fmt.Println("[ERROR] " + err.Error())
		return 2
	}
	for _, a := range added {
		fmt.Println("  [补] " + a)
	}
	fmt.Println("补完再对一次——")
	return run(false, dir)
}

func defaultDir() (string, error) {
	for _, rel := range []string{"testdata/ini/rule", "../testdata/ini/rule", "../../testdata/ini/rule"} {
		if st, err := os.Stat(rel); err == nil && st.IsDir() {
			abs, err := filepath.Abs(rel)
			return abs, err
		}
	}
	return "", errors.New("找不到 testdata/ini/rule：在仓库根目录跑，或用 -dir 指定")
}

// writeMissing 把缺的键按文件补进去：没有的文件新建（带记号、UTF-8、LF），已有的在 </Object> 前
// 追加行。回「补了什么」的清单。
func writeMissing(dir string, all []rule.Entry, missing []rule.Entry) ([]string, error) {
	groups := map[string][]rule.Entry{}
	for _, e := range missing {
		groups[e.File] = append(groups[e.File], e)
	}
	files := make([]string, 0, len(groups))
	for f := range groups {
		files = append(files, f)
	}
	sort.Strings(files)
	var added []string
	for _, file := range files {
		path := filepath.Join(dir, file+".xml")
		raw, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		rows := make([]string, 0, len(groups[file]))
		for _, e := range groups[file] {
			rows = append(rows, fmt.Sprintf("\t<Property ID=%s %s=%s desc=%s/>",
				xmlAttr(e.ID), e.Attr, xmlAttr(rule.FormatValue(e.Kind, e.Default)), xmlAttr(e.Desc)))
			added = append(added, e.Key())
		}
		var text string
		switch {
		case len(raw) == 0:
			text = header(file) + strings.Join(rows, "\n") + "\n</Object>\n"
		default:
			if text, err = appendRows(raw, rows); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	return added, nil
}

func header(file string) string {
	return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" +
		"<!-- " + file + ".xml 由 " + rule.GeneratedMark + " 按代码登记生成：改取值直接改、重启生效；只补缺的键、不改已有取值。\n" +
		"     一行一个参数：Value＝数值，MS＝时长（毫秒）。代码缺省见登记处（internal/rule 的调用点）。 -->\n" +
		"<Object>\n"
}

var declaration = regexp.MustCompile(`(?i)encoding\s*=\s*["'](gb2312|gbk|gb18030)["']`)

// appendRows 在已有的规则文件末尾（</Object> 前）追加行，保留行尾；黑金 GBK 原档转成 UTF-8。
func appendRows(raw []byte, rows []string) (string, error) {
	text := string(raw)
	if !utf8.Valid(raw) {
		utf, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
		if err != nil {
			return "", errors.New("既不是 UTF-8 也解不成 GBK")
		}
		text = declaration.ReplaceAllString(string(utf), `encoding="utf-8"`)
	}
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	i := strings.LastIndex(strings.ToLower(text), "</object>")
	if i < 0 {
		return "", errors.New("没有 </Object>")
	}
	head := text[:i]
	if !strings.HasSuffix(head, "\n") {
		head += eol
	}
	return head + strings.Join(rows, eol) + eol + text[i:], nil
}

func xmlAttr(s string) string {
	if s == "" {
		return `""`
	}
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return `"` + b.String() + `"`
}
