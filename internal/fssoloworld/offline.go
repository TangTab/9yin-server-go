// offline.go 离线江湖（OffLineJob）宿主面——设计书 docs/combat/离线系统模型
// 设计书.md；裁决 A1 照官服、A2 本进程下线、A3 延时 5 分钟（env）、A14
// TDateTime、A20 绑票做解救不做。
//
// 本文件 M2 段：退出应答（C2S 819 → S2C 111）。客户端在场景里按退出必发
// 819 并起 2 秒定时器：应答 date=0 立即弹普通「确定退出」，应答带候选弹
// 离线江湖窗，不应答就白等 2 秒（真机线路 28/75 会话实证，本仓此前从不
// 应答）。应答在事件循环上同步出、幂等（同一会话可连发——取消退出后再
// 按，每次重选候选重发）。
//
// 化身 / 结算 / 打赏 / 修炼 / 绑票在 offlineavatar.go 等段（M3 起）。
package fssoloworld

import (
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/offlinedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 客户端自定义消息号（当前客户端 client_custom_define.lua；本仓
// internal/proto 的旧一代 Desc 不作数——811 是 START_OFFLINE_TRUSTEE）。
const (
	clientCustomAskOpenDaily        int32 = 819 // 退出时问离线江湖（零参）
	clientCustomOfflineDailyPrize   int32 = 818 // 领当日奖励
	clientCustomGetOfflinePrize     int32 = 824 // 领离线奖励 [prizeID]
	clientCustomOfflineInteract     int32 = 816 // 打赏 [目标名, 档, 类型]
	clientCustomOfflineFeePrize     int32 = 817 // 接受打赏回礼（零参）
	clientCustomStartOfflineTrustee int32 = 811 // 离线修炼 [小时, 每小时费用]
	clientCustomEndOfflineTrustee   int32 = 812 // 结束离线修炼（零参）
	clientCustomOfflineSetFree      int32 = 821 // 赎身 [类型, 目标名]（M9）
	clientCustomGiveupAbduct        int32 = 822 // 放弃绑架（零参；M9）
)

// S2C 路由号（当前客户端引擎表 docs/verified/s2c-custommsg-handler-table-cn2026.tsv）。
const (
	serverCustomShowOfflineDaily int32 = 111 // custom_show_offline_job_daily
	serverCustomShowOfflinePrize int32 = 113 // custom_show_offline_prize
	serverCustomOfflineFeePrize  int32 = 117 // custom_show_offline_job_interact_prize
)

// offlineEnabled 离线江湖总开关（缺省开；NINEYIN_OFFLINE=off 关停——819 也
// 应答 date=0，退出不再白等）。
func offlineEnabled() bool {
	return os.Getenv("NINEYIN_OFFLINE") != "off"
}

// offlineDelay 延时激活（A3：缺省 5 分钟；NINEYIN_OFFLINE_DELAY 秒，0＝立即）。
func offlineDelay() time.Duration {
	if v := os.Getenv("NINEYIN_OFFLINE_DELAY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Minute
}

// offlineCatalogCache 进程级目录缓存（binglu 定式：首个含产物的数据根胜出）。
var offlineCatalogCache = struct {
	mu      sync.Mutex
	loaded  bool
	catalog *offlinedata.Catalog
}{}

// offlineCatalogOf 离线配置目录（缺产物返回 nil，调用方按离线不可用处理，
// trace 一次不刷屏）。
func (s *Server) offlineCatalogOf() *offlinedata.Catalog {
	offlineCatalogCache.mu.Lock()
	defer offlineCatalogCache.mu.Unlock()
	if !offlineCatalogCache.loaded {
		offlineCatalogCache.loaded = true
		var lastErr error
		for _, root := range skillDataRoots() {
			catalog, err := offlinedata.Load(root)
			if err == nil {
				offlineCatalogCache.catalog = catalog
				s.trace("offline catalog loaded from %s", root)
				break
			}
			lastErr = err
		}
		if offlineCatalogCache.catalog == nil {
			s.trace("offline catalog unavailable（离线江湖整体不可用）: %v", lastErr)
		}
	}
	return offlineCatalogCache.catalog
}

// offlineSceneIDOf 玩家当前场景的客户端场景号（打工表的键）。
func (s *Server) offlineSceneIDOf(pl *Player) (int, bool) {
	catalog := s.offlineCatalogOf()
	if catalog == nil || !pl.haveRoleState {
		return 0, false
	}
	return catalog.SceneIDOf(pl.roleState.Resource)
}

// handleAskOpenDaily C2S 819：当场应答 111（照官服，A1）。不可离线回
// date=0（客户端立即弹普通「确定退出」）；可离线选 JobCnt 份候选、建当前
// 周期行并推 332，再发 111。
func (s *Server) handleAskOpenDaily(pl *Player) {
	if !offlineEnabled() || pl.cloneInst != nil || !pl.haveRoleState {
		s.sendOfflineDaily(pl, 0, nil, 0)
		return
	}
	catalog := s.offlineCatalogOf()
	sceneID, ok := s.offlineSceneIDOf(pl)
	if catalog == nil || !ok {
		s.sendOfflineDaily(pl, 0, nil, 0)
		return
	}
	ready := catalog.ReadyJobsForScene(sceneID)
	if len(ready) == 0 {
		s.sendOfflineDaily(pl, 0, nil, 0)
		return
	}
	now := time.Now()
	candidates := offlinePickCandidates(catalog, sceneID, ready, pl.roleState.Sex)
	off := pl.roleState.Offline
	if off == nil {
		off = &rolestate.OfflineState{}
		pl.roleState.Offline = off
	}
	off.Candidates = candidates
	// 当前周期不存在（新档 / 上周期已翻日）→ 建周期行并推 332 第 0 行。
	if off.CycleStartUnix == 0 || offlineDayOf(off.CycleStartUnix, now) != offlineDayOf(now.Unix(), now) {
		off.ResetCycle(offlineDayStart(now).Unix(), offlineDayStart(now.Add(24*time.Hour)).Unix())
		off.JobID = ""
		if id := pl.wireIdent(); id.objectID != 0 {
			for _, f := range entergen.OfflineLogRebuildFrames(id.objectID, id.ownerID, 0, off, now) {
				s.sendToClient(pl, f)
			}
		}
	}
	s.sendOfflineDaily(pl, offlineDaySerial(now), candidates, sceneID)
	s.trace("offline: 819 应答 client=%d scene=%d 候选 %d 份", pl.Conn1, sceneID, len(candidates))
}

// sendOfflineDaily S2C 111。date＝今天零点的 TDateTime 整数（客户端 +1 后
// 与 332 行的 f64 日期比较，见 offline_define/get_job_row；A14 同源真机校正）。
// 不可离线＝全零（客户端走 date==0 分支立即弹「确定退出」）。
func (s *Server) sendOfflineDaily(pl *Player, date int32, candidates []string, sceneID int) {
	values := []entergen.CustomValue{
		entergen.CustomInt(date),
		entergen.CustomInt(0), // type：0＝显示
	}
	for i := 0; i < 5; i++ {
		job := int32(0)
		if i < len(candidates) {
			if j, ok := s.offlineCatalogOf().Job(candidates[i]); ok {
				job = int32(j.JobNum())
			}
		}
		values = append(values, entergen.CustomInt(job))
	}
	values = append(values,
		entergen.CustomInt(int32(len(candidates))), // idCnt
		entergen.CustomInt(int32(sceneID)),
		entergen.CustomInt(1), // jobSuff：显示「有打工加成」绿字
		entergen.CustomInt(0), // isNewRole（新手 20 天礼包不做）
		entergen.CustomInt(0), // stage
	)
	if frame, err := entergen.CustomMessageFrame(serverCustomShowOfflineDaily, values...); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("offline: 111 编码失败 client=%d: %v", pl.Conn1, err)
	}
}

// offlinePickCandidates 退出窗候选：场景表给了 JobID1..5 的照用（可开才
// 用），再从可开列表随机补齐到 JobCnt。Sex＝0 男 / 1 女 / 2 不限（推断口
// 径，真机验）。
func offlinePickCandidates(catalog *offlinedata.Catalog, sceneID int, ready []offlinedata.Job, sex int) []string {
	readySet := make(map[string]bool, len(ready))
	for _, job := range ready {
		readySet[job.ID] = true
	}
	want := catalog.SceneJobCnt(sceneID)
	var out []string
	for _, id := range catalog.SceneJobIDs(sceneID) {
		if readySet[id] && len(out) < want {
			out = append(out, id)
		}
	}
	var pool []string
	for _, job := range ready {
		if job.Sex == 2 || job.Sex == sex {
			pool = append(pool, job.ID)
		}
	}
	if len(pool) == 0 {
		for _, job := range ready {
			pool = append(pool, job.ID)
		}
	}
	// 洗牌后取前 want−len(out) 份（去重靠 readySet 本身无重复）。
	rng := offlineRNG(pool, time.Now().UnixNano())
	for i := len(pool) - 1; i > 0; i-- {
		j := int(rng % uint64(i+1))
		pool[i], pool[j] = pool[j], pool[i]
		rng = rng*6364136223846793005 + 1442695040888963407
	}
	for _, id := range pool {
		if len(out) >= want {
			break
		}
		out = append(out, id)
	}
	return out
}

func offlineRNG(pool []string, seed int64) uint64 {
	h := uint64(1469598103934665603)
	for _, id := range pool {
		for _, c := range []byte(id) {
			h = (h ^ uint64(c)) * 1099511628211
		}
	}
	h ^= uint64(seed)
	return h
}

// offlineRNGPick 洗牌种子 → [0,n) 下标。取模必须在 uint64 域做：offlineRNG
// 返回 uint64，先 int() 再 % 会得到负下标（2026-12-07 线上崩溃，
// shadowArmJob index out of range [-15]）。
func offlineRNGPick(pool []string, n int, seed int64) int {
	if n <= 0 {
		return 0
	}
	return int(offlineRNG(pool, seed) % uint64(n))
}

// offlineDayStart 当天零点；offlineDayOf unix → 当天零点；offlineDaySerial
// 今天零点的 TDateTime 整数（111 的 date 与 332 日期列同基准）。
func offlineDayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func offlineDayOf(unix int64, now time.Time) int64 {
	return offlineDayStart(time.Unix(unix, 0).In(now.Location())).Unix()
}

func offlineDaySerial(t time.Time) int32 {
	return int32(entergen.DateDouble(offlineDayStart(t)))
}
