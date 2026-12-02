package fssoloworld

// skillrows_test.go View40 技能行对官服（docs/combat/技能系统建模.md §一）：列序、零省、每列的
// 取值源。夹具是官服抓包里的真行（tmp/m5check/view40_dump.py 导出，列按帧内次序
// "名=值|名=值…"）——大号 7072 线（运行阴柔内功、手持单手剑＋飞刀）与新号（无装备、无运行
// 内功）。NINEYIN_V40_ROWS 指向导出 JSON 的目录时全量对拍（503 行＋新号 31 行）。

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// officialSkillRow 一行官服夹具：who＝玩家状态（大号 / 新号），login＝登录整推行（带
// MaxLevel / CanUse）还是学会簇的追加行（两列都不带、随后另发单属性帧）。
type officialSkillRow struct {
	who   string
	login bool
	cols  string
}

// 官服行（A-登陆 #…：大号行 1 / 6 / 13 / 14 / 20 / 27 / 35 / 54 / 57 / 113 / 119 / 159 / 168 /
// 221 / 251 / 354——覆盖全部 40 列；初始账号登陆-完整引导-女：新号行 1 / 2 / 4 / 5（登录）与
// 行 8 / 12 / 13 / 14（引导中学会的追加行））。带 CurFillValue 的行不在夹具里（升级玩法未建）。
var officialSkillRows = []officialSkillRow{
	{"大号", true, "ItemType=1000|ConfigID=CS_light_rad_81|CanUse=1|StaticData=5266|Level=1|VarPropNo=105301|MaxLevel=1|AConsumeMP=1|TargetShapePara2=5|HitShapePara1=180|HitShapePara2=5|CoolDownTime=5000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=6840"},
	{"大号", true, "ItemType=1000|ConfigID=CS_base_pgd02|StaticData=5460|UseLimit=1|Level=1|VarPropNo=109181|MaxLevel=3|TotalFillValue=29900|Quality=1|WuXing=3|AConsumeMP=3|TargetShapePara2=5|HitShapePara1=120|HitShapePara2=5|CoolDownTime=2000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=6670"},
	{"大号", true, "ItemType=1001|ConfigID=CS_base_pgd03|StaticData=5461|UseLimit=1|Level=1|VarPropNo=109201|PauseTime=30000|MaxLevel=3|TotalFillValue=29900|Quality=1|WuXing=3|AConsumeMP=3|AConsumeQGP=10|TargetShapePara2=3|CoolDownTime=5000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1"},
	{"大号", true, "ItemType=1000|ConfigID=hw_normal_dw|StaticData=625|UseLimit=27|Level=1|VarPropNo=12481|MaxLevel=1|Quality=1|WuXing=2|ConsumeItemCount=1|TargetShapePara2=25|CoolDownTime=1500|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=1179"},
	{"大号", true, "ItemType=1000|ConfigID=zf_jh_01_01|CanUse=1|StaticData=241|Level=1|VarPropNo=4801|MaxLevel=1|WuXing=5|AConsumeMP=30|TargetShapePara1=120|TargetShapePara2=10|CoolDownTime=10000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=682|HitTime=1000"},
	{"大号", true, "ItemType=1000|ConfigID=CS_jz_wyjf06|StaticData=4259|UseLimit=5|Level=13|VarPropNo=85173|MaxLevel=13|Quality=2|WuXing=2|AConsumeSP=50|TargetShapePara2=8|HitShapePara2=8|CoolDownTime=10000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=25257"},
	{"大号", true, "ItemType=1000|ConfigID=zf_jhts_01_002|StaticData=245|UseLimit=55|Level=1|VarPropNo=4881|MaxLevel=1|WuXing=5|TargetShapePara2=50|HitShapePara2=5|CoolDownTime=20000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=1017|PrepareTime=800"},
	{"大号", true, "ItemType=1000|ConfigID=zs_default_01|CanUse=1|StaticData=22|UseLimit=9|Level=1|VarPropNo=421|MaxLevel=1|Quality=1|WuXing=5|CoolDownTime=5000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=5|LeadTime=10000|LeadSepTime=1500"},
	{"大号", true, "ItemType=1000|ConfigID=CS_jz_lyfh07|CanUse=1|StaticData=5269|UseLimit=2|Level=13|VarPropNo=105373|MaxLevel=13|Quality=2|WuXing=2|AConsumeMP=124|TargetShapePara2=5|HitShapePara2=5|CoolDownTime=15000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=15521"},
	{"大号", true, "ItemType=1000|ConfigID=CS_change_258|CanUse=1|StaticData=9409|Level=6|VarPropNo=188166|MaxLevel=6|Quality=5|WuXing=5|ConsumeFaculty=7500|CoolDownTime=10000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=13859"},
	{"大号", true, "ItemType=1000|ConfigID=CS_jh_dpgx03|StaticData=6019|UseLimit=3|Level=1|VarPropNo=120361|MaxLevel=3|TotalFillValue=250600|Quality=3|WuXing=4|AConsumeHP=16|HitShapePara1=120|HitShapePara2=5|CoolDownTime=2000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=7464"},
	{"大号", true, "ItemType=1000|ConfigID=CS_jh_hyjf07|CanUse=1|StaticData=7648|UseLimit=2|Level=11|VarPropNo=152951|MaxLevel=11|TotalFillValue=2531800|Quality=5|WuXing=2|AConsumeMP=90|TargetShapePara2=15|HitShapePara2=5|CoolDownTime=10000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=25315"},
	{"大号", true, "ItemType=1000|ConfigID=CS_jh_dpgx06|StaticData=6026|UseLimit=3|Level=1|VarPropNo=120501|MaxLevel=3|TotalFillValue=250600|Quality=3|WuXing=4|PConsumeMP=45|CoolDownTime=10000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=7468"},
	// 官服这行 WuXing=2：CS_jh_mzjf / CS_jh_xfz 两个太极套路的 16 行官服给 2，规则没找到，
	// 本服按 nWuXing 发 5（skillrows.go skillRowWuXing 留档），其余列照比。
	{"大号", true, "ItemType=1000|ConfigID=CS_jh_xfz02|CanUse=1|StaticData=13190|Level=12|VarPropNo=263792|MaxLevel=12|Quality=3|WuXing=5|AConsumeMP=128|TargetShapePara2=20|CoolDownTime=8000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=33048"},
	{"大号", true, "ItemType=1000|ConfigID=CS_sl_djgq03|CanUse=1|StaticData=3931|Level=2|VarPropNo=78602|BreakPackage=6|MaxLevel=4|TotalFillValue=59050|Quality=2|WuXing=1|AConsumeMP=14|TargetShapePara2=5|HitShapePara1=120|HitShapePara2=5|CoolDownTime=3000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=4905|PrepareTime=1500"},
	{"大号", true, "ItemType=1001|ConfigID=CS_by_gxcj05|StaticData=13805|UseLimit=6|Level=1|VarPropNo=276081|PauseTime=30000|MaxLevel=1|TotalFillValue=48500|Quality=3|WuXing=2|AConsumeMP=16|PConsumeQGP=10|TargetShapePara2=3|CoolDownTime=6000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1"},
	{"新号", true, "ItemType=1000|ConfigID=taolu_zhenfa_wzyx|StaticData=11356|UseLimit=241|Level=1|VarPropNo=227101|MaxLevel=1|WuXing=5|CoolDownTime=500|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=18677"},
	{"新号", true, "ItemType=1001|ConfigID=CS_jh_cqgf01|CanUse=1|StaticData=4401|Level=1|VarPropNo=88001|PauseTime=30000|MaxLevel=3|TotalFillValue=19950|Quality=1|WuXing=2|AConsumeMP=3|AConsumeQGP=10|TargetShapePara2=3|CoolDownTime=6000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1"},
	{"新号", true, "ItemType=1000|ConfigID=CS_jh_cqgf04|CanUse=1|StaticData=4404|Level=1|VarPropNo=88061|MaxLevel=3|TotalFillValue=19950|Quality=1|WuXing=2|AConsumeMP=3|TargetShapePara2=5|HitShapePara1=120|HitShapePara2=5|CoolDownTime=3000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=5328"},
	{"新号", false, "ItemType=1000|ConfigID=CS_jh_cqgf03|StaticData=4403|Level=1|VarPropNo=88041|TotalFillValue=19950|Quality=1|WuXing=2|AConsumeMP=1|CoolDownTime=1000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=5325"},
	{"新号", false, "ItemType=1000|ConfigID=zs_default_01|StaticData=22|UseLimit=9|Level=1|VarPropNo=421|Quality=1|WuXing=5|CoolDownTime=5000|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=5|LeadTime=10000|LeadSepTime=1500"},
	{"新号", false, "ItemType=1000|ConfigID=hw_normal_zl|StaticData=624|UseLimit=33|Level=1|VarPropNo=12461|Quality=1|WuXing=2|TargetShapePara2=25|CoolDownTime=1500|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=1178"},
	{"新号", false, "ItemType=1000|ConfigID=hw_normal_dw|StaticData=625|UseLimit=27|Level=1|VarPropNo=12481|Quality=1|WuXing=2|ConsumeItemCount=1|TargetShapePara2=25|CoolDownTime=1500|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=1179"},
}

