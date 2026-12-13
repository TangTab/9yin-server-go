package fssoloworld

// stance_resolve_test.go 架招的分类与后续 buff 的解析（以招式描述为准，stance.go 文件头）：三类
// 怎么分、后续 buff 怎么点出来（点名 / 计数 / 对得上 / 同名）、挂给谁、解析不出的原因；以及格挡
// 成功后按解析结果挂的几条线路。文案是真实 string_buff_desc.idres / string_skill_desc.idres 的原行
// （2026-12-13 部署根）——仓内 testdata 没有文案表，经 stanceTextsOverride 喂进去。

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// stanceClassIDres 真实文案表的原行：buff 的显示名（buf_…=名字）与招式描述（desc_招式_层=…）。
const stanceClassIDres = `buf_CS_bg_wch01=悬衡揣物
buf_CS_bg_wch01_quan=权
buf_CS_bg_wch01_wuchang=无常衡
buf_CS_bg_wch01_yin=应
buf_CS_by_gxcj04=反守为攻
buf_CS_by_xyjj03=逆
buf_CS_cf_yjqf07=壮怀激烈
buf_CS_cf_yjqf07_01=壮怀激烈
buf_CS_cf_yjqf07_hide=精忠
buf_CS_dh_txxhjp05=三日射谷
buf_CS_dm_qys06=虚怀若谷
buf_CS_dm_qys06_hide=虚怀若谷
buf_CS_em_yxc04=仙人指路
buf_CS_em_yxc04_01=虚弱
buf_CS_gb_lhz05=借花献佛
buf_CS_gb_lhz05_01=借花献佛
buf_CS_jh_bgd08=山劲
buf_CS_jh_cyjf03=离火真气
buf_CS_jh_dl03=凝神混元
buf_CS_jh_dl03_01=凝神
buf_CS_jh_dl03_02=凝神混元
buf_CS_jh_dpgx05=邪灭四方
buf_CS_jh_dpgx05_01=邪灭四方
buf_CS_jh_jgjf04=戴九履一
buf_CS_jh_jgjf04_1=遁甲
buf_CS_jh_jgjf04_2=伏吟
buf_CS_jh_jsz08=九思
buf_CS_jh_liusha06=一毛不拔
buf_CS_jh_liusha06_01=一毛不拔
buf_CS_jh_mmqfj04=九五二七
buf_CS_jh_mmqfj04_1=九五二七（计次）
buf_CS_jh_mmqfj04_2=愤怒的小强
buf_CS_jh_mqc07=榴花妖
buf_CS_jh_mqc07_1=魅泣刺计次
buf_CS_jh_mqc07_2=榴花妖
buf_CS_jh_pjjt04=龙虎身
buf_CS_jh_pjjt04_1=龙威
buf_CS_jh_pjjt04_2=龙威虎震
buf_CS_jh_sxjj05=雨无间
buf_CS_jh_sxjj05_01=无间
buf_CS_jh_sxjj05_02=昏迷
buf_CS_jh_whjf05=盘花易绾
buf_CS_jh_whjf05_1=锦阵花营（计次）
buf_CS_jh_whjf05_2=易绾
buf_CS_jh_yss08=双煞登极
buf_CS_jh_yss08_b=白煞
buf_CS_jh_yss08_q=青煞
buf_CS_sl_lhq04=垂眉
buf_CS_tls_xycd06=不虚不实
buf_CS_tls_xycd06_1=不虚不实
buf_CS_wqb_gmfs04=四面楚歌
buf_CS_wqb_gmfs04_01=四面楚歌计数
desc_buf_CS_jh_sxjj05_02_1=<font color="#f9fc00">昏迷</font>
desc_CS_bg_wch01_1=衡悬乾坤静，杆微胜负分。格挡成功时：<br>若自身当前气血百分比低于攻击目标，则获得一层<font color="#FFAE00">“权”</font>：每层使自身外功命中率提高3%，最多叠加5层，持续10秒<br>若自身当前气血百分比不小于攻击目标，则获得一层<font color="#FFAE00">“应”</font>：每层使无常衡招式伤害提高3%，最多叠加5层，持续10秒<br>每次成功格挡，均有概率进入持续5秒的<font color="#FFAE00">“无常衡”</font>状态:每1.5秒获得随机一个<font color="#FFAE00">“权”</font>或<font color="#FFAE00">“应”</font>状态（30秒内只能触发一次“无常衡”，升级可降低调息时间及缩短获取间隔）
desc_CS_by_gxcj04_1=陌上清歌最可听，谁知此是断肠声，使自身进入<font color="#FFAE00">“反守为攻”</font>状态：处于招架状态被敌人攻击时，可拆解敌招，并反击敌人，状态可持续5秒。<br>（防反招式，对霸体无效，可被虚招克制）
desc_CS_by_xyjj03_1=佯守待机，争而不抗，招架成功10次后：<br>逆袭突刺，反守为攻，自动反击周围敌人，将其<font color="#f9fc00">击退</font>并造成伤害。<br>（反击时出招过程为<font color="#f9fc00">黄霸体</font>状态）
desc_CS_cf_yjqf07_1=抬望眼，仰天长啸，壮怀激烈。提枪邀敌，豪气冲天，成功招架敌人暴击，自身获得<font color="#FFAE00">“壮怀激烈”</font>状态：受到伤害降低20%，持续3秒。此状态25秒内只能获得一次。<br>成功招架时，额外获得一层<font color="#FFAE00">“精忠”</font>效果：<font color="#f9fc00">【寒金鸣夜】</font>每击可消耗一层获得短暂<font color="#f9fc00">黄霸体</font>效果（激活此效果需与<font color="#FFAE00">巫墟宗派深处山鬼地窟的巫莎琪（77,-124）</font>咨询获取<font color="#FFAE00">“筋经蜕武"效果</font>方可生效）
desc_CS_dh_txxhjp05_1=润于枯渎，三日射谷，招架成功时，有20%几率给攻击者添加<font color="#FFAE00">“太玄”</font>状态，可叠加3层，持续30秒。
desc_CS_dm_qys06_1=戒庄严故，能生一切佛法义利，胸若虚怀。招架攻击后给敌人添加<font color="#FFAE00">“虚怀若谷”</font>状态，此状态可叠加，叠加到10层后清除此状态并消减对手5点怒气值。
desc_CS_em_yxc04_1=防御架势，招架时以柔绵化劲方式，使攻击之敌体魄降低（降低20体魄持续15s）。
desc_CS_gb_lhz05_1=防御架势，每次成功招架后，可化解对方之力转为<font color="#FFAE00">“莲花真气”</font>储存起来，最多可叠加3层。<br><br>同时激活全部<font color="#f9fc00">【霸绝】</font>及<font color="#f9fc00">【逐犬】</font>武技则招式调息时间提高至30秒，招式使用后的12秒内每秒源源不断的提供<font color="#FFAE00">“莲花真气”</font>效果(需在战斗中)。
desc_CS_jh_bgd08_1=艮为山，艮以止之，招架成功后，<br>为自己添加<font color="#FF3030">“山”</font>：提升自身20%外功防御，持续8秒。
desc_CS_jh_cyjf03_1=残阳架势，凝聚“<font color="#FFAE00">残阳剑气</font>”护身：成功招架时，传递三道“<font color="#FFAE00">离火真气</font>”至敌方体内，同时回复自身一丝内力。<br>此招源自<font color="#FFAE00">韩似锦</font>的防御招式。
desc_CS_jh_dl03_1=防御架势，凝神提气。<br/>每次招架成功都可以给攻击者添加1层“<font color="#FFAE00">混元</font>”之气（最多可叠加到6层，持续20秒），当“<font color="#FFAE00">混元</font>”之气结束或者叠加到6层的时候，受到影响的单位会立刻损失一定的气血，“<font color="#FFAE00">混元</font>”之气层数越高伤害也越高；<br/>每次招架成功都可以给自身添加1层“<font color="#FFAE00">凝神</font>”状态（可叠加4次，持续20秒），每层状态有25%的概率在使用销魂幻影掌的时候能将目标击飞。<br/>衍生于幽冥山庄<font color="#FFAE00">古淞</font>的绝活。
desc_CS_jh_dpgx05_1=防守架势，真气萦绕周身，招架成功时：降低目标韧性，使之更容易被暴击。<br>当自身怒气高于60时，下一次出招时不消耗气血。
desc_CS_jh_jgjf04_1=戴九履一，通悖乱逆，招架成功时：<br>自身处于<font color="#f9fc00">天时</font>，则获得<font color="#FFAE00">“遁甲”</font>状态：反弹50%伤害，可叠加5层，受击则移除1层。<br>自身处于<font color="#f9fc00">地利</font>，则获得<font color="#FFAE00">“伏吟”</font>状态：攻击时附加伤害，可叠加5层，攻击则移除1层。<br>当自身不处于天时地利时，招架则可获得1道<font color="#FFAE00">“剑光”</font>，可叠加9层。<br>（招式功力提升，<font color="#FFAE00">伏吟</font>状态附加伤害提升）
desc_CS_jh_jsz08_1=惩忿窒怒，慎思戒患。招架成功时，为攻击者添加<font color="#FFAE00">“九思”</font>状态：<font color="#FFAE00">移动速度</font>降低5%，持续3.5秒，可叠加9层；若敌方存在9层<font color="#FFAE00">“九思”</font>状态，则目标将<font color="#f9fc00">倒地</font>并移除<font color="#FFAE00">“九思”</font>状态。<br>（释放其他套路招式时，将移除<font color="#FFAE00">“忿思难”</font>）
desc_CS_jh_liusha06_1=凝聚内力护住全身，增强防御，每成功招架目标攻击都会令防御更加坚不可摧。<br/>真是深得奸商<font color="#FFAE00">沈义山</font>的真传啊。
desc_CS_jh_mmqfj04_1=九五二七就是我的终身代号，招架成功15次后，<br>自身获得<font color="#FF3030">愤怒的小强</font>状态：使<font color="#f9fc00">【娇花嫩草】</font>出招过程为<font color="#f9fc00">黄霸体</font>状态，且附带<font color="#f9fc00">击倒</font>效果。
desc_CS_jh_mqc07_1=妖艳烘，绿杨带雨垂垂重。格挡成功3次可获得一层<font color="#f9fc00">榴花妖</font>状态：使用套路下<font color="#FFAE00">【掌情绕】【鬓丝磨】【魑魅博】</font>时附带额外效果。状态持续5秒。最多可叠加1层。<br><font color="#FFAE00">【掌情绕】</font>:触发<font color="#FFAE00">‘情绕’</font>的同时使目标<font color="#FFAE00">封招</font>1秒<br><font color="#FFAE00">【鬓丝磨】</font>:额外造成0.3倍伤害<br><font color="#FFAE00">【魑魅博】</font>:每击命中未招架目标可短暂<font color="#FFAE00">剥夺其视野</font>
desc_CS_jh_pjjt04_1=战马若龙虎，腾陵何壮哉。笔垂中宫，给自身添加<font color="#FFAE00">“龙虎身”</font>状态，每次招架成功给自身添加1层<font color="#FFAE00">“龙威”</font>状态，持续10秒，该状态叠加9层后将会移除并触发<font color="#FFAE00">“虎震”</font>效果：将对方<font color="#f9fc00">击退</font>，并使其在7秒内所有防御降低12%。<br><font color="#FFAE00">“龙威”</font>持续时间调整至15秒。且触发<font color="#FFAE00">“虎震”</font>时额外对其添加<font color="#FFAE00">“弃甲投戈”</font>状态：<font color="#f9fc00">缴械</font>，持续3秒。（激活此效果需与<font color="#FFAE00">巫墟宗派深处山鬼地窟的巫莎琪（77,-124）</font>咨询获取<font color="#FFAE00">“筋经蜕武"效果</font>方可生效）
desc_CS_jh_sxjj05_1=拧身旋剑，密雨无间，招架成功，使没有<font color="#FFAE00">“无间”</font>状态的目标获得1层<font color="#FFAE00">“无间”</font>状态，持续12秒；<br>当<font color="#FFAE00">“无间”</font>状态叠加4层时，使目标<font color="#f9fc00">昏迷</font>2秒并清除<font color="#FFAE00">“无间”</font>状态，15秒内将<font color="#FFAE00">“免受无间状态影响”</font>。<br>当目标处于<font color="#FFAE00">“免受无间状态影响”</font>时，被本套路招式攻击将额外受到25点刚伤害（受近身威力和内功威力加成）。
desc_CS_jh_whjf05_1=盘花易绾，愁心难整，脉脉乱如丝，招架成功三次后：<br>给攻击者添加<font color="#FFAE00">“易绾”</font>状态：招式伤害降低3%，持续15秒，可叠加3层。
desc_CS_jh_yss08_1=玄白交缠碎岩甲，毒火焚髓透骨缝。招架成功时，为自身添加<font color="#FFAE00">“白煞”</font>状态：施展【蛇涂吟】套路攻击存在<font color="#FFAE00">“青煞”</font>状态的敌人时，伤害提升8%，持续10秒；同时为敌方添加<font color="#FFAE00">“青煞”</font>状态：攻击存在<font color="#FFAE00">“白煞”</font>状态的敌人时，伤害降低8%，持续10秒。
desc_CS_sl_lhq04_1=防御架势，以雄浑内力恪守丹田，招架时成功给自己添加<font color="#FFAE00">“垂眉”</font>效果：增加自身内外功防御，可叠加5次。<br>使用其他套路技能则清除自身<font color="#FFAE00">弥勒垂眉</font>效果
desc_CS_tls_xycd06_1=虚由实生，实仗虚行，虚实之间，摇摆往复。成功格挡敌方攻击时使其<font color="#FFAE00">“不虚不实”</font>持续10秒：每次出招时流失部分气血。<br>提高招式等级提升伤害
desc_CS_wqb_gmfs04_1=四面楚歌，英勇无畏。召唤大型傀儡护持己身：每次格挡成功时，获得1层<font color="#FFAE00">护持</font>。<br>叠加10层<font color="#FFAE00">护持</font>后,大型傀儡发起反击，<font color="#f9fc00">击退</font>目标并为其添加一层<font color="#FFAE00">雷霆</font>效果：<font color="#FFAE00">减速</font>90%，并在9秒内逐渐恢复。（50秒调息时间，升级招式减少调息时间）`

