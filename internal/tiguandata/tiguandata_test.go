package tiguandata

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// writeTiguanTree 合成一棵最小的数据树（两座馆、一个入口 / 出口 NPC）。
func writeTiguanTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("share/war/tiguan.ini", "\ufeff// 注释\r\n[junk]\r\nName=x\r\n"+
		"[1]\r\nLevel=2\r\nName=SystemInfo_huanhuajianpai\r\nSceneID=17\r\nDifficult=15\r\nLimitTime=1800\r\n"+
		"MinPlayerCount=1\r\nMaxPlayerCount=6\r\nTransOutX=1165\r\nTransOutY=81\r\nTransOutZ=697\r\nTransOutO=3.1\r\n"+
		"ChallengeGroup=1/1/10/1;2/2/15/1;10/10/15/1;bad;0/0\r\n"+
		"BossList=bosstg01001;bosstg01103;bosstg01101\r\nAwardID=1\r\nFastCostItemId=item_tg_1\r\nFastCostItemCount=3\r\n"+
		"[2]\r\nName=SystemInfo_tianxiang\r\nSceneID=18\r\nChallengeGroup=5/5/10/1\r\nBossList=bosstg02001\r\n"+
		"[3]\r\nName=no-boss\r\nBossList=\r\n")
	write("share/war/tiguan_award.ini", "// 踢馆奖励\r\n[1]\r\nBaiFu=box_tgcbjl_guj09\r\nVipBaiFu=TG_VIPcuobai_01\r\n"+
		"Appraise0=\r\nAppraise1=0,0,0,6000,12000,BoxTG013\r\nAppraise2=0,0,0,10000,20000,BoxTG012\r\nAppraise3=bad\r\n")
	write("share/war/tiguan_success_condition.ini", "// 说明\r\n[1]\r\nr=0,bosstg01001,1,1,0,66,-40,0\r\n"+
		"r=0,montg01006,10,0,0,25,-10,0\r\nr=0,montg01007,6,0,0,25,-11,0\r\nr=bad\r\n"+
		"[15]\r\nr=0,bosstg01101,1,1,0,66,-40,0\r\nr=1,item_x,1,0,0,0,0,0\r\n")
	write("share/rule/optiontalk_npc.ini", "[WorldNpc00016]\r\nDialogID=15\r\n\r\n[TGnpc001]\r\nDialogID=125\r\n\r\n"+
		"[TGnpc002]\r\nDialogID=126\r\n\r\n[TGnpc005]\r\nDialogID=129\r\n")
	write("share/rule/optiontalk_dialog_pack.ini", "[125]\r\nOption=tiguan|biaoti01011|0/1|||||,tiguan|biaoti01014|10/1|||||\r\n"+
		"MenuID=biaoti0101\r\nTitleID=tg001\r\n[126]\r\nOption=tiguan|biaoti01021|1|||||,tiguan|biaoti01022|3|||||\r\n"+
		"MenuID=biaoti0103\r\nTitleID=tg003\r\n"+
		// 129：第二项函数组留空（客户端表 308 节那种笔误）——同一行首项是 tiguan 就算这一族。
		"[129]\r\nOption=tiguan|biaoti02021|1|||||,|biaoti02022|3|||||\r\nMenuID=biaoti0202\r\n")
	// 馆界：1 正方形（夹一行只有一个字符的坏行）；2 不足三个顶点；3 L 形（非凸——顶点
	// 平均落在界外）；4 三点共线（面积 0）。
	write("ini/ui/tiguan/border_point.ini", "; 馆界\r\n[1]\r\ne\r\ne=0,80,0\r\ne=10,81,0\r\ne=10,82,10\r\ne=0,83,10\r\ne=bad,80,0\r\n[2]\r\ne=1,80,1\r\n"+
		"[3]\r\ne=0,80,0\r\ne=10,80,0\r\ne=10,80,4\r\ne=4,80,4\r\ne=4,80,10\r\ne=0,80,10\r\n[4]\r\ne=0,7,0\r\ne=2,8,0\r\ne=4,9,0\r\n")
	return root
}

