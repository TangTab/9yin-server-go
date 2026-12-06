package offlinedata

import (
	"os"
	"testing"
)

const realRoot = `F:/Game/Online/9yin/9yin-server-go2/Res`

func loadFixtures(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load("testdata")
	if err != nil {
		t.Fatalf("Load(testdata): %v", err)
	}
	return c
}

func TestJobFields(t *testing.T) {
	c := loadFixtures(t)
	job, ok := c.Job("LX_001_001")
	if !ok {
		t.Fatal("LX_001_001 缺席")
	}
	if job.SceneID != 1 || job.Resource != "born04" {
		t.Fatalf("场景 = %d/%s", job.SceneID, job.Resource)
	}
	if job.Name != "驿站伙计" || job.FeeType != 1 || job.NeedTime != 60 {
		t.Fatalf("打工字段异常: %+v", job)
	}
	if job.WorkCloth != "FBjianghu024" || job.RandomLo != 1 || job.RandomHi != 12 {
		t.Fatalf("工作服 / 随机窗异常: %+v", job)
	}
	if len(job.PathIDs) != 6 || job.PathIDs[0] != "LJ_001_001_001" {
		t.Fatalf("PathID = %v", job.PathIDs)
	}
	if job.JobNum() != 1 {
		t.Fatalf("JobNum = %d", job.JobNum())
	}
	if job.DailySec != 1 || job.DailyArg != 80 {
		t.Fatalf("DailyDesc = %d;%d", job.DailySec, job.DailyArg)
	}
}

func TestReadyAndStations(t *testing.T) {
	c := loadFixtures(t)
	job, _ := c.Job("LX_001_001")
	if !c.Ready(job) {
		t.Fatal("LX_001_001 应可开（六个站位都在）")
	}
	st, ok := c.Stations("LX_001_001")
	if !ok || len(st) != 6 {
		t.Fatalf("站位 = %d ok=%v", len(st), ok)
	}
	first := st[0]
	if first.Action != "offact147" || first.DwellMs != 20000 {
		t.Fatalf("首站 = %+v", first)
	}
	if first.X < 429.82 || first.X > 429.84 || first.Z < 590.70 || first.Z > 590.72 {
		t.Fatalf("首站坐标 = %+v", first)
	}
	// A/B 两行同点：取首行，六节不翻倍。
	if st[1].X < 413.43 || st[1].X > 413.45 {
		t.Fatalf("次站坐标 = %+v", st[1])
	}
	// 无 PathID（scene03 家族）与缺部分站位（LJ_013_001_999）都不可开。
	noPath, _ := c.Job("LX_020_001")
	if c.Ready(noPath) {
		t.Fatal("LX_020_001 无站位应不可开")
	}
	partial, _ := c.Job("LX_013_001")
	if c.Ready(partial) {
		t.Fatal("LX_013_001 缺 999 节应不可开")
	}
	if ready := c.ReadyJobsForScene(1); len(ready) != 1 || ready[0].ID != "LX_001_001" {
		t.Fatalf("场景 1 可开 = %+v", ready)
	}
}

func TestSceneTable(t *testing.T) {
	c := loadFixtures(t)
	if c.SceneJobCnt(1) != 4 || c.SceneJobCnt(5) != 3 || c.SceneJobCnt(13) != 4 {
		t.Fatal("JobCnt 异常")
	}
	if c.SceneJobCnt(9) != 4 {
		t.Fatal("缺节应回落 4")
	}
	if res, ok := c.SceneResource(1); !ok || res != "born04" {
		t.Fatalf("场景 1 资源 = %s", res)
	}
	if _, ok := c.SceneResource(999); ok {
		t.Fatal("未知场景不应有资源")
	}
}

func TestConfig(t *testing.T) {
	c := loadFixtures(t)
	cfg := c.Cfg()
	if cfg.CanLoad != 1 || cfg.ConditionID != 120069 {
		t.Fatalf("CONFIG = %+v", cfg)
	}
	if cfg.WorthFast != 40 || cfg.RatioNormal != 30 || cfg.TrusteeMax != 4 {
		t.Fatalf("TRUSTEE = %+v", cfg)
	}
	if cfg.JobPoint != 400 || cfg.JobPointMax != 50000 || cfg.GenPrizeHours != 1 {
		t.Fatalf("PRIZE = %+v", cfg)
	}
	if cfg.PkBind != 100 || cfg.PkSetFreeBag != 50 {
		t.Fatalf("ABDUCT = %+v", cfg)
	}
	if cfg.SaleAppend[1] != 0 || cfg.SaleAppend[3] != 4 || cfg.SaleAppend[11] != 24 {
		t.Fatalf("SaleAppend = %v", cfg.SaleAppend)
	}
	if len(cfg.ExtraScenes) != 12 || cfg.ExtraScenes[0] != 5 {
		t.Fatalf("ExtraScenes = %v", cfg.ExtraScenes)
	}
}

