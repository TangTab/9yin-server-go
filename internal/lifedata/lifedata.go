package lifedata

// lifedata.go 生活职业配置（客户端 share 树，只读）：
//
//	share/Life/job.ini               17 个职业：等级上下限 / 奖励工具 / 对应身份 / 送技能点
//	share/Life/job_type.ini          四大类（采集 / 制造 / 文化 / 市井）与所属职业
//	share/Life/lifejobstudycast.ini  拜师：同组职业、学费（按已学个数取档）、同组学习上限
//	share/Life/fishing.ini           钓鱼小游戏参数，按鱼的档位 0..15
//	ini/ui/life/job_gather_drop.ini  采集点 / 采集配方 → 掉落（CommonDrop / SepcialDrop，
//	                                 原表拼写；ToolLimitedID＝所需工具）
//	share/Life/lifelevelexp.ini      职业各级的熟练度门槛（累计值，r= 行）
//	share/Life/gatherfacultyprize.ini 职业到级奖励（修为 FacultyID）
//	share/Life/lifejob_origin.ini   职业各级对应的身份号（1201…＝1 级身份 sta_kg0101…）
//	share/npc/npcconfig/lifenpc/gathernpc/minenpc.txt  采集点行（矿脉 / 树木 / 草药 /
//	                                 鱼群：采集范围、读条时长、所需职业与等级、钓鱼难度…）
//
// 串一律转成 UTF-8（表是 UTF-8 或 GBK 带 BOM，首行是注释或空行，fskit 不受 BOM
// 影响）。

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 配置档（相对数据根）。
const (
	JobFile          = "share/Life/job.ini"
	JobTypeFile      = "share/Life/job_type.ini"
	StudyCastFile    = "share/Life/lifejobstudycast.ini"
	FishingFile      = "share/Life/fishing.ini"
	GatherDropFile   = "ini/ui/life/job_gather_drop.ini"
	LevelExpFile     = "share/Life/lifelevelexp.ini"
	FacultyPrizeFile = "share/Life/gatherfacultyprize.ini"
	OriginFile       = "share/Life/lifejob_origin.ini"
	GatherNodeFile   = "share/npc/npcconfig/lifenpc/gathernpc/minenpc.txt"
)

// 采集点 NpcType（minenpc.txt「NPC类型」列）：矿脉 / 树木 / 草药 / 毒草 / 鱼群。
const (
	NodeTypeMine    int32 = 142
	NodeTypeTree    int32 = 143
	NodeTypeHerb    int32 = 144
	NodeTypeToxic   int32 = 145
	NodeTypeFish    int32 = 141
	NodeTypeFishTHD int32 = 421 // 桃花岛钓鱼（thd_diaoyu_*）
)

// Job 一个生活职业。
type Job struct {
	ID        string
	Min, Max  int32
	Tool      string // 学会后奖励的工具（渔夫＝鱼竿、矿工＝矿镐…）
	ToolNum   int32
	Origin    string // 对应的身份（job.ini Origin 列）
	GivePoint int32  // 学会即送的技能点
}

// JobType 职业大类。
type JobType struct {
	Index       int32
	TypeName    string
	JobType     int32
	NoticeType  string
	StudyRepute int32
	Jobs        []string
}

// StudyGroup 拜师组（lifejobstudycast.ini 的一节）。
type StudyGroup struct {
	Index         int32
	Jobs          []string
	Cast          []int64 // 学第 1..N 个同组职业的学费（盘缠，按碎银扣——lifejob.go）
	StudyNumLimit int32   // 同组最多学几个
	NeedLevel     int32
}

// Cost 学本组第 count+1 个职业（count＝本组已学个数）的学费：超出档位的
// 取末档；表里没给为 0。
func (g StudyGroup) Cost(count int) int64 {
	if len(g.Cast) == 0 {
		return 0
	}
	return g.Cast[min(max(count, 0), len(g.Cast)-1)]
}