func TestLoad(t *testing.T) {
	root := writeTiguanTree(t)
	cat, err := Load(filepath.Join(root, "share", "war"), filepath.Join(root, "share", "rule"), filepath.Join(root, "ini", "ui"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Guans) != 2 || len(cat.Order) != 2 || cat.Order[0] != 1 || cat.Order[1] != 2 {
		t.Fatalf("馆数 / 顺序: %v", cat.Order)
	}
	g, ok := cat.Get(1)
	if !ok {
		t.Fatal("缺馆 1")
	}
	if g.ID != 1 || g.Level != 2 || g.Name != "SystemInfo_huanhuajianpai" || g.SceneID != 17 || g.Difficult != 15 ||
		g.LimitTime != 1800 || g.MinPlayers != 1 || g.MaxPlayers != 6 || g.AwardID != 1 ||
		g.FastCostItem != "item_tg_1" || g.FastCostCount != 3 {
		t.Errorf("馆 1 标量: %+v", g)
	}
	if g.TransOut != [4]float32{1165, 81, 697, 3.1} {
		t.Errorf("出馆落点: %v", g.TransOut)
	}
	if len(g.BossList) != 3 || g.BossList[0] != "bosstg01001" {
		t.Errorf("馆主: %v", g.BossList)
	}
	if len(g.ChallengeGroups) != 3 || g.ChallengeGroups[0] != 1 || g.ChallengeGroups[2] != 10 {
		t.Errorf("轮盘组（坏段跳过）: %v", g.ChallengeGroups)
	}
	if len(g.ChallengeConditions) != 3 || g.ChallengeConditions[10] != 10 || g.ChallengeConditions[2] != 2 {
		t.Errorf("组 → 条件节: %v", g.ChallengeConditions)
	}
	// 没给值的缺省：馆 2 的检查半径 / 最少人数 / 时限（参考服同值）。
	g2, _ := cat.Get(2)
	if g2.CheckAroundRange != 15 || g2.MinPlayers != 1 || g2.MaxPlayers != 6 || g2.LimitTime != 1800 {
		t.Errorf("馆 2 缺省: %+v", g2)
	}
	if _, ok := cat.Get(3); ok {
		t.Error("没有馆主的节不该进表")
	}
	if _, ok := cat.Get(9); ok {
		t.Error("不存在的馆")
	}
	// 条件：r= 行按序，坏行跳过，不分大小写的键。
	conds := cat.ConditionsFor(1)
	if len(conds) != 3 || conds[0] != (Condition{Type: 0, Identifier: "bosstg01001", Need: 1, Must: true}) ||
		conds[1] != (Condition{Type: 0, Identifier: "montg01006", Need: 10}) {
		t.Errorf("条件节 1: %+v", conds)
	}
	if c15 := cat.ConditionsFor(15); len(c15) != 2 || c15[1].Type != 1 || c15[1].Must {
		t.Errorf("条件节 15: %+v", c15)
	}
	// 奖励与按积分取箱。
	a := cat.AwardFor(g)
	if a == nil || a.BaiFu != "box_tgcbjl_guj09" || a.VipBaiFu != "TG_VIPcuobai_01" || len(a.Appraise) != 2 ||
		a.Appraise[0] != (AppraiseBand{ScoreLow: 6000, ScoreHigh: 12000, BoxID: "BoxTG013"}) {
		t.Errorf("奖励: %+v", a)
	}
	for _, c := range []struct {
		score int32
		want  []string
	}{{0, []string{"box_tgcbjl_guj09"}}, {6000, []string{"box_tgcbjl_guj09", "BoxTG013"}},
		{10000, []string{"box_tgcbjl_guj09", "BoxTG012"}}, {99999, []string{"box_tgcbjl_guj09", "BoxTG012"}}} {
		got := a.LootBoxes(c.score)
		if len(got) != len(c.want) {
			t.Errorf("积分 %d 取箱 = %v, want %v", c.score, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("积分 %d 取箱 = %v, want %v", c.score, got, c.want)
			}
		}
	}
	var none *Award
	if boxes := none.LootBoxes(99999); boxes != nil {
		t.Errorf("没有奖励节不该给箱: %v", boxes)
	}
	// 入口 / 出口 NPC 的对话。
	e, ok := cat.Entrances["tgnpc001"]
	if !ok || e.GuanID != 1 || e.DialogID != 125 || e.MenuID != "biaoti0101" || e.TitleID != "tg001" ||
		e.ChallengeID != "biaoti01011" || e.JoinID != "biaoti01014" {
		t.Errorf("入口: %+v ok=%v", e, ok)
	}
	if _, ok := cat.Entrances["tgnpc004"]; ok {
		t.Error("对话表里没有的入口 NPC 不该建")
	}
	x, ok := cat.Exits["tgnpc002"]
	if !ok || x.DialogID != 126 || x.SettleID != "biaoti01021" || x.LeaveID != "biaoti01022" {
		t.Errorf("出口: %+v ok=%v", x, ok)
	}
	if x, ok := cat.Exits["tgnpc005"]; !ok || x.SettleID != "biaoti02021" || x.LeaveID != "biaoti02022" {
		t.Errorf("留空函数组的出口: %+v ok=%v", x, ok)
	}
	if len(cat.Missing) != 0 {
		t.Errorf("齐全的树不该缺表: %v", cat.Missing)
	}
	// 馆界：正方形里的点在里面、外面的不在；不足三个顶点的节丢弃；重心＝面积重心＋顶点
	// 平均高度。
	if !cat.Borders.Contains(1, 5, 5) || cat.Borders.Contains(1, 15, 5) || cat.Borders.Contains(1, 5, 15) ||
		cat.Borders.Contains(2, 1, 1) || cat.Borders.Contains(9, 0, 0) {
		t.Error("馆界判定不对")
	}
	if cx, y, cz, ok := cat.Borders.Center(1); !ok || cx != 5 || y != 81.5 || cz != 5 {
		t.Errorf("馆界重心: %v %v %v %v", cx, y, cz, ok)
	}
	if _, _, _, ok := cat.Borders.Center(2); ok {
		t.Error("丢掉的节不该有重心")
	}
	// 非凸：顶点平均 (4.67, 4.67) 在 L 形外面，面积重心 (3.875, 3.875) 在里面。
	if cx, _, cz, ok := cat.Borders.Center(3); !ok || math.Abs(cx-3.875) > 1e-9 || math.Abs(cz-3.875) > 1e-9 ||
		!cat.Borders.Contains(3, cx, cz) {
		t.Errorf("L 形馆界重心应在界内: %v %v %v", cx, cz, ok)
	}
	// 面积 0（共线）：内部没有点，退回首个顶点。
	if cx, y, cz, ok := cat.Borders.Center(4); !ok || cx != 0 || y != 7 || cz != 0 {
		t.Errorf("共线馆界刷怪点: %v %v %v %v", cx, y, cz, ok)
	}
	// 馆 ↔ 入口 NPC 清单（35 座）。
	if len(entryNPCs) != 35 || len(exitNPCs) != 70 {
		t.Errorf("入口 / 出口清单: %d / %d", len(entryNPCs), len(exitNPCs))
	}
	for _, c := range []struct {
		guan int
		npc  string
	}{{1, "tgnpc001"}, {14, "tgnpc031"}, {35, "tgnpc109"}} {
		if got := EntryNPCOf(c.guan); got != c.npc {
			t.Errorf("馆 %d 的入口 = %s, want %s", c.guan, got, c.npc)
		}
	}
	if EntryNPCOf(0) != "" || EntryNPCOf(36) != "" {
		t.Error("清单外的馆不该有入口 NPC")
	}
}

// 馆表读不出来才算错；别的表缺席各自降级。
func TestLoadDegraded(t *testing.T) {
	root := t.TempDir()
	if _, err := Load(filepath.Join(root, "share", "war"), filepath.Join(root, "share", "rule"), filepath.Join(root, "ini", "ui")); err == nil {
		t.Fatal("没有馆表应报错")
	}
	if err := os.MkdirAll(filepath.Join(root, "share", "war"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "war", "tiguan.ini"), []byte("[1]\nBossList=b1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cat, err := Load(filepath.Join(root, "share", "war"), filepath.Join(root, "share", "rule"), filepath.Join(root, "ini", "ui"))
	if err != nil || len(cat.Guans) != 1 || len(cat.Awards) != 0 || len(cat.Conditions) != 0 ||
		len(cat.Entrances) != 0 || len(cat.Exits) != 0 || len(cat.Borders) != 0 {
		t.Fatalf("只有馆表时应降级载入: %v %+v", err, cat)
	}
	// 降级不静默：缺的四路（奖励 / 条件 / 对话 / 馆界）各记一条。
	if len(cat.Missing) != 4 {
		t.Errorf("缺表应记下来: %v", cat.Missing)
	}
	if g, _ := cat.Get(1); len(g.ChallengeGroups) != 0 || g.TransOut != [4]float32{} {
		t.Errorf("馆 1: %+v", g)
	}
}

// 真实数据根（TIGUAN_TEST_ROOT＝客户端资源根）：35 座馆、入口 / 出口对话齐、馆界 34 节。
func TestLoadRealRoot(t *testing.T) {
	root := os.Getenv("TIGUAN_TEST_ROOT")
	if root == "" {
		t.Skip("TIGUAN_TEST_ROOT 未设")
	}
	cat, err := Load(filepath.Join(root, "share", "war"), filepath.Join(root, "share", "rule"), filepath.Join(root, "ini", "ui"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Guans) < 30 || len(cat.Order) != len(cat.Guans) {
		t.Errorf("馆数: %d", len(cat.Guans))
	}
	if len(cat.Entrances) != len(entryNPCs) || len(cat.Exits) != len(exitNPCs) {
		t.Errorf("入口 %d / 出口 %d（清单 %d / %d）", len(cat.Entrances), len(cat.Exits), len(entryNPCs), len(exitNPCs))
	}
	g, _ := cat.Get(1)
	if len(g.ChallengeGroups) != 6 || len(cat.ConditionsFor(1)) != 5 || cat.AwardFor(g) == nil || cat.AwardFor(g).BaiFu == "" {
		t.Errorf("馆 1: 组 %v 条件 %d 奖励 %v", g.ChallengeGroups, len(cat.ConditionsFor(1)), cat.AwardFor(g))
	}
	if len(cat.Borders) == 0 {
		t.Error("馆界没读出来")
	}
	for id, next := range entryNPCs {
		e, ok := cat.Entrances[next]
		if !ok || e.GuanID != id+1 || e.MenuID == "" || e.ChallengeID == "" || e.JoinID == "" {
			t.Errorf("入口 %s: %+v ok=%v", next, e, ok)
		}
		if _, ok := cat.Guans[id+1]; !ok {
			t.Errorf("馆 %d 不在馆表里", id+1)
		}
	}
	if cx, _, cz, ok := cat.Borders.Center(1); !ok || cx < 1100 || cx > 1450 || cz < 550 || cz > 730 {
		t.Errorf("馆 1 重心: %v %v %v", cx, cz, ok)
	}
	if len(cat.Missing) != 0 {
		t.Errorf("真表齐全，不该缺表: %v", cat.Missing)
	}
	// 每座馆的刷怪点都得落在自己的馆界里（真表里馆 2 / 20 / 27 是非凸的）。
	inside, outside := 0, 0
	for id := range cat.Borders {
		cx, _, cz, ok := cat.Borders.Center(id)
		if ok && cat.Borders.Contains(id, cx, cz) {
			inside++
		} else {
			outside++
			t.Errorf("馆 %d 的刷怪点不在馆界里: %v %v %v", id, cx, cz, ok)
		}
	}
	if inside != len(cat.Borders) {
		t.Errorf("馆界 %d 节，刷怪点在界内 %d、界外 %d", len(cat.Borders), inside, outside)
	}
}
