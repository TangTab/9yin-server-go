package rolestate

// repute.go 声望与历练的累加面（任务完成奖励；官服引导抓包 #1933/#2409：
// Repute_Record 行＝名称、数值、标志位，新声望加行、已有声望逐格写数值；
// #1938：历练写玩家属性 LiveGroove_<下标>）。历练域口径＝2433 线
// docs/systems/livepoint-conversion.md：毫历练存储、1 点历练=1000 修为、
// 槽 5 个每槽上限 999 点、转化速度 10/20/50/100/200 修为/100 秒、普通档
// 70% 进修为 30% 进潜能。

// LiveGrooveCap 历练槽上限（毫历练：999 点 ×1000；2433 线 grooveCap 同值）。
const LiveGrooveCap int32 = 999_000

// AddRepute 声望累加、不要行操作与帧的简写（标志列取任务奖励的 1；行操作
// 驱动的正式入口是 ReputeAdd）：已有同名记录累加数值（added=false，返回行
// 下标与新数值）；没有则追加一条（added=true）。
func (s *RoleState) AddRepute(name string, count int32) (row int, total int32, added bool) {
	row, total, added, _, _ = s.ReputeAdd(name, count, ReputeFlagTask)
	return
}

// AddLiveGroove 历练累加（下标 1..5，毫历练；钳槽上限 999 点），返回新
// 余额；下标越界不累加。扣减穿底钳 0（现行调用方只加不减，防御口径）。
// 带档位的来源走这里：任务奖励的档位取奖励串 LiveGroove 列（官服引导链
// 1344→一级 … 1341→四级、1340→五级），禁地挑战奖励恒五级（官服
// share/Rule/cloneaward/awardpack.ini 只有 LiveGroove_5 非零）。
func (s *RoleState) AddLiveGroove(index int, count int32) (int32, bool) {
	if index < 1 || index >= len(s.LiveGrooves) || count == 0 {
		return 0, false
	}
	s.LiveGrooves[index] += count
	if s.LiveGrooves[index] > LiveGrooveCap {
		s.LiveGrooves[index] = LiveGrooveCap
	}
	if s.LiveGrooves[index] < 0 {
		s.LiveGrooves[index] = 0
	}
	return s.LiveGrooves[index], true
}

// InsightBacklogMillis 通用历练的「积压」线：槽内余额达到它就不再往这个槽放、
// 顺延下一档（AddLiveInsight 第②步）。官服抓包只能把它夹在 33～62 点之间
// （五级 32.8 / 33 点时仍进五级，62.4 点起改入四级），取 50 点。
const InsightBacklogMillis int32 = 50_000

// livePointsMillis 历练点数 → 毫：负数归 0，单次上限 999 点（2433 GM 入口同限）。
func livePointsMillis(points int32) int32 {
	if points <= 0 {
		return 0
	}
	return min(points, 999) * 1000
}

// AddLivePoints 发 N 点历练（×1000 毫，五级槽起往下填：槽 5 → 1，全满溢出
// 丢弃）。不带档位的来源（GM add_livepoint / 历练药）走这里。返回实际入槽毫数。
func (s *RoleState) AddLivePoints(points int32) int32 {
	remaining := livePointsMillis(points)
	return s.fillLiveTopDown(&remaining)
}

// HasLiveSpace 历练还有没有空位（任一槽未满）。
func (s *RoleState) HasLiveSpace() bool {
	for i := 1; i < len(s.LiveGrooves); i++ {
		if s.LiveGrooves[i] < LiveGrooveCap {
			return true
		}
	}
	return false
}

// fillLiveGroove 往一个槽放 remaining 毫（钳槽上限），扣掉放进去的量。返回放入毫数。
func (s *RoleState) fillLiveGroove(index int, remaining *int32) int32 {
	put := min(LiveGrooveCap-s.LiveGrooves[index], *remaining)
	if put > 0 {
		s.LiveGrooves[index] += put
		*remaining -= put
	}
	return max(put, 0)
}

// fillLiveTopDown 五级槽起往下填（槽 5 → 1）直到放完或全满。返回放入毫数。
func (s *RoleState) fillLiveTopDown(remaining *int32) (added int32) {
	for i := len(s.LiveGrooves) - 1; i >= 1 && *remaining > 0; i-- {
		added += s.fillLiveGroove(i, remaining)
	}
	return added
}

// AddLiveInsight 顿悟这类零星获得的通用历练按官服落槽（2026-12-06 五份官服抓包
// 31 发顿悟重放定版；入口 fssoloworld/trigger.go 的 livepoint add）：
//
//	① 先补空槽：五 → 一 找第一个空槽（官服新号一进场就因「初来此地」顿悟拿了
//	   1 点五级历练，所以之后四发依次进四 / 三 / 二 / 一级）；
//	② 没有空槽：五 → 一 找第一个余额低于 InsightBacklogMillis 的槽——五级
//	   积压不多仍进五级，积压多了顺延四级；
//	③ 都积压：五 → 一 第一个未满槽；全满不入。
//
// 官服顿悟帧只改一个 LiveGroove_N，所以只落选中的那个槽；装不下的余量先往低档
// 顺延（选槽时跳过的积压槽不回头），低档也放不下才放高档。返回落槽下标
// （0＝没入）与实际入槽毫数。
func (s *RoleState) AddLiveInsight(points int32) (int, int32) {
	remaining := livePointsMillis(points)
	if remaining == 0 {
		return 0, 0
	}
	target := 0
	for pass := 0; pass < 3 && target == 0; pass++ {
		target = s.insightGroove(pass)
	}
	if target == 0 {
		return 0, 0
	}
	added := s.fillLiveGroove(target, &remaining)
	for i := target - 1; i >= 1 && remaining > 0; i-- {
		added += s.fillLiveGroove(i, &remaining)
	}
	for i := len(s.LiveGrooves) - 1; i > target && remaining > 0; i-- {
		added += s.fillLiveGroove(i, &remaining)
	}
	return target, added
}

// insightGroove 顿悟选槽的一轮（五 → 一）：pass 0 取空槽、1 取未积压的槽（有
// 余额且低于积压线）、2 取未满槽。没有合用的返回 0。
func (s *RoleState) insightGroove(pass int) int {
	for i := len(s.LiveGrooves) - 1; i >= 1; i-- {
		balance := s.LiveGrooves[i]
		fits := balance < LiveGrooveCap
		switch pass {
		case 0:
			fits = balance == 0
		case 1:
			fits = balance > 0 && balance < InsightBacklogMillis
		}
		if fits {
			return i
		}
	}
	return 0
}
