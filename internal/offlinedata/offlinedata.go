// Package offlinedata 离线江湖（OffLineJob）数据面：share/task/offline 十九张
// 配置 INI、离线站位路线（mappath/<场景>_offline.ini）、工作服表的装载与
// 查询。
//
// 设计书：docs/combat/离线系统模型设计书.md（2026-12-06 定稿，裁决 A1/A2/
// A3/A14/A20）。编码：share/task/offline 与 mappath 都是 GBK、`;` 与 `//`
// 注释、节内 `r=` 可重复（走 fskit.ParseItems 按出现序收）。场景号＝客户端
// scenes.ini 的节号（1 千灯镇 born04 / 4 漠河镇 born01 / 5–12 八大门派 /
// 13–17 五大城市），从打工行的 WorkPlace 推资源名。
//
// 不读：CS_/CJ_（换场景 / 换活，全树无定义）、DH_（站位行尾挂件）、WA_/
// SN_/Desc_*（客户端文案键，整串透传）；offline_trustee_lifejob（生活修炼
// 不做）、offline_weather（不做）、offline_gamestep（门槛全 0）。
package offlinedata

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// Station 一个站位：mappath 离线路线节的首个路点（A/B 两行同点，取第一行）。
type Station struct {
	X, Y, Z, Orient float32
	DwellMs         int64  // 停留毫秒（表里恒 20000）
	Action          string // 到达动作（offact147）
}

// Gates 打工闸门（School / NewSchool / Force 三选一满足即可进门派限活；
// 全空＝无闸门）。
type Gates struct {
	School    []string
	NewSchool []string
	Force     []string
}

// Job offline_job.ini 的一节。
type Job struct {
	ID         string // LX_001_001
	SceneID    int    // 客户端场景号
	Resource   string // born04（WorkPlace 推）
	Name       string // 驿站伙计
	JobType    int    // 一期只开 1
	FeeType    int    // 打赏名义 1..5
	Sex        int    // 0 男 1 女 2 不限（按分布推断）
	NeedTime   int    // 分钟（表里恒 60）
	JobDate    int    // 按日轮换权重（推断）
	PathIDs    []string
	RandomLo   int // 起始站位随机窗
	RandomHi   int
	WorkCloth  string
	Gates      Gates
	ManagerNpc string
	FeeAction  string
	DailySec   int // dailydesc 节号
	DailyArg   int // 第二段（含义无依据，透传）
}

// JobNum 打工号的第三段数值（LX_005_020 → 20）：S2C 111 的 job_idN 与客户端
// GetOffLineJobSProp(场景号, 整数) 的键（裁决 A13 的推断口径，真机验）。
func (j Job) JobNum() int {
	parts := strings.Split(j.ID, "_")
	if len(parts) != 3 {
		return 0
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return 0
	}
	return n
}

// Interact offline_interact.ini 的一节（打赏档）。
type Interact struct {
	Section         int
	Type            int    // 名义 1..5
	Payfor          int64  // 该档打赏额（文）
	RatioFree       int    // 白送权重
	RatioPay        int    // 低价卖权重（表里 1:9）
	DescFree        string // 白送文案键
	DescPay         string // 卖文案键
	Talk            string // 目标台词键
	TargetAction    string // 目标动作（offact283）
	SelfPrizeRandom int    // 回礼池组 1..4
}

// Gift offline_interact_item.ini 的一行。
type Gift struct {
	Item  string
	Count int
	Kind  int
	Price int64
}

// LevelComp offline_config_level.ini 的一节（按实力点数 0–200 的每小时补偿）。
type LevelComp struct {
	Faculty     int
	HoldFaculty int
	LiveGroove  int
	SuiYin      int64
	YinZi       int64
	FreePay     int64 // 赎身价（绑票用）
	AbductSale  int64
}

// Prize offline_prize.ini 的一节（离线事件 / 每日奖励与奇遇的掷面）。
type Prize struct {
	ID          int
	PrizeType   int // 1 打工钱 2 历练 5 碎银 9 自身属性 10 修为 11 潜能
	PrizeDesc   string
	TimeHours   int // 离线时长门槛
	IsVIP       bool
	HasJob      bool
	Probability int // 百分比
}

// TrusteePoint offline_trusteepath.ini 的一节（挂机站位）。
type TrusteePoint struct {
	X, Y, Z, Orient float64
	SceneID         int
}

