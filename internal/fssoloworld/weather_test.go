package fssoloworld

// weather_test.go 场景天气（weather.go）：WeatherRec 行帧 / 逐格帧的字节形、
// 随机初值（同场景的人拿到同一档）、切换只发给同场景的人、自动轮换到点才换
// 且没人在线的场景不换、轮换关着固定晴天、GM 命令方言。

import (
	"encoding/binary"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/weatherdata"
)

// weatherFix 三个在线真人：甲乙在场景 alpha、丙在场景 beta；掷点取可拨的序号
// （nil＝恒取末位）。返回服务器与帧捕获。
func weatherFix(t *testing.T) (s *Server, alpha, beta, gamma *Player, frames *[][]byte) {
	t.Helper()
	s, alpha = newCustomTestServer(t)
	frames = captureFrames(t)
	beta = s.Players().AddPlayer(8, 1, "acct-b")
	gamma = s.Players().AddPlayer(9, 1, "acct-c")
	for _, pl := range []*Player{alpha, beta, gamma} {
		pl.State = PlOnline
		pl.setWeatherSceneForTest("SceneAlpha")
	}
	gamma.setWeatherSceneForTest("sceneBETA")
	s.weather.roll = func(n int) int { return n - 1 }
	return s, alpha, beta, gamma, frames
}

// setWeatherSceneForTest 把玩家放进某个场景（roleState 的场景 / 资源——天气键按它现解析，
// 路径优先于资源名，所以路径清掉；npcScene 同步成同一个，别的读取方口径一致）。
func (pl *Player) setWeatherSceneForTest(scene string) {
	pl.npcMu.Lock()
	pl.npcScene = scene
	pl.npcMu.Unlock()
	pl.roleState.Scene, pl.roleState.Resource = "", scene
}

// 切图重入簇里 npcScene 还是旧场景（sceneNPCEnter 在后面才换）：天气键得跟 roleState 走，
// 不读 npcScene——不然重入推的是旧场景的天气行。
func TestWeatherKeyFollowsSwitch(t *testing.T) {
	s, alpha, _, _, _ := weatherFix(t)
	if s.weatherKeyOf(alpha) != "scenealpha" {
		t.Fatalf("进场前的键 = %q", s.weatherKeyOf(alpha))
	}
	alpha.roleState.Resource = "SceneBeta" // 切图在途：npcScene 仍是 SceneAlpha
	if s.weatherKeyOf(alpha) != "scenebeta" {
		t.Fatalf("天气键应跟 roleState 走，不读 npcScene: %q", s.weatherKeyOf(alpha))
	}
}

// weatherRecordFrames 已捕获帧里 WeatherRec 的行加 / 逐格帧（按序；其余丢弃）。
func weatherRecordFrames(t *testing.T, frames [][]byte) (adds [][]byte, grids [][]byte) {
	t.Helper()
	want := clientdata.MustRecordIndexByName("WeatherRec")
	for _, f := range frames {
		if len(f) >= 16 && (f[0] == 0x11 || f[0] == 0x13) && binary.LittleEndian.Uint16(f[10:]) == want {
			if f[0] == 0x11 {
				adds = append(adds, f)
			} else {
				grids = append(grids, f)
			}
		}
	}
	return adds, grids
}

// weatherColumnTypes WeatherRec 的官方列型（[3 3 4 7 7 4 2]）。
func weatherColumnTypes(t *testing.T) []byte {
	t.Helper()
	schema, ok := clientdata.RecordSchemaByName("WeatherRec")
	if !ok {
		t.Fatal("官方记录表里没有 WeatherRec")
	}
	return schema.ColumnTypes
}