// officialPlayerState 夹具玩家的状态：大号运行阴柔内功（CurNeiGongWuXing=6）、手持单手剑
// （ItemType 102）＋飞刀（113）；新号什么都没有。
func officialPlayerState(who string) rolestate.RoleState {
	switch who {
	case "大号":
		return rolestate.RoleState{CurNeiGong: "ng_jh_001", Equips: []rolestate.EquipItem{
			{Slot: 22, ConfigID: "weapon_x", EquipType: "Weapon", ItemType: 102},
			{Slot: 23, ConfigID: "shot_x", EquipType: "ShotWeapon", ItemType: 113},
		}}
	}
	return rolestate.RoleState{}
}

// decodeViewRow 把 0x18 视图行帧解成 "名=值" 序列（值按线型：整数原样、浮点去掉 .0）。
func decodeViewRow(t *testing.T, frame []byte) string {
	t.Helper()
	if len(frame) < 7 || frame[0] != 0x18 {
		t.Fatalf("不是 0x18 视图行帧: % x", frame)
	}
	n := int(binary.LittleEndian.Uint16(frame[5:]))
	off := 7
	parts := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if off+2 > len(frame) {
			t.Fatalf("帧截断: % x", frame)
		}
		idx := int(binary.LittleEndian.Uint16(frame[off:]))
		off += 2
		entry, ok := clientdata.PropertyByIndex(idx)
		if !ok {
			t.Fatalf("属性表里没有 idx %d: % x", idx, frame)
		}
		var value string
		switch entry.Type {
		case clientdata.WireByte:
			value = strconv.Itoa(int(frame[off]))
			off++
		case clientdata.WireWord:
			value = strconv.Itoa(int(binary.LittleEndian.Uint16(frame[off:])))
			off += 2
		case clientdata.WireInt32:
			value = strconv.Itoa(int(binary.LittleEndian.Uint32(frame[off:])))
			off += 4
		case clientdata.WireInt64:
			value = strconv.FormatInt(int64(binary.LittleEndian.Uint64(frame[off:])), 10)
			off += 8
		case clientdata.WireFloat32:
			value = fmtFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(frame[off:]))))
			off += 4
		case clientdata.WireString, clientdata.WireWideString:
			size := int(binary.LittleEndian.Uint32(frame[off:]))
			off += 4
			text := string(frame[off : off+size])
			if end := strings.IndexByte(text, 0); end >= 0 {
				text = text[:end]
			}
			value = text
			off += size
		default:
			t.Fatalf("idx %d（%s）线型 %d 不会解: % x", idx, entry.Name, entry.Type, frame)
		}
		parts = append(parts, entry.Name+"="+value)
	}
	if off != len(frame) {
		t.Fatalf("帧尾残留 %d 字节: % x", len(frame)-off, frame)
	}
	return strings.Join(parts, "|")
}