// Buyer offline_abduct.ini 的买家节（AbductNpc01..17：贩卖点；ID 尾号＝
// 场景号）。
type Buyer struct {
	ID        string
	SceneID   int
	X, Y, Z   float64
	Orient    float64
	StartHour int
	EndHour   int
	Schools   []string
}

// Employer offline_abduct.ini 的雇主节（FuncNpc* / WorldNpc*：买了人安排活）。
type Employer struct {
	ID        string
	X, Y, Z   float64
	Orient    float64
	Condition int
	CvtOffJob string // 被卖身后干的活（卖身为奴）
	NpcTalk   string
}

// WorkCloth ini/offline/workcloth.ini 的一节（按性别取模型，default＝不覆盖）。
type WorkCloth struct {
	Male   map[string]string // Cloth/Hat/Pants/Shoes → 模型
	Female map[string]string
}

// ClothSlots 工作服可覆盖的部位。
var ClothSlots = []string{"Cloth", "Hat", "Pants", "Shoes"}

// Catalog 离线江湖配置。
type Catalog struct {
	root string

	jobs       map[string]*Job
	jobsByScn  map[int][]*Job
	scnRes     map[int]string                  // 场景号 → 资源名
	routes     map[string]map[string][]Station // 资源名 → PathID → 站位序列
	stations   map[string][]Station            // 打工号 → 站位（全部 PathID 都在才有）
	scnJobCnt  map[int]int
	scnJobIDs  map[int][]string // 场景号 → 场景表特化候选（JobID1..5，门派场景）
	comp       map[int]LevelComp
	fee        map[int]int64     // 档 0..8 → 文
	interacts  map[int]*Interact // 节号 → 档
	gifts      map[string][]Gift // 池节名 → 行
	prizes     []*Prize
	adventures map[int]string          // 等级 → 奇遇奖品
	dailydesc  map[int][]string        // 场景号 → 文案键池
	trustee    map[string]TrusteePoint // 节号 → 挂机点
	trusteePts map[int][]string        // 场景号 → 节号（随机取）
	faculty    map[int]int             // 等级 1..60 → 修为速率
	buyers     []*Buyer
	slaveBoy   string
	slaveGirl  string
	employers  map[string]*Employer
	workcloth  map[string]*WorkCloth
	cfg        Config
}

// Config offline_config.ini 的全局参数（一期用到的键）。
type Config struct {
	CanLoad       int
	ConditionID   int
	ExtraScenes   []int
	FightDistance int
	FightTime     int
	TrusteeMax    int
	TrusteeMin    int
	WorthFast     int
	WorthNormal   int
	WorthSlow     int
	RatioFast     int
	RatioNormal   int
	RatioSlow     int
	GenPrizeHours int
	JobPoint      int // 每 5 分钟奖励点
	JobPointMax   int
	PkBind        int
	PkBindBag     int
	PkSetFree     int
	PkSetFreeBag  int
	// SaleAppend 贩卖次数 → 掠夺比例附加值（OffLineSaleRationAppend 的
	// 「n-r」对）。
	SaleAppend map[int]int
}

// offlineDir 离线表目录。
func offlineDir(root string) string {
	return filepath.Join(root, "share", "task", "offline")
}

// Load 从数据根装载离线江湖配置。缺 share/task/offline/offline_job.ini 返回
// 错误（调用方降级：离线系统整体关闭）；其余表缺席只缩小可用面。
func Load(root string) (*Catalog, error) {
	c := &Catalog{
		root:       root,
		jobs:       map[string]*Job{},
		jobsByScn:  map[int][]*Job{},
		scnRes:     map[int]string{},
		routes:     map[string]map[string][]Station{},
		stations:   map[string][]Station{},
		scnJobCnt:  map[int]int{},
		scnJobIDs:  map[int][]string{},
		comp:       map[int]LevelComp{},
		fee:        map[int]int64{},
		interacts:  map[int]*Interact{},
		gifts:      map[string][]Gift{},
		prizes:     nil,
		adventures: map[int]string{},
		dailydesc:  map[int][]string{},
		trustee:    map[string]TrusteePoint{},
		trusteePts: map[int][]string{},
		faculty:    map[int]int{},
		employers:  map[string]*Employer{},
		workcloth:  map[string]*WorkCloth{},
	}
	if err := c.loadJobs(); err != nil {
		return nil, err
	}
	c.loadRoutes()
	c.loadSceneTable()
	c.loadConfig()
	c.loadConfigLevel()
	c.loadFee()
	c.loadInteract()
	c.loadInteractItems()
	c.loadPrize()
	c.loadAdventures()
	c.loadDailyDesc()
	c.loadTrusteePath()
	c.loadTrusteeFaculty()
	c.loadAbduct()
	c.loadWorkCloth()
	return c, nil
}

