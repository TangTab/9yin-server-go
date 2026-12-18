package fssoloworld

// weathertime_test.go 游戏内的时间（weather.go 时段推进＋m496；用户 2026-12-10「游戏内的
// 时间没有走」）：天气行的到期列、到点推两帧 0x13、不在时段表里的场景不换、带 Para 的档
// 时段不跟表走、没人在线时到期只改簿、读穿、没有资源名的场景行进场时补上、m496 的值与线形
// （对官服队伍包样本）、就绪簇里 m496 排在 m2 之前、接线（切图重入 / 老号登录发，新建角色
// 第一次进场不发）；地图配置了天气的图按配置走（用户 2026-12-11「按配置下发」）。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/weatherdata"
)

// writeWeatherTimeTree 临时数据根下落时段推进要的三张表（真实树的形）：born03 用常规八段；
// school07 是「配置了天气的地图」（真实树 scene12 那类特殊图的形）——time004 / 008 各配一个候选、
// time005 配三个（重复的中雨＝加权）、time006 配的中雨与 time005 挑中的同档、其余段没配；
// born_single_01 用新手五段；nowhere 不在 maplist 里。数据根里没有天气预设表，候选只能用
// 内建七档的键。
func writeWeatherTimeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	const eight = "r=0/1;Born04_time001;\nr=2/2;Born04_time002;\nr=3/3;Born04_time003;\nr=4/5;Born04_time004;\n" +
		"r=6/6;Born04_time005;\nr=7/8;Born04_time006;\nr=9/9;Born04_time007;\nr=10/11;Born04_time008;\n"
	const configured = "r=0/1;Born04_time001;\nr=2/2;Born04_time002;\nr=3/3;Born04_time003;\nr=4/5;Born04_time004;light_rain;\n" +
		"r=6/6;Born04_time005;heavy_snow,medium_rain,medium_rain;\nr=7/8;Born04_time006;medium_rain;\n" +
		"r=9/9;Born04_time007;\nr=10/11;Born04_time008;light_rain;\n"
	files := map[string]string{
		"share/rule/maplist.ini":               "[MapList]\n3=born03\n11=school07\n300=born_single_01\n",
		"share/rule/weather/weatherconfig.ini": "[TimeRule]\nYear=12\nMonth=30\nDay=12\nHour=6\nMinute=50\n",
		"share/rule/weather/weatherchange.ini": "[3]\n" + eight + "[11]\n" + configured +
			"[300]\nr=0/3;clone003_time4;\nr=4/5;clone003_time1;\nr=6/7;clone003_time2;\nr=8/9;clone003_time3;\nr=10/11;clone003_time4;\n",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// weatherSent 一帧发给了谁。
type weatherSent struct {
	pl    *Player
	frame []byte
}

// captureWeatherSends 按人捕获发出的帧（clientSendObserver 是包级钩子，用例串行）。
func captureWeatherSends(t *testing.T) *[]weatherSent {
	t.Helper()
	var out []weatherSent
	prev := clientSendObserver
	clientSendObserver = func(pl *Player, frame []byte) { out = append(out, weatherSent{pl, frame}) }
	t.Cleanup(func() { clientSendObserver = prev })
	return &out
}

// weatherGridsOf 某个人收到的 WeatherRec 逐格帧（按序，每帧一格串）。
func weatherGridsOf(t *testing.T, sent *[]weatherSent, pl *Player) []string {
	t.Helper()
	var frames [][]byte
	for _, item := range *sent {
		if item.pl == pl && len(item.frame) > 0 && item.frame[0] == 0x13 {
			frames = append(frames, item.frame)
		}
	}
	_, grids := weatherRecordFrames(t, frames)
	var out []string
	for _, g := range grids {
		_, _, _, _, _, cells := decodeWeatherGrid(t, g)
		out = append(out, strings.Join(cells, " "))
	}
	return out
}

// weatherFileTimeOf 时刻 → 行里到期列的值（FILETIME 毫秒）；行解码成 I:<值>、逐格解码成 5:I<值>。
func weatherFileTimeOf(sec int64) string {
	return strconv.FormatInt(time.Unix(sec, 0).UnixMilli()+weatherdata.FileTimeEpochMs, 10)
}

// 北京时间 2026-12-08 晚（队伍包 7073 线那一晚）。
const (
	wtEnterUnix = 1796734738 // 20:58:58 进场
	wtExpire0   = 1796734801 // 到期＝21:00:00 日界后 1 秒
	wtExpire1   = 1796735401 // time001 覆盖时辰 0–1，到 21:10
	wtExpire2   = 1796735701 // time002 到 21:15
	wtExpire3   = 1796736001 // time003 到 21:20

	// wtEnter2FileTimeMs 2026-12-17 21:32:19.922（时间与马车跨场景 7074 线进 born02 那一刻的
	// m2 值；同簇 m496 [2, 10372, 11, 26, 6, 2, "Born04_time005", 161, ","]）。
	wtEnter2FileTimeMs = 13441987939922
)

// wtAt 某一秒刚过 0.2 秒（每秒的换段检查在整秒后跑）。
func wtAt(sec int64) time.Time { return time.Unix(sec, 200000000) }

// customMessageIds 0x1E 帧序列的消息号（首值 int32；只读首值——后面的值型这里不解）。
func customMessageIds(t *testing.T, frames [][]byte) string {
	t.Helper()
	var out []string
	for _, f := range frames {
		if len(f) < 8 || f[0] != 0x1E || f[3] != 2 {
			t.Fatalf("不是以 int32 开头的自定义消息帧：%x", f[:min(len(f), 16)])
		}
		out = append(out, itoa(int(int32(binary.LittleEndian.Uint32(f[4:])))))
	}
	return strings.Join(out, " ")
}

// weatherAutoOff 关掉自动轮换（weatherFix 带的是 env 缺省＝开）：这些用例要的是固定晴天，
// 时段才会跟着时段表走。
func weatherAutoOff(s *Server) {
	s.weather.mu.Lock()
	s.weather.auto = 0
	s.weather.mu.Unlock()
}

// TestWeatherPeriodRowAndAdvance 行带到期、到点推两帧、表外场景不换、没人在线只改簿、读穿。
func TestWeatherPeriodRowAndAdvance(t *testing.T) {
	s, alpha, beta, gamma, _ := weatherFix(t)
	sent := captureWeatherSends(t)
	weatherAutoOff(s)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	for _, pl := range []*Player{alpha, beta} {
		pl.setWeatherSceneForTest("born03")
	}
	gamma.setWeatherSceneForTest("nowhere")
	key := s.weatherKeyOf(alpha)
	enter := time.Unix(wtEnterUnix, 129000000)

	w := s.weatherOf(key, alpha.roleState.Resource, enter)
	if w.timeID != "Born04_time008" || w.expire.Unix() != wtExpire0 {
		t.Fatalf("20:58:58 的时段 = %q 到期 %v，want Born04_time008 / 21:00:01", w.timeID, w.expire)
	}
	// 行：到期列＝FILETIME 毫秒（官服同一刻 13441208401116 / 117，差的是官服那零点几秒）。
	row, err := weatherAddFrame(w)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, cells := decodeWeatherRow(t, row); cells[3] != "s:Born04_time008" || cells[5] != "I:13441208401000" {
		t.Fatalf("行 = %v，时段 / 到期列 want s:Born04_time008 / I:13441208401000", cells)
	}
	// 表外场景：到期列 0、时段是缺省。
	other := s.weatherOf(s.weatherKeyOf(gamma), gamma.roleState.Resource, enter)
	if !other.expire.IsZero() || other.timeID != weatherDayTimeID {
		t.Fatalf("表外场景 = %q 到期 %v", other.timeID, other.expire)
	}
	// 21:00:00 整点还没到官服的到期（界后 1 秒）：不换。
	s.weatherTick(wtAt(wtExpire0 - 1))
	if got := weatherGridsOf(t, sent, alpha); len(got) != 0 {
		t.Fatalf("整点不该换段：%v", got)
	}
	// 到点：同场景的甲乙各两帧（先时段、后到期）；表外场景的丙零帧。
	s.weatherTick(wtAt(wtExpire0))
	joined := func(pl *Player, from int) string { return strings.Join(weatherGridsOf(t, sent, pl)[from:], " | ") }
	for _, pl := range []*Player{alpha, beta} {
		if got, want := joined(pl, 0), "3:sBorn04_time001 | 5:I"+weatherFileTimeOf(wtExpire1); got != want {
			t.Fatalf("换段帧 = %q，want %q", got, want)
		}
	}
	if got := weatherGridsOf(t, sent, gamma); len(got) != 0 {
		t.Fatalf("表外场景不该收到换段帧：%v", got)
	}
	// 时段里的第二个时辰界（21:05；time001 覆盖时辰 0–1）不换，21:10 才换到 time002。
	s.weatherTick(wtAt(1796735101))
	if got := weatherGridsOf(t, sent, alpha); len(got) != 2 {
		t.Fatalf("时段内的时辰界不该换段：%v", got)
	}
	s.weatherTick(wtAt(wtExpire1))
	if got := joined(alpha, 2); got != "3:sBorn04_time002 | 5:I"+weatherFileTimeOf(wtExpire2) {
		t.Fatalf("21:10 的换段帧 = %q", got)
	}
	// 读穿：到期了、每秒的换段还没跑，有人来查——给新时段，簿不动（推送留给 tick）。
	late := wtAt(wtExpire2 + 1)
	if v := s.weatherOf(key, "", late); v.timeID != "Born04_time003" || v.expire.Unix() != wtExpire3 {
		t.Fatalf("读穿 = %q 到期 %v，want Born04_time003 / 21:20:01", v.timeID, v.expire)
	}
	s.weather.mu.Lock()
	booked := s.weather.scenes[key].timeID
	s.weather.mu.Unlock()
	if booked != "Born04_time002" {
		t.Fatalf("读穿不该改簿：簿里 = %q", booked)
	}
	// 没人在线时到期：只改簿、不发帧。
	for _, pl := range []*Player{alpha, beta} {
		pl.setWeatherSceneForTest("elsewhere")
	}
	s.weatherTick(late)
	if got := weatherGridsOf(t, sent, alpha); len(got) != 4 {
		t.Fatalf("没人在线不该发换段帧：%v", got)
	}
	s.weather.mu.Lock()
	booked, expire := s.weather.scenes[key].timeID, s.weather.scenes[key].expire
	s.weather.mu.Unlock()
	if booked != "Born04_time003" || expire.Unix() != wtExpire3 {
		t.Fatalf("没人在线的换段：簿里 = %q 到期 %v", booked, expire)
	}
}

// TestWeatherPeriodPresetPara 带 Para 的档（雨雪）时段是它的 Para；时段到期时 Para 不动、
// 到期往前走；换回不带 Para 的档，时段回到场景此刻的那一段；刚过界（换段还没跑）时换档落到
// 此刻的时段。
func TestWeatherPeriodPresetPara(t *testing.T) {
	s, alpha, beta, _, _ := weatherFix(t)
	sent := captureWeatherSends(t)
	weatherAutoOff(s)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	for _, pl := range []*Player{alpha, beta} {
		pl.setWeatherSceneForTest("born03")
	}
	key := s.weatherKeyOf(alpha)
	s.weatherOf(key, alpha.roleState.Resource, time.Unix(wtEnterUnix, 0)) // 进场：簿里先有这个场景（资源名）
	rain, _ := s.weatherCatalogOf().Lookup("medium_rain")
	s.weather.mu.Lock()
	w := s.weatherApplyLocked(key, rain, time.Unix(wtEnterUnix, 0))
	s.weather.mu.Unlock()
	if w.timeID != "Middling_rain_001" || w.expire.Unix() != wtExpire0 {
		t.Fatalf("雨档 = %q 到期 %v，want Middling_rain_001 / 21:00:01", w.timeID, w.expire)
	}
	// 换档那一帧逐格写的到期列也是活的。
	g, err := weatherGridFrame(w)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, cells := decodeWeatherGrid(t, g); cells[2] != "5:I"+weatherFileTimeOf(wtExpire0) {
		t.Fatalf("换档逐格帧 = %v，到期格 want 5:I%s", cells, weatherFileTimeOf(wtExpire0))
	}
	s.weatherTick(wtAt(wtExpire0))
	if got := strings.Join(weatherGridsOf(t, sent, alpha), " | "); got != "3:sMiddling_rain_001 | 5:I"+weatherFileTimeOf(wtExpire1) {
		t.Fatalf("带 Para 的档换段帧 = %q", got)
	}
	s.weather.mu.Lock()
	w = s.weatherApplyLocked(key, weatherdata.Clear(), wtAt(wtExpire0+1))
	s.weather.mu.Unlock()
	if w.timeID != "Born04_time001" {
		t.Fatalf("换回晴天后的时段 = %q，want Born04_time001", w.timeID)
	}
	// 时段刚过界、每秒的换段还没跑（这一秒内）：这时换档，档落到此刻的时段、到期也是新一段的。
	s.weather.mu.Lock()
	w = s.weatherApplyLocked(key, weatherdata.Clear(), wtAt(wtExpire1+1))
	s.weather.mu.Unlock()
	if w.timeID != "Born04_time002" || w.expire.Unix() != wtExpire2 {
		t.Fatalf("过界后换档 = %q 到期 %v，want Born04_time002 / 21:15:01", w.timeID, w.expire)
	}
}

// TestWeatherPeriodLateResource 簿里的场景行还没有资源名（没人进场就按场景键设了天气——
// GM 面板 / 自动轮换拿键直设的形）：有人进场时补上资源名，时段 / 到期按场景算。
func TestWeatherPeriodLateResource(t *testing.T) {
	s, alpha, _, _, _ := weatherFix(t)
	weatherAutoOff(s)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	alpha.setWeatherSceneForTest("born03")
	key := s.weatherKeyOf(alpha)
	enter := time.Unix(wtEnterUnix, 129000000)
	rain, _ := s.weatherCatalogOf().Lookup("medium_rain")
	s.weather.mu.Lock()
	w := s.weatherApplyLocked(key, rain, enter)
	s.weather.mu.Unlock()
	if w.timeID != "Middling_rain_001" || !w.expire.IsZero() {
		t.Fatalf("没有资源名的场景行 = %q 到期 %v，want Middling_rain_001 / 没有时段", w.timeID, w.expire)
	}
	v := s.weatherOf(key, alpha.roleState.Resource, enter)
	if v.timeID != "Middling_rain_001" || v.expire.Unix() != wtExpire0 {
		t.Fatalf("进场后的场景行 = %q 到期 %v，want Middling_rain_001 / 21:00:01", v.timeID, v.expire)
	}
	s.weather.mu.Lock()
	resource := s.weather.scenes[key].resource
	s.weather.mu.Unlock()
	if resource != alpha.roleState.Resource {
		t.Fatalf("簿里的资源名 = %q，want %q", resource, alpha.roleState.Resource)
	}
}

// TestWeatherSceneTimeFrame m496 的值与线形对官服两份抓包的样本（队伍包 7073 线 2026-12-08
// 20:58:58、时间与马车跨场景 7074 线 2026-12-17 21:32:19）——第 2 格是按历法算出来的月份
// （4 → 11），不是天气类型（两份都是晴天 0，发上去就与官服差一格）；就绪簇里排在 m2 之前；
// 表外场景剩余秒 0；登录时身在新手场景不发。
func TestWeatherSceneTimeFrame(t *testing.T) {
	s, alpha, gamma, _, _ := weatherFix(t)
	weatherAutoOff(s)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	alpha.setWeatherSceneForTest("born03")
	gamma.setWeatherSceneForTest("nowhere")
	samples := []struct {
		now  time.Time
		want entergen.SceneTime
	}{
		{time.Unix(wtEnterUnix, 129000000), entergen.SceneTime{Year: 10372, Month: 4, Day: 19, Hour: 11, Minute: 4, TTID: "Born04_time008", SecondsLeft: 62}},
		{time.UnixMilli(wtEnter2FileTimeMs - weatherdata.FileTimeEpochMs), entergen.SceneTime{Year: 10372, Month: 11, Day: 26, Hour: 6, Minute: 2, TTID: "Born04_time005", SecondsLeft: 161}},
	}
	var st *entergen.SceneTime
	for _, tc := range samples {
		st = s.weatherSceneTimeOf(alpha, tc.now)
		if st == nil || *st != tc.want {
			t.Fatalf("%s 的 m496 = %+v，want %+v", tc.now.Format(time.RFC3339), st, tc.want)
		}
		frame, err := entergen.SceneTimeFrame(*st)
		if err != nil {
			t.Fatal(err)
		}
		vals, ok := decodeCustomFrame(frame)
		var got []string
		for _, v := range vals {
			if v.kind == 6 {
				got = append(got, v.text)
			} else {
				got = append(got, itoa(int(v.i32)))
			}
		}
		want := fmt.Sprintf("496 2 %d %d %d %d %d %s %d ,", st.Year, st.Month, st.Day, st.Hour, st.Minute, st.TTID, st.SecondsLeft)
		if !ok || strings.Join(got, " ") != want {
			t.Fatalf("m496 线形 = %v（ok=%v），want %q", got, ok, want)
		}
	}
	enter := time.Unix(wtEnterUnix, 129000000)
	st = s.weatherSceneTimeOf(alpha, enter)
	// 就绪簇（官服序）：登录 m496 → m586 → m52 → m2 → m607，切图重入不带 m607；没给就不发。
	login, err := entergen.ReadyInfoFrames(entergen.Context{SceneTime: st}, enter, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(login) != 5 || customMessageIds(t, login) != "496 586 52 2 607" {
		t.Fatalf("带 m496 的登录就绪簇 = %s", customMessageIds(t, login))
	}
	reentry, err := entergen.ReadyInfoFrames(entergen.Context{SceneTime: st}, enter, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(reentry) != 4 || customMessageIds(t, reentry) != "496 586 52 2" {
		t.Fatalf("切图重入的就绪簇 = %s", customMessageIds(t, reentry))
	}
	without, err := entergen.ReadyInfoFrames(entergen.Context{}, enter, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(without) != 4 || customMessageIds(t, without) != "586 52 2 607" {
		t.Fatalf("不带 m496 的就绪簇 = %s", customMessageIds(t, without))
	}
	// 表外场景：没有时段，剩余秒 0。
	if other := s.weatherSceneTimeOf(gamma, enter); other == nil || other.SecondsLeft != 0 || other.TTID != weatherDayTimeID || other.Day != 19 {
		t.Fatalf("表外场景的 m496 = %+v", other)
	}
	// 登录：老号发；身在新手场景（新建角色第一次进场）不发；切图重入不看场景。
	if st := s.weatherLoginSceneTime(alpha, enter); st == nil {
		t.Fatal("老号登录应带 m496")
	}
	alpha.roleState.Resource = guideScene
	if st := s.weatherLoginSceneTime(alpha, enter); st != nil {
		t.Fatalf("新手场景的登录不该带 m496：%+v", st)
	}
	if st := s.weatherSceneTimeOf(alpha, enter); st == nil {
		t.Fatal("切图重入应带 m496")
	}
}

// weatherSkyOrder 一批帧里第一帧 m496 / 第一帧 m2 的下标（没有＝-1）与 m496 的帧数。
// 只认首值是 int32 的 0x1E 帧。
func weatherSkyOrder(frames [][]byte) (sky, asyn, count int) {
	sky, asyn = -1, -1
	for i, f := range frames {
		if len(f) < 8 || f[0] != 0x1E || f[3] != 2 {
			continue
		}
		switch int32(binary.LittleEndian.Uint32(f[4:])) {
		case entergen.MsgWeatherSky:
			if sky < 0 {
				sky = i
			}
			count++
		case entergen.MsgServerAsynTime:
			if asyn < 0 {
				asyn = i
			}
		}
	}
	return sky, asyn, count
}

// readyInfoOrder 一批帧里就绪信息簇那几个消息号（m496 / m586 / m52 / m2 / m607）的先后。
func readyInfoOrder(frames [][]byte) string {
	var out []string
	for _, f := range frames {
		if len(f) < 8 || f[0] != 0x1E || f[3] != 2 {
			continue
		}
		switch id := int32(binary.LittleEndian.Uint32(f[4:])); id {
		case entergen.MsgWeatherSky, entergen.MsgStatePushHead, entergen.MsgServerTime, entergen.MsgServerAsynTime, entergen.MsgAccountCard:
			out = append(out, itoa(int(id)))
		}
	}
	return strings.Join(out, " ")
}

// TestWeatherSceneTimeWiring 接线：切图重入的就绪簇发一帧 m496（排在 m2 之前）、按官服序
// m496 → m586 → m52 → m2、不带 m607；登录就绪簇老号发、身在新手场景的新号不发。
func TestWeatherSceneTimeWiring(t *testing.T) {
	s, alpha, _, _, frames := weatherFix(t)
	weatherAutoOff(s)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	alpha.setWeatherSceneForTest("born03")
	alpha.haveRoleState = true
	mark := len(*frames)
	s.reentryReady(alpha, &sceneSwitchState{source: "weather-test"})
	if sky, asyn, count := weatherSkyOrder((*frames)[mark:]); count != 1 || sky < 0 || asyn < sky {
		t.Fatalf("切图重入的就绪簇：m496 %d 帧、首帧下标 %d，m2 下标 %d（共 %d 帧）", count, sky, asyn, len(*frames)-mark)
	}
	if got := readyInfoOrder((*frames)[mark:]); got != "496 586 52 2" {
		t.Fatalf("切图重入的就绪簇序 = %q，want 496 586 52 2（官服重入簇没有 m607）", got)
	}
	// 登录就绪簇：老号发；身在新手场景（新建角色的第一次进场）不发——两趟都发了 m2。
	mark = len(*frames)
	s.clientReady(alpha)
	if sky, asyn, count := weatherSkyOrder((*frames)[mark:]); count != 1 || sky < 0 || asyn < sky {
		t.Fatalf("老号登录的就绪簇：m496 %d 帧、首帧下标 %d，m2 下标 %d（共 %d 帧）", count, sky, asyn, len(*frames)-mark)
	}
	if got := readyInfoOrder((*frames)[mark:]); got != "496 586 52 2 607" {
		t.Fatalf("老号登录的就绪簇序 = %q，want 496 586 52 2 607", got)
	}
	alpha.setWeatherSceneForTest(guideScene)
	mark = len(*frames)
	s.clientReady(alpha)
	if sky, asyn, count := weatherSkyOrder((*frames)[mark:]); count != 0 || asyn < 0 {
		t.Fatalf("新手场景登录的就绪簇：m496 %d 帧（下标 %d），m2 下标 %d", count, sky, asyn)
	}
	if got := readyInfoOrder((*frames)[mark:]); got != "586 52 2 607" {
		t.Fatalf("新手场景登录的就绪簇序 = %q，want 586 52 2 607", got)
	}
}

// TestWeatherSceneConfig 地图配置了天气的图（时段表第三列）按配置走（用户 2026-12-11「按配置
// 下发」）：进场与每段从候选里挑一档（夹具的掷点取末位）、没配的段是晴天；不参加自动轮换；
// 换档发一帧四格逐格帧、挑中的还是同档只发换段的两帧；GM 设的档到下一个时段界为止；读穿
// 不掷点。没配的图照旧（进场掷一档、排轮换）。
func TestWeatherSceneConfig(t *testing.T) {
	s, alpha, beta, gamma, _ := weatherFix(t) // 自动轮换开着（env 缺省）、掷点取末位
	sent := captureWeatherSends(t)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	for _, pl := range []*Player{alpha, beta} {
		pl.setWeatherSceneForTest("school07")
	}
	gamma.setWeatherSceneForTest("born03")
	key := s.weatherKeyOf(alpha)
	catalog := s.weatherCatalogOf()
	// 四格逐格帧的线形（时段 / 特效 / 到期 / 类型）。
	grid := func(key string, expire int64) string {
		p, _ := catalog.Lookup(key)
		ttid := map[string]string{"clear": "", "light_rain": "Light_rain_001", "medium_rain": "Middling_rain_001", "light_snow": "Light_snow_001"}[key]
		if ttid == "" {
			ttid = map[int64]string{1796734801: "Born04_time008", 1796735401: "Born04_time001", 1796736601: "Born04_time004",
				1796736901: "Born04_time005", 1796737501: "Born04_time006", 1796737801: "Born04_time007"}[expire]
		}
		return "3:s" + ttid + " 4:s" + p.TXID + " 5:I" + weatherFileTimeOf(expire) + " 6:w" + strconv.Itoa(int(p.Type))
	}
	// 20:58:58 进场：time008 配的是小雨——按配置挑中它（随机池的末位是大雪，掷了就不是小雨）；
	// 不排轮换。m496 的时段 / 剩余秒跟着这档走（第 2 格仍是月份，与天气无关）。
	enter := time.Unix(wtEnterUnix, 129000000)
	w := s.weatherOf(key, alpha.roleState.Resource, enter)
	if w.preset.Key != "light_rain" || w.timeID != "Light_rain_001" || !w.configured || !w.next.IsZero() {
		t.Fatalf("配置图进场 = %s 时段 %q configured=%v next=%v，want light_rain / Light_rain_001 / true / 不排期",
			w.preset.Key, w.timeID, w.configured, w.next)
	}
	if st := s.weatherSceneTimeOf(alpha, enter); st.Month != 4 || st.TTID != "Light_rain_001" || st.SecondsLeft != 62 {
		t.Fatalf("配置图的 m496 = %+v", *st)
	}
	if other := s.weatherOf(s.weatherKeyOf(gamma), gamma.roleState.Resource, enter); other.preset.Key != "heavy_snow" || other.configured || other.next.IsZero() {
		t.Fatalf("没配的图进场 = %s configured=%v next=%v，want heavy_snow / false / 有排期", other.preset.Key, other.configured, other.next)
	}
	// 21:00 → time001（没配）：晴天，四格帧。
	s.weatherTick(wtAt(wtExpire0))
	grids := func() []string { return weatherGridsOf(t, sent, alpha) }
	if got := strings.Join(grids(), " | "); got != grid("clear", wtExpire1) {
		t.Fatalf("21:00 换档帧 = %q，want %q", got, grid("clear", wtExpire1))
	}
	for _, pl := range []*Player{alpha, beta} {
		if got := strings.Join(weatherGridsOf(t, sent, pl), " | "); got != grid("clear", wtExpire1) {
			t.Fatalf("同场景的 %s 收到的换档帧 = %q", pl.Name, got)
		}
	}
	// 21:20 → time004（小雨）、21:30 → time005（三个候选挑末位中雨）：各一帧四格。
	s.weatherTick(wtAt(wtExpire3))
	s.weatherTick(wtAt(1796736601))
	if len(grids()) != 3 || grids()[1] != grid("light_rain", 1796736601) || grids()[2] != grid("medium_rain", 1796736901) {
		t.Fatalf("time004 / time005 的换档帧 = %v", grids())
	}
	// 21:35 → time006（配的中雨，与上一段挑中的同档）：只发换段的两帧。
	s.weatherTick(wtAt(1796736901))
	if got := strings.Join(grids()[3:], " | "); got != "3:sMiddling_rain_001 | 5:I"+weatherFileTimeOf(1796737501) {
		t.Fatalf("同档换段帧 = %q", got)
	}
	// GM 改档：到下一个时段界为止（不排轮换）。
	s.weather.mu.Lock()
	w = s.weatherApplyLocked(key, weatherdata.Preset{Key: "light_snow"}, wtAt(1796737000))
	s.weather.mu.Unlock()
	if w.preset.Key != "light_snow" || !w.next.IsZero() {
		t.Fatalf("GM 改档后 = %s next=%v，want light_snow / 不排期", w.preset.Key, w.next)
	}
	// 21:45 → time007（没配）：回晴天——GM 的档被换掉，照发四格帧。
	s.weatherTick(wtAt(1796737501))
	if len(grids()) != 6 || grids()[5] != grid("clear", 1796737801) {
		t.Fatalf("回晴天的换档帧 = %v", grids())
	}
	// 读穿不掷点：time007 到期后、换段还没跑——仍按上一段给，掷点计数不动；tick 才挑 time008 的小雨。
	rolls := 0
	s.weather.roll = func(n int) int { rolls++; return n - 1 }
	late := wtAt(1796737801 + 1)
	if v := s.weatherOf(key, "", late); v.timeID != "Born04_time007" || v.expire.Unix() != 1796737801 || rolls != 0 {
		t.Fatalf("配置图读穿 = %q 到期 %v 掷点 %d 次，want 仍是 Born04_time007 / 21:50:01 / 0 次", v.timeID, v.expire, rolls)
	}
	s.weatherTick(late)
	if rolls != 1 || len(grids()) != 7 || grids()[6] != grid("light_rain", 1796738401) {
		t.Fatalf("time008：掷点 %d 次、换档帧 = %v", rolls, grids())
	}
	// 再读一次：配置图不排轮换（没人在线时到期没换过的那条懒重排对它不生效）。
	if v := s.weatherOf(key, "", late.Add(time.Second)); !v.next.IsZero() || rolls != 1 {
		t.Fatalf("配置图读一次后被排了轮换：next=%v 掷点 %d 次", v.next, rolls)
	}
	// 自动轮换冲不到配置图：排期被拨到过去也不换。
	s.weather.mu.Lock()
	s.weather.scenes[key].next = late.Add(-time.Hour)
	s.weather.mu.Unlock()
	s.weatherTick(late)
	if rolls != 1 || len(grids()) != 7 {
		t.Fatalf("配置图被轮换了：掷点 %d 次、帧 %v", rolls, grids())
	}
	// 没配候选的段有人进场：晴天（不掷）。场景行清掉后重新进场。
	s.weatherForget(key)
	w = s.weatherOf(key, alpha.roleState.Resource, wtAt(1796737600)) // 21:46：time007
	if w.preset.Key != "clear" || w.timeID != "Born04_time007" || rolls != 1 || !w.next.IsZero() {
		t.Fatalf("没配候选的段进场 = %s 时段 %q 掷点 %d 次 next %v，want clear / Born04_time007 / 1 次 / 不排期",
			w.preset.Key, w.timeID, rolls, w.next)
	}
}

// TestWeatherSceneConfigGM 配置图的 GM 面：status 印本段候选与「不轮换」；改间隔不给它排期；
// set 的回执提示到下一个时段界为止。
func TestWeatherSceneConfigGM(t *testing.T) {
	s, pl, _, gm := newGmDebugFixture(t)
	t.Setenv("NINEYIN_DATA_ROOT", writeWeatherTimeTree(t))
	pl.setWeatherSceneForTest("school07")
	key := s.weatherKeyOf(pl)
	// 先让簿里有这个场景（有人查过），再改间隔：各场景重排时它不该被排上。
	s.weatherOf(key, pl.roleState.Resource, time.Now())
	gm("weather", "acct", "auto", "300")
	s.weather.mu.Lock()
	configured, next := s.weather.scenes[key].configured, s.weather.scenes[key].next
	s.weather.mu.Unlock()
	if !configured || !next.IsZero() {
		t.Fatalf("改间隔后配置图 = configured %v next %v，want true / 不排期", configured, next)
	}
	if status := gm("weather", "acct", "status"); !strings.Contains(status, "地图配置候选") || !strings.Contains(status, "本图按地图配置、不轮换") {
		t.Fatalf("status = %q", status)
	}
	if got := gm("weather", "acct", "set", "heavy_rain"); !strings.Contains(got, "到下一个时段界为止") {
		t.Fatalf("set = %q", got)
	}
}
