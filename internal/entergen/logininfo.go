package entergen

// 登录信息帧簇（b-line official_login_align.go 移植）：
// 0.1s 位 m366/m623/m655 + 就绪位 m586/m52/m2/m607 + m169 buff/m416/m294。
// 位置：0x0A 记录表后、进场前（m366 族）；ClientReady 后（m607 族）。

import (
	"fmt"
	"time"
)

// 官方消息号（lua64 client_custom_define.lua / 抓包实证）。
const (
	MsgServerTime     = 52  // [1, unix 秒]
	MsgClientIP       = 366 // [客户端 IP]
	MsgServerInfo     = 623 // [0,0,3]
	MsgAccountCard    = 607 // [账号, 角色名]
	MsgServerIdentity = 655 // [sid,sid,服务器名,sid,账号,账号 ID]
	MsgStatePushHead  = 586 // [5]
	MsgBuff           = 169 // [buff 名, obj]
	MsgTimeSync       = 294 // 对钟应答
	MsgServerTimeNow  = 52
	MsgServerAsynTime = 2 // custom_asyn_time(i64 FILETIME 毫秒)：官服在就绪簇 m24 后 m607 前
)

// fileTimeEpochOffsetMs 1601-01-01 相对 1970-01-01 的毫秒差。
const fileTimeEpochOffsetMs = int64(11644473600000)

// excelEpochDays OLE / Excel 日期序列的纪元 1899-12-30 距 1970-01-01 的天数（m294 尾值）。
const excelEpochDays = 25569

// buffGroupFlag101 公共 buff 组标志（BufferGroupPublicRec 同域，永久）。
const buffGroupFlag101 = "buff_group_flag_101"

// MsgWeatherSky m496 on_weather_sky；子令 2＝场景时间 / 天气（下面的 SceneTime）。
const MsgWeatherSky = 496

// SceneTime m496 [2, 年, 月, 日, 时辰, 分, 时段TTID, 本时段剩余秒, ","]：切图重入 / 老号登录
// 进普通场景时告知游戏历（官服「队伍.pcapng」「时间与马车跨场景.pcapng」的就绪簇，m52 前 9 帧；
// 历法在 internal/weatherdata gametime.go）。第 2 格是月份、不是天气类型：客户端 SetGameTime
// 把它存进 GetGameMonth 的字段，官服 13 条样本都是按历法算出来的月（12-08 发 4、12-17 发 11）。
type SceneTime struct {
	Year, Month       int32
	Day, Hour, Minute int32
	TTID              string
	SecondsLeft       int32
}

// SceneTimeFrame m496 子令 2。末位 "," 是空的特效表（官服样本恒为它）。
func SceneTimeFrame(st SceneTime) ([]byte, error) {
	return CustomMessageFrame(MsgWeatherSky, CustomInt(2), CustomInt(st.Year), CustomInt(st.Month), CustomInt(st.Day),
		CustomInt(st.Hour), CustomInt(st.Minute), CustomString(st.TTID), CustomInt(st.SecondsLeft), CustomString(","))
}

// LoginInfoFrames 0.1s 位帧簇（表后、进场前）：m366/m623/m655。
func LoginInfoFrames(ctx Context) ([][]byte, error) {
	frames := make([][]byte, 0, 3)
	ipFrame, err := CustomMessageFrame(MsgClientIP, CustomString(ctx.Session.ClientIP))
	if err != nil {
		return nil, err
	}
	frames = append(frames, ipFrame)
	infoFrame, err := CustomMessageFrame(MsgServerInfo, CustomInt(0), CustomInt(0), CustomInt(3))
	if err != nil {
		return nil, err
	}
	frames = append(frames, infoFrame)
	idFrame, err := CustomMessageFrame(MsgServerIdentity,
		CustomInt(ctx.Session.ServerID), CustomInt(ctx.Session.ServerID),
		CustomWideString(ctx.Session.ServerName), CustomInt(ctx.Session.ServerID),
		CustomString(ctx.Session.Account), CustomInt64(ctx.Session.AccountID))
	if err != nil {
		return nil, err
	}
	frames = append(frames, idFrame)
	return frames, nil
}

