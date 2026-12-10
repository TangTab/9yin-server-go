package rolestate

// life.go 生活职业存档面（fssoloworld/lifejob.go：拜师 C2S 864、采集攒熟练度、师傅
// 升级、放弃；行帧＝job_rec 九列）。规则面在 internal/lifedata。
//
// Life 零值＝一门生活职业都没学过（功能上线前的旧档）：不落盘，登录不推行。

import (
	"strings"
	"time"
)

// LifeJob 一门已学的生活职业。
type LifeJob struct {
	ID      string `json:"id"`              // 职业 ID（sh_kg / sh_yf…）
	Level   int32  `json:"level"`           // 职业等级（1 起）
	Exp     int32  `json:"exp,omitempty"`   // 本级已攒的熟练度
	NextExp int32  `json:"nextExp"`         // 本级需求（攒满即到瓶颈，找师傅升级；满级为 0）
	Daily   int32  `json:"daily,omitempty"` // 每日熟练度上限（job.ini GivePoint，学会时定格；job_rec 第 6 列）
}

// LifeState 生活职业档。
type LifeState struct {
	Ene  int32     `json:"ene"`            // 体力（job_prop_info.ini：0..100，采集耗）
	Jobs []LifeJob `json:"jobs,omitempty"` // 已学职业（行序＝job_rec 行序＝学会序）
	// EneAt 体力最近一次结算的 unix 秒（懒回复的起算点，见 LifeEneTick）；0＝没记。
	EneAt int64 `json:"eneAt,omitempty"`
}

// LifeEneRegen 体力回复：每满这么多秒回 1 点。官服按饱食度回复（11850「当前饱食度是
// {@0:数值}，体力回复{@1:数值}点」），饱食度系统本服没有——取常量口径（满 100 约 5 分钟）。
const LifeEneRegen int64 = 3

// LifeEneMax 体力上限（share/Life/job_prop_info.ini EneMax）。
const LifeEneMax int32 = 100

// LifeEneTick 结算到此刻的体力（懒回复：学过职业、体力没满时，距上次结算每满
// LifeEneRegen 秒回 1 点）并重置起算点；回了多少一并返回。没学过职业恒 0。
func (s *RoleState) LifeEneTick(now time.Time) (ene int32, gained int32) {
	life := &s.Life
	if len(life.Jobs) == 0 {
		return 0, 0
	}
	nowUnix := now.Unix()
	ene = life.Ene
	if life.EneAt > 0 && ene < LifeEneMax {
		// 夹 0：时钟回拨 / 档里的起算点在未来时差值是负的，不能倒扣体力。
		gained = int32(max(min((nowUnix-life.EneAt)/LifeEneRegen, int64(LifeEneMax-ene)), 0))
		ene += gained
	}
	life.Ene, life.EneAt = ene, nowUnix
	return ene, gained
}

// LifeEneSpend 花体力：now 是已结算过的此刻（调用方先 LifeEneTick）；不够花回 false。
func (s *RoleState) LifeEneSpend(cost int32, now time.Time) bool {
	if s.Life.Ene < cost {
		return false
	}
	s.Life.Ene -= cost
	s.Life.EneAt = now.Unix()
	return true
}

// LifeJobIndex 按 ID 找已学职业的下标（大小写不敏感）；没学回 -1。
func (s *RoleState) LifeJobIndex(id string) int {
	id = strings.ToLower(strings.TrimSpace(id))
	for i := range s.Life.Jobs {
		if strings.ToLower(s.Life.Jobs[i].ID) == id {
			return i
		}
	}
	return -1
}

// AddLifeJob 学一门职业：1 级、熟练度 0，本级需求取 need、每日上限取 givePoint；体力落满。
// 返回新行下标。学过即脱离新手保护（单向标，放弃不回来；freshman.go）。
func (s *RoleState) AddLifeJob(id string, need, givePoint int32) int {
	s.Life.Jobs = append(s.Life.Jobs, LifeJob{ID: id, Level: 1, NextExp: need, Daily: givePoint})
	s.Life.Ene = LifeEneMax
	s.FreshManLeft = true
	return len(s.Life.Jobs) - 1
}

// RemoveLifeJob 放弃一门职业（放弃后其余职业的行号前移）。回被删下标，没学回 -1。
func (s *RoleState) RemoveLifeJob(id string) int {
	i := s.LifeJobIndex(id)
	if i < 0 {
		return -1
	}
	s.Life.Jobs = append(s.Life.Jobs[:i], s.Life.Jobs[i+1:]...)
	if len(s.Life.Jobs) == 0 {
		s.Life = LifeState{}
	}
	return i
}