// Fishing 钓鱼小游戏一档的参数（秒）。
type Fishing struct {
	Tier         int32
	BeginValue   float32 // 起始进度
	MaxValue     float32 // 满进度
	Error        int32   // 容错次数
	MinBeginTime float64 // 最小 / 最大上钩时间
	MaxBeginTime float64
	MinPullTime  float64 // 最小 / 最大拉线时间
	MaxPullTime  float64
	MinFreeTime  float64 // 最小 / 最大放线时间
	MaxFreeTime  float64
	PullRatio    int32 // 出现拉线的概率（百分比）
	FishPower    int32 // 鱼挣脱力度
}

// GatherDrop 一个采集点 / 配方的掉落。
type GatherDrop struct {
	ConfigID      string
	Common        []string // CommonDrop（逗号分隔多件，各一件）
	Special       []string // SepcialDrop（原表拼写）
	ToolLimitedID int32
}

// GatherNode 采集点行（minenpc.txt；模板 script=MineNpc）。
type GatherNode struct {
	ConfigID      string
	Script        string
	Name          string
	NpcType       int32
	Range         float64  // 采集范围（米；离得多远还能采）
	Action        string   // 采集动作名（玩家 State）
	RefreshMS     int32    // 刷新时间（ms）
	ChannelMS     int32    // 读条时间（ms）
	GatherType    int32    // 采集类型（2＝按职业采集）
	Job           string   // 参数1：所需生活职业（sh_kg / sh_yf…）
	JobLevel      int32    // 参数2：所需职业等级（缺省不设门）
	FishTier      int32    // 钓鱼难度（fishing.ini 档位）
	WorldDropID   string   // 掉落
	Drops         []string // 掉落物品（引号里的逗号清单）
	MaxCount      int32    // 最多可采集次数（一轮刷新里总共几次）
	NonVIPCount   int32    // 非名俊可采次数（一轮刷新里单个非名俊玩家能采几次）
	NeedEne       int32    // 每次采集耗的体力
	UseHardiness  int32    // 每次采集耗的工具耐久
	ToolLimitedID int32    // 工具限制ID（0＝不限）
}

// GatherableType 这个 NpcType 是不是可采集的野生采集物（矿 / 树 / 草药 / 鱼群；活动、
// 副本里的采集物与家园作物不在此列）。npcfeed 摆放联查与本表的行判定共用。
func GatherableType(npcType int32) bool {
	switch npcType {
	case NodeTypeMine, NodeTypeTree, NodeTypeHerb, NodeTypeToxic, NodeTypeFish, NodeTypeFishTHD:
		return true
	}
	return false
}

// Gatherable 是不是可采集的野生采集点（见 GatherableType）。
func (n GatherNode) Gatherable() bool { return GatherableType(n.NpcType) }

// IsFishSchool 是不是鱼群。
func (n GatherNode) IsFishSchool() bool {
	return n.NpcType == NodeTypeFish || n.NpcType == NodeTypeFishTHD
}

// LevelPrize 职业升到某一级的奖励（gatherfacultyprize.ini 一节）。
type LevelPrize struct {
	Job     string
	Level   int32
	Faculty int32 // 修为
}

// Catalog 生活职业配置全集。
type Catalog struct {
	Root string

	jobs      map[string]Job
	jobOrder  []string
	jobTypes  []JobType
	jobTypeOf map[string]int32
	groups    []StudyGroup
	groupOf   map[string]int32
	fishing   map[int32]Fishing
	gather    map[string]GatherDrop
	nodes     map[string]GatherNode
	// levelNeed 职业各级的熟练度需求：下标 i＝从 i+1 级升到 i+2 级要攒的熟练度
	//（lifelevelexp.ini 相邻两行累计值相减）；职业等级上限＝len+1。
	levelNeed   map[string][]int32
	levelPrizes map[string]map[int32]LevelPrize
	origins     map[string][]int32 // 职业各级的身份号（下标＝等级−1）
	expPercent  int32              // job.ini [config] GetExpPercent：一次采集得本级需求的百分之几
}

