package gmpanel

// jstest_test.go 前端逻辑回归（Node 在 PATH 才跑，缺席跳过）：真起面板测试服务
// 取 /api/gm/scenes，把嵌入的前端脚本拷到临时目录，在 Node 里跑 jstest/*.mjs
//（fakedom.mjs 的 vm 上下文 + fetch 桩，真跑嵌入的脚本本体）：
//   - data_test.mjs 接线层：world 应答行解析、日志行级别、告警类型码、场景索引
//     与回退、名单按需取（缓存 / 并发合并 / 失败降级）、倍率与经脉读数行解析、
//     /api 错误透传、服务操作的 busy 过渡、refresh 的落库与降级；
//   - gmcomplete_test.mjs 命令补全：命令表 → 各参数位候选（枚举 / 子动作分支 /
//     目标角色 / 场景 / 自由参数提示）、懒加载信号、Tab 补全的行尾替换；
//   - scene_subpage.mjs「传送与场景」：下拉分组 / 重名 / 回退键、选驿站填坐标、
//     gm scene / gm tp 命令行、接口失败回退、坐标读数（迟到应答丢弃）、目标
//     下拉的懒加载与过滤；
//   - debug_subpage.mjs「调试工具」：怒气 / 移动参数的 gm rage / gm move 命令行；
//   - role_subpage.mjs「角色状态」：快照格读 world 内存里此刻生效的值（gm state 的
//     血蓝 / 怒气「当前 / 上限」、五维总量(基础+加成)）、战斗面板三表（基础 / 加成 /
//     总量，行序跟 world 的 panel 段）、旧版 world 只回存档白板时的降级；
//   - skill_subpage.mjs「武学与修炼」：重发 View40/43/46、内功点数的独立页入口、
//     gm actratio、学习套路（gm skill learn：套路下拉取 gm bot taolus 清单 / 层数留空＝
//     满层 / 填错不发、「已学招式」读数；清单按武器类型分类——第 7 列的分组头＋行首
//     武器下拉筛选＋副标，旧版 world 的 6 列不分组）、赋予内功（gm neigong learn：
//     内功下拉取 gm ngbooks 目录、按门派分类——分组头＋行首门派下拉筛选＋副标，
//     层数留空＝满层 / 填错不发、「已学内功」读数）；
//   - ngpoint_page.mjs「内功点数」（独立功能，不属于 GM 控制台）：gm ngbooks 目录
//     首读常驻、按门派 / 势力 / 江湖分组、层数文本框实时算（填错 / 档缺 / 超满层）、
//     满层 / 清空 / 筛选、载入角色已学内功（gm ngpoint <who> 逐书行）、取不到重试；
//   - feature_subpage.mjs 新增功能：控制台补全弹层、「定制装备」gm equiptmpl、
//     「经脉」gm jingmai info / list / reset、「全局参数」gm ratio；
//   - treasure_subpage.mjs「火浣台」：gm treasure give 发放、window 免格位开窗四键；
//   - card_subpage.mjs「风物志 / 身份装」：gm card 收集 / 穿脱 / 发卡牌道具（分开的头发跟着发图纸）/ 只发头发图纸、gm fashion
//     激活 / 穿脱（卸下拉的槽位属性名）；
//   - item_mail_subpage.mjs「货币与物品」/「邮件」：物品检索分页表（gm items 静默
//     全量首屏 / 翻页 / 每页行数 / 选中高亮）、发放行在表格上方（gm item）、邮件
//     正文文本域与附件选行（gm mail config:数量）；
//   - bot_subpage.mjs「AI 玩家」：套路下拉（gm bot taolus 静默取清单 / 行解析含第 7 列
//     武器类型 / 空应答补一趟 / 过滤 / 选中填招式框）、内功下拉（gm ngbooks）、gm bot spawn 的选项命令行
//     （taolu / skills 的 configID 串 / level / neigong / nglevel / hp / dmg / style 分类）、
//     状态表（gm bot list 静默重读、十二列含分类与旧版十一列 / 点行选中 / 切模式 / 清除 / 解散选中）；
//   - bag_subpage.mjs「背包」：gm bag <who> 静默读清单（四个分类页的行 + 扩容包）、
//     分类页 / 关键字筛选、删除（确认框、成组的件可改件数、不可丢弃的件与扩容包、
//     world 拒收时行还在、弹窗开着时换目标命令仍打原目标）、换目标重读与迟到应答
//     丢弃、取不到给原因、行解析纯函数；
//   - shell_test.mjs 启动壳（app.js）：导航 / 路由 / 轮询发 Bus tick（详情抽屉
//     靠它刷）/ 自动刷新开关，详情抽屉的订阅摘除与叠开替换、未建角不出 "null"，
//     目标下拉失败保留名单，日志「清屏」只显示新行，角色查询深链占位，补全
//     弹层候选变少时高亮不悬空。
//
// 命令行方言两端各写一份（pages/gm.js / gmcmd.go 等），这里钉对——面板拼错一个
// 词，服务端只会回用法行。命令名集合另由 gmcatalog_test.go 钉对。

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDataJS(t *testing.T)           { runSubpageJS(t, "data_test.mjs") }
func TestGmCompleteJS(t *testing.T)     { runSubpageJS(t, "gmcomplete_test.mjs") }
func TestSceneSubpageJS(t *testing.T)   { runSubpageJS(t, "scene_subpage.mjs") }
func TestDebugSubpageJS(t *testing.T)   { runSubpageJS(t, "debug_subpage.mjs") }
func TestRoleSubpageJS(t *testing.T)    { runSubpageJS(t, "role_subpage.mjs") }
func TestSkillSubpageJS(t *testing.T)   { runSubpageJS(t, "skill_subpage.mjs") }
func TestFeatureSubpageJS(t *testing.T) { runSubpageJS(t, "feature_subpage.mjs") }
func TestShellJS(t *testing.T)          { runSubpageJS(t, "shell_test.mjs") }