// Root 数据根（trace 用）。
func (c *Catalog) Root() string { return c.root }

// ---- 打工表 ----

func (c *Catalog) loadJobs() error {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_job.ini"))
	if err != nil {
		return fmt.Errorf("offlinedata: 数据根缺 share/task/offline/offline_job.ini: %w", err)
	}
	cur := ""
	start := func(section string) {
		if c.jobs[section] == nil {
			c.jobs[section] = &Job{ID: section}
		}
		cur = section
	}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		if section != cur {
			start(section)
		}
		job := c.jobs[section]
		v := strings.TrimSpace(value)
		switch key {
		case "SceneID":
			job.SceneID = atoi(v)
		case "WorkPlace":
			job.Resource = resourceOf(v)
		case "Name":
			job.Name = v
		case "JobType":
			job.JobType = atoi(v)
		case "FeeType":
			job.FeeType = atoi(v)
		case "Sex":
			job.Sex = atoi(v)
		case "NeedTime":
			job.NeedTime = atoi(v)
		case "JobDate":
			job.JobDate = atoi(v)
		case "PathID":
			for _, p := range strings.Split(v, ";") {
				if p = strings.TrimSpace(p); p != "" {
					job.PathIDs = append(job.PathIDs, p)
				}
			}
		case "RandomRegion":
			if lo, hi, ok := parseRange(v); ok {
				job.RandomLo, job.RandomHi = lo, hi
			}
		case "WorkCloth":
			job.WorkCloth = v
		case "School":
			job.Gates.School = splitSemi(v)
		case "NewSchool":
			job.Gates.NewSchool = splitSemi(v)
		case "Force":
			job.Gates.Force = splitSemi(v)
		case "ManagerNpc":
			job.ManagerNpc = v
		case "FeeAction":
			job.FeeAction = v
		case "DailyDesc":
			if a, b, ok := parseRange(v); ok {
				job.DailySec, job.DailyArg = a, b
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("offlinedata: offline_job.ini: %w", err)
	}
	ids := make([]string, 0, len(c.jobs))
	for id := range c.jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		job := c.jobs[id]
		if job.SceneID == 0 || job.Resource == "" {
			continue // 残节（无场景号）：不进索引
		}
		c.jobsByScn[job.SceneID] = append(c.jobsByScn[job.SceneID], job)
		if _, ok := c.scnRes[job.SceneID]; !ok {
			c.scnRes[job.SceneID] = job.Resource
		}
	}
	return nil
}