// decodeWeatherRow 0x11 行帧 →（target, obj, own, 行号, 七格按 schema 解码）。
func decodeWeatherRow(t *testing.T, f []byte) (target byte, obj, own uint32, row uint16, cells []string) {
	t.Helper()
	types := weatherColumnTypes(t)
	target, obj, own, row = f[1], binary.LittleEndian.Uint32(f[2:]), binary.LittleEndian.Uint32(f[6:]), binary.LittleEndian.Uint16(f[12:])
	if binary.LittleEndian.Uint16(f[14:]) != 1 {
		t.Fatalf("行数 = %d，want 1", binary.LittleEndian.Uint16(f[14:]))
	}
	off := 16
	for _, col := range types {
		switch col {
		case 3:
			cells = append(cells, "i:"+itoa(int(int32(binary.LittleEndian.Uint32(f[off:])))))
			off += 4
		case 2:
			cells = append(cells, "w:"+itoa(int(binary.LittleEndian.Uint16(f[off:]))))
			off += 2
		case 4:
			cells = append(cells, "I:"+strconv.FormatInt(int64(binary.LittleEndian.Uint64(f[off:])), 10))
			off += 8
		case 7:
			n := int(binary.LittleEndian.Uint32(f[off:]))
			cells = append(cells, "s:"+string(f[off+4:off+4+n-1]))
			off += 4 + n
		default:
			t.Fatalf("列型 %d 未处理", col)
		}
	}
	if off != len(f) {
		t.Fatalf("行帧长度 %d，解到 %d", len(f), off)
	}
	return
}

// decodeWeatherGrid 0x13 逐格帧 →（target, obj, own, 格数, 行号, 逐格 列:值）。
func decodeWeatherGrid(t *testing.T, f []byte) (target byte, obj, own uint32, count, row uint16, cells []string) {
	t.Helper()
	types := weatherColumnTypes(t)
	target, obj, own = f[1], binary.LittleEndian.Uint32(f[2:]), binary.LittleEndian.Uint32(f[6:])
	count, row = binary.LittleEndian.Uint16(f[12:]), binary.LittleEndian.Uint16(f[14:])
	off := 16
	for i := 0; i < int(count); i++ {
		col := int(f[off])
		off++
		switch types[col] {
		case 3:
			cells = append(cells, itoa(col)+":"+"i"+itoa(int(binary.LittleEndian.Uint32(f[off:]))))
			off += 4
		case 2:
			cells = append(cells, itoa(col)+":"+"w"+itoa(int(binary.LittleEndian.Uint16(f[off:]))))
			off += 2
		case 4:
			cells = append(cells, itoa(col)+":"+"I"+strconv.FormatInt(int64(binary.LittleEndian.Uint64(f[off:])), 10))
			off += 8
		case 7:
			n := int(binary.LittleEndian.Uint32(f[off:]))
			cells = append(cells, itoa(col)+":"+"s"+string(f[off+4:off+4+n-1]))
			off += 4 + n
		default:
			t.Fatalf("列型 %d 未处理", types[col])
		}
	}
	if off != len(f) {
		t.Fatalf("逐格帧长度 %d，解到 %d", len(f), off)
	}
	return
}

// TestWeatherRowFrameShape 行帧：全局域（target 2、obj/own 0）、行 0、七格与参考服
// sceneWeatherState.cells 同值。
func TestWeatherRowFrameShape(t *testing.T) {
	w := sceneWeather{preset: weatherdata.Preset{Key: "k", TXID: "heavy_rain,heavy_lightning", Type: 3}, timeID: "Heavy_rain_001"}
	f, err := weatherAddFrame(w)
	if err != nil {
		t.Fatal(err)
	}
	target, obj, own, row, cells := decodeWeatherRow(t, f)
	if f[0] != 0x11 || target != 2 || obj != 0 || own != 0 || row != 0 {
		t.Fatalf("头 = %x target=%d obj=%d own=%d row=%d", f[:16], target, obj, own, row)
	}
	// 官方表列型 [3 3 4 7 7 4 2]：第 3 列是 int64（参考服自己的表记成 int——
	// 本仓按官方 0x0A 表写 8 字节）。
	want := []string{"i:-1", "i:0", "I:0", "s:Heavy_rain_001", "s:heavy_rain,heavy_lightning", "I:0", "w:3"}
	if strings.Join(cells, " ") != strings.Join(want, " ") {
		t.Fatalf("格 = %v\nwant %v", cells, want)
	}
	// 逐格帧：行 0 的时段 / 特效 / 到期 / 类型四格。
	g, err := weatherGridFrame(w)
	if err != nil {
		t.Fatal(err)
	}
	gtarget, gobj, gown, count, grow, gcells := decodeWeatherGrid(t, g)
	if g[0] != 0x13 || gtarget != 2 || gobj != 0 || gown != 0 || count != 4 || grow != 0 {
		t.Fatalf("头 = %x target=%d obj=%d own=%d count=%d row=%d", g[:16], gtarget, gobj, gown, count, grow)
	}
	if strings.Join(gcells, " ") != "3:sHeavy_rain_001 4:sheavy_rain,heavy_lightning 5:I0 6:w3" {
		t.Fatalf("逐格 = %v", gcells)
	}
	// 晴天也带时段（首参为空的更新客户端会忽略）。
	clear, _ := weatherAddFrame(sceneWeather{preset: weatherdata.Clear(), timeID: weatherDayTimeID})
	if _, _, _, _, cc := decodeWeatherRow(t, clear); cc[3] != "s:Born04_time006" || cc[4] != "s:" || cc[6] != "w:0" {
		t.Fatalf("晴天格 = %v", cc)
	}
}

