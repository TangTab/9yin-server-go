// Package propflag 属性同步标志构建器：生成数据根的 property_flags.xml
// （attrdef/flags.go 的文件方言）。输入只有仓内的两份事实源——官服 0x10 可推
// 面（attrdef.PushableNames：16 份官服抓包统计）与官方 0x09 属性表
// （clientdata，取线型码）——不读客户端资源根。生成后用装载器回读，核对
// 可推面与内嵌白名单一致（线型 6 的 7 个日期属性除外：文件里标 0）。
package propflag

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
)

// Options 一次构建的输出位置与校验开关（路径由 tools/datagen 解析好传入）。
type Options struct {
	Out    string // 输出根：生成物落在 <Out>/property_flags.xml
	Verify bool   // 生成后用 attrdef.LoadPushFlagsFile 回读，核对与内嵌白名单一致
}

// Run 生成标志文件 + 控制台摘要。
func Run(opt Options) error {
	names := attrdef.PushableNames()
	text, err := attrdef.FormatPushFlags(names)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(opt.Out, 0o755); err != nil {
		return err
	}
	path := filepath.Join(opt.Out, attrdef.PushFlagsFileName)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	fmt.Printf("propflag: %d 行 → %s\n", len(names), path)
	if !opt.Verify {
		return nil
	}
	set, err := attrdef.LoadPushFlagsFile(path)
	if err != nil {
		return fmt.Errorf("propflag: 回读失败: %w", err)
	}
	for _, name := range names {
		if _, ok := set[name]; ok != attrdef.EncodableName(name) {
			return fmt.Errorf("propflag: 回读后 %s 的 realtime 标志与预期不符", name)
		}
	}
	fmt.Printf("propflag: verify 通过（回读 %d 个 realtime 属性）\n", len(set))
	return nil
}