// Len 职业个数。
func (c *Catalog) Len() int { return len(c.jobs) }

// Job 按职业 ID 取（sh_kg / sh_yf / …；大小写不敏感）。
func (c *Catalog) Job(id string) (Job, bool) {
	job, ok := c.jobs[strings.ToLower(strings.TrimSpace(id))]
	return job, ok
}

// Jobs 职业清单（job.ini 节序）。
func (c *Catalog) Jobs() []Job {
	out := make([]Job, 0, len(c.jobOrder))
	for _, id := range c.jobOrder {
		out = append(out, c.jobs[id])
	}
	return out
}

// JobTypes 四大类（节序）。
func (c *Catalog) JobTypes() []JobType { return c.jobTypes }

// JobTypeOf 职业所属大类。
func (c *Catalog) JobTypeOf(jobID string) (JobType, bool) {
	idx, ok := c.jobTypeOf[strings.ToLower(strings.TrimSpace(jobID))]
	if !ok {
		return JobType{}, false
	}
	return c.jobTypes[idx], true
}

// StudyGroupOf 职业所在的拜师组。
func (c *Catalog) StudyGroupOf(jobID string) (StudyGroup, bool) {
	idx, ok := c.groupOf[strings.ToLower(strings.TrimSpace(jobID))]
	if !ok {
		return StudyGroup{}, false
	}
	return c.groups[idx], true
}

// Fishing 鱼的档位参数（档位不在表里回落 0 档）。
func (c *Catalog) Fishing(tier int32) (Fishing, bool) {
	if f, ok := c.fishing[tier]; ok {
		return f, true
	}
	f, ok := c.fishing[0]
	return f, ok
}

// GatherDrop 采集点 / 配方的掉落（节名大小写不敏感）。
func (c *Catalog) GatherDrop(configID string) (GatherDrop, bool) {
	drop, ok := c.gather[strings.ToLower(strings.TrimSpace(configID))]
	return drop, ok
}

// Node 采集点行（configID 大小写不敏感）。
func (c *Catalog) Node(configID string) (GatherNode, bool) {
	node, ok := c.nodes[strings.ToLower(strings.TrimSpace(configID))]
	return node, ok
}

// LevelNeed 职业升各级要攒的熟练度（下标 i＝i+1 级 → i+2 级）；表里没有该职业
// 回 nil——职业不能升级。
func (c *Catalog) LevelNeed(jobID string) []int32 {
	return c.levelNeed[strings.ToLower(strings.TrimSpace(jobID))]
}

// LevelPrize 职业升到 level 的奖励。
func (c *Catalog) LevelPrize(jobID string, level int32) (LevelPrize, bool) {
	prize, ok := c.levelPrizes[strings.ToLower(strings.TrimSpace(jobID))][level]
	return prize, ok
}

// GatherLimit 一个玩家（名俊与否）一轮刷新里能从这个采集点采几次；表里没给按 1。
func (n GatherNode) GatherLimit(vip bool) int32 {
	if n.MaxCount <= 0 {
		return 1
	}
	if !vip && n.NonVIPCount > 0 {
		return min(n.NonVIPCount, n.MaxCount)
	}
	return n.MaxCount
}

// GatherExp 一次采集得的职业熟练度：本级需求的 ExpPercent%（表没给按 2%）。
func (c *Catalog) GatherExp(need int32) int32 {
	percent := c.expPercent
	if percent <= 0 {
		percent = 2
	}
	return need * percent / 100
}