// resourceOf WorkPlace（ini\Scene\scene_born04）→ 资源名（born04）。
func resourceOf(workPlace string) string {
	name := workPlace
	if i := strings.LastIndexAny(name, "\\/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimPrefix(name, "scene_")
	if i := strings.IndexByte(name, '_'); i >= 0 {
		name = name[:i]
	}
	return name
}

// Jobs 全部打工（ID 序）。
func (c *Catalog) Jobs() []Job {
	out := make([]Job, 0, len(c.jobs))
	for _, job := range c.jobs {
		out = append(out, *job)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

// Job 打工号 → 定义。
func (c *Catalog) Job(id string) (Job, bool) {
	job, ok := c.jobs[id]
	if !ok {
		return Job{}, false
	}
	return *job, true
}

// Ready 站位路线全在且 JobType=1（558/646；其余不开、不回落）。
func (c *Catalog) Ready(job Job) bool {
	if job.JobType != 1 || len(job.PathIDs) == 0 {
		return false
	}
	_, ok := c.stations[job.ID]
	return ok
}

// ReadyJobsForScene 场景号 → 可开打工（ID 序）。
func (c *Catalog) ReadyJobsForScene(sceneID int) []Job {
	var out []Job
	for _, job := range c.jobsByScn[sceneID] {
		if c.Ready(*job) {
			out = append(out, *job)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

// Stations 打工的站位（PathID 序）。不可开（缺节）返回 false。
func (c *Catalog) Stations(jobID string) ([]Station, bool) {
	st, ok := c.stations[jobID]
	return st, ok
}

// SceneResource 场景号 → 资源名（打工表推）。
func (c *Catalog) SceneResource(sceneID int) (string, bool) {
	res, ok := c.scnRes[sceneID]
	return res, ok
}

// SceneJobCnt offline_scene.ini 的 JobCnt（缺省 4）。
func (c *Catalog) SceneJobCnt(sceneID int) int {
	if n, ok := c.scnJobCnt[sceneID]; ok && n > 0 {
		return n
	}
	return 4
}

// ---- 站位路线 ----

func (c *Catalog) loadRoutes() {
	mappath := filepath.Join(c.root, "share", "creator", "mappath")
	for _, resource := range c.scnRes {
		data, err := sharedata.ReadTextFile(filepath.Join(mappath, resource+"_offline.ini"))
		if err != nil {
			continue
		}
		routes := parseOfflineRoutes(data)
		if len(routes) > 0 {
			c.routes[resource] = routes
		}
	}
	// 站位表：每个 PathID 节都存在且至少有一个绝对坐标站位才可开。
	for id, job := range c.jobs {
		if len(job.PathIDs) == 0 {
			continue
		}
		routes := c.routes[job.Resource]
		var stations []Station
		complete := true
		for _, pathID := range job.PathIDs {
			st, ok := routes[pathID]
			if !ok || len(st) == 0 {
				complete = false
				break
			}
			stations = append(stations, st...)
		}
		if complete {
			c.stations[id] = stations
		}
	}
}

// parseOfflineRoutes 离线路线文件（mappath 家族）：节名=PathID，一节是
// 一条多路点打工路线。行有两种——
//
//		r=,x,y,z,朝向,停留ms,到达动作,…  绝对坐标站位（干活的点；A/B 性别
//		                                   变体两行同点，相邻同点去重）
//		r=<id>,,,,…                     引用腿（首列＝同场景 mappath 路点 id，
//	                                  坐标空）——移动路径，一期不取
//
// 返回节名 → 绝对坐标站位序列。与 NPC 巡逻不同（巡逻要求 ≥2 路点成线、
// 引用腿要解析），不能走 npcfeed 的装载口。
func parseOfflineRoutes(data []byte) map[string][]Station {
	out := map[string][]Station{}
	section := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		eq := strings.IndexByte(line, '=')
		if section == "" || eq <= 0 || line[0] != 'r' {
			continue
		}
		st, ok := parseStationLine(line[eq+1:])
		if !ok {
			continue
		}
		rows := out[section]
		if n := len(rows); n > 0 {
			prev := rows[n-1]
			dx, dy, dz := prev.X-st.X, prev.Y-st.Y, prev.Z-st.Z
			if dx*dx+dy*dy+dz*dz < 0.25 && prev.Action == st.Action {
				continue // A/B 变体：相邻同点同动作只留一行
			}
		}
		out[section] = append(rows, st)
	}
	return out
}

// parseStationLine 绝对坐标站位行：r=<空>,x,y,z,朝向,停留ms,到达动作,…
// （引用腿首列是整数导航点 id、坐标空，在此返回 false）。朝向 -10＝按行
// 进方向（哨兵值透传，站位上按上一腿方向）。
func parseStationLine(payload string) (Station, bool) {
	parts := strings.Split(payload, ",")
	if len(parts) < 4 {
		return Station{}, false
	}
	first := strings.TrimSpace(parts[0])
	if first != "" {
		return Station{}, false // 引用腿（导航点 id）：一期不取
	}
	atof := func(idx int) (float32, bool) {
		v, err := strconv.ParseFloat(strings.TrimSpace(parts[idx]), 32)
		return float32(v), err == nil
	}
	x, ok := atof(1)
	if !ok {
		return Station{}, false
	}
	y, ok := atof(2)
	if !ok {
		return Station{}, false
	}
	z, ok := atof(3)
	if !ok {
		return Station{}, false
	}
	var orient float32
	if len(parts) > 4 && strings.TrimSpace(parts[4]) != "" {
		if orient, ok = atof(4); !ok {
			return Station{}, false
		}
	}
	dwell := int64(20000)
	if len(parts) > 5 && strings.TrimSpace(parts[5]) != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(parts[5]), 64); err == nil {
			dwell = int64(v)
		}
	}
	action := ""
	if len(parts) > 6 {
		action = strings.TrimSpace(parts[6])
	}
	return Station{X: x, Y: y, Z: z, Orient: orient, DwellMs: dwell, Action: action}, true
}

func (c *Catalog) loadSceneTable() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_scene.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		idx := atoi(section)
		v := strings.TrimSpace(value)
		switch key {
		case "JobCnt":
			if n := atoi(v); n > 0 {
				c.scnJobCnt[idx] = n
			}
		case "JobID1", "JobID2", "JobID3", "JobID4", "JobID5":
			if v != "" {
				c.scnJobIDs[idx] = append(c.scnJobIDs[idx], v)
			}
		}
		return nil
	})
}