func fmtFloat(v float64) string {
	if v == math.Trunc(v) {
		return strconv.Itoa(int(v))
	}
	return strconv.FormatFloat(v, 'g', -1, 32)
}

// skillOfOfficialRow 从夹具列取存档行（ConfigID / Level / MaxLevel）。
func skillOfOfficialRow(t *testing.T, cols string) rolestate.StarterSkill {
	t.Helper()
	var skill rolestate.StarterSkill
	for _, part := range strings.Split(cols, "|") {
		name, value, _ := strings.Cut(part, "=")
		switch name {
		case "ConfigID":
			skill.ConfigID = value
		case "Level":
			skill.Level, _ = strconv.Atoi(value)
		case "MaxLevel":
			skill.MaxLevel, _ = strconv.Atoi(value)
		}
	}
	if skill.ConfigID == "" {
		t.Fatalf("夹具缺 ConfigID: %s", cols)
	}
	return skill
}

// checkOfficialRow 用本服的数据面生成这一行，与官服列逐列比对（次序、零省、取值）。
func checkOfficialRow(t *testing.T, row officialSkillRow) {
	t.Helper()
	state := officialPlayerState(row.who)
	skill := skillOfOfficialRow(t, row.cols)
	var frame []byte
	var err error
	if row.login {
		state.Skills = []rolestate.StarterSkill{skill}
		var frames [][]byte
		if frames, err = entergen.SkillViewFrames(state); err == nil {
			frame = frames[1]
		}
	} else {
		frame, err = entergen.SkillRowFrame(state, 0, skill)
	}
	if err != nil {
		t.Fatalf("%s: %v", skill.ConfigID, err)
	}
	if got := decodeViewRow(t, frame); got != row.cols {
		t.Errorf("%s（%s，登录形=%v）\n got  %s\n want %s", skill.ConfigID, row.who, row.login, got, row.cols)
	}
}