// stanceClassTexts 把 stanceClassIDres 落成真文件的形态（UTF-8 带 BOM、CRLF），按键扫出 buff
// 文案表与招式文案表。
func stanceClassTexts(t *testing.T) (buffs, skills map[string]*stanceBuffText) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "text.idres")
	raw := strings.ReplaceAll(stanceClassIDres, "\n", "\r\n")
	if err := os.WriteFile(path, append([]byte("\xEF\xBB\xBF"), raw...), 0o644); err != nil {
		t.Fatal(err)
	}
	wantBuffs, wantSkills := map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(stanceClassIDres, "\n") {
		key, _, _ := strings.Cut(line, "=")
		if id, ok := strings.CutPrefix(key, "desc_"); ok {
			wantSkills[id[:strings.LastIndexByte(id, '_')]] = true
		} else {
			wantBuffs[key] = true
		}
	}
	return scanStanceTexts(path, wantBuffs), scanStanceTexts(path, wantSkills)
}

// stanceRulesWith 用给定的文案表出全量规则（换掉取面、丢掉缓存，用例结束复位）。
func stanceRulesWith(t *testing.T, s *Server, buffs, skills map[string]*stanceBuffText) *stanceRules {
	t.Helper()
	prev := stanceTextsOverride
	stanceTextsOverride = func(*skilldata.Catalog) (map[string]*stanceBuffText, map[string]*stanceBuffText) {
		return buffs, skills
	}
	t.Cleanup(func() { stanceTextsOverride = prev })
	resetStanceRules()
	t.Cleanup(resetStanceRules)
	return s.stanceRulesOf()
}