// SceneJobIDs 场景表特化候选（JobID1..5 按键序；无则空）。
func (c *Catalog) SceneJobIDs(sceneID int) []string {
	return c.scnJobIDs[sceneID]
}

// SceneIDOf 资源名 → 场景号（打工表推的反查）。
func (c *Catalog) SceneIDOf(resource string) (int, bool) {
	for sceneID, res := range c.scnRes {
		if res == resource {
			return sceneID, true
		}
	}
	return 0, false
}

// ---- 全局参数 ----

func (c *Catalog) loadConfig() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_config.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(sec, key, value string) error {
		v := strings.TrimSpace(value)
		switch sec + "/" + key {
		case "CONFIG/CanLoad":
			c.cfg.CanLoad = atoi(v)
		case "CONFIG/condition_id":
			c.cfg.ConditionID = atoi(v)
		case "CONFIG/extra_scene":
			for _, f := range strings.Split(v, ",") {
				if n := atoi(strings.TrimSpace(f)); n > 0 {
					c.cfg.ExtraScenes = append(c.cfg.ExtraScenes, n)
				}
			}
		case "FIGHT/DistanceLimit":
			c.cfg.FightDistance = atoi(v)
		case "FIGHT/TimeLimit":
			c.cfg.FightTime = atoi(v)
		case "TRUSTEE/TrusTeeTimeMax":
			c.cfg.TrusteeMax = atoi(v)
		case "TRUSTEE/TrusTeeTimeMin":
			c.cfg.TrusteeMin = atoi(v)
		case "TRUSTEE/ConvertWorthFast":
			c.cfg.WorthFast = atoi(v)
		case "TRUSTEE/ConvertWorthNormal":
			c.cfg.WorthNormal = atoi(v)
		case "TRUSTEE/ConvertWorthSlow":
			c.cfg.WorthSlow = atoi(v)
		case "TRUSTEE/ConvertRatioFast":
			c.cfg.RatioFast = atoi(v)
		case "TRUSTEE/ConvertRatioNormal":
			c.cfg.RatioNormal = atoi(v)
		case "TRUSTEE/ConvertRatioSlow":
			c.cfg.RatioSlow = atoi(v)
		case "PRIZE/GenPrizeOffLineTime":
			c.cfg.GenPrizeHours = atoi(v)
		case "PRIZEPOINT/OfflineJobPoint":
			c.cfg.JobPoint = atoi(v)
		case "PRIZEPOINT/OfflineJobPointMax":
			c.cfg.JobPointMax = atoi(v)
		case "ABDUCT/PkValueChangeBind":
			c.cfg.PkBind = atoi(v)
		case "ABDUCT/PkValueChangeBindBag":
			c.cfg.PkBindBag = atoi(v)
		case "ABDUCT/PkValueChangeSetFree":
			c.cfg.PkSetFree = atoi(v)
		case "ABDUCT/PkValueChangeSetFreeBag":
			c.cfg.PkSetFreeBag = atoi(v)
		case "ABDUCT/OffLineSaleRationAppend":
			c.cfg.SaleAppend = parseSaleAppend(v)
		}
		return nil
	})
}

// parseSaleAppend OffLineSaleRationAppend 的「次数-附加值」对串
// （1-0-2-2-3-4…＝1 次 +0、2 次 +2、3 次 +4…）。
func parseSaleAppend(v string) map[int]int {
	out := map[int]int{}
	fields := strings.Split(v, "-")
	for i := 0; i+1 < len(fields); i += 2 {
		out[atoi(strings.TrimSpace(fields[i]))] = atoi(strings.TrimSpace(fields[i+1]))
	}
	return out
}

// Cfg 全局参数。
func (c *Catalog) Cfg() Config { return c.cfg }

// ---- 补偿表 ----