// TestSkillViewRowOfficial 夹具行逐列对官服。
func TestSkillViewRowOfficial(t *testing.T) {
	s, _ := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	for _, row := range officialSkillRows {
		checkOfficialRow(t, row)
	}
}

// knownWuXingException 官服行 WuXing=2 而数据 nWuXing=5 的两个套路（skillrows.go 留档）：
// 全量对拍时按本服口径（5）比，单独计数。
func knownWuXingException(configID string) bool {
	return strings.HasPrefix(configID, "CS_jh_mzjf") || strings.HasPrefix(configID, "CS_jh_xfz")
}

// TestSkillViewRowOfficialAll 全量对拍：NINEYIN_V40_ROWS＝view40_dump.py 导出的 JSON 目录
// （dahao.json＝大号；其余＝新号）。带 CurFillValue 的行跳过（升级玩法未建）。
func TestSkillViewRowOfficialAll(t *testing.T) {
	dir := os.Getenv("NINEYIN_V40_ROWS")
	if dir == "" {
		t.Skip("设 NINEYIN_V40_ROWS 指向导出目录才跑全量")
	}
	s, _ := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("目录里没有 JSON: %v", err)
	}
	checked, skipped, known := 0, 0, 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct {
			Row  int              `json:"row"`
			Cols [][2]interface{} `json:"cols"`
		}
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		who := "新号"
		if strings.Contains(filepath.Base(file), "dahao") {
			who = "大号"
		}
		for _, r := range rows {
			parts := make([]string, 0, len(r.Cols))
			hasCur, hasMax := false, false
			currentID := ""
			for _, c := range r.Cols {
				name := fmt.Sprint(c[0])
				switch name {
				case "CurFillValue":
					hasCur = true
				case "MaxLevel":
					hasMax = true
				}
				value := fmtOfficial(c[1])
				if name == "ConfigID" {
					currentID = value
				}
				if name == "WuXing" && knownWuXingException(currentID) {
					value = "5"
					known++
				}
				parts = append(parts, name+"="+value)
			}
			if hasCur {
				skipped++
				continue
			}
			// 登录整推行都带 MaxLevel；学会簇的追加行不带。
			checkOfficialRow(t, officialSkillRow{who: who, login: hasMax, cols: strings.Join(parts, "|")})
			checked++
		}
	}
	t.Logf("对拍 %d 行，跳过带 CurFillValue 的 %d 行，WuXing 已知差异 %d 行", checked, skipped, known)
}