func TestComp(t *testing.T) {
	c := loadFixtures(t)
	zero := c.Comp(0)
	if zero.Faculty != 409 || zero.HoldFaculty != 286 || zero.LiveGroove != 2736 || zero.SuiYin != 383 {
		t.Fatalf("0 档 = %+v", zero)
	}
	mid := c.Comp(30)
	if mid.Faculty != 594 || mid.FreePay != 10000 {
		t.Fatalf("30 档 = %+v", mid)
	}
	top := c.Comp(500) // 钳到 75 档（表里最高）
	if top.Faculty != 945 || top.SuiYin != 12195 {
		t.Fatalf("钳顶 = %+v", top)
	}
	if c.Comp(-3).Faculty != 409 {
		t.Fatal("负值应钳到 0 档")
	}
}

func TestFeeAndInteract(t *testing.T) {
	c := loadFixtures(t)
	if c.FeeTier(0) != 100 || c.FeeTier(8) != 40000 {
		t.Fatalf("九档金额 = %d/%d", c.FeeTier(0), c.FeeTier(8))
	}
	if c.FeeTier(9) != 100 || c.FeeTier(-1) != 100 {
		t.Fatal("越界档应回落 100")
	}
	lo, ok := c.InteractByTypeTier(1, 0)
	if !ok || lo.Payfor != 1000 || lo.SelfPrizeRandom != 1 || lo.TargetAction != "offact283" {
		t.Fatalf("type1 档0 = %+v", lo)
	}
	hi, ok := c.InteractByTypeTier(1, 3)
	if !ok || hi.Payfor != 10000000 || hi.SelfPrizeRandom != 4 {
		t.Fatalf("type1 档3 = %+v", hi)
	}
	give, ok := c.InteractByTypeTier(5, 0)
	if !ok || give.TargetAction != "offact284" || give.DescFree != "desc_interact_free_5" {
		t.Fatalf("type5 档0 = %+v", give)
	}
	if _, ok := c.InteractByTypeTier(6, 0); ok {
		t.Fatal("名义 6 越界")
	}
}

func TestGifts(t *testing.T) {
	c := loadFixtures(t)
	rows := c.Gifts("13")
	if len(rows) != 4 {
		t.Fatalf("池 13 行数 = %d", len(rows))
	}
	if rows[0].Item != "yaopin_10500" || rows[0].Count != 20 || rows[0].Price != 666 {
		t.Fatalf("池 13 首行 = %+v", rows[0])
	}
	if len(c.Gifts("1")) != 4 || c.Gifts("1")[0].Item != "yaopin_10100" {
		t.Fatal("池 1 异常")
	}
	if pools := c.GiftPools(); len(pools) != 3 {
		t.Fatalf("池数 = %v", pools)
	}
}

func TestPrizeAndDesc(t *testing.T) {
	c := loadFixtures(t)
	prizes := c.Prizes()
	if len(prizes) != 2 || prizes[0].ID != 1 || prizes[1].PrizeType != 10 || !prizes[1].IsVIP {
		t.Fatalf("事件表 = %+v", prizes)
	}
	if prizes[0].Probability != 100 || !prizes[0].HasJob {
		t.Fatalf("事件 1 = %+v", prizes[0])
	}
	if c.Adventure(0) != "Aditem_000_001" || c.Adventure(9) != "" {
		t.Fatalf("奇遇 = %q/%q", c.Adventure(0), c.Adventure(9))
	}
	if pool := c.DailyDescPool(1); len(pool) != 3 || pool[0] != "desc_offdaily_101" {
		t.Fatalf("每日文案池 = %v", pool)
	}
}

func TestTrustee(t *testing.T) {
	c := loadFixtures(t)
	if c.TrusteeFaculty(1) != 25 || c.TrusteeFaculty(60) != 1500 {
		t.Fatal("速率表异常")
	}
	if c.TrusteeFaculty(99) != 1500 || c.TrusteeFaculty(0) != 25 {
		t.Fatal("速率应钳 1–60")
	}
	pts := c.TrusteePoints(10)
	if len(pts) != 2 {
		t.Fatalf("挂机点 = %d", len(pts))
	}
	if pts[0].X < 608.16 || pts[0].X > 608.17 || pts[0].Orient < 2.034 || pts[0].Orient > 2.035 {
		t.Fatalf("挂机点 0 = %+v", pts[0])
	}
	if len(c.TrusteePoints(1)) != 0 {
		t.Fatal("场景 1 无挂机点")
	}
}