func (c *Catalog) loadConfigLevel() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_config_level.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		idx := atoi(section)
		v := strings.TrimSpace(value)
		row := c.comp[idx]
		switch key {
		case "Faculty":
			row.Faculty = atoi(v)
		case "HoldFaculty":
			row.HoldFaculty = atoi(v)
		case "LiveGroove":
			row.LiveGroove = atoi(v)
		case "SuiYin":
			row.SuiYin = atoi64(v)
		case "YinZi":
			row.YinZi = atoi64(v)
		case "FreePay":
			row.FreePay = atoi64(v)
		case "AbductSale", "AbductNpcSale":
			row.AbductSale = atoi64(v)
		}
		c.comp[idx] = row
		return nil
	})
}

// Comp 实力点数档（钳 0–200；缺节回落到不大于它的最大档，表 0–200 连续）。
func (c *Catalog) Comp(powerLevel int) LevelComp {
	if powerLevel < 0 {
		powerLevel = 0
	}
	if powerLevel > 200 {
		powerLevel = 200
	}
	if row, ok := c.comp[powerLevel]; ok {
		return row
	}
	// 表 0..200 连续，此处只防残表。
	for i := powerLevel; i >= 0; i-- {
		if row, ok := c.comp[i]; ok {
			return row
		}
	}
	return LevelComp{}
}

// ---- 打赏 ----

func (c *Catalog) loadFee() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_fee.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "Fee_Amount" {
			c.fee[atoi(key)] = atoi64(strings.TrimSpace(value))
		}
		return nil
	})
}

// FeeTier 打赏档（0..8）→ 文；缺表回落 100 文。
func (c *Catalog) FeeTier(tier int) int64 {
	if v, ok := c.fee[tier]; ok && v > 0 {
		return v
	}
	return 100
}

func (c *Catalog) loadInteract() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_interact.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		idx := atoi(section)
		if idx == 0 {
			return nil
		}
		row := c.interacts[idx]
		if row == nil {
			row = &Interact{Section: idx}
			c.interacts[idx] = row
		}
		v := strings.TrimSpace(value)
		switch key {
		case "Type":
			row.Type = atoi(v)
		case "Payfor":
			row.Payfor = atoi64(v)
		case "RatioFree":
			row.RatioFree = atoi(v)
		case "RatioPay":
			row.RatioPay = atoi(v)
		case "DescFree":
			row.DescFree = v
		case "DescPay":
			row.DescPay = v
		case "Talk":
			row.Talk = v
		case "TargetAction":
			row.TargetAction = v
		case "SelfPrizeRandom":
			row.SelfPrizeRandom = atoi(v)
		}
		return nil
	})
}

// InteractByTypeTier 名义（1..5）× 档内序（0..3）→ 打赏档（表按
// Type 分五组、每组四档）。缺表返回 false（该名义不可打赏）。
func (c *Catalog) InteractByTypeTier(typ, tierIdx int) (Interact, bool) {
	if typ < 1 || typ > 5 || tierIdx < 0 || tierIdx > 3 {
		return Interact{}, false
	}
	// 表节 1..20 按 Type 连续分组（1–4 / 5–8 / 9–12 / 13–16 / 17–20）。
	base := (typ-1)*4 + 1
	// 同组内按 Payfor 升序找第 tierIdx 档（节序即档序，双保险再排一次）。
	var rows []*Interact
	for i := base; i < base+4; i++ {
		if row, ok := c.interacts[i]; ok {
			rows = append(rows, row)
		}
	}
	if len(rows) <= tierIdx {
		return Interact{}, false
	}
	sort.Slice(rows, func(a, b int) bool { return rows[a].Payfor < rows[b].Payfor })
	return *rows[tierIdx], true
}

func (c *Catalog) loadInteractItems() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_interact_item.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if key != "r" || section == "" {
			return nil
		}
		fields := strings.Split(value, ",")
		if len(fields) < 4 {
			return nil
		}
		c.gifts[section] = append(c.gifts[section], Gift{
			Item:  strings.TrimSpace(fields[0]),
			Count: atoi(strings.TrimSpace(fields[1])),
			Kind:  atoi(strings.TrimSpace(fields[2])),
			Price: atoi64(strings.TrimSpace(fields[3])),
		})
		return nil
	})
}

// Gifts 回礼池（节名 "0".."68"；馈赠 / 孝敬名义缺节，调用方回落 A11）。
func (c *Catalog) Gifts(pool string) []Gift {
	return c.gifts[pool]
}