func TestTreasureSubpageJS(t *testing.T) { runSubpageJS(t, "treasure_subpage.mjs") }
func TestCardSubpageJS(t *testing.T)     { runSubpageJS(t, "card_subpage.mjs") }
func TestQingGongSubpageJS(t *testing.T) { runSubpageJS(t, "qinggong_subpage.mjs") }
func TestMountSubpageJS(t *testing.T)    { runSubpageJS(t, "mount_subpage.mjs") }
func TestCloneSubpageJS(t *testing.T)    { runSubpageJS(t, "clone_subpage.mjs") }
func TestItemMailSubpageJS(t *testing.T) { runSubpageJS(t, "item_mail_subpage.mjs") }
func TestNgPointPageJS(t *testing.T)     { runSubpageJS(t, "ngpoint_page.mjs") }
func TestBotSubpageJS(t *testing.T)      { runSubpageJS(t, "bot_subpage.mjs") }
func TestBagSubpageJS(t *testing.T)      { runSubpageJS(t, "bag_subpage.mjs") }

// jstestScripts 回归涉及的前端脚本（相对 web/static/assets/js；pages/ 整目录另行
// 处理，index.html 的 script 清单由 TestIndexScriptTags 守）。app.js 启动壳只在
// shell_test.mjs 进沙箱（installContext 的 shell 模式）。
var jstestScripts = []string{"api.js", "ui.js", "data.js", "gmcomplete.js", "shared.js", "app.js"}

// runSubpageJS 跑包内 jstest/<script>（脚本的断言不过即非零退出）。
func runSubpageJS(t *testing.T, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不在 PATH：跳过前端逻辑测试")
	}
	world := fakeWorldEcho(t)
	s := newTestPanel(t, world, nil)
	code, body := get(t, "http://"+s.Addr().String()+"/api/gm/scenes")
	if code != 200 {
		t.Fatalf("scenes %d: %v", code, body)
	}
	scenes, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	// 前端脚本拷到临时目录（保持相对结构；pages/ 整目录——全局参数页等也在
	// 回归里）；脚本留在包内 jstest/（按脚本目录解析 fakedom.mjs / gmharness.mjs
	//——测试代码与数据分开放）。
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range jstestScripts {
		content, err := assets.ReadFile("web/static/assets/js/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		write("app/"+rel, string(content))
	}
	err = fs.WalkDir(assets, "web/static/assets/js/pages", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, rerr := assets.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		write("app/pages/"+d.Name(), string(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	write("gm_scenes.json", string(scenes))

	scriptPath, err := filepath.Abs(filepath.Join("jstest", script))
	if err != nil {
		t.Fatal(err)
	}
	// 带超时：脚本里的假 DOM 若与真实行为不一致卡住等待，测试不能跟着挂死
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, scriptPath)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GM_JS_APP="+filepath.Join(dir, "app"),
		"GM_JS_SCENES="+filepath.Join(dir, "gm_scenes.json"),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
	if !strings.Contains(string(out), "all assertions passed") {
		t.Fatalf("%s: 未见到通过标记\n%s", script, out)
	}
}