// TestWeatherEnterRandomInitial 随机初值：场景第一次有人进场掷一档（掷点取末位
// ＝大雪），同场景后来的人拿到同一档；另一个场景各掷各的；每人一帧行加。
func TestWeatherEnterRandomInitial(t *testing.T) {
	s, alpha, beta, gamma, frames := weatherFix(t)
	s.weather.mu.Lock()
	s.weather.auto = 10 * time.Minute
	s.weather.mu.Unlock()
	picks := 0
	s.weather.roll = func(n int) int { picks++; return n - 1 }

	if n := s.weatherEnterPush(alpha); n != 1 {
		t.Fatalf("甲 进场帧数 = %d", n)
	}
	if n := s.weatherEnterPush(beta); n != 1 {
		t.Fatalf("乙 进场帧数 = %d", n)
	}
	if n := s.weatherEnterPush(gamma); n != 1 {
		t.Fatalf("丙 进场帧数 = %d", n)
	}
	adds, _ := weatherRecordFrames(t, *frames)
	if len(adds) != 3 {
		t.Fatalf("行加帧 %d，want 3", len(adds))
	}
	_, _, _, _, a := decodeWeatherRow(t, adds[0])
	_, _, _, _, b := decodeWeatherRow(t, adds[1])
	_, _, _, _, c := decodeWeatherRow(t, adds[2])
	if strings.Join(a, " ") != strings.Join(b, " ") {
		t.Fatalf("同场景两人拿到的不同：\n%v\n%v", a, b)
	}
	// 掷点取末位＝大雪（type 6、tq906）；每进场一次只掷初值一次（同场景第二
	// 个人不再掷）＋每个新场景排期一次。
	// 特效 / 类型 / 时段都是表里 tq906 节的真值（不是节名）。
	if a[6] != "w:6" || a[4] != "s:heavy_snow,heavy_smoke/middling_snow,middling_smoke" || a[3] != "s:Heavy_snow_001" {
		t.Fatalf("甲 = %v", a)
	}
	if strings.Join(c, " ") != strings.Join(a, " ") {
		t.Fatalf("两个场景各掷各的：丙 %v", c)
	}
	// 掷点次数：alpha 初值 1＋beta 场景初值 1（同场景第二个人不再掷；排期是固定
	// 间隔，不掷点）。
	if picks != 2 {
		t.Fatalf("掷点次数 = %d", picks)
	}
}

// TestWeatherSetOnlyReachesSameScene 切换：同场景两人各一帧逐格写，别的场景零帧；
// 带 Para 的档换时段，不带的沿用。
func TestWeatherSetOnlyReachesSameScene(t *testing.T) {
	s, _, _, _, frames := weatherFix(t)
	heavy, _ := s.weatherCatalogOf().Lookup("heavy_rain")
	if sent := s.setSceneWeather("SCENEALPHA", heavy, "test"); sent != 2 {
		t.Fatalf("送达 %d，want 2", sent)
	}
	_, grids := weatherRecordFrames(t, *frames)
	if len(grids) != 2 {
		t.Fatalf("逐格帧 %d，want 2", len(grids))
	}
	for _, g := range grids {
		_, _, _, _, _, cells := decodeWeatherGrid(t, g)
		if strings.Join(cells, " ") != "3:sHeavy_rain_001 4:sheavy_rain,heavy_lightning,heavy_smoke 5:I0 6:w3" {
			t.Fatalf("逐格 = %v", cells)
		}
	}
	if w := s.weatherOf("scenealpha", "", time.Now()); w.preset.Key != "heavy_rain" || w.timeID != "Heavy_rain_001" {
		t.Fatalf("alpha = %+v", w)
	}
	// 丙（beta 场景）零帧；beta 仍是初值（掷点末位＝大雪）。
	if w := s.weatherOf("scenebeta", "", time.Now()); w.preset.Key != "heavy_snow" {
		t.Fatalf("beta 被动了 = %+v", w)
	}
	// 切回晴天：不带 Para，时段沿用 Heavy_rain_001。
	*frames = nil
	if sent := s.setSceneWeather("scenealpha", weatherdata.Clear(), "test"); sent != 2 {
		t.Fatalf("送达 %d，want 2", sent)
	}
	if w := s.weatherOf("sceneALPHA", "", time.Now()); w.preset.Type != 0 || w.preset.TXID != "" || w.timeID != "Heavy_rain_001" {
		t.Fatalf("alpha 晴天 = %+v", w)
	}
}