// GiftPools 有行的池节名（测试 / 巡检用）。
func (c *Catalog) GiftPools() []string {
	out := make([]string, 0, len(c.gifts))
	for k := range c.gifts {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---- 事件 / 奇遇 / 文案池 ----

func (c *Catalog) loadPrize() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_prize.ini"))
	if err != nil {
		return
	}
	rows := map[int]*Prize{}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		idx := atoi(section)
		if idx == 0 {
			return nil
		}
		row := rows[idx]
		if row == nil {
			row = &Prize{ID: idx}
			rows[idx] = row
		}
		v := strings.TrimSpace(value)
		switch key {
		case "PrizeType":
			row.PrizeType = atoi(v)
		case "PrizeDesc":
			row.PrizeDesc = v
		case "Time":
			row.TimeHours = atoi(v)
		case "IsVIP":
			row.IsVIP = atoi(v) != 0
		case "HasOffLineJob":
			row.HasJob = atoi(v) != 0
		case "Probability":
			row.Probability = atoi(v)
		}
		return nil
	})
	ids := make([]int, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		c.prizes = append(c.prizes, rows[id])
	}
}

// Prizes 离线事件表（ID 序）。
func (c *Catalog) Prizes() []Prize {
	out := make([]Prize, 0, len(c.prizes))
	for _, p := range c.prizes {
		out = append(out, *p)
	}
	return out
}

func (c *Catalog) loadAdventures() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_adventures.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		// 节名是 OA_00N_001（N＝等级），等级挂在节名第二段上。
		if key == "Prize" {
			c.adventures[adventureLevel(section)] = strings.TrimSpace(value)
		}
		return nil
	})
}

// adventureLevel OA_005_001 → 5（节名第二段的数字）。
func adventureLevel(section string) int {
	fields := strings.Split(section, "_")
	if len(fields) != 3 {
		return -1
	}
	n, err := strconv.Atoi(fields[1])
	if err != nil {
		return -1
	}
	return n
}

// Adventure 奇遇奖品（等级 0..8；缺返回空）。
func (c *Catalog) Adventure(level int) string {
	if v, ok := c.adventures[level]; ok {
		return v
	}
	return ""
}

func (c *Catalog) loadDailyDesc() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_dailydesc.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if key == "r" && section != "" {
			c.dailydesc[atoi(section)] = append(c.dailydesc[atoi(section)], strings.TrimSpace(value))
		}
		return nil
	})
}

// DailyDescPool 场景号的每日日志文案池（空池返回 nil）。
func (c *Catalog) DailyDescPool(sceneID int) []string {
	return c.dailydesc[sceneID]
}

// ---- 离线修炼 ----

func (c *Catalog) loadTrusteePath() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_trusteepath.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		pt := c.trustee[section]
		v := strings.TrimSpace(value)
		switch key {
		case "PosX":
			pt.X = atof(v)
		case "PosY":
			pt.Y = atof(v)
		case "PosZ":
			pt.Z = atof(v)
		case "Orient":
			pt.Orient = atof(v)
		case "SceneID":
			pt.SceneID = atoi(v)
		}
		c.trustee[section] = pt
		return nil
	})
	for id, pt := range c.trustee {
		if pt.SceneID > 0 {
			c.trusteePts[pt.SceneID] = append(c.trusteePts[pt.SceneID], id)
		}
	}
}

// TrusteePoints 场景号的挂机点（节号序；空＝该场景不可离线修炼）。
func (c *Catalog) TrusteePoints(sceneID int) []TrusteePoint {
	ids := c.trusteePts[sceneID]
	out := make([]TrusteePoint, 0, len(ids))
	for _, id := range ids {
		out = append(out, c.trustee[id])
	}
	return out
}

func (c *Catalog) loadTrusteeFaculty() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_trustee_faculty.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if key == "Faculty" {
			c.faculty[atoi(section)] = atoi(strings.TrimSpace(value))
		}
		return nil
	})
}

// TrusteeFaculty 等级（钳 1–60）→ 每小时修为速率；缺表回落 25。
func (c *Catalog) TrusteeFaculty(level int) int {
	if level < 1 {
		level = 1
	}
	if level > 60 {
		level = 60
	}
	if v, ok := c.faculty[level]; ok && v > 0 {
		return v
	}
	return 25
}

// ---- 绑票 ----