// fmtOfficial JSON 值按夹具口径格式化（整数原样、浮点去掉 .0）。
func fmtOfficial(v interface{}) string {
	switch x := v.(type) {
	case float64:
		return fmtFloat(x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// ---- CanUse 的运行期（官服新号抓包 初始账号登陆-完整引导-女）----

// decodeSkillProp View40 单属性帧（0x10 x=1 obj=40 owner=行 n=1）解成 行 / 属性名 / 值。
func decodeSkillProp(t *testing.T, frame []byte) (row int, prop, value string) {
	t.Helper()
	if len(frame) < 12 || frame[0] != 0x10 || frame[1] != 1 ||
		binary.LittleEndian.Uint32(frame[2:]) != entergen.ViewportSkill ||
		binary.LittleEndian.Uint16(frame[10:]) != 1 {
		t.Fatalf("不是 View40 单属性帧: % x", frame)
	}
	idx := int(binary.LittleEndian.Uint16(frame[12:]))
	entry, ok := clientdata.PropertyByIndex(idx)
	if !ok {
		t.Fatalf("属性表里没有 idx %d: %x", idx, frame)
	}
	rest := frame[14:]
	switch entry.Type {
	case clientdata.WireByte:
		value = strconv.Itoa(int(rest[0]))
	case clientdata.WireInt32:
		value = strconv.Itoa(int(binary.LittleEndian.Uint32(rest)))
	default:
		t.Fatalf("属性 %s 线型 %d 测试不会解: % x", entry.Name, entry.Type, frame)
	}
	return int(binary.LittleEndian.Uint32(frame[6:])), entry.Name, value
}

// sameFrames 帧序列逐字节相同。
func sameFrames(got, want [][]byte) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if string(got[i]) != string(want[i]) {
			return false
		}
	}
	return true
}

// canUseFrames 期望的 CanUse 帧序列（行号 → 可用）。
func canUseFrames(t *testing.T, rows ...int) [][]byte {
	t.Helper()
	var out [][]byte
	for _, row := range rows {
		frame, err := canUseFrame(row, true)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, frame)
	}
	return out
}

// TestEnterContextRegistersSkillRowSource 行的数据面随技能目录首次装载登记：进程刚起、没人碰过
// 技能目录时，登录建帧路径（enterContext）要先装目录，否则整推的技能行只有存档列。
func TestEnterContextRegistersSkillRowSource(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	resetSkillRowSource()
	t.Cleanup(resetSkillRowSource)
	pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "CS_jz_lyfh07", Level: 13, MaxLevel: 13}}
	frames, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, frame := range frames {
		if frame[0] != 0x18 || binary.LittleEndian.Uint16(frame[1:]) != entergen.ViewportSkill ||
			binary.LittleEndian.Uint16(frame[3:]) != 1 {
			continue
		}
		if cols := decodeViewRow(t, frame); !strings.Contains(cols, "UseLimit=2|") || !strings.Contains(cols, "VarPropNo=105373|") {
			t.Fatalf("登录行没走数据面（UseLimit / VarPropNo 应来自技能目录）: %s", cols)
		}
		return
	}
	t.Fatal("就绪簇里没有 View40 行 1")
}