// stanceFollowsText 规则里的后续 buff 清单：buff / buff→攻击者 / buff(计数 X 满 N 层)。
func stanceFollowsText(follows []stanceFollow) string {
	var parts []string
	for _, follow := range follows {
		part := follow.buff
		if follow.counter != "" {
			part += fmt.Sprintf("(计数 %s 满 %d 层)", follow.counter, follow.needs)
		}
		if follow.onAttacker {
			part += "→攻击者"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " ")
}

// stanceBuffList 身上通用 buff 的「ID×层数」清单（不带剩余时间），次序照身上。
func stanceBuffList(f *pvpFixture, pl *Player) string {
	var parts []string
	for _, buff := range f.s.buffsOf(playerHandle(pl)) {
		part := buff.id
		if buff.overlay > 0 {
			part += "×" + strconv.Itoa(max(buff.stacks, 1))
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "|")
}

// stanceRecorded 出招时记下的架势（效果型没有 buff 可看，只认它）。
func stanceRecorded(pl *Player) string {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	return pl.combat.stance
}

// ---- 文案与判读的小件 ----

func TestStanceTriggerAt(t *testing.T) {
	for _, tc := range []struct{ text, trigger string }{ // trigger＝触发词本身；空＝不是触发
		{"招架成功时，给攻击者添加“X”状态", "招架成功"},
		{"处于招架状态被敌人攻击时，可拆解敌招", "招架状"},
		{"格挡敌方攻击时使其“不虚不实”", "格挡敌"},
		{"横刀格挡，借力弹刃", ""},      // 诗词
		{"无视招架拉近敌方", ""},       // 说明里的
		{"未招架时减少10%受到的伤害", ""}, // 未
		{"取消招架则效果消失", ""},      // 取消
	} {
		want := -1
		if tc.trigger != "" {
			want = strings.Index(tc.text, tc.trigger)
		}
		if got := stanceTriggerAt(tc.text); got != want {
			t.Errorf("stanceTriggerAt(%q) = %d, want %d", tc.text, got, want)
		}
	}
}

func TestStanceStrip(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		// 括号注释不属于触发句的本体。
		{"格挡成功时（受影响目标 2 秒内不会重复触发），给攻击者添加“X”状态", "格挡成功时，给攻击者添加“X”状态"},
		// 【招式名】同理；引号内侧的空白去掉（表里常写成「“ 混元 ”之气」），外侧的留着。
		{"每层 “坚冰” 状态【霜雪】减少的受击伤害提高5%", "每层 “坚冰” 状态减少的受击伤害提高5%"},
		{"招架成功时，给攻击者添加1层“ 混元 ”之气", "招架成功时，给攻击者添加1层“混元”之气"},
	} {
		if got := stanceStrip(tc.in); got != tc.want {
			t.Errorf("stanceStrip(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStanceNumber(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"15", 15}, {"0", 0}, {"三", 3}, {"十五", 15}, {"二十三", 23}, {"十", 10}, {"两", 2},
		{"一百", 0}, {"x", 0}, {"", 0},
	} {
		if got := stanceNumber(tc.text); got != tc.want {
			t.Errorf("stanceNumber(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

// TestStanceUnparried 触发句开头「招架 X 攻击」里的 X 是被招架的一方、这句的主语，不是效果的
// 接受者；动词后面跟着指代他的「其 / 之」时才是。
func TestStanceUnparried(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"招架目标攻击都会令防御更加坚不可摧", "招架　　攻击都会令防御更加坚不可摧"},
		{"格挡敌方攻击时使其“不虚不实”", "格挡敌方攻击时使其“不虚不实”"},
		{"招架成功时给攻击者添加X", "招架成功时给攻击者添加X"},
	} {
		if got := stanceUnparried(tc.in); got != tc.want {
			t.Errorf("stanceUnparried(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestStanceOnAttacker 没被点名的后续 buff（靠数据认下的）挂给谁。
func TestStanceOnAttacker(t *testing.T) {
	for _, tc := range []struct {
		note, tail string
		same       bool // 与主 buff 同名（出招人自己的状态）
		want       bool
	}{
		{"一毛不拔：「招架目标攻击都会令防御更加坚不可摧」说的是自己更硬", "招架目标攻击都会令防御更加坚不可摧", true, false},
		{"「攻击无视目标招架减免」里的目标不是给它", "招架成功后，获得状态：攻击无视目标2.5%招架减免，可叠加4层", true, false},
		{"点明了攻击者", "招架成功时给攻击者添加X", false, true},
		{"仙人指路：「攻击之敌」是对方", "招架时以柔绵化劲方式，使攻击之敌体魄降低", false, true},
		{"「对方之力」的对方是被招架的人，不表态 → 给自己", "招架后，可化解对方之力转为“莲花真气”储存起来，最多可叠加3层", false, false},
		{"触发词所在的分句先说", "招架成功后会震酥敌人，同时：提升移动速度", false, true},
	} {
		if got := stanceOnAttacker(tc.tail, tc.same); got != tc.want {
			t.Errorf("%s: stanceOnAttacker(%q, %t) = %t, want %t", tc.note, tc.tail, tc.same, got, tc.want)
		}
	}
}

// ---- 分类与后续 buff ----

// TestStanceClassify 真实描述下的分类与后续 buff（每条对应部署树审计表里的一行）。
func TestStanceClassify(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newStanceFixture(t)
	rules := stanceRulesWith(t, f.s, buffs, skills)
	for _, tc := range []struct {
		main, note string
		kind       stanceKind
		follows    string // 后续 buff 清单（stanceFollowsText）
		via        string // 解析依据
		why        string // 解析不出：原因里要有的一段
	}{
		{"buf_CS_jh_yss08", "双煞登极：一句里两个后续，一个给自己、一个给敌方", stanceState,
			"buf_CS_jh_yss08_b buf_CS_jh_yss08_q→攻击者", "点名", ""},
		{"buf_CS_jh_dl03", "凝神混元：分号后另起一句也算；「混元」对的是「凝神混元」", stanceState,
			"buf_CS_jh_dl03_02→攻击者 buf_CS_jh_dl03_01", "点名", ""},
		{"buf_CS_jh_sxjj05", "雨无间：叠 4 层后的「昏迷」不是每次都给", stanceState, "buf_CS_jh_sxjj05_01→攻击者", "点名", ""},
		{"buf_CS_jh_pjjt04", "龙虎身：出招时进入的「龙虎身」不认，叠 9 层后的「虎震」不认", stanceState,
			"buf_CS_jh_pjjt04_1", "点名", ""},
		{"buf_CS_cf_yjqf07", "壮怀激烈：招架暴击那句带条件，后面不带的「精忠」照给", stanceState,
			"buf_CS_cf_yjqf07_hide", "点名", ""},
		{"buf_CS_dm_qys06", "虚怀若谷：给敌人 → 攻击者", stanceState, "buf_CS_dm_qys06_hide→攻击者", "点名", ""},
		{"buf_CS_tls_xycd06", "不虚不实：「格挡敌方攻击时使其…」的「其」指被招架的人", stanceState,
			"buf_CS_tls_xycd06_1→攻击者", "点名", ""},
		{"buf_CS_jh_mmqfj04", "九五二七：招架 15 次后才给（先叠计次 buff）", stanceState,
			"buf_CS_jh_mmqfj04_2(计数 buf_CS_jh_mmqfj04_1 满 15 层)", "计数+点名", ""},
		{"buf_CS_jh_whjf05", "盘花易绾：招架三次后给攻击者（中文数字）", stanceState,
			"buf_CS_jh_whjf05_2(计数 buf_CS_jh_whjf05_1 满 3 层)→攻击者", "计数+点名", ""},
		{"buf_CS_jh_mqc07", "榴花妖：触发词和状态在同一个分句里", stanceState,
			"buf_CS_jh_mqc07_2(计数 buf_CS_jh_mqc07_1 满 3 层)", "计数+点名", ""},
		{"buf_CS_wqb_gmfs04", "四面楚歌：点名的「护持」不在族里，族里只有计数的那个", stanceState,
			"buf_CS_wqb_gmfs04_01", "计数 buff", ""},
		{"buf_CS_em_yxc04", "仙人指路：没点名、15 秒对得上；「攻击之敌」是对方", stanceState,
			"buf_CS_em_yxc04_01→攻击者", "对得上", ""},
		{"buf_CS_jh_liusha06", "一毛不拔：与主 buff 同名；说的是自己更硬", stanceState, "buf_CS_jh_liusha06_01", "同名", ""},
		{"buf_CS_jh_dpgx05", "邪灭四方：与主 buff 同名；「降低目标韧性」给目标", stanceState,
			"buf_CS_jh_dpgx05_01→攻击者", "同名", ""},
		{"buf_CS_jh_jsz08", "忿思难：同名 buff 带时限、格挡成功才给攻击者", stanceEffect,
			"buf_CS_jh_jsz08→攻击者", "同名·格挡成功才给", ""},
		{"buf_CS_jh_cyjf03", "离火真气：同上", stanceEffect, "buf_CS_jh_cyjf03→攻击者", "同名·格挡成功才给", ""},
		{"buf_CS_sl_lhq04", "垂眉：格挡成功才给自己", stanceEffect, "buf_CS_sl_lhq04", "同名·格挡成功才给", ""},
		{"buf_CS_jh_bgd08", "山劲：描述里没有出招时进入状态的句子", stanceEffect, "buf_CS_jh_bgd08", "同名·格挡成功才给", ""},
		{"buf_wx_jz_wyjf05", "基础武学格挡反击：要选目标的打击技，不进架招分支", stanceNone, "", "", "打击类"},
		{"buf_CS_by_gxcj04", "反守为攻：出招进入状态（状态型），格挡后的效果是反击", stanceState, "", "", "防反反击类"},
		{"buf_CS_bg_wch01", "悬衡揣物：看自身气血高低，不是每次都给", stanceState, "", "", "带条件"},
		{"buf_CS_jh_jgjf04", "戴九履一：得自身处在天时 / 地利", stanceState, "", "", "带条件"},
		{"buf_CS_dh_txxhjp05", "三日射谷：点名的「太玄」不在客户端数据里", stanceState, "", "", "描述点名的状态不在客户端数据里"},
		{"buf_CS_by_xyjj03", "逆：招架 10 次后才给，族里没有计数 buff", stanceState, "", "", "族里没有计数 buff"},
	} {
		rule := rules.ruleOf(tc.main)
		if rule.kind != tc.kind || stanceFollowsText(rule.follows) != tc.follows || rule.via != tc.via ||
			!strings.Contains(rule.reason, tc.why) {
			t.Errorf("%s（%s）= %v %q via=%q reason=%q, want %v %q via=%q reason 含 %q", tc.main, tc.note, rule.kind,
				stanceFollowsText(rule.follows), rule.via, rule.reason, tc.kind, tc.follows, tc.via, tc.why)
		}
	}
	// 类别落在取面表上：状态型 / 效果型的主 buff 各在一张表里，打击类两边都不在。
	for main, want := range map[string][2]bool{
		"buf_CS_jh_yss08": {true, false}, "buf_CS_jh_jsz08": {false, true}, "buf_wx_jz_wyjf05": {false, false},
	} {
		if rules.states[main] != want[0] || rules.effects[main] != want[1] {
			t.Errorf("%s: states=%t effects=%t, want %v", main, rules.states[main], rules.effects[main], want)
		}
	}
	// 招式描述：去标签、<br> 当空白；字体标签拆开的引号里留着空格（「“ 残阳剑气 ”」，解析时
	// stanceStrip 去掉）。
	if got := skills["CS_jh_cyjf03"].desc(1); got != "残阳架势，凝聚“ 残阳剑气 ”护身：成功招架时，传递三道“ 离火真气 ”至敌方体内，同时回复自身一丝内力。 此招源自 韩似锦 的防御招式。" {
		t.Errorf("招式描述 = %q", got)
	}
	// 只有显示名、没有正文的（0 层常是占位）不算有描述。
	if got := (&stanceBuffText{name: "昏迷", descs: map[int]string{1: "昏迷"}}).desc(1); got != "" {
		t.Errorf("只有显示名不该算描述: %q", got)
	}
}

// ---- 格挡成功后按解析结果挂 ----

func (f *pvpFixture) stanceParrying(pl *Player) {
	pl.parryMu.Lock()
	pl.parrying = true
	pl.parryMu.Unlock()
}

// strikeParried 挨一招并招架，放掉三条线路上的在途帧。
func (f *pvpFixture) strikeParried(again bool) {
	if again {
		f.strikeAgain()
	} else {
		f.strike()
	}
	f.take(f.a)
	f.take(f.b)
	f.take(f.c)
}

// TestStanceParryTwoFollowUps 双煞登极：一次格挡成功挂两个后续——「白煞」给自己、「青煞」
// 给攻击者。
func TestStanceParryTwoFollowUps(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newStanceFixture(t)
	stanceRulesWith(t, f.s, buffs, skills)
	f.stanceOf(f.b, "CS_jh_yss08")
	f.stanceParrying(f.b)
	f.strikeParried(false)
	if got := stanceBuffList(f, f.b); got != "buf_CS_jh_yss08|buf_CS_jh_yss08_b" {
		t.Fatalf("出招的人：架招 buff + 白煞，实得 %s", got)
	}
	if got := stanceBuffList(f, f.a); got != "buf_CS_jh_yss08_q" {
		t.Fatalf("攻击者：青煞，实得 %q", got)
	}
}

// TestStanceParryCountFollowUp 盘花易绾（计数型）：前两次格挡只给出招的人叠计次 buff，第三次
// 计满——计次 buff 清掉，才给攻击者挂「易绾」（普攻一招两拍，两次招架）。
func TestStanceParryCountFollowUp(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newStanceFixture(t)
	stanceRulesWith(t, f.s, buffs, skills)
	f.stanceOf(f.b, "CS_jh_whjf05")
	f.stanceParrying(f.b)
	// 第一招两拍：两次招架都只叠计次 buff。
	f.strikeParried(false)
	if got := stanceBuffList(f, f.b); got != "buf_CS_jh_whjf05|buf_CS_jh_whjf05_1×2" {
		t.Fatalf("前两次：计次 buff 2 层，实得 %s", got)
	}
	if got := stanceBuffList(f, f.a); got != "" {
		t.Fatalf("没计满不该给攻击者挂: %s", got)
	}
	// 第二招的第一拍是第三次：计次 buff 清掉、给攻击者挂“易绾”；第二拍从头再计。
	f.strikeParried(true)
	if got := stanceBuffList(f, f.a); got != "buf_CS_jh_whjf05_2×1" {
		t.Fatalf("第三次才给攻击者挂易绾: %s", got)
	}
	if got := stanceBuffList(f, f.b); got != "buf_CS_jh_whjf05|buf_CS_jh_whjf05_1×1" {
		t.Fatalf("计满后计次 buff 清掉、从头再计: %s", got)
	}
}

// TestStanceParryFollowUpStaysSelf 一毛不拔：「招架目标攻击都会令防御更加坚不可摧」——后续
// 挂给出招的人，不挂攻击者。
func TestStanceParryFollowUpStaysSelf(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newStanceFixture(t)
	stanceRulesWith(t, f.s, buffs, skills)
	f.stanceOf(f.b, "CS_jh_liusha06")
	f.stanceParrying(f.b)
	f.strikeParried(false)
	// 普攻一招两拍，两次都招架成功：叠 2 层。
	if got := stanceBuffList(f, f.b); got != "buf_CS_jh_liusha06|buf_CS_jh_liusha06_01×2" {
		t.Fatalf("出招的人：架招 buff + 一毛不拔 2 层，实得 %s", got)
	}
	if got := stanceBuffList(f, f.a); got != "" {
		t.Fatalf("攻击者身上不该有: %s", got)
	}
}

// TestStanceHitTypeSkill 格挡反击的打击技（基础武学 wx_jz_wyjf05）：判定帧照常打目标——对方
// 挨打、减益挂对方身上；出招的人身上没有架招 buff，也没记架势。
func TestStanceHitTypeSkill(t *testing.T) {
	f := newStanceFixture(t)
	f.jianghu(f.b) // 出招的人得在江湖模式才打得出去
	def, ok := f.s.skillDefinition(f.b, "wx_jz_wyjf05")
	if !ok || def.EffectType != skilldata.SkillEffectTypeStance || !def.NeedsTarget() {
		t.Fatalf("前提变了：wx_jz_wyjf05 应是要选目标的架招: ok=%t %+v", ok, def.EffectType)
	}
	f.drain()
	f.cast(f.b, "wx_jz_wyjf05", f.a)
	f.drain()
	f.pump(time.Second)
	// 命中帧（m24 17）到了对方身上、招式名是这一招；挨打的人涨怒气。
	a := strings.Join(f.take(f.a), " | ")
	if !strings.Contains(a, "m24(a,i:17,") || !strings.Contains(a, "s:wx_jz_wyjf05,") || !strings.Contains(a, "a:SP=1") {
		t.Fatalf("对方应挨这一下: %s", a)
	}
	f.take(f.b)
	f.take(f.c)
	// 当成自身架招的旧写法：目标被改成自己、伤害被吞、同名 buff（命中挂给目标的减益）挂在
	// 出招的人身上。命中后给目标挂 buf_<技能> 是锁定技命中链的事（combathit.go emitLockBuff）。
	if got := stanceBuffList(f, f.b); got != "" {
		t.Fatalf("出招的人身上不该挂同名 buff: %s", got)
	}
	if got := stanceRecorded(f.b); got != "" {
		t.Fatalf("打击技不该记架势: %q", got)
	}
}

// TestStanceEffectKind 效果型（离火真气 CS_jh_cyjf03：同名 buff 10 秒 / 叠 20 层，描述是
// 「成功招架时，传递三道“离火真气”至敌方体内」）：出招只记架势、不挂 buff；格挡成功才把
// 同名 buff 挂给攻击者，在身时再触发叠一层；重出不带 CurTargetCount，也不摘格挡给出去的那个。
func TestStanceEffectKind(t *testing.T) {
	buffs, skills := stanceClassTexts(t)
	f := newStanceFixture(t)
	stanceRulesWith(t, f.s, buffs, skills)
	f.drain()
	f.cast(f.b, "CS_jh_cyjf03", f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "出招 b", f.take(f.b),
		"view41.1:CurTargetCount=1", "m205(b,s:CS_jh_cyjf03,b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	f.take(f.a)
	f.take(f.c)
	if got := stanceBuffList(f, f.b); got != "" {
		t.Fatalf("效果型出招不挂 buff: %s", got)
	}
	if got := stanceRecorded(f.b); got != "buf_CS_jh_cyjf03" {
		t.Fatalf("出招应记下架势: %q", got)
	}
	f.stanceParrying(f.b)
	f.strikeParried(false)
	// 普攻一招两拍，两次都招架成功：叠 2 层。
	if got := stanceBuffList(f, f.a); got != "buf_CS_jh_cyjf03×2" {
		t.Fatalf("格挡成功才给攻击者挂同名 buff: %s", got)
	}
	f.strikeParried(true)
	if got := stanceBuffList(f, f.a); got != "buf_CS_jh_cyjf03×4" {
		t.Fatalf("在身时再触发叠层: %s", got)
	}
	if got := stanceBuffList(f, f.b); got != "" {
		t.Fatalf("出招的人身上一直没有 buff: %s", got)
	}
	// 重出：不带 CurTargetCount（重出同一个），格挡给出去的效果不被出招摘掉。
	f.pump(3 * time.Second)
	f.cast(f.b, "CS_jh_cyjf03", f.b)
	f.drain()
	f.pump(time.Second)
	pvpCheck(t, "重出 b", f.take(f.b), "m205(b,s:CS_jh_cyjf03,b)", "b:CurSkillID=", "b:CurSkillTarget=o:0/0")
	f.take(f.a)
	f.take(f.c)
	if got := stanceBuffList(f, f.a); got != "buf_CS_jh_cyjf03×4" {
		t.Fatalf("格挡给出去的效果不该被出招摘掉: %s", got)
	}
}