// TestWeatherAutoTick 随机轮换：到点前不换；到点且有人在线换一档（不与当前档
// 重复）并下发；没人在线的场景到点不换，等有人进场后从进场时刻重新排期。
func TestWeatherAutoTick(t *testing.T) {
	s, _, _, _, frames := weatherFix(t)
	s.weather.mu.Lock()
	s.weather.auto = time.Minute
	s.weather.mu.Unlock()
	t0 := time.Now()
	first := s.weatherOf("scenealpha", "", t0)
	if first.preset.Key != "heavy_snow" || !first.next.Equal(t0.Add(time.Minute)) {
		t.Fatalf("初值 = %s next=%v（want %v）", first.preset.Key, first.next, t0.Add(time.Minute))
	}
	if beta := s.weatherOf("scenebeta", "", t0); beta.preset.Key != "heavy_snow" {
		t.Fatalf("beta 初值 = %s", beta.preset.Key)
	}
	s.weatherTick(t0.Add(59 * time.Second))
	if _, grids := weatherRecordFrames(t, *frames); len(grids) != 0 {
		t.Fatalf("没到点就换了：%d 帧", len(grids))
	}
	s.weatherTick(t0.Add(61 * time.Second))
	_, grids := weatherRecordFrames(t, *frames)
	if len(grids) != 3 {
		t.Fatalf("到点换天逐格帧 %d，want 3（甲乙＋丙）", len(grids))
	}
	second := s.weatherOf("scenealpha", "", time.Now())
	if second.preset.Key != "medium_snow" || second.preset.Key == first.preset.Key {
		t.Fatalf("换天后 = %s（want medium_snow）", second.preset.Key)
	}
	// beta 场景（丙在场）同一拍也到点：各换各的。
	if w := s.weatherOf("scenebeta", "", time.Now()); w.preset.Key != "medium_snow" {
		t.Fatalf("beta = %s", w.preset.Key)
	}

	// 没人在线的场景：到点不换；之后有人进场，从进场时刻重新排期（不会一进场
	// 就撞上换天）。
	*frames = nil
	solo := s.Players().AddPlayer(10, 1, "acct-d")
	solo.State = PlOnline
	solo.setWeatherSceneForTest("SceneGamma")
	t1 := time.Now()
	s.weatherEnterPush(solo)
	gamma := s.weatherOf("scenegamma", "", t1)
	solo.State = PlOffline
	s.weatherTick(t1.Add(3 * time.Minute)) // 周期 60 秒，早已到点
	// 进场那一帧落簿的时间是 weatherEnterPush 自己取的 now，与 t1 隔着一次目录读；
	// 「没被换过」看的是这一行还是进场时那一行（档与落簿时刻都没动）。
	if w := s.weatherOf("scenegamma", "", t1.Add(3*time.Minute)); w.preset.Key != gamma.preset.Key || !w.changedAt.Equal(gamma.changedAt) {
		t.Fatalf("没人在线的场景被换了：%+v（进场时 %+v）", w, gamma)
	}
	solo.State = PlOnline
	after := s.weatherOf("scenegamma", "", t1.Add(3*time.Minute))
	if !after.next.After(t1.Add(3 * time.Minute)) {
		t.Fatalf("进场后没重新排期：next=%v", after.next)
	}
	// 这一拍 alpha（两人）/ beta（一人）照常到点换天（它们的排期按真实时钟），gamma
	// 的那个没到点：只有 3 帧、没有第 4 帧。
	*frames = nil
	s.weatherTick(after.next.Add(-time.Second))
	if _, grids := weatherRecordFrames(t, *frames); len(grids) != 3 {
		t.Fatalf("到点换天 3 帧（alpha 2＋beta 1）、gamma 排期没到不换：实得 %d 帧", len(grids))
	}
}