// LoadRoot 读数据根下的各张表（缺档的表为空，不报错——Root 留痕）。
func LoadRoot(root string) *Catalog {
	if root == "" {
		return nil
	}
	c := &Catalog{Root: root,
		jobs: map[string]Job{}, jobTypeOf: map[string]int32{}, groupOf: map[string]int32{},
		fishing: map[int32]Fishing{}, gather: map[string]GatherDrop{}, nodes: map[string]GatherNode{},
		levelNeed: map[string][]int32{}, levelPrizes: map[string]map[int32]LevelPrize{},
		origins: map[string][]int32{},
	}
	c.loadJobs(read(root, JobFile))
	c.loadJobTypes(read(root, JobTypeFile))
	c.loadStudyGroups(read(root, StudyCastFile))
	c.loadFishing(read(root, FishingFile))
	c.loadGatherDrops(read(root, GatherDropFile))
	c.loadLevelExp(read(root, LevelExpFile))
	c.loadLevelPrizes(read(root, FacultyPrizeFile))
	c.loadOrigins(read(root, OriginFile))
	c.loadNodes(read(root, GatherNodeFile))
	return c
}

// read 读一张表并转成 UTF-8（合法 UTF-8 直通，否则 GBK 转码——真数据的
// job_type.ini 是 GBK， TypeName 等串不转码会比不上字面量；bodydata 同款）。
func read(root, rel string) []byte {
	data, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	if !utf8.Valid(data) {
		if decoded, derr := simplifiedchinese.GB18030.NewDecoder().Bytes(data); derr == nil {
			data = decoded
		}
	}
	return data
}

func atoi(s string) int32 {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return int32(n)
}

func atoil(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func atof(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return n
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func sectionMap(sec fskit.Section) map[string]string {
	m := make(map[string]string, len(sec.Keys))
	for i, key := range sec.Keys {
		if _, dup := m[key]; !dup { // 同名键首见胜出（r= 行另走逐行）
			m[key] = sec.Values[i]
		}
	}
	return m
}

func (c *Catalog) loadJobs(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		if sec.Name == "config" {
			c.expPercent = atoi(kv["GetExpPercent"])
			continue
		}
		if sec.Name == "" {
			continue
		}
		job := Job{
			ID: sec.Name, Min: atoi(kv["min"]), Max: atoi(kv["max"]),
			Tool: strings.TrimSpace(kv["tool"]), ToolNum: atoi(kv["toolnum"]),
			Origin: strings.TrimSpace(kv["Origin"]), GivePoint: atoi(kv["GivePoint"]),
		}
		id := strings.ToLower(sec.Name)
		if _, dup := c.jobs[id]; dup {
			continue
		}
		c.jobs[id], c.jobOrder = job, append(c.jobOrder, id)
	}
}

func (c *Catalog) loadJobTypes(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		jt := JobType{Index: atoi(sec.Name), TypeName: strings.TrimSpace(kv["TypeName"]), JobType: atoi(kv["JobType"]),
			NoticeType: strings.TrimSpace(kv["NoticeType"]), StudyRepute: atoi(kv["StudyRepute"])}
		for i, key := range sec.Keys {
			job, _, _ := strings.Cut(sec.Values[i], ",")
			if job = strings.ToLower(strings.TrimSpace(job)); key == "r" && job != "" {
				jt.Jobs = append(jt.Jobs, job)
				c.jobTypeOf[job] = jt.Index
			}
		}
		c.jobTypes = append(c.jobTypes, jt)
	}
}

func (c *Catalog) loadStudyGroups(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		group := StudyGroup{Index: atoi(sec.Name), Jobs: splitList(kv["jobname"]),
			StudyNumLimit: atoi(kv["studynumlimit"]), NeedLevel: atoi(kv["needlevel"])}
		for _, tier := range strings.Split(kv["cast"], ",") {
			cost, _, _ := strings.Cut(tier, "|")
			group.Cast = append(group.Cast, atoil(cost))
		}
		idx := int32(len(c.groups))
		for _, job := range group.Jobs {
			c.groupOf[job] = idx
		}
		c.groups = append(c.groups, group)
	}
}

