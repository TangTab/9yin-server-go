// offline.go 离线江湖档（RoleState.Offline；docs/combat/离线系统模型设计书
// §6.1）。随 role_state_json 存取——真玩家与离线化身手里的 roleState 是同
// 一份结构，下线激活 / 上线接管都不用搬运。
package rolestate

// OfflineInteract OffLineInteract_Log（官方 333）的一行：谁在什么时候对
// 我做过什么。客户端只显示日期列与文案（format_desc_text 是空壳），参数
// 列照官表线型透传。
type OfflineInteract struct {
	DateUnix int64  `json:"date,omitempty"`
	ID       string `json:"id,omitempty"`   // 序号（文案键族）
	Text     string `json:"text,omitempty"` // 文案键（util_text）
	Name     string `json:"name,omitempty"` // 对方名（宽串列）
	Para     string `json:"para,omitempty"` // 参数表（; 分隔的文案键）
}

// OfflineTrustee 离线修炼（811 受理时写；化身期间按它站位与结算）。
type OfflineTrustee struct {
	Hours     int   `json:"hours,omitempty"`   // 1..4
	Worth     int   `json:"worth,omitempty"`   // 每小时黄金 10/25/40
	Ratio     int   `json:"ratio,omitempty"`   // 转化比 10/30/50（%）
	StartUnix int64 `json:"start,omitempty"`   // 起算时刻（0＝受理了还没下线激活）
	EndUnix   int64 `json:"end,omitempty"`     // 到时（Start + Hours 小时）
	Paid      int64 `json:"paid,omitempty"`    // 已扣黄金（费用 × 小时）
	Settled   bool  `json:"settled,omitempty"` // 已结算（幂等位）
}

// OfflineState 离线江湖档。零值＝没进过离线江湖。
type OfflineState struct {
	// 下线 / 激活
	DownUnix     int64  `json:"downUnix,omitempty"`     // 下线时刻（playerLeave 写）
	StartUnix    int64  `json:"startUnix,omitempty"`    // 化身登场时刻
	Active       bool   `json:"active,omitempty"`       // 化身在场（重启即失效，A2）
	JobID        string `json:"jobId,omitempty"`        // 当前打工（LX_001_001）
	JobScene     int    `json:"jobScene,omitempty"`     // 打工场景号
	StationIdx   int    `json:"stationIdx,omitempty"`   // 站位游标
	NextMoveUnix int64  `json:"nextMoveUnix,omitempty"` // 下一拍（去下一站 / 换活）

	// 离线修炼（nil＝没设）
	Trustee *OfflineTrustee `json:"trustee,omitempty"`

	// 化身期间累积（结算入账后清）
	Points  int64 `json:"points,omitempty"`  // 打工奖励点（每 5 分钟 +400，上限表值）
	Douceur int64 `json:"douceur,omitempty"` // 打赏所得（文）
	PointAt int64 `json:"pointAt,omitempty"` // 上次奖励点结算时刻

	// 周期（OffLineJob_Log 的 332 行只推当前一行）
	CycleStartUnix int64  `json:"cycleStartUnix,omitempty"`
	CycleEndUnix   int64  `json:"cycleEndUnix,omitempty"`
	DailyDateUnix  int64  `json:"dailyDateUnix,omitempty"` // 当日奖励对应日（0＝无）
	DailyPrize     int64  `json:"dailyPrize,omitempty"`    // 当日奖励（文；非 0 出「领取」）
	DailyClaimed   bool   `json:"dailyClaimed,omitempty"`  // 818 已领
	DailyDesc      string `json:"dailyDesc,omitempty"`     // 当日日志文案键
	AdventureKey   string `json:"adventureKey,omitempty"`
	AdventureDate  int64  `json:"adventureDateUnix,omitempty"`
	AdventurePrize string `json:"adventurePrize,omitempty"`

	// 交互记录（新行 append；上限 offlineInteractCap，旧的从头上丢）
	InteractLog []OfflineInteract `json:"interactLog,omitempty"`

	// 打赏冷却（对化身；unix 截止）
	FeeCoolUntil int64 `json:"feeCoolUntil,omitempty"`

	// 819 应答的候选（上次选的，登录窗与退出窗同源）
	Candidates []string `json:"candidates,omitempty"`

	// 待领的离线奖励（113 列出、824 逐项领）：PrizeType → 数量
	Prizes  map[int]int64 `json:"prizes,omitempty"`
	Claimed []int         `json:"claimed,omitempty"` // 已领的 PrizeType

	// 绑票（A20：绑票做、解救不做）
	Abducted   bool   `json:"abducted,omitempty"`   // 被卖身（卖身为奴）
	AbductorBy string `json:"abductorBy,omitempty"` // 牙侩名
	SoldJobID  string `json:"soldJobId,omitempty"`  // 被卖后的打工（雇主 CvtOffJob）
	SoldUntil  int64  `json:"soldUntil,omitempty"`  // 卖身截止（当日周期结束）

	// 打工换活计数（NeedTime 到点换一份）
	JobSwitches int `json:"jobSwitches,omitempty"`
}

// offlineInteractCap 交互记录上限（客户端日志页只显示最近 30 条，60 条留
// 余量；官服表无上限说明，防档膨胀）。
const offlineInteractCap = 60

// AppendInteract 追加一条交互记录（超上限丢最旧）。
func (o *OfflineState) AppendInteract(entry OfflineInteract) {
	o.InteractLog = append(o.InteractLog, entry)
	if len(o.InteractLog) > offlineInteractCap {
		o.InteractLog = o.InteractLog[len(o.InteractLog)-offlineInteractCap:]
	}
}

// Claim 离线奖励标记已领；重复领返回 false。
func (o *OfflineState) Claim(prizeType int) bool {
	if o.Prizes == nil {
		return false
	}
	if _, pending := o.Prizes[prizeType]; !pending {
		return false
	}
	for _, claimed := range o.Claimed {
		if claimed == prizeType {
			return false
		}
	}
	o.Claimed = append(o.Claimed, prizeType)
	return true
}

// ResetCycle 新周期（化身登场 / 新的一天）：清当日奖励面＋已领清单（上一
// 周期的 Claimed 残留会把新周期同号奖励拒掉；未领的 Prizes 保留不动）。
func (o *OfflineState) ResetCycle(start, end int64) {
	o.CycleStartUnix, o.CycleEndUnix = start, end
	o.DailyDateUnix, o.DailyPrize, o.DailyClaimed = 0, 0, false
	o.DailyDesc = ""
	o.Claimed = nil
}