func (c *Catalog) loadAbduct() {
	data, err := sharedata.ReadTextFile(filepath.Join(offlineDir(c.root), "offline_abduct.ini"))
	if err != nil {
		return
	}
	buyers := map[string]*Buyer{}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		v := strings.TrimSpace(value)
		if strings.HasPrefix(section, "AbductNpc") {
			b := buyers[section]
			if b == nil {
				b = &Buyer{ID: section}
				buyers[section] = b
			}
			switch key {
			case "PosX":
				b.X = atof(v)
			case "PosY":
				b.Y = atof(v)
			case "PosZ":
				b.Z = atof(v)
			case "Orient":
				b.Orient = atof(v)
			case "StartTime":
				b.StartHour = atoi(v)
			case "EndTime":
				b.EndHour = atoi(v)
			case "School":
				b.Schools = splitSemi(v)
			}
			if b.SceneID == 0 {
				// AbductNpc13 → 场景 13（表里没有独立场景列）。
				if n := atoi(strings.TrimPrefix(section, "AbductNpc")); n > 0 {
					b.SceneID = n
				}
			}
			return nil
		}
		e := c.employers[section]
		if e == nil {
			e = &Employer{ID: section}
			c.employers[section] = e
		}
		switch key {
		case "PosX":
			e.X = atof(v)
		case "PosY":
			e.Y = atof(v)
		case "PosZ":
			e.Z = atof(v)
		case "Orient":
			e.Orient = atof(v)
		case "Condition":
			e.Condition = atoi(v)
		case "CvtOffJob":
			e.CvtOffJob = v
		case "NpcTalk":
			e.NpcTalk = v
		case "CvtJobSaleBoy":
			c.slaveBoy = v
		case "CvtJobSaleGirl":
			c.slaveGirl = v
		}
		return nil
	})
	ids := make([]string, 0, len(buyers))
	for id, b := range buyers {
		if b.X != 0 || b.Z != 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		c.buyers = append(c.buyers, buyers[id])
	}
}

// Buyers 贩卖买家（AbductNpc*，ID 序）。
func (c *Catalog) Buyers() []Buyer {
	out := make([]Buyer, 0, len(c.buyers))
	for _, b := range c.buyers {
		out = append(out, *b)
	}
	return out
}

// SlaveJobs 贩卖后按性别转的打工（CvtJobSaleBoy / CvtJobSaleGirl；缺表空串
// ＝卖了就自由）。
func (c *Catalog) SlaveJobs() (boy, girl string) {
	return c.slaveBoy, c.slaveGirl
}

// Employer 雇主（场景 NPC 节名，FuncNpc* / WorldNpc*）。
func (c *Catalog) Employer(npcID string) (Employer, bool) {
	e, ok := c.employers[npcID]
	if !ok {
		return Employer{}, false
	}
	return *e, true
}

// ---- 工作服 ----

func (c *Catalog) loadWorkCloth() {
	data, err := sharedata.ReadTextFile(filepath.Join(c.root, "ini", "offline", "workcloth.ini"))
	if err != nil {
		return
	}
	_ = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		w := c.workcloth[section]
		if w == nil {
			w = &WorkCloth{Male: map[string]string{}, Female: map[string]string{}}
			c.workcloth[section] = w
		}
		v := strings.TrimSpace(value)
		if v == "" || v == "default" {
			return nil // default＝不覆盖
		}
		if slot, female := clothSlotOf(key); slot != "" {
			if female {
				w.Female[slot] = v
			} else {
				w.Male[slot] = v
			}
		}
		return nil
	})
}

func clothSlotOf(key string) (slot string, female bool) {
	if strings.HasSuffix(key, "_g") {
		female = true
		key = key[:len(key)-2]
	}
	switch key {
	case "Cloth", "Hat", "Pants", "Shoes":
		return key, female
	}
	return "", false
}

// WorkClothOf 打工的工作服（缺表 / 缺节 → ok=false：不覆盖外观）。
func (c *Catalog) WorkClothOf(job Job) (WorkCloth, bool) {
	w, ok := c.workcloth[job.WorkCloth]
	if !ok || (len(w.Male) == 0 && len(w.Female) == 0) {
		return WorkCloth{}, false
	}
	return *w, true
}

// ---- 小工具 ----

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

func splitSemi(v string) []string {
	var out []string
	for _, f := range strings.Split(v, ";") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// parseRange 「lo,hi」或「a;b」两段整数。
func parseRange(v string) (int, int, bool) {
	sep := ","
	if strings.Contains(v, ";") {
		sep = ";"
	}
	fields := strings.Split(v, sep)
	if len(fields) != 2 {
		return 0, 0, false
	}
	lo, err1 := strconv.Atoi(strings.TrimSpace(fields[0]))
	hi, err2 := strconv.Atoi(strings.TrimSpace(fields[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return lo, hi, true
}