func (c *Catalog) loadFishing(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		c.fishing[atoi(sec.Name)] = Fishing{
			Tier: atoi(sec.Name), BeginValue: float32(atof(kv["BeginValue"])), MaxValue: float32(atof(kv["MaxValue"])),
			Error:        atoi(kv["Error"]),
			MinBeginTime: atof(kv["MinBeginTime"]), MaxBeginTime: atof(kv["MaxBeginTime"]),
			MinPullTime: atof(kv["MinPullTime"]), MaxPullTime: atof(kv["MaxPullTime"]),
			MinFreeTime: atof(kv["MinFreeTime"]), MaxFreeTime: atof(kv["MaxFreeTime"]),
			PullRatio: atoi(kv["PullRatio"]), FishPower: atoi(kv["FishPower"]),
		}
	}
}

func (c *Catalog) loadGatherDrops(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		if strings.HasPrefix(sec.Name, "//") {
			continue
		}
		id := strings.ToLower(sec.Name)
		c.gather[id] = GatherDrop{ConfigID: sec.Name, Common: splitList(sectionMap(sec)["CommonDrop"]),
			Special: splitList(sectionMap(sec)["SepcialDrop"]), ToolLimitedID: atoi(sectionMap(sec)["ToolLimitedID"])}
	}
}

// loadLevelExp lifelevelexp.ini：每节一个职业，r=<累计门槛>,,<buff>,,<文案>, …；第 k 行
// 的累计门槛减前一行＝从 k 级升到 k+1 级要攒的熟练度（首行即 1 级的需求）。
func (c *Catalog) loadLevelExp(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		if sec.Name == "" {
			continue
		}
		var cum []int64
		for i, key := range sec.Keys {
			if strings.EqualFold(strings.TrimSpace(key), "r") {
				first, _, _ := strings.Cut(sec.Values[i], ",")
				if v := atoil(first); v > 0 {
					cum = append(cum, v)
				}
			}
		}
		need := make([]int32, 0, len(cum))
		for i, v := range cum {
			if i > 0 {
				v -= cum[i-1]
			}
			need = append(need, int32(v))
		}
		if len(need) > 0 {
			c.levelNeed[strings.ToLower(sec.Name)] = need
		}
	}
}

func (c *Catalog) loadLevelPrizes(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		job := strings.ToLower(strings.TrimSpace(kv["Job"]))
		if job == "" {
			continue
		}
		if c.levelPrizes[job] == nil {
			c.levelPrizes[job] = map[int32]LevelPrize{}
		}
		c.levelPrizes[job][atoi(kv["Level"])] = LevelPrize{Job: job, Level: atoi(kv["Level"]), Faculty: atoi(kv["FacultyID"])}
	}
}

// Origins 职业各级对应的身份号（下标＝等级−1）；表里没有回 nil。
func (c *Catalog) Origins(jobID string) []int32 {
	return c.origins[strings.ToLower(strings.TrimSpace(jobID))]
}

// loadOrigins lifejob_origin.ini：一节 [origin_id]，每行 <职业>=<身份号>;<身份号>…。
func (c *Catalog) loadOrigins(data []byte) {
	for _, sec := range fskit.ParseSections(data) {
		kv := sectionMap(sec)
		for key, value := range kv {
			var ids []int32
			for _, part := range strings.Split(value, ";") {
				if id := atoi(part); id > 0 {
					ids = append(ids, id)
				}
			}
			if len(ids) > 0 {
				c.origins[strings.ToLower(strings.TrimSpace(key))] = ids
			}
		}
	}
}