// TestWeatherSceneKeys 批量场景键（频道投递 / 天气轮换按它比对全部玩家）与逐人
// weatherKeyOf 同值；副本实例带实例号；没上线的不在表里。
func TestWeatherSceneKeys(t *testing.T) {
	s, alpha, beta, gamma, _ := weatherFix(t)
	solo := s.Players().AddPlayer(10, 1, "acct-d")
	solo.State = PlOnline
	solo.setWeatherSceneForTest("SceneGamma")
	off := s.Players().AddPlayer(11, 1, "acct-e")
	off.setWeatherSceneForTest("SceneAlpha") // 没上线
	keys := s.weatherSceneKeys()
	if len(keys) != 4 {
		t.Fatalf("表里 %d 人，want 4", len(keys))
	}
	for _, pl := range []*Player{alpha, beta, gamma, solo} {
		if keys[pl] != s.weatherKeyOf(pl) || keys[pl] == "" {
			t.Fatalf("批量 %q ≠ 逐人 %q", keys[pl], s.weatherKeyOf(pl))
		}
	}
	if _, ok := keys[off]; ok {
		t.Fatal("没上线的不该在表里")
	}
	// solo 进了 SceneGamma 的 7 号副本实例：键带实例号，批量与逐人仍然同值。
	solo.cloneInst = &cloneInstance{no: 7, resource: "SceneGamma"}
	if keys = s.weatherSceneKeys(); keys[solo] != s.weatherKeyOf(solo) || keys[solo] != sceneKeyOf("scenegamma", 7) {
		t.Fatalf("副本实例键 = %q（逐人 %q，want %q）", keys[solo], s.weatherKeyOf(solo), sceneKeyOf("scenegamma", 7))
	}
	if keys[gamma] != "scenebeta" {
		t.Fatalf("世界场景键 = %q", keys[gamma])
	}
}

// TestWeatherAutoOff 轮换关着：初值固定晴天、tick 零动作；GM 照常能切。
func TestWeatherAutoOff(t *testing.T) {
	s, alpha, _, _, frames := weatherFix(t)
	s.weather.mu.Lock()
	s.weather.auto = 0
	s.weather.mu.Unlock()
	s.weatherEnterPush(alpha)
	adds, _ := weatherRecordFrames(t, *frames)
	if len(adds) != 1 {
		t.Fatalf("行加帧 %d", len(adds))
	}
	_, _, _, _, cells := decodeWeatherRow(t, adds[0])
	if cells[4] != "s:" || cells[6] != "w:0" || cells[3] != "s:Born04_time006" {
		t.Fatalf("关着轮换的初值 = %v", cells)
	}
	s.weatherTick(time.Now().Add(time.Hour))
	if _, grids := weatherRecordFrames(t, *frames); len(grids) != 0 {
		t.Fatalf("关着轮换还在换：%d 帧", len(grids))
	}
	s.setSceneWeather("scenealpha", weatherdata.Clear(), "test")
	if w := s.weatherOf("scenealpha", "", time.Now()); !w.next.IsZero() {
		t.Fatalf("关着轮换却排了期：%v", w.next)
	}
}

