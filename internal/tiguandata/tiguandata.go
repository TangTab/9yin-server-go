// Package tiguandata 踢馆的数据层（参考服 internal/tiguan＋cmd/protocol-probe/
// tiguan_dialogue.go 的口径）：馆表 share/war/tiguan.ini、奖励 tiguan_award.ini、
// 成功条件 tiguan_success_condition.ini、馆界 ini/ui/tiguan/border_point.ini、
// 入口 / 出口 NPC 的对话表 share/rule/optiontalk_npc.ini＋optiontalk_dialog_pack.ini。
//
// 全是参考服自推——参考仓里没有 865 / 868 / 287 / 250 的官服抓包。
package tiguandata

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Guan tiguan.ini 的一节（一座馆）。
type Guan struct {
	ID               int
	Level            int
	Name             string // 文案键（SystemInfo_huanhuajianpai）
	SceneID          int
	Difficult        int
	LimitTime        int // 秒（表里的旧规则值；客户端挑战条固定 30 分钟）
	CheckAroundRange int
	SuccessCloseTime int
	FailedCloseTime  int
	MinPlayers       int
	MaxPlayers       int
	BossList         []string // 馆主 ConfigID（bosstgNNxxx）
	// ChallengeGroups ChallengeGroup 里的轮盘组号；ChallengeConditions 是同一字段
	// 第二段（成功条件节号——多数馆恰好等于组号，不保证）。
	ChallengeGroups     []int
	ChallengeConditions map[int]int
	AwardID             int
	FastCostItem        string
	FastCostCount       int
	TransOut            [4]float32 // 出馆落点 X/Y/Z/朝向
	OpenPublic          bool
}

// Condition tiguan_success_condition.ini 的一行 r=：Type 0 是击杀计数
// （0,ConfigID,需求数,是否必须,…），1/2/3 是收集 / buff / 对话（本仓不会让
// 它们悄悄算完成）。
type Condition struct {
	Type       int
	Identifier string
	Need       int
	Must       bool
}

// Award tiguan_award.ini 的一节。
type Award struct {
	ID       int
	BaiFu    string // 拜服奖励箱：share/item/tool_item.ini 里的箱子道具 ConfigID（当道具发进背包，不是场景对象）
	VipBaiFu string
	Appraise []AppraiseBand
}

// AppraiseBand AppraiseN=a,b,c,scoreLow,scoreHigh,BoxID。
type AppraiseBand struct {
	ScoreLow  int32
	ScoreHigh int32
	BoxID     string
}

// Entrance 入口 NPC（tgnpc 奇数号）与它的对话文案键。
type Entrance struct {
	ConfigID    string
	DialogID    int
	GuanID      int
	MenuID      string // 主对话里的「挑战」行（funcID 878000000）
	TitleID     string // 选择窗标题
	ChallengeID string // 「挑战」
	JoinID      string // 「加入」
}

// Exit 出口 NPC（tgnpc 偶数号）与它的对话文案键。
type Exit struct {
	ConfigID string
	DialogID int
	SettleID string // 「结算」（funcID 878000003）
	LeaveID  string // 「离开」（funcID 878000004）
}

// Catalog 馆表 + 奖励 + 条件 + 对话 + 馆界。
type Catalog struct {
	Guans      map[int]*Guan
	Awards     map[int]*Award
	Conditions map[int][]Condition
	Order      []int
	Entrances  map[string]*Entrance // 键＝ConfigID 小写
	Exits      map[string]*Exit     // 键＝ConfigID 小写
	Borders    Borders
	// Missing 读不出来的可选表（奖励 / 条件 / 对话 / 馆界——各自降级，对应功能没有）。
	// 调用方要留痕：静默降级过——部署根的 ini/ui 只在资源包里，直读文件读不到馆界。
	Missing []string
}

// entryNPCs 第 N 座馆的入口 NPC（参考服 tiguanEntranceDialogues 逐条照抄；
// tiguan.ini 里没有 NPC 列，这是唯一的馆 ↔ NPC 对应）。出口 NPC 是每馆两个
// （exitNPCs 两两一组）。
var entryNPCs = []string{
	"tgnpc001", "tgnpc004", "tgnpc007", "tgnpc012", "tgnpc017", "tgnpc025", "tgnpc022", "tgnpc028",
	"tgnpc049", "tgnpc043", "tgnpc037", "tgnpc040", "tgnpc052", "tgnpc031", "tgnpc034", "tgnpc046",
	"tgnpc055", "tgnpc058", "tgnpc061", "tgnpc064", "tgnpc067", "tgnpc070", "tgnpc073", "tgnpc076",
	"tgnpc079", "tgnpc082", "tgnpc085", "tgnpc088", "tgnpc091", "tgnpc094", "tgnpc097", "tgnpc100",
	"tgnpc103", "tgnpc106", "tgnpc109",
}