// ReadyInfoFrames 就绪位帧簇（ClientReady 后首拍）：[m496] → m586 → m52 → m2 → [m607]。
// 官服序（「队伍.pcapng」7073 线登录簇与切图重入簇、「时间与马车跨场景.pcapng」7074 线两次
// 进场一致）：m586 → … → m52 → … → m100 → m2；m607 紧跟在 m2 之后、只有登录簇发
// （withCard），切图重入簇没有它。ctx.SceneTime 有值时再在最前排一帧 m496（切图重入 /
// 老号登录进普通场景）。m2 是倒计时窗的时间基准（A13——官服在 m24 后 m607 前）。
func ReadyInfoFrames(ctx Context, now time.Time, withCard bool) ([][]byte, error) {
	frames := make([][]byte, 0, 5)
	if ctx.SceneTime != nil {
		skyFrame, err := SceneTimeFrame(*ctx.SceneTime)
		if err != nil {
			return nil, err
		}
		frames = append(frames, skyFrame)
	}
	headFrame, err := CustomMessageFrame(MsgStatePushHead, CustomInt(5))
	if err != nil {
		return nil, err
	}
	frames = append(frames, headFrame)
	timeFrame, err := CustomMessageFrame(MsgServerTime, CustomInt(1), CustomInt64(now.Unix()))
	if err != nil {
		return nil, err
	}
	frames = append(frames, timeFrame)
	asynFrame, err := ServerAsynTimeFrame(now)
	if err != nil {
		return nil, err
	}
	frames = append(frames, asynFrame)
	if !withCard {
		return frames, nil
	}
	cardFrame, err := CustomMessageFrame(MsgAccountCard,
		CustomString(ctx.Session.Account), CustomWideString(ctx.RoleName))
	if err != nil {
		return nil, err
	}
	return append(frames, cardFrame), nil
}

// LoginBuffFrames 登录期 m169 buff（两值方言）：组标志 + 装备内功可见 buff +
// 身上跨登录保留的 buff（State.Buffs，设计书 §4.3；切图重入同样整段重演）。
func LoginBuffFrames(ctx Context) ([][]byte, error) {
	names := []string{buffGroupFlag101}
	for i := range ctx.State.NeiGong {
		book := &ctx.State.NeiGong[i]
		if book.ConfigID == ctx.State.CurNeiGong && book.BuffID != "" {
			names = append(names, book.BuffID)
			break
		}
	}
	for _, buff := range ctx.State.Buffs {
		if buff.ConfigID != "" {
			names = append(names, buff.ConfigID)
		}
	}
	frames := make([][]byte, 0, len(names))
	for _, name := range names {
		frame, err := CustomMessageFrame(MsgBuff,
			CustomString(name), CustomObject(ctx.Identity.ObjectID, ctx.Identity.OwnerID))
		if err != nil {
			return nil, fmt.Errorf("encode login buff %s: %w", name, err)
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TimeSyncReplyFrame m294 对钟应答：[客户端毫秒回显, 此刻 FILETIME 毫秒, unix 秒, 此刻的
// OLE 日期（天，服务器本地时区）]。官服对 C2S m924 每条必答（「时间与马车跨场景.pcapng」
// 7074 线每秒一对：1797514125 → 46373.89496527778＝21:28:45，每秒 +1/86400）；此前尾值发的是
// 外服样本的常量。客户端 MessageDelay 的服务器时间只靠这条对表——游戏时钟每秒取它算年月日
// 时分，不应答就一直停在 0。
func TimeSyncReplyFrame(clientMs int64, now time.Time) ([]byte, error) {
	_, offset := now.Zone()
	return CustomMessageFrame(MsgTimeSync,
		CustomInt64(clientMs),
		CustomInt64(now.UnixMilli()+fileTimeEpochOffsetMs),
		CustomInt64(now.Unix()),
		CustomFloat64(float64(now.Unix()+int64(offset))/86400+excelEpochDays),
	)
}