func TestAbductTables(t *testing.T) {
	c := loadFixtures(t)
	buyers := c.Buyers()
	if len(buyers) != 1 || buyers[0].ID != "AbductNpc13" {
		t.Fatalf("买家 = %+v", buyers)
	}
	b := buyers[0]
	if b.StartHour != 17 || b.EndHour != 23 || len(b.Schools) != 3 || b.Z < 197.08 || b.Z > 197.10 {
		t.Fatalf("买家字段 = %+v", b)
	}
	e, ok := c.Employer("FuncNpc00001")
	if !ok || e.CvtOffJob != "LX_001_007" || e.Condition != 3979 || e.X < 777.08 || e.X > 777.09 {
		t.Fatalf("雇主 = %+v", e)
	}
	if w, ok := c.Employer("WorldNpc00013"); !ok {
		t.Fatal("雇主 WorldNpc00013 缺席")
	} else if w.X != 0 {
		// WorldNpc 节无坐标（场景摆放已有），坐标面保持 0。
		t.Fatalf("WorldNpc 坐标应未设: %+v", w)
	}
}

func TestWorkCloth(t *testing.T) {
	c := loadFixtures(t)
	job, _ := c.Job("LX_001_001")
	w, ok := c.WorkClothOf(job)
	if !ok {
		t.Fatal("FBjianghu024 缺席")
	}
	if w.Male["Cloth"] != `obj\char\b_FBjianghu024\b_FBcloth024` {
		t.Fatalf("男装 = %q", w.Male["Cloth"])
	}
	if w.Female["Shoes"] != `obj\char\g_FBjianghu024\g_FBshoes024` {
		t.Fatalf("女装 = %q", w.Female["Shoes"])
	}
	if _, has := w.Male["Hat"]; has {
		t.Fatal("Hat=default 不应入表")
	}
	bare, _ := c.Job("LX_020_001")
	bw, ok := c.WorkClothOf(bare)
	if !ok || bw.Female["Pants"] != `obj\char\g_FBjianghu000\g_FBpants000` {
		t.Fatalf("FBjianghu000 = %+v ok=%v", bw, ok)
	}
}

func TestGates(t *testing.T) {
	c := loadFixtures(t)
	job, _ := c.Job("LX_005_020")
	if len(job.Gates.NewSchool) != 1 || job.Gates.NewSchool[0] != "school_jinyiwei" {
		t.Fatalf("门派闸门 = %v", job.Gates.NewSchool)
	}
	free, _ := c.Job("LX_001_001")
	if len(free.Gates.School)+len(free.Gates.NewSchool)+len(free.Gates.Force) != 0 {
		t.Fatal("无闸门打工异常")
	}
}

// TestRealRootCensus 真实数据根上的齐备度普查。部署根缺席时跳过。
//
// 可开口径＝「每个 PathID 节都至少有一个绝对坐标站位」（463/646、40 场景）。
// 设计书 §4.4 初稿的 558 是「节名存在」口径——路线节里 5,794 条引用腿
// （r=<id>,,,, 指向同场景主 mappath 的路点 id）只有 52% 能解到坐标，不取；
// 只有绝对站位的节能直接放化身。
func TestRealRootCensus(t *testing.T) {
	if _, err := os.Stat(realRoot); err != nil {
		t.Skipf("真实数据根缺席: %v", err)
	}
	c, err := Load(realRoot)
	if err != nil {
		t.Fatalf("Load(real): %v", err)
	}
	jobs := c.Jobs()
	if len(jobs) != 646 {
		t.Fatalf("打工总数 = %d（应 646）", len(jobs))
	}
	ready, scenes := 0, map[int]bool{}
	for _, job := range jobs {
		if c.Ready(job) {
			ready++
			scenes[job.SceneID] = true
		}
	}
	if ready != 463 || len(scenes) != 40 {
		t.Fatalf("可开 = %d / %d 场景（应 463 / 40）", ready, len(scenes))
	}
	// 站位规模哨兵：全部可开打工都有站位、动作非空率抽得出来。
	total, withAction := 0, 0
	for _, job := range jobs {
		if !c.Ready(job) {
			continue
		}
		st, _ := c.Stations(job.ID)
		total += len(st)
		for _, s := range st {
			if s.Action != "" {
				withAction++
			}
		}
	}
	if total < 4000 || withAction*2 < total {
		t.Fatalf("站位 = %d 带动作 = %d", total, withAction)
	}
	// 补偿档抽查（真实表 0–200 连续）。
	if got := c.Comp(75); got.Faculty != 945 || got.SuiYin != 12195 {
		t.Fatalf("75 档 = %+v", got)
	}
	if got := c.Comp(200); got.Faculty != 945 {
		t.Fatalf("200 档 = %+v", got)
	}
	// 买家 / 挂机点 / 每日文案的规模哨兵。
	if n := len(c.Buyers()); n < 10 {
		t.Fatalf("买家 = %d", n)
	}
	if n := len(c.TrusteePoints(10)); n < 50 {
		t.Fatalf("武当挂机点 = %d", n)
	}
	if n := len(c.DailyDescPool(13)); n < 5 {
		t.Fatalf("city01 每日文案 = %d", n)
	}
}