var exitNPCs = []string{
	"tgnpc002", "tgnpc003", "tgnpc005", "tgnpc006", "tgnpc008", "tgnpc009", "tgnpc013", "tgnpc014",
	"tgnpc018", "tgnpc019", "tgnpc026", "tgnpc027", "tgnpc023", "tgnpc024", "tgnpc029", "tgnpc030",
	"tgnpc050", "tgnpc051", "tgnpc044", "tgnpc045", "tgnpc038", "tgnpc039", "tgnpc041", "tgnpc042",
	"tgnpc053", "tgnpc054", "tgnpc032", "tgnpc033", "tgnpc035", "tgnpc036", "tgnpc047", "tgnpc048",
	"tgnpc056", "tgnpc057", "tgnpc059", "tgnpc060", "tgnpc062", "tgnpc063", "tgnpc065", "tgnpc066",
	"tgnpc068", "tgnpc069", "tgnpc071", "tgnpc072", "tgnpc074", "tgnpc075", "tgnpc077", "tgnpc078",
	"tgnpc080", "tgnpc081", "tgnpc083", "tgnpc084", "tgnpc086", "tgnpc087", "tgnpc089", "tgnpc090",
	"tgnpc092", "tgnpc093", "tgnpc095", "tgnpc096", "tgnpc098", "tgnpc099", "tgnpc101", "tgnpc102",
	"tgnpc104", "tgnpc105", "tgnpc107", "tgnpc108", "tgnpc110", "tgnpc111",
}

// EntryNPCOf 第 guanID 座馆的入口 NPC；超出清单回空。
func EntryNPCOf(guanID int) string {
	if guanID < 1 || guanID > len(entryNPCs) {
		return ""
	}
	return entryNPCs[guanID-1]
}

// Load 读全部表：warDir＝share/war，ruleDir＝share/rule，uiDir＝ini/ui。
// 馆表读不出来才算错；奖励 / 条件 / 对话 / 馆界缺席各自降级（对应功能没有），缺了
// 哪张记进 Missing。
func Load(warDir, ruleDir, uiDir string) (*Catalog, error) {
	c := &Catalog{
		Guans:      map[int]*Guan{},
		Awards:     map[int]*Award{},
		Conditions: map[int][]Condition{},
		Entrances:  map[string]*Entrance{},
		Exits:      map[string]*Exit{},
	}
	if err := c.loadGuans(filepath.Join(warDir, "tiguan.ini")); err != nil {
		return nil, err
	}
	degrade := func(err error) {
		if err != nil {
			c.Missing = append(c.Missing, err.Error())
		}
	}
	degrade(c.loadAwards(filepath.Join(warDir, "tiguan_award.ini")))
	degrade(c.loadConditions(filepath.Join(warDir, "tiguan_success_condition.ini")))
	degrade(c.loadTalk(filepath.Join(ruleDir, "optiontalk_npc.ini"), filepath.Join(ruleDir, "optiontalk_dialog_pack.ini")))
	borders, err := LoadBorders(filepath.Join(uiDir, "tiguan", "border_point.ini"))
	degrade(err)
	c.Borders = borders
	return c, nil
}

func (c *Catalog) loadGuans(path string) error {
	sections, err := loadINI(path)
	if err != nil {
		return err
	}
	for _, name := range sections.order {
		id, err := strconv.Atoi(strings.TrimSpace(name))
		if err != nil || id <= 0 {
			continue
		}
		f := sections.fields[name]
		g := &Guan{
			ID:                  id,
			Level:               iniInt(f, "Level"),
			Name:                iniValue(f, "Name"),
			SceneID:             iniInt(f, "SceneID"),
			Difficult:           iniInt(f, "Difficult"),
			LimitTime:           iniInt(f, "LimitTime"),
			CheckAroundRange:    iniInt(f, "CheckAroundRange"),
			SuccessCloseTime:    iniInt(f, "SuccessCloseTime"),
			FailedCloseTime:     iniInt(f, "FailedCloseTime"),
			MinPlayers:          iniInt(f, "MinPlayerCount"),
			MaxPlayers:          iniInt(f, "MaxPlayerCount"),
			AwardID:             iniInt(f, "AwardID"),
			FastCostItem:        iniValue(f, "FastCostItemId"),
			FastCostCount:       iniInt(f, "FastCostItemCount"),
			OpenPublic:          iniInt(f, "OpenPublic") != 0,
			BossList:            splitSemi(iniValue(f, "BossList")),
			ChallengeGroups:     parseGroups(iniValue(f, "ChallengeGroup")),
			ChallengeConditions: parseConditions(iniValue(f, "ChallengeGroup")),
		}
		g.TransOut = [4]float32{iniFloat(f, "TransOutX"), iniFloat(f, "TransOutY"), iniFloat(f, "TransOutZ"), iniFloat(f, "TransOutO")}
		if g.MinPlayers < 1 {
			g.MinPlayers = 1
		}
		if g.MaxPlayers < g.MinPlayers {
			g.MaxPlayers = 6
		}
		if g.LimitTime < 1 {
			g.LimitTime = 1800
		}
		if g.CheckAroundRange < 1 {
			g.CheckAroundRange = 15
		}
		if len(g.BossList) == 0 {
			continue
		}
		c.Guans[id] = g
		c.Order = append(c.Order, id)
	}
	if len(c.Guans) == 0 {
		return fmt.Errorf("tiguan: %s 里没有馆", path)
	}
	sort.Ints(c.Order)
	return nil
}