// TestLearnedSkillRowFramesCanUse 学会簇：MaxLevel 总发、CanUse 可用才发（官服 #5407..#5429：
// 没暗器时学会的五个暗器招式只有 MaxLevel 帧），并把这一行记进客户端认定集。
func TestLearnedSkillRowFramesCanUse(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	pl.roleState.Skills = []rolestate.StarterSkill{
		{ConfigID: "hw_normal_fb", Level: 1, MaxLevel: 1}, // 飞镖 114（UseLimit 25）
		{ConfigID: "CS_jh_cqgf01", Level: 1, MaxLevel: 3}, // 没有限制
	}
	// 官服 #5551 的帧形：15 字节 0x10 x=1 obj=40 owner=行 n=1 CanUse=1。
	official, err := canUseFrame(16, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(official) != 15 || official[14] != 1 || binary.LittleEndian.Uint32(official[6:]) != 16 {
		t.Errorf("CanUse 帧 = % x, want 15 字节 [View40, 16] CanUse=1", official)
	}
	// 不可用（没飞镖）：只有 MaxLevel。
	got := s.learnedSkillRowFrames(pl, 0, pl.roleState.Skills[0], 1)
	if len(got) != 1 {
		t.Fatalf("不可用的行应只有 MaxLevel 帧: % x", got)
	}
	if row, prop, value := decodeSkillProp(t, got[0]); row != 1 || prop != "MaxLevel" || value != "1" {
		t.Errorf("MaxLevel 帧 = %d %s=%s, want 1 MaxLevel=1", row, prop, value)
	}
	if pl.skillCanUseSynced[1] {
		t.Errorf("飞镖招式没飞镖不应记成可用")
	}
	// 可用：MaxLevel → CanUse=1。
	got = s.learnedSkillRowFrames(pl, 1, pl.roleState.Skills[1], 3)
	if len(got) != 2 {
		t.Fatalf("可用的行应 MaxLevel → CanUse: % x", got)
	}
	if row, prop, value := decodeSkillProp(t, got[0]); row != 2 || prop != "MaxLevel" || value != "3" {
		t.Errorf("MaxLevel 帧 = %d %s=%s, want 2 MaxLevel=3", row, prop, value)
	}
	if row, prop, value := decodeSkillProp(t, got[1]); row != 2 || prop != "CanUse" || value != "1" {
		t.Errorf("CanUse 帧 = %d %s=%s, want 2 CanUse=1", row, prop, value)
	}
	// 换上飞刀（113）：飞镖那行仍不可用，零帧。
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 23, ConfigID: "shot_fd", EquipType: "ShotWeapon", ItemType: 113}}
	if got := s.skillCanUseDeltaFrames(pl); len(got) != 0 {
		t.Errorf("换上飞刀不该动任何行: % x", got)
	}
	// 换上飞镖（114）：只给飞镖那行补 CanUse=1（官服 #5551 行 16）。
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 23, ConfigID: "shot_fb", EquipType: "ShotWeapon", ItemType: 114}}
	if got := s.skillCanUseDeltaFrames(pl); !sameFrames(got, canUseFrames(t, 1)) {
		t.Errorf("换上飞镖应只给飞镖那行补 CanUse=1: % x", got)
	}
	if got := s.skillCanUseDeltaFrames(pl); len(got) != 0 {
		t.Errorf("没变化应零帧: % x", got)
	}
}