// loadNodes minenpc.txt：首行表头的制表符分隔表（列名是中文），值带引号的去掉引号。
func (c *Catalog) loadNodes(data []byte) {
	lines := strings.Split(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"), "\n")
	if len(lines) < 2 {
		return
	}
	column := map[string]int{}
	for i, name := range strings.Split(strings.TrimRight(lines[0], "\r"), "\t") {
		column[strings.TrimSpace(name)] = i
	}
	at := func(cells []string, name string) string {
		i, ok := column[name]
		if !ok || i >= len(cells) {
			return ""
		}
		return strings.TrimSpace(strings.Trim(strings.TrimSpace(cells[i]), `"`))
	}
	for _, line := range lines[1:] {
		cells := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(cells) < 2 || strings.HasPrefix(cells[0], "//") {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(cells[0]))
		if id == "" {
			continue
		}
		if _, dup := c.nodes[id]; dup {
			continue
		}
		node := GatherNode{
			ConfigID: strings.TrimSpace(cells[0]), Script: at(cells, "对象类型"),
			Name:          at(cells, "名称"),
			NpcType:       atoi(at(cells, "NPC类型")),
			Range:         atof(at(cells, "采集范围")),
			Action:        at(cells, "采集动作名"),
			RefreshMS:     atoi(at(cells, "刷新时间（ms）")),
			ChannelMS:     atoi(at(cells, "读条时间(ms)")),
			GatherType:    atoi(at(cells, "采集类型")),
			Job:           strings.ToLower(at(cells, "参数1")),
			JobLevel:      atoi(at(cells, "参数2")),
			FishTier:      atoi(at(cells, "钓鱼难度")),
			WorldDropID:   at(cells, "掉落"),
			Drops:         splitList(at(cells, "掉落物品")),
			MaxCount:      atoi(at(cells, "最多可采集次数")),
			NonVIPCount:   atoi(at(cells, "非vip采集次数")),
			NeedEne:       atoi(at(cells, "体力")),
			UseHardiness:  atoi(at(cells, "消耗工具耐久")),
			ToolLimitedID: atoi(at(cells, "工具限制ID（不填写表示没有限制）")),
		}
		c.nodes[id] = node
	}
}

// jobNameText 职业在客户端文案表里的名字键（form_job_main_new.lua 放弃确认框的
// job_id → jobtext 对照，ui_ 键大小写不敏感）。提示文案的 {@0:job_id} 占位符吃的是它。
var jobNameText = map[string]string{
	"sh_kg": "ui_KuangGong", "sh_lh": "ui_LieHu", "sh_nf": "ui_NongFu", "sh_qf": "ui_QiaoFu",
	"sh_yf": "ui_YuFu", "sh_cf": "ui_CaiFeng", "sh_cs": "ui_ChuShi", "sh_ds": "ui_DuShi",
	"sh_jq": "ui_JinJiang", "sh_tj": "ui_TieJiang", "sh_ys": "ui_YaoShi", "sh_qs": "ui_QinShi",
	"sh_qis": "ui_QiShi", "sh_ss": "ui_ShuSheng", "sh_hs": "ui_HuaShi", "sh_gs": "ui_GuaShi",
	"sh_qg": "ui_QiGai",
}

// NameText 职业名字的文案键（表外职业回原 ID）。
func (j Job) NameText() string {
	if text, ok := jobNameText[strings.ToLower(j.ID)]; ok {
		return text
	}
	return j.ID
}

// ---- 进程级缓存（根不变只读一次） ----

var (
	cacheMu       sync.Mutex
	cacheRoot     string
	cacheTried    bool
	cacheCatalog  *Catalog
	cacheOverride *Catalog // 测试面
)

// ResetCache 清缓存（测试面）。
func ResetCache() {
	cacheMu.Lock()
	cacheRoot, cacheTried, cacheCatalog = "", false, nil
	cacheMu.Unlock()
}

// Override 测试面：钉一张目录（nil＝还原）。
func Override(c *Catalog) {
	cacheMu.Lock()
	cacheOverride = c
	cacheMu.Unlock()
}

// Cached 按数据根取（进程级缓存；root 为空返回 nil）。
func Cached(root string) *Catalog {
	cacheMu.Lock()
	if cacheOverride != nil {
		c := cacheOverride
		cacheMu.Unlock()
		return c
	}
	if cacheTried && cacheRoot == root {
		c := cacheCatalog
		cacheMu.Unlock()
		return c
	}
	cacheRoot, cacheTried = root, true
	cacheMu.Unlock()
	c := LoadRoot(root)
	cacheMu.Lock()
	cacheCatalog = c
	cacheMu.Unlock()
	return c
}