func parseGroups(raw string) []int {
	var out []int
	seen := map[int]bool{}
	for _, entry := range splitSemi(raw) {
		head, _, _ := strings.Cut(entry, "/")
		id, err := strconv.Atoi(strings.TrimSpace(head))
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func parseConditions(raw string) map[int]int {
	out := map[int]int{}
	for _, entry := range splitSemi(raw) {
		parts := strings.Split(entry, "/")
		if len(parts) < 2 {
			continue
		}
		group, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		cond, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 == nil && err2 == nil && group > 0 && cond > 0 {
			out[group] = cond
		}
	}
	return out
}

func (c *Catalog) loadConditions(path string) error {
	sections, err := loadINI(path)
	if err != nil {
		return err
	}
	for _, name := range sections.order {
		id, err := strconv.Atoi(strings.TrimSpace(name))
		if err != nil || id <= 0 {
			continue
		}
		for _, field := range sections.fields[name] {
			if !strings.EqualFold(field.key, "r") {
				continue
			}
			parts := strings.Split(field.value, ",")
			if len(parts) < 4 {
				continue
			}
			typ, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			need, err2 := strconv.Atoi(strings.TrimSpace(parts[2]))
			must, err3 := strconv.Atoi(strings.TrimSpace(parts[3]))
			ident := strings.TrimSpace(parts[1])
			if err1 != nil || err2 != nil || err3 != nil || ident == "" || need < 1 {
				continue
			}
			c.Conditions[id] = append(c.Conditions[id], Condition{Type: typ, Identifier: ident, Need: need, Must: must != 0})
		}
	}
	return nil
}

func (c *Catalog) loadAwards(path string) error {
	sections, err := loadINI(path)
	if err != nil {
		return err
	}
	for _, name := range sections.order {
		id, err := strconv.Atoi(strings.TrimSpace(name))
		if err != nil || id <= 0 {
			continue
		}
		f := sections.fields[name]
		a := &Award{ID: id, BaiFu: iniValue(f, "BaiFu"), VipBaiFu: iniValue(f, "VipBaiFu")}
		for _, key := range []string{"Appraise1", "Appraise2", "Appraise3"} {
			parts := strings.Split(iniValue(f, key), ",")
			if len(parts) < 6 || strings.TrimSpace(parts[5]) == "" {
				continue
			}
			low, _ := strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 32)
			high, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 32)
			a.Appraise = append(a.Appraise, AppraiseBand{ScoreLow: int32(low), ScoreHigh: int32(high), BoxID: strings.TrimSpace(parts[5])})
		}
		c.Awards[id] = a
	}
	return nil
}