// TestSkillCanUseDeltaFrames 换装后 CanUse 按变化补推：单手剑 102（UseLimit 2）、飞刀 113
// （UseLimit 26）、飞镖 114（UseLimit 25）、无限制四行；脱下武器推 CanUse=0（官服只有补 1
// 的样本 #5551，变回不可用按对称推）。
func TestSkillCanUseDeltaFrames(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	pl.roleState.Skills = []rolestate.StarterSkill{
		{ConfigID: "CS_jz_lyfh07", Level: 13, MaxLevel: 13}, // 单手剑（UseLimit 2）
		{ConfigID: "hw_normal_fd", Level: 1, MaxLevel: 1},   // 飞刀（UseLimit 26）
		{ConfigID: "hw_normal_fb", Level: 1, MaxLevel: 1},   // 飞镖（UseLimit 25）
		{ConfigID: "CS_jh_cqgf01", Level: 1, MaxLevel: 3},   // 没有限制
	}
	s.markSkillParamsSynced(pl)
	for row, usable := range pl.skillCanUseSynced {
		if usable != (row == 4) {
			t.Fatalf("基线：空手时只有无限制的行可用，got %v", pl.skillCanUseSynced)
		}
	}
	weapon := rolestate.EquipItem{Slot: 22, ConfigID: "weapon_x", EquipType: "Weapon", ItemType: 102}
	shot := rolestate.EquipItem{Slot: 23, ConfigID: "shot_x", EquipType: "ShotWeapon", ItemType: 113}
	if got := s.skillCanUseDeltaFrames(pl); len(got) != 0 {
		t.Fatalf("没换装应零帧: % x", got)
	}
	pl.roleState.Equips = []rolestate.EquipItem{weapon}
	if got := s.skillCanUseDeltaFrames(pl); !sameFrames(got, canUseFrames(t, 1)) {
		t.Errorf("换上单手剑: % x, want 行 1 CanUse=1", got)
	}
	pl.roleState.Equips = []rolestate.EquipItem{weapon, shot}
	if got, want := s.skillCanUseDeltaFrames(pl), canUseFrames(t, 2); !sameFrames(got, want) {
		t.Errorf("再上飞刀: % x, want 行 2 CanUse=1", got)
	}
	// 脱剑：行 1 CanUse=0（官服大号手持单手剑＋飞刀时两族都可用，脱下一族另一族不动）。
	off, _ := canUseFrame(1, false)
	pl.roleState.Equips = []rolestate.EquipItem{shot}
	if got := s.skillCanUseDeltaFrames(pl); len(got) != 1 || string(got[0]) != string(off) {
		t.Errorf("脱下单手剑: % x, want 行 1 CanUse=0", got)
	}
	// 同槽换飞镖：行 2 变 0、行 3 变 1，按行号升序。
	off2, _ := canUseFrame(2, false)
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 23, ConfigID: "shot_fb", EquipType: "ShotWeapon", ItemType: 114}}
	got, want := s.skillCanUseDeltaFrames(pl), [][]byte{off2, canUseFrames(t, 3)[0]}
	if !sameFrames(got, want) {
		t.Errorf("飞刀换飞镖: % x, want 行 2 CanUse=0 → 行 3 CanUse=1", got)
	}
	// 没有基线（没经过整推的会话）：以此刻建基线、不推。
	pl.skillCanUseSynced = nil
	pl.roleState.Equips = nil
	if got := s.skillCanUseDeltaFrames(pl); len(got) != 0 || len(pl.skillCanUseSynced) != 4 {
		t.Errorf("没基线应只建基线: frames=% x synced=%v", got, pl.skillCanUseSynced)
	}
}

// TestWeaponItemTypesResolvesByCatalog 存档行没记 ItemType 的武器按 ConfigID 从物品目录补；
// 非武器 / 暗器槽不列；多件按 | 连接。
func TestWeaponItemTypesResolvesByCatalog(t *testing.T) {
	s, pl := newCustomTestServer(t)
	st := &pl.roleState
	st.Equips = []rolestate.EquipItem{
		{Slot: 1, ConfigID: "cloth_x", EquipType: "Armor", ItemType: 101}, // 非武器槽：不列
		{Slot: 22, ConfigID: "no_such_item", EquipType: "Weapon"},         // 目录里没有：不列
		{Slot: 23, ConfigID: "shot_x", EquipType: "ShotWeapon", ItemType: 113},
	}
	if got := s.weaponItemTypes(st); got != "113" {
		t.Fatalf("weaponItemTypes = %q, want 113", got)
	}
	catalog := s.itemCatalogOf()
	if catalog == nil {
		t.Skip("数据根没有物品目录")
	}
	var blade int
	catalog.Each(func(entry itemdata.Entry) {
		if blade == 0 && entry.ConfigID != "" && entry.EquipType == "Weapon" && entry.ItemType > 0 {
			blade = entry.ItemType
			st.Equips[1].ConfigID = entry.ConfigID
		}
	})
	if blade == 0 {
		t.Skip("物品目录里没有武器")
	}
	if got := s.weaponItemTypes(st); got != fmt.Sprintf("%d|113", blade) {
		t.Errorf("没记 ItemType 的武器应按 ConfigID 从目录补: %q, want %d|113", got, blade)
	}
}
