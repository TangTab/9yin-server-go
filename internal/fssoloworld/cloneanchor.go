package fssoloworld

// cloneanchor.go 补位表的运行时编辑面（gm clone anchor …；设计书 §6.6.3–
// §6.6.4 / §十一 / A21）：改的是内存覆盖层（overlay 增改、removed 删除），
// `anchor save` 把「磁盘行 ± 覆盖层」合成写回 Res\ini\Scene\clone_boss_spawn.xml
// 并重载数据层。A19：draft 出的候选行直接生效（Confirm 只是标签）。

import (
	"encoding/xml"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// cloneFillKey 覆盖层键（目录|Boss 小写；难度在行内——一行一个 Boss 的
// 难度细分由行自带 Level，编辑按 Boss 整行覆盖）。
func cloneFillKey(dir, boss string) string {
	return strings.ToLower(dir) + "|" + strings.ToLower(boss)
}

// anchorRefSeed A20 已裁决：参考仓 5 条对象 / 路线绑定录成候选行
// （Source="参考仓绑定"；两条质心不录）。draft 时并入。
var anchorRefSeed = []clonedata.FillRow{
	{Scene: "clone003", Boss: "BossClone003010", Pos: "anchor=EventNpcClone003006", Source: "参考仓绑定：宇文绝动画"},
	{Scene: "clone021", Boss: "bossclone021003", Pos: "anchor=EventNpcClone021031", Source: "参考仓绑定：五行阵剧情触发（东厅）"},
	{Scene: "clone021", Boss: "bossclone021006", Pos: "anchor=EventNpcClone021023", Source: "参考仓绑定：五行阵剧情触发"},
	{Scene: "clone021", Boss: "bossclone021008", Pos: "anchor=TriggerNpcClone021016", Source: "参考仓绑定：西最终场触发"},
	{Scene: "clone021", Boss: "bossclone021004", Pos: "path=clone021_054", Source: "参考仓绑定：薛仁路线首点"},
}

// overlayRow 覆盖层里的一行——见 cloneFillOverlay.rows（clonedata.FillRow
// 原样存）。

// cloneFillOverlay 服务端的补位表编辑层（mu 保护）。
type cloneFillOverlay struct {
	mu      sync.Mutex
	rows    map[string]clonedata.FillRow // 键见 cloneFillKey
	removed map[string]bool              // 被删的磁盘行
	dirty   bool                         // save 后清
}

// cloneFillRowOf 生效行：覆盖层（行内 Level 匹配该档或通用）→ 磁盘行
// （被删的没有）。覆盖层是精确档且不匹配本档时落到磁盘行（那里还有通用
// 行兜底——clonedata.FillRow 同语义）。
func (s *Server) cloneFillRowOf(dir, boss string, level int) *clonedata.FillRow {
	key := cloneFillKey(dir, boss)
	s.cloneFill.mu.Lock()
	over, hasOver := s.cloneFill.rows[key]
	removed := s.cloneFill.removed[key]
	s.cloneFill.mu.Unlock()
	if hasOver {
		if lv := atoiDefault(over.Level, 0); lv == 0 || lv == level {
			out := over
			return &out
		}
	}
	if removed {
		return nil
	}
	return s.cloneCatalog().FillRow(dir, boss, level)
}

// cloneFillUpsert 覆盖层写一行。
func (s *Server) cloneFillUpsert(row clonedata.FillRow) {
	key := cloneFillKey(row.Scene, row.Boss)
	s.cloneFill.mu.Lock()
	if s.cloneFill.rows == nil {
		s.cloneFill.rows = map[string]clonedata.FillRow{}
		s.cloneFill.removed = map[string]bool{}
	}
	s.cloneFill.rows[key] = row
	delete(s.cloneFill.removed, key)
	s.cloneFill.dirty = true
	s.cloneFill.mu.Unlock()
}

// cloneFillRemove 删一行（覆盖层与磁盘行都删）。
func (s *Server) cloneFillRemove(dir, boss string) bool {
	key := cloneFillKey(dir, boss)
	s.cloneFill.mu.Lock()
	if s.cloneFill.rows == nil {
		s.cloneFill.rows = map[string]clonedata.FillRow{}
		s.cloneFill.removed = map[string]bool{}
	}
	_, inOverlay := s.cloneFill.rows[key]
	delete(s.cloneFill.rows, key)
	onDisk := s.cloneCatalog().FillRow(dir, boss, 0) != nil
	if onDisk {
		s.cloneFill.removed[key] = true
	}
	s.cloneFill.dirty = s.cloneFill.dirty || inOverlay || onDisk
	s.cloneFill.mu.Unlock()
	return inOverlay || onDisk
}

// cloneFillEffectiveRows 当前生效的全部行（磁盘 ± 覆盖层；Boss 序）。
func (s *Server) cloneFillEffectiveRows() []clonedata.FillRow {
	s.cloneFill.mu.Lock()
	overlay := make(map[string]clonedata.FillRow, len(s.cloneFill.rows))
	for k, v := range s.cloneFill.rows {
		overlay[k] = v
	}
	removed := make(map[string]bool, len(s.cloneFill.removed))
	for k := range s.cloneFill.removed {
		removed[k] = true
	}
	s.cloneFill.mu.Unlock()
	out := make([]clonedata.FillRow, 0, len(overlay))
	for _, row := range s.cloneCatalog().FillRows() {
		key := cloneFillKey(row.Scene, row.Boss)
		if removed[key] {
			continue
		}
		if over, ok := overlay[key]; ok {
			out = append(out, over)
			delete(overlay, key)
			continue
		}
		out = append(out, row)
	}
	for _, row := range overlay {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scene != out[j].Scene {
			return out[i].Scene < out[j].Scene
		}
		return strings.ToLower(out[i].Boss) < strings.ToLower(out[j].Boss)
	})
	return out
}