// TestWeatherGMCommand GM 方言：status / list / 切档 / roll / auto。
func TestWeatherGMCommand(t *testing.T) {
	s, pl, _, gm := newGmDebugFixture(t)
	pl.setWeatherSceneForTest("SceneAlpha")
	s.weather.mu.Lock()
	s.weather.auto = 0
	s.weather.mu.Unlock()
	status := gm("weather", "acct", "status")
	if !strings.Contains(status, "scene=scenealpha") || !strings.Contains(status, "自动轮换 关") {
		t.Fatalf("status = %q", status)
	}
	if got := gm("weather", "acct", "set", "heavy_rain"); !strings.Contains(got, "heavy_rain") || !strings.Contains(got, "送达 1 人") {
		t.Fatalf("set = %q", got)
	}
	// pl 自己在场景里：切换送达 1 人。
	if got := gm("weather", "acct", "heavy_snow"); !strings.Contains(got, "送达 1 人") {
		t.Fatalf("切档 = %q", got)
	}
	if w := s.weatherOf("scenealpha", "", time.Now()); w.preset.Key != "heavy_snow" {
		t.Fatalf("切档后 = %s", w.preset.Key)
	}
	if got := gm("weather", "acct", "no-such-weather"); !strings.Contains(got, "unknown key") {
		t.Fatalf("未知键 = %q", got)
	}
	if got := gm("weather", "acct", "list"); !strings.Contains(got, "light_rain") || !strings.Contains(got, "clear") {
		t.Fatalf("list = %q", got)
	}
	// 改间隔：先排到 300 秒后（auto 300 → roll 一次，场景排期在 300 秒后），再改成 120——
	// 各场景从现在起按新间隔重排（固定间隔，不抖动）；只改数值不重排的话下次轮换还停在 300 秒后。
	// 掷点取末位（避开当前的大雪 → 中雪），下面那次 roll 取 0 仍落在晴天。
	gm("weather", "acct", "auto", "300")
	s.weather.roll = func(n int) int { return n - 1 }
	gm("weather", "acct", "roll")
	if got := gm("weather", "acct", "auto", "120"); !strings.Contains(got, "每 120s 换一次") {
		t.Fatalf("auto = %q", got)
	}
	s.weather.mu.Lock()
	auto := s.weather.auto
	s.weather.mu.Unlock()
	if auto != 120*time.Second {
		t.Fatalf("auto = %v", auto)
	}
	// 改间隔后各场景从现在起重排：下次轮换 ≈ 现在＋120 秒（固定间隔，不抖动）。
	next := s.weatherOf("scenealpha", "", time.Now()).next
	if !next.After(time.Now().Add(119*time.Second)) || !next.Before(time.Now().Add(121*time.Second)) {
		t.Fatalf("改间隔后没按新间隔重排：next=%v", next)
	}
	s.weather.roll = func(n int) int { return 0 }
	if got := gm("weather", "acct", "roll"); !strings.Contains(got, "clear") {
		t.Fatalf("roll = %q", got)
	}
	if got := gm("weather", "acct", "auto", "off"); !strings.Contains(got, "off") {
		t.Fatalf("auto off = %q", got)
	}
	s.weather.mu.Lock()
	auto = s.weather.auto
	s.weather.mu.Unlock()
	if auto != 0 {
		t.Fatalf("auto off 后 = %v", auto)
	}
	if got := gm("weather", "acct", "auto", "0"); !strings.Contains(got, "bad seconds") && !strings.Contains(got, "off") {
		t.Fatalf("auto 0 = %q", got)
	}
}

// TestWeatherAutoFromEnv 轮换周期的缺省与 env 开关：缺省半小时一次（用户 2026-12-10）。
func TestWeatherAutoFromEnv(t *testing.T) {
	if weatherAutoDefault != 30*60 {
		t.Fatalf("缺省周期 = %ds，want 1800（半小时一次）", weatherAutoDefault)
	}
	t.Setenv(weatherAutoEnv, "")
	if d := weatherAutoFromEnv(); d != weatherAutoDefault*time.Second {
		t.Fatalf("缺省 = %v", d)
	}
	t.Setenv(weatherAutoEnv, "off")
	if d := weatherAutoFromEnv(); d != 0 {
		t.Fatalf("off = %v", d)
	}
	t.Setenv(weatherAutoEnv, "0")
	if d := weatherAutoFromEnv(); d != 0 {
		t.Fatalf("0 = %v", d)
	}
	t.Setenv(weatherAutoEnv, "90")
	if d := weatherAutoFromEnv(); d != 90*time.Second {
		t.Fatalf("90 = %v", d)
	}
	t.Setenv(weatherAutoEnv, "999999999")
	if d := weatherAutoFromEnv(); d != weatherAutoMax*time.Second {
		t.Fatalf("超上限 = %v", d)
	}
}