// loadTalk 入口 / 出口 NPC 的对话：optiontalk_npc.ini 给 NPC → DialogID，
// optiontalk_dialog_pack.ini 的同号节给 MenuID / TitleID 与 Option 行
// （`tiguan|<文案键>|<参数>|…`：入口包头两项是挑战 / 加入，出口包头两项是结算 / 离开）。
func (c *Catalog) loadTalk(npcPath, packPath string) error {
	npcs, err := loadINI(npcPath)
	if err != nil {
		return err
	}
	packs, err := loadINI(packPath)
	if err != nil {
		return err
	}
	dialogOf := func(configID string) int {
		for _, name := range npcs.order {
			if strings.EqualFold(strings.TrimSpace(name), configID) {
				return iniInt(npcs.fields[name], "DialogID")
			}
		}
		return 0
	}
	// options 一节里的 tiguan 选项文案键（按行序）。客户端表里有函数组留空的行
	//（308 节「|biaoti14022|3」是数据笔误）：同一行首项是 tiguan 时，留空的后续项
	// 也算这一族的。
	options := func(pack iniFieldList) []string {
		var out []string
		for _, field := range pack {
			if !strings.EqualFold(field.key, "Option") {
				continue
			}
			for _, option := range strings.Split(field.value, ",") {
				parts := strings.Split(option, "|")
				if len(parts) < 2 {
					continue
				}
				group := strings.EqualFold(strings.TrimSpace(parts[0]), "tiguan")
				blank := strings.TrimSpace(parts[0]) == "" && len(out) > 0
				if group || blank {
					out = append(out, strings.TrimSpace(parts[1]))
				}
			}
		}
		return out
	}
	for i, configID := range entryNPCs {
		dialogID := dialogOf(configID)
		pack := packs.fields[strconv.Itoa(dialogID)]
		if dialogID == 0 || len(pack) == 0 {
			continue
		}
		opts := options(pack)
		if len(opts) < 2 {
			continue
		}
		e := &Entrance{ConfigID: configID, DialogID: dialogID, GuanID: i + 1,
			MenuID: iniValue(pack, "MenuID"), TitleID: iniValue(pack, "TitleID"), ChallengeID: opts[0], JoinID: opts[1]}
		c.Entrances[strings.ToLower(configID)] = e
	}
	for _, configID := range exitNPCs {
		dialogID := dialogOf(configID)
		pack := packs.fields[strconv.Itoa(dialogID)]
		if dialogID == 0 || len(pack) == 0 {
			continue
		}
		opts := options(pack)
		if len(opts) < 2 {
			continue
		}
		c.Exits[strings.ToLower(configID)] = &Exit{ConfigID: configID, DialogID: dialogID, SettleID: opts[0], LeaveID: opts[1]}
	}
	return nil
}

// Get 取馆。
func (c *Catalog) Get(id int) (*Guan, bool) {
	if c == nil {
		return nil, false
	}
	g, ok := c.Guans[id]
	return g, ok
}

// ConditionsFor 成功条件节（防御拷贝）。
func (c *Catalog) ConditionsFor(conditionID int) []Condition {
	if c == nil {
		return nil
	}
	return append([]Condition(nil), c.Conditions[conditionID]...)
}

// AwardFor 馆的奖励节。
func (c *Catalog) AwardFor(g *Guan) *Award {
	if c == nil || g == nil {
		return nil
	}
	return c.Awards[g.AwardID]
}

// LootBoxes 这一局该给的奖励箱：拜服箱恒给，再按积分取达到下限的最高一档
// 评价箱（表里评价分是万级；本局积分是百级——没够到任何一档时不给评价箱）。
func (a *Award) LootBoxes(score int32) []string {
	if a == nil {
		return nil
	}
	var out []string
	if a.BaiFu != "" {
		out = append(out, a.BaiFu)
	}
	var best *AppraiseBand
	for i := range a.Appraise {
		if b := &a.Appraise[i]; score >= b.ScoreLow && (best == nil || b.ScoreLow >= best.ScoreLow) {
			best = b
		}
	}
	if best != nil && best.BoxID != "" {
		out = append(out, best.BoxID)
	}
	return out
}

// ---- INI ----

type iniField struct{ key, value string }

type iniFieldList []iniField

type iniFile struct {
	order  []string
	fields map[string]iniFieldList
}

// loadINI 节内保持出现序、同键多行都留（r= 行）；BOM / ; # // 注释跳过。原文走
// sharedata.ReadTextFile：数据根可能打包在资源包里（部署根的 ini/ui 就只在包里），
// os.Open 直读不到；GBK 也一并转成 UTF-8。
func loadINI(path string) (*iniFile, error) {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("tiguan: 读 %s: %w", filepath.ToSlash(path), err)
	}
	out := &iniFile{fields: map[string]iniFieldList{}}
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if section = strings.TrimSpace(line[1 : len(line)-1]); section != "" {
				if _, ok := out.fields[section]; !ok {
					out.order = append(out.order, section)
				}
			}
			continue
		}
		if section == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out.fields[section] = append(out.fields[section], iniField{strings.TrimSpace(key), strings.TrimSpace(value)})
	}
	return out, sc.Err()
}

func iniValue(fields iniFieldList, key string) string {
	for i := len(fields) - 1; i >= 0; i-- {
		if strings.EqualFold(fields[i].key, key) {
			return fields[i].value
		}
	}
	return ""
}

func iniInt(fields iniFieldList, key string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(iniValue(fields, key)))
	return v
}

func iniFloat(fields iniFieldList, key string) float32 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(iniValue(fields, key)), 32)
	return float32(v)
}

func splitSemi(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