// cloneFillSave 落盘：生效行合成写回 <root>\ini\Scene\clone_boss_spawn.xml，
// 重载数据层（clonedata 缓存清空）。返回行数。
func (s *Server) cloneFillSave() (int, error) {
	rows := s.cloneFillEffectiveRows()
	doc := struct {
		XMLName xml.Name            `xml:"rows"`
		Rows    []clonedata.FillRow `xml:"row"`
	}{Rows: rows}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return 0, err
	}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return 0, fmt.Errorf("NPC 数据根缺席")
	}
	path := filepath.Join(root, "ini", "Scene", "clone_boss_spawn.xml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, append(out, '\r', '\n'), 0o644); err != nil {
		return 0, err
	}
	s.cloneFill.mu.Lock()
	s.cloneFill.rows = map[string]clonedata.FillRow{}
	s.cloneFill.removed = map[string]bool{}
	s.cloneFill.dirty = false
	s.cloneFill.mu.Unlock()
	clonedata.ResetCache()
	s.cloneCatalog() // 立即重载
	return len(rows), nil
}

// ---- GM 子命令 ----

// gmCloneAnchorCommand gm clone <who> anchor <list|suggest|draft|confirm|unconfirm|set|rm|save> …。
func (s *Server) gmCloneAnchorCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm clone <who> anchor <list [基名]|suggest 基名|draft 基名|confirm|unconfirm|set|rm|save>\r")
		return
	}
	action := fields[3]
	switch action {
	case "list":
		rows := s.cloneFillEffectiveRows()
		if len(rows) == 0 {
			fmt.Fprint(nc, ">clone_boss_spawn: (empty)\r")
			return
		}
		for _, row := range rows {
			confirm := row.Confirm
			if confirm == "" {
				confirm = "待确认"
			}
			fmt.Fprintf(nc, ">%s %s L=%s %s [%s] %s\r", row.Scene, row.Boss, row.Level, row.Pos, confirm, row.Source)
		}
	case "suggest":
		if len(fields) < 5 {
			fmt.Fprint(nc, ">usage: gm clone <who> anchor suggest <基名>\r")
			return
		}
		base := strings.ToLower(fields[4])
		cands := s.cloneCatalog().Suggest(base)
		if len(cands) == 0 {
			fmt.Fprintf(nc, ">%s: 无候选（本地数据给不出锚点线索）\r", base)
			return
		}
		for _, cand := range cands {
			fmt.Fprintf(nc, ">%s 「%s」 %s %s → %s (%.1f,%.1f,%.1f)\r",
				cand.Boss, cand.Name, cand.Kind, cand.Detail, cand.Form, cand.Pos.X, cand.Pos.Y, cand.Pos.Z)
		}
	case "draft":
		if len(fields) < 5 {
			fmt.Fprint(nc, ">usage: gm clone <who> anchor draft <基名>\r")
			return
		}
		base := strings.ToLower(fields[4])
		added := 0
		for _, cand := range s.cloneCatalog().Suggest(base) {
			s.cloneFillUpsert(clonedata.FillRow{
				Scene: base, Boss: cand.Boss, Pos: cand.Form,
				Confirm: "待确认", Source: "候选：" + cand.Kind + " " + cand.Detail,
			})
			added++
		}
		// A20：参考仓绑定种子（该场景的部分）。
		for _, seed := range anchorRefSeed {
			if !strings.EqualFold(seed.Scene, base) {
				continue
			}
			if s.cloneFillRowOf(seed.Scene, seed.Boss, 0) != nil {
				continue
			}
			s.cloneFillUpsert(seed)
			added++
		}
		fmt.Fprintf(nc, ">draft %s: +%d 行（A19 直接生效；anchor save 落盘）\r", base, added)
	case "confirm", "unconfirm":
		if len(fields) < 6 {
			fmt.Fprint(nc, ">usage: gm clone <who> anchor <confirm|unconfirm> <Boss>\r")
			return
		}
		boss := fields[5]
		row := s.findFillRowAnyScene(boss)
		if row == nil {
			fmt.Fprintf(nc, ">anchor %s: %q 不在补位表\r", action, boss)
			return
		}
		row.Confirm = map[bool]string{true: "已确认", false: "待确认"}[action == "confirm"]
		s.cloneFillUpsert(*row)
		fmt.Fprintf(nc, ">anchor %s: %s %s\r", action, row.Boss, row.Confirm)
	case "set":
		// gm clone <who> anchor set <Boss> [难度] [x y z [朝向] | anchor=对象 | path=路线]
		if len(fields) < 6 {
			fmt.Fprint(nc, ">usage: gm clone <who> anchor set <Boss> [x y z [朝向]|anchor=对象|path=路线]（不带位置＝站位采样，须在该副本场景里）\r")
			return
		}
		boss := fields[5]
		posSpec := strings.Join(fields[6:], " ")
		if strings.TrimSpace(posSpec) == "" {
			// 站位采样：当前坐标写进该 Boss 的行。
			if pl == nil {
				fmt.Fprint(nc, ">anchor set: 站位采样须指定在线角色（gm clone <who> anchor set …）\r")
				return
			}
			pl.npcMu.Lock()
			scene := pl.npcScene
			pl.npcMu.Unlock()
			dir, _ := sceneKeyParts(scene)
			if s.cloneCatalog().ByDir(dir) == nil {
				fmt.Fprintf(nc, ">anchor set: 站位采样须在副本场景里（现在 %q）\r", scene)
				return
			}
			pos := pl.roleState.Position
			posSpec = fmt.Sprintf("%g,%g,%g,%g", pos[0], pos[1], pos[2], pos[3])
			s.cloneFillUpsert(clonedata.FillRow{Scene: dir, Boss: boss, Pos: posSpec,
				Confirm: "已确认", Source: "人工:" + time.Now().Format("2006-01-02")})
			fmt.Fprintf(nc, ">anchor set: %s@%s ← 站位 (%s) 已登记\r", boss, dir, posSpec)
			return
		}
		if !validPosSpec(posSpec) {
			fmt.Fprintf(nc, ">anchor set: 位置写法 %q 不认识（x y z [朝向] / anchor=对象 / path=路线）\r", posSpec)
			return
		}
		dir := s.anchorSceneGuess(boss)
		s.cloneFillUpsert(clonedata.FillRow{Scene: dir, Boss: boss, Pos: strings.TrimSpace(posSpec),
			Confirm: "已确认", Source: "人工:" + time.Now().Format("2006-01-02")})
		fmt.Fprintf(nc, ">anchor set: %s@%s ← %s 已登记\r", boss, dir, posSpec)
	case "rm":
		if len(fields) < 6 {
			fmt.Fprint(nc, ">usage: gm clone <who> anchor rm <Boss>\r")
			return
		}
		boss := fields[5]
		if row := s.findFillRowAnyScene(boss); row != nil {
			dir := row.Scene
			if s.cloneFillRemove(dir, boss) {
				fmt.Fprintf(nc, ">anchor rm: %s 已删（save 落盘）\r", boss)
			}
			return
		}
		fmt.Fprintf(nc, ">anchor rm: %q 不在补位表\r", boss)
	case "save":
		n, err := s.cloneFillSave()
		if err != nil {
			fmt.Fprintf(nc, ">anchor save: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">anchor save: %d 行落盘 clone_boss_spawn.xml\r", n)
	default:
		fmt.Fprintf(nc, ">anchor: unknown sub %q\r", action)
	}
}

// findFillRowAnyScene 按 Boss ID 在生效行里找（confirm/rm 不要求给场景）。
func (s *Server) findFillRowAnyScene(boss string) *clonedata.FillRow {
	for _, row := range s.cloneFillEffectiveRows() {
		if strings.EqualFold(row.Boss, boss) {
			out := row
			return &out
		}
	}
	return nil
}

// anchorSceneGuess 显式坐标登记时按 Boss 找场景（补位表已有行用其场景；
// 关链里找 col_boss 命中的配置）。
func (s *Server) anchorSceneGuess(boss string) string {
	if row := s.findFillRowAnyScene(boss); row != nil {
		return row.Scene
	}
	for _, def := range s.cloneCatalog().Definitions() {
		for lv := 1; lv <= 4; lv++ {
			if def.Levels[lv] == nil {
				continue
			}
			for _, col := range def.Levels[lv].Cols {
				if strings.EqualFold(col.Boss, boss) {
					return def.Dir
				}
			}
		}
	}
	return ""
}

// validPosSpec 位置写法粗校验（解析在 clonedata.ResolvePos，登记时不强制
// 解析成功——场景数据可能后铺）。
func validPosSpec(spec string) bool {
	fields := strings.FieldsFunc(spec, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' })
	if len(fields) == 0 {
		return false
	}
	if strings.HasPrefix(fields[0], "anchor=") || strings.HasPrefix(fields[0], "path=") ||
		strings.HasPrefix(fields[0], "near=") {
		return true
	}
	if len(fields) < 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if _, err := strconv.ParseFloat(fields[i], 64); err != nil {
			return false
		}
	}
	return true
}
