# -*- coding:utf-8 -*-
"""skill_pack_fill.py —— 招式族礼包逐域定稿（2026-12-05 用户裁决；同日审查按 desc 文案
与物品字段订正了选件口径；2026-12-07 按说明句式扩到全部开包族箱）。

对象：名字域专属判招式、报告 unresolved、box_contents 无清单的开包族箱，以及（12-07 起）
说明里写明「某门武学第 N 层 / N 篇一套」的开包族箱——名字不带礼包 / 礼盒的不在礼包
名集里（魅影剑法（入门）· huodong_myjf_002、金蛇剑法（第1页）· box_jsjf_01），按说明认。

  规格 ← 现行客户端说明（逐箱写的，最可信：箱名会互换写错、会一族共用一个笼统名）；
         说明没写规格时依次试 箱名（ini 名＝客户端显示名）、报告名、报告残句
         （后两个是另一代数据的名字与说明）
         说明 / 报告名里的武学与箱名对不上时：说明与报告名是同一门、箱名是另一门（两票对一票，
         箱名写的是旧名 / 误名：全真剑法第1层＝无为剑法、断情七绝＝陪风刀诀）按说明；只说明
         一边对不上仍不填
         括注里不带层 / 页的单个数字是档位序号不是层数（「雪斋剑法3」＝一至三层、「回归礼包（一）」）
  武学件族 ← 内功层书（ng_book_…「X(第N层)」，页号＝层号）/ 四条桥：秘籍件（ItemType 20
             「X秘籍」）/ 节名内嵌 base（box_book_…）/ 节名缩写唯一命中页族
             （box_jinwu_cjhyy_001 → book_CS_jh_cjhyy）/ 武学名别名（手写表 ART_ALIAS＋从数据里
             习得的「箱名 ↔ 节名缩写」成对出现；新旧名 ART_SAME 的另一边也拿去找族）
  分布兜底（distribution_fill.py）盖住的箱不算「别人已配置」——那是没数据时的通用兜底，
  说明写明武学规格的由这里接管、分布让位（两边的候选集互斥）。
  每招各 1 件：

    规格            → 件
    X篇             族里有档位书 → 该档书全招；没有档位书的古谱老族 → 页常量
                    （入门=第 1-2 页、进阶=第 3 页、中阶=第 9 页；huodong_lzs 先例）
    第N层 / a-b层   逐层并集：有第 N 页给页；没页的层带给档位书（1-3 入门、4-6 进阶、
                    7-8 中阶、9-10 高阶、11-12 精研；每种书只给一次）
    残卷            cjbook 残卷件（名字带（K）则 ×K）
    无层无篇        不填

  层带依据＝物品字段（tool_item.ini）：页位件 SkillMaxLevel＝页号（页 0N 尾段两位数字；
  第 9 / 10 页另有一种命名 _gj / _jy：book_CS_by_xhmdl01_gj「孽海茫茫(高阶)」＝第 9 页）；
  档位书入门/进阶/中阶＝3/6/8。desc 实证：「载着全套惊鸿刀法的入门篇」＝入门书全招
  （不是第 1 页）、「惊鸿刀法第一层全招式武学书页」＝第 1 页；同代兄弟族已有清单
  （huodong_tjq_010「太极拳古谱（11）」＝第 11 页）。

说明只认一句写死的「获得 X 第 N 层 / X 篇」：带「有机会 / 概率 / 随机 / 任意 / 阶段」或
写了几种规格的（九阴志 N 内阶段打开可获得…）不填——那是条件箱 / 概率箱，不是整套。

解不了的（武学无件族 / 名字解不出 / 无规格 / 与报告名的武学对不上 / 选出的件里同一招
同一角色给了两件）不改不填，出到 -list 清单留用户裁决。

产物 tools/boxgen/overrides_skill.xml（独立生成文件；boxgen merged_overrides 与人工表
合并、人工胜）。重跑幂等：自己上一版里的箱不因「box_contents 里已有」被当成已配置——
反过来说，哪一版漏掉的箱下一版起会被当成「别人已配置」，改生成器后对账要看旧箱有没有消失。

用法：
  python -I tools/boxgen/skill_pack_fill.py -root <Res> \\
      -list tmp/giftpack/招式无数据清单.tsv -blocks tmp/giftpack/skill_blocks.xml
"""
import argparse
import io
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import distribution_fill as df  # noqa: E402（-I 隔离模式不带脚本目录，显式插入）

HERE = os.path.dirname(os.path.abspath(__file__))
OUTPUT = os.path.join(HERE, "overrides_skill.xml")

SPECIFIC = ("grade", "layer", "range", "canjuan")  # 有明确规格的 kind
MAX_LAYER = 12
CN_NUM = {"一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9, "十": 10}
NUM = r"[0-9一二三四五六七八九十]+"
# 层区间的连接：1-3层 / 1至3层 / 1到3层 / 1~3层 / 九、十页 / 11、12 / 1，2，3层；
# 「四只六层」是「四至六层」的错字（15年88版本礼包一族，8 箱）
SEP = r"[-—~～至到、，,和及与只]"
GRADES = r"入门|进阶|中阶|高阶|精研"
# 层数（第四层 / 第4页 / 第四至六层 / 第九、十层 / 十一层）：a 起、b 止（重复组取最后一个）
LAY = r"第?(?P<a>%s)(?:%s(?P<b>%s))*[层页]" % (NUM, SEP, NUM)
# 说明里的武学名：不跨引号 / 括号 / 标点
ART = r"(?:全套|整套|所有)?(?P<art>[^“”\"《》【】，。；：、（）()]+?)"

# 档位书：SkillMaxLevel 上限 → 档（入门书 3 / 进阶书 6 / 中阶书 8 / 高阶书 10 / 精研书 12）。
BAND_OF_LEVEL = ((3, "入门"), (6, "进阶"), (8, "中阶"), (10, "高阶"), (12, "精研"))
BAND_LEVEL = {grade: top for top, grade in BAND_OF_LEVEL}  # 档 → 上限层
# 后缀优先（一部分族的书没写 SkillMaxLevel）：_rm/_1st=入门、_jj/_2nd=进阶、_zj/_3rd=中阶、
# _4th=高阶（名字实证：无双碎魂 入门 / 鉴影分光（入门篇）/ 兵无常势(进阶篇)）。
GRADE_BOOK_SUFFIX = {"rm": "入门", "jj": "进阶", "zj": "中阶", "4th": "高阶",
                     "1st": "入门", "2nd": "进阶", "3rd": "中阶"}
# 页位件的另一种尾段：第 9 / 10 页写成 _gj / _jy（SkillMaxLevel＝9 / 10）。
PAGE_SUFFIX = {"gj": 9, "jy": 10}
# 没有档位书的古谱老族（页只有 1/2/3/9-12）：篇 → 页。
GRADE_PAGES = {"入门": (1, 2), "进阶": (3,), "中阶": (9,), "高阶": (10,), "精研": (11, 12)}
# 件族成员：base＋两位招序号＋尾段（页位件尾段＝两位页号或 _gj/_jy；档位书尾段＝_rm/_1st… 或没有）
MEMBER = re.compile(r"^(?P<base>.+?\D)(?P<move>\d{2})(?P<tail>.*)$")

# 节名内嵌 base：box_book_CS_jh_jhsyd_004 / …_1012 / …_rm / …_jj / …_zj → book_CS_jh_jhsyd
EMBED_BASE = re.compile(r"^box_(book_[A-Za-z0-9_]+?)_(?:\d{1,4}|rm|jj|zj|cq|3rd)(?:_a)?$", re.I)
# 节名缩写桥的分词停用词（活动前缀不是武学缩写）。lzy 是活动前缀：件族 book_skill_lzy_jjgc_hcly
# 里也带这一段，不停用的话「饮血问路1-3层」「天轮宝盒」这些 box_lzy_* 箱会唯一命中到它身上。
STOP_TOKENS = {"box", "book", "item", "new", "gift", "sell",
               "huodong", "wnhd", "jinwu", "senluo", "jjgg", "shp", "lzy"}
# 武学名 → 件族 base 必含的分段：缩写不是拼音首字母、又没有秘籍件当桥的族。证据＝同族箱
# 「名 ↔ 节名」成对出现 40 多箱（Box_Yanm_hyjf_lv07「雪斋剑法7」、box_drop_hyjf_rm
# 「雪斋剑法1至3层武学包」…），招式名也在这个族的节上（惊雪无常 / 锋霜影雪 / 漫天风雪）。
# 光写 hyjf 会同时命中昆仑的两族（book_CS_kl_hyjf / book_CS_kl_tyhg_hyjf），要带上门类段 jh。
# 流云剑法：武技书「武技书·断雨残云【流云剑法】」的招式名都在 jh 族（wd 那族是两仪剑法）。
# 12-07 增：游龙剑法的件族节名是旧名 jsjf（金蛇剑法），缩写桥对不上；太极拳 / 打狗八绝 /
# 捻花功 / 天魔追魂刀的缩写各有多族（镇派 zp、tbook / tibook 空壳），要指到正主那一族；
# 大力金刚指的箱名是参合指（节名 chz），同族另一套节名 dmjx 没有缩写可桥
#（huodong_dmjx_002 与 huodong_chz_002 同名同说明）。
ART_ALIAS = {"雪斋剑法": ("jh", "hyjf"), "流云剑法": ("jh", "lyjf"),
             "游龙剑法": ("jh", "jsjf"), "金蛇剑法": ("jh", "jsjf"),
             "太极拳": ("wd", "tjq"), "打狗八绝": ("gb", "dgbf"), "打狗棒法": ("gb", "dgbf"),
             "捻花功": ("sl", "lzs"), "龙爪手": ("sl", "lzs"),
             "天魔追魂刀": ("tm", "tmzhd"),
             "大力金刚指": ("jh", "chz"), "参合指": ("jh", "chz"),
             # 流沙：件族节名是全拼 liusha（招式：扇中乾坤 / 大漠流沙），箱子的节名缩写只有两位
             # ls 桥不过去（Box_Longm_ls_lv07「流沙7」、box_ls_rm「流沙礼盒（入门）」说明「全套流沙的入门篇」）
             "流沙": ("jh", "liusha")}
# 从数据里习得的「武学名 → 件族」（learn_aliases，main 里填；单测不带数据根时为空）。
LEARNED = {}
# 同一门武学的新旧名（箱名 ↔ 说明互证，兄弟箱已有清单指向同一件族）：对得上才算同一门。
# 12-07 增：箱名写旧名 / 误名、说明与报告名写另一边、节名缩写指向同一件族——
# Box_Qingy_dqd_lv07「断情七绝7」↔ 陪风刀诀（book_cs_jy_dqd）；jixiangfudai_box_003「飘雪穿云掌」
# ↔ 傲雪凌霜掌（book_cs_em_pxcyz）；fudai15_88_box_047「井中八法」↔ 永字八法（book_cs_jh_jzbf）。
# 天魔追魂刀 ↔ 泼天风雨刀不在此列（各有一族：tmzhd / kfdf，箱名写混的靠两票对一票按说明）。
ART_SAME = [("金蛇剑法", "游龙剑法"), ("参合指", "大力金刚指"), ("打狗棒法", "打狗八绝"),
            ("龙爪手", "捻花功"), ("圣火令", "焚天令秘笈"), ("圣火令", "焚天令"),
            ("断情七绝", "陪风刀诀"), ("飘雪穿云掌", "傲雪凌霜掌"), ("飘雪", "傲雪凌霜掌"),
            ("井中八法", "永字八法")]

NAME_PATTERNS = [
    # 惊鸿刀法第一层全招式礼包 / 镜花水月刀9层全招式礼盒 / 镜花水月刀10-12层全招式礼包
    re.compile(r"^(?P<art>.+?)第?(?P<a>%s)(?:[-—到至](?P<b>%s))?层全?招式?礼(?:包|盒)$" % (NUM, NUM)),
    # 天志谱入门全招式礼包 / 永字八法入门篇全招式礼包
    re.compile(r"^(?P<art>.+?)(?P<grade>%s)篇?全?招式?礼(?:包|盒)$" % GRADES),
    # 回弓射犬(古谱)残卷礼包 / X残卷礼包（2）
    re.compile(r"^(?P<art>.+?)(?:古谱)?残卷(?:[（(]\d+[)）])?礼(?:包|盒)(?:[（(](?P<multi>\d+)[)）])?$"),
    # 青筠剑意门全招式礼包（有武学名、无层无篇）
    re.compile(r"^(?P<art>.+?)(?:全招式|招式|书页)礼(?:包|盒)$"),
    # 刘云剑法礼盒 / 炎阳刀法礼盒
    re.compile(r"^(?P<art>.+?)礼(?:包|盒)$"),
    # 括注族：魅影剑法礼包（1-10层）/ 捻花功古谱礼包（入门篇）/
    # 15年88版本礼包（金蛇剑法）（1到3）/ 吉祥福袋武学奖励（断情七绝）/
    # 魅影剑法（入门）一套 / 魅影剑法（第四页）一套 / 魅影剑法（九、十页）/ 打狗棒法古谱（11、12）
    re.compile(r"^(?P<pre>.+?)(?:[（(](?P<p1>[^（）()]+)[)）])?[（(](?P<p2>[^（）()]+)[)）](?:一套|全招式)?$"),
]
BRACKET = NAME_PATTERNS[5]
# 括注里「武学名＋层数」：金蛇剑法一层 / 雪斋剑法11-12 / 如梦翩跹第一层（武学名不以数字收尾：
# 「通用声望礼包(500)」的 500 不是层数）
INNER = re.compile(r"^(?P<art>.+?\D)(?:的)?第?(?P<a>%s)(?:%s(?P<b>%s))*[层页]?$" % (NUM, SEP, NUM))
# 括注是注记不是武学名也不是规格：…（绑定）/（本身绑定）/（不绑定）
# 括注整段是数字：档位序号（回归礼包（一）/ 通用声望礼包(500)），既不是武学名也不是规格
ONLY_NUM = re.compile(r"^%s$" % NUM)
NOTE_BRACKET = re.compile(r"^(?:本身|不|非)?绑定$")
# 名字不带括注、规格直接跟在武学名后面（12-07）：傲雪凌霜掌第1层 / 梵行剑法第1页一套 /
# 玲珑骰第1~3页一套 / 陪风1~3层 / 傲雪凌霜掌1，2，3层；乱世八谋4~6一套（不带层字的一律要带
# 「一套」，免得把「永字八法」这类名字里的数字当层数）；禅定功入门篇 / 缠魂擒拿手入门篇。
BARE_PATTERNS = [
    re.compile(r"^(?P<art>.+?)(?:的)?第?(?P<nums>%s(?:%s%s)*)[层页](?:一套|全招式)?$" % (NUM, SEP, NUM)),
    re.compile(r"^(?P<art>.+?)(?:的)?(?P<nums>%s(?:%s%s)*)一套$" % (NUM, SEP, NUM)),
    re.compile(r"^(?P<art>.+?)(?P<grade>%s)篇?$" % GRADES),
]
# 武学名里不会出现的字（「如意福袋4-6」「天梯积分段3」这类名字解出的不是武学）。
NOT_ART = re.compile(r"礼|盒|袋|包|箱|奖励|版本|周年|积分|福|修炼")
# 说明里切出来不可能是武学名的形状（带标点 / 太长）：「少量镶金令牌（绝技」「800忠义点、声望1000、飞天策」
JUNK_ART = re.compile(r"[（）()、，。“”：:《》【】\[\]]")
GRADE_WORD = re.compile(r"^(%s)篇?$" % GRADES)
# 档位字样后面跟的是这些东西：不是武学的篇（「天轮寺奇遇入门道具求援书」）
NOT_AFTER_GRADE = re.compile(r"^(?:道具|装备|丹药|药品|秘药|材料|令牌|凭证|礼包|礼盒|奖励|包裹|资格|状态)")
SPEC_LIST = re.compile(r"^第?(?P<nums>%s(?:%s%s)*)[层页]?$" % (NUM, SEP, NUM))
QUOTED = re.compile(r'^["“](?P<art>[^"”]+)["”]')  # "求败棍法"礼盒 / “炎阳刀”礼盒（两代数据的引号写法不同）
QUOTES = str.maketrans("", "", '"“”')
TAIL_BRACKET = re.compile(r"[（(]([^（）()]+)[)）]\s*$")
# 报告名里的武学名：层 / 篇 / 包字 / 括注之前的那段（「九思篆第1层」「浮光引入门全招式宝箱」）。
ART_CUT = re.compile(r"第?%s层|入门|进阶|中阶|高阶|精研|礼(?:包|盒)|宝箱|[（(]" % NUM)

# 说明文案里的规格（12-07 按说明句式，前六条；后四条是 12-05 的报告 desc 旁证句式）。
# 武学名后面可带（古谱）括注、古谱 / 招式 / 套路 / 武学尾巴，前面的「明教武学」「全套」由 clean_art 切。
DESC_PATTERNS = [
    # 档位：打开后获得“魅影剑法”所有入门篇书籍 / 打开可获得缠魂擒拿手入门篇书页需江湖名俊方可打开礼包 /
    # 打开后获得“打狗八绝（古谱）”所有进阶篇书籍 / 可获得非绑定的乱势八谋入门篇全招式武学书页
    re.compile(r"(?:可)?(?:获得?|得到|开出)(?:绑定的|非绑定的|不绑定的)?[“\"《【]?%s"
               r"(?:[（(][^（）()]*[)）])?[”\"》】]?(?:所有|全套|整套)?的?(?P<grade>%s)篇" % (ART, GRADES)),
    # 武学名在引号 / 书名号里、层数紧跟其后：内藏古谱武学“魅影剑法”所有招式的第四层书页 /
    # 内藏绝世武学“野球拳”一至十层 / 打开可以获得《游龙剑法》一至十层 / 内藏古谱武学【太极拳】4至6层 /
    # 打开可以获得【八卦刀】一层
    re.compile(r"[“\"《【]%s[”\"》】](?:所有招式的|所有招式|套路所有武学|套路)?的?%s" % (ART, LAY)),
    # 武学名裸写：打开后获得“魅影剑法”第四至六层书页 / 可获得绑定的雪斋剑法第4层全招式武学书页 /
    # 打开可获得明教武学光影明灭刺第6层书页 / 内含魅影剑法古谱招式4-6层 / 可获男人煞武学1-3层 /
    # 内含太玄镶华剑谱所有招式第一页
    re.compile(r"(?:可)?(?:获得?|得到|开出|内含|内藏|装有|装着|载着|装载着)(?:绑定的|非绑定的|不绑定的)?[“\"《【]?"
               r"%s(?:[（(][^（）()]*[)）])?[”\"》】]?(?:所有(?:招式|套路)?|全套)?的?%s" % (ART, LAY)),
    # 全套 X 的第 N 层：里面装载着全套游龙剑法的第1层 / 里面装有全套清国清城掌的第十层秘笈 /
    # 里面装有全套野球拳的第十层书页
    re.compile(r"全套%s的?第?(?P<a>%s)层" % (ART, NUM)),
    # 层数写在括注里：里面装载着全套八卦刀（第一层）
    re.compile(r"全套%s[（(]%s[)）]" % (ART, LAY)),
    # 《X（入门篇）》一套 / 《X（第四页）》一套（魅影剑法一套 · box_myjf）
    re.compile(r"《%s[（(](?:(?P<grade>%s)篇?|%s)[)）]》" % (ART, GRADES, LAY)),
    # —— 以下 12-05 ——
    re.compile(r"^(?P<pre>.*?)第?(?P<a>%s)(?:至|到|[-—])(?P<b>%s)层(?P<rest>.*)$" % (NUM, NUM)),
    re.compile(r"^(?P<pre>.*?)第?(?P<a>%s)层(?P<rest>.*)$" % NUM),
    re.compile(r"载着全套(?P<art>.+?)的(?P<grade>%s)篇" % GRADES),
    re.compile(r"^(?P<art>.+?)(?P<grade>%s)篇?" % GRADES),  # 天志谱入门全招式…
]
NEW_DESC_PATTERNS = 6
DESC_TAIL = re.compile(r"(?:全招式|武学|书页|书卷|礼包|礼盒|宝箱|书)$")
# 说明里的动词：武学名裸写时用它切掉前面的套话
DESC_VERB = re.compile(r"(?:打开后?|使用后|右击使用|右键点击打开|即可|就)?(?:可)?"
                       r"(?:获得?|得到|开出|内含|内藏|装有|装着|装了|内有|载着|装载着|藏着|包含)")
# 武学名前面的量词 / 套话（「一本二指禅」「一整套醉八仙的」）
ART_HEAD = re.compile(r"^(?:一整套|一套|整套|全套|一本|一张|一卷|一部|一册)")
# 武学名后面的通用尾巴（古谱 / 招式 / 套路 / 武学 / 绝世…）
ART_TAIL = re.compile(r"(?:古谱|招式|各招式|套路|武学|绝世|绝学|所有|全套|各)+$")
# 概率箱 / 条件箱：说明里带这些字的不按整套填；写了几种不同规格的也不填（desc_specs 多解）
CHANCE = re.compile(r"机会|概率|几率|随机|任选|任意|其中之|其中一|之一|中的一|阶段")
# 内功层书：ng_book_<势力>_<内功序号><层>「定军武略(第10层)」（ItemType 2017）。族键＝前缀＋内功名。
NG_LAYER = re.compile(r"^(?P<art>.+?)[（(]第(?P<n>\d{1,3})层[)）]$")
NG_PREFIX = "ng:"
NG_SEC = re.compile(r"^ng_book_", re.I)
# 内功样的武学名才去查内功层书（层书里有只叫「血刀」「古墓」的内功，招式「血刀刀法」不能被 same_art 的
# 二字公共前缀规则认过去）。
NG_SUFFIX = re.compile(r"(?:功|诀|经|劲|录|策|略|鉴|卷|术|谱|论|纲|咒|典|书|心法|章|篇|笈)$")


def to_int(s):
    if s.isdigit():
        return int(s)
    if s in CN_NUM:
        return CN_NUM[s]
    # 中文组合（十一、二十）按位加法粗解
    total, num = 0, 0
    for ch in s:
        if ch in CN_NUM:
            v = CN_NUM[ch]
            if v == 10:
                total += (num or 1) * 10
                num = 0
            else:
                num = v
    return total + num


def _span(a, b):
    """「a」「a-b」→ (kind, spec)。"""
    lo = to_int(a)
    hi = to_int(b) if b else lo
    return ("layer" if lo == hi else "range"), (lo, hi)


def _nums(text):
    """「4」「一至十」「九、十」「11、12」「1，2，3」→ (kind, (最小层, 最大层))。"""
    values = [to_int(x) for x in re.findall(NUM, text)]
    lo, hi = min(values), max(values)
    return ("layer" if lo == hi else "range"), (lo, hi)


def _spec_of(text):
    """纯规格串（1-10层 / 入门篇 / 第四页 / 九、十页 / 11、12 / 3）→ (kind, spec)；不是规格 → None。
    不带层 / 页的单个数字是档位序号（回归礼包（一）、15年88版本礼包（雪斋剑法3）＝一至三层），不是层数。"""
    g = GRADE_WORD.match(text)
    if g:
        return "grade", g.group(1)
    m = SPEC_LIST.match(text)
    if not m:
        return None
    if not re.search(r"[层页]", text) and len(re.findall(NUM, text)) < 2:
        return None
    return _nums(m.group("nums"))


def looks_like_art(text):
    """解出来的那段像武学名：不少于两个字、不带箱类字（礼 / 盒 / 包…）、不带标点、不超过 12 个字
    （「如意福袋4-6」「天梯积分段3」「少量镶金令牌（绝技」「800忠义点、声望1000、飞天策」都不是）。"""
    return bool(text) and 2 <= len(text) <= 12 and not NOT_ART.search(text) and not JUNK_ART.search(text)


def clean_art(art):
    """武学名清洗：去引号、切掉动词前面的套话与「绝世武林秘籍——」这类引子、去量词（一本 / 一整套）、
    「门派武学X」取 X、去尾部的（古谱）括注与通用尾巴、去首尾散落的括号。"""
    text = (art or "").translate(QUOTES).strip()
    text = DESC_VERB.split(text)[-1].strip()
    if "武学" in text[:-2]:
        text = text.rsplit("武学", 1)[1]
    if "内功" in text[:-2]:  # 「长风镖局内功天龙劲」
        text = text.rsplit("内功", 1)[1]
    text = text.rsplit("——", 1)[-1].strip()
    text = ART_HEAD.sub("", text).strip()
    text = re.sub(r"[（(][^（）()]*[)）]\s*$", "", text).strip()
    text = ART_TAIL.sub("", text).strip()
    return text.strip("（）()[]【】《》“”的").strip()


def _pre_art(pre, with_spec=True):
    """括注前缀 → 武学名：去【…】头、剥礼包 / 礼盒 / 古谱尾巴；规格另有时再剥掉结尾的档位字样
    （「神龙北武剑高阶（9-10）」→ 神龙北武剑）。"""
    text = re.sub(r"^[【\[].*?[】\]]", "", pre or "").strip()
    text = re.sub(r"古谱?$", "", re.sub(r"(礼(?:包|盒))+$", "", text)).strip()
    if with_spec:
        text = re.sub(r"(?:%s)篇?$" % GRADES, "", text).strip()
    return text


def _norm_art(art):
    """同一门武学的写法差异不计：引号、【】、尾部括注与「古谱」尾缀（太极拳古谱 / 太极拳（古谱）/
    焚天令秘笈（入门）/【八卦刀】）。"""
    text = (art or "").translate(QUOTES).strip()
    text = re.sub(r"[（(][^（）()]*[)）]$", "", text).strip()
    text = re.sub(r"(?:[（(]\s*古谱\s*[)）]|古谱)$", "", text).strip()
    return text.strip("【】[]“”\"").strip()


def parse_name(name):
    """箱名 → (武学名, kind, spec)；kind ∈ grade|layer|range|canjuan|bare，认不出 → (None, None, None)。"""
    q = QUOTED.match(name)
    if q:  # "求败棍法"礼盒 / "求败棍法"礼盒(酒和招式都绑定)：引号里是武学名
        art = q.group("art").strip()
        m = TAIL_BRACKET.search(name[q.end():])
        sp = _spec_of(m.group(1)) if m else None
        return (art, sp[0], sp[1]) if sp else (art, "bare", None)
    for pat in NAME_PATTERNS[:5]:
        m = pat.match(name)
        if not m:
            continue
        g = m.groupdict()
        art = g["art"].strip()
        if g.get("a"):
            kind, spec = _span(g["a"], g.get("b"))
            return art, kind, spec
        if g.get("grade"):
            return art, "grade", g["grade"]
        if g.get("multi") is not None:
            return art, "canjuan", int(g["multi"])
        if pat is NAME_PATTERNS[2]:
            return art, "canjuan", 1
        return art, "bare", None
    m = BRACKET.match(name)
    if m:
        p1, p2, pre = m.group("p1"), m.group("p2"), m.group("pre") or ""
        sp = _spec_of(p2)
        if sp:  # 末括注是规格：武学名取前一括注（金蛇剑法）或前缀（捻花功古谱礼包）
            return _pre_art(p1 or pre), sp[0], sp[1]
        if "残卷" in pre:  # 古谱残卷礼包（本身绑定）：括注是注记不是武学名
            return (re.sub(r"(?:古谱)?残卷礼(?:包|盒)$", "", pre).strip() or "古谱"), "canjuan", 1
        if NOTE_BRACKET.match(p2):  # …（绑定）：括注是注记，武学名在前缀里（「禅定功入门篇（绑定）」带档位）
            text = _pre_art(p1 or pre, with_spec=False)
            g = re.search(r"(%s)篇?$" % GRADES, text)
            return (_pre_art(text), "grade", g.group(1)) if g else (text, "bare", None)
        im = INNER.match(p2)
        if im and im.group("art").strip():
            if not re.search(r"[层页]", p2) and im.group("b") is None:
                return _pre_art(im.group("art"), with_spec=False), "bare", None  # 「（雪斋剑法3）」：档位序号＝一至三层
            kind, spec = _span(im.group("a"), im.group("b"))
            return _pre_art(im.group("art"), with_spec=False), kind, spec
        if ONLY_NUM.match(p2.strip()):
            return None, "bare", None
        return p2.strip(), "bare", None  # 括注整段是武学名（断情七绝）或注记（酒和招式都绑定）
    for pat in BARE_PATTERNS:
        m = pat.match(name)
        if not m:
            continue
        art = m.group("art").strip()
        if not looks_like_art(art):
            return None, None, None
        g = m.groupdict()
        if g.get("nums"):
            kind, spec = _nums(g["nums"])
            return art, kind, spec
        return art, "grade", g["grade"]
    return None, None, None


def _desc_match(m):
    """说明句式的一次命中 → (武学名, kind, spec)；切不出武学名的 → None。"""
    g = m.groupdict()
    art = clean_art(g.get("art", ""))
    if g.get("grade"):
        return art or None, "grade", g["grade"]
    if g.get("a"):
        # 「青壁何天诀入门1-9层」：跟在层数前面的档位字样不是武学名的一部分
        art = re.sub(r"(?:%s)篇?$" % GRADES, "", art).strip()
        return art or None, *_span(g["a"], g.get("b"))
    return None


def desc_specs(text):
    """说明文案里全部写死的规格（按出现序去重）→ [(武学名, kind, spec)]。

    说明句式逐个 finditer（套话里的「获得绑定的道具」「用户获得绑定书页」解不出规格，不影响）；
    一句都没命中再落 12-05 的报告 desc 旁证句式。条件箱 / 概率箱在这里就会解出几种不同的规格。
    """
    if not text:
        return []
    out = []
    for pat in DESC_PATTERNS[:NEW_DESC_PATTERNS]:
        for m in pat.finditer(text):
            p = _desc_match(m)
            if p and p not in out:
                out.append(p)
    if out:
        return out
    for pat in DESC_PATTERNS[NEW_DESC_PATTERNS:]:
        m = pat.search(text)
        if not m:
            continue
        g = m.groupdict()
        if g.get("a"):
            kind, spec = _span(g["a"], g.get("b"))
            art = clean_art(g.get("pre", "").strip() or DESC_TAIL.sub("", g.get("rest", "")).strip())
        else:
            kind, spec, art = "grade", g["grade"], clean_art(g["art"])
            if NOT_AFTER_GRADE.match(text[m.end("grade"):]):
                return []  # 「天轮寺奇遇入门道具求援书」：入门的是道具，不是武学篇
        if art and not looks_like_art(art):
            return []  # 「礼盒内含少量镶金令牌（绝技武学入门）」：切出来的不是武学名
        return [(art or None, kind, spec)]
    return []


def parse_desc(text):
    """说明文案 → 头一个 (武学名, kind, spec)；没有规格 → None。"""
    specs = desc_specs(text)
    return specs[0] if specs else None


def same_art(a, b):
    """两个写法指同一门武学（引号 / 括注 / 古谱尾缀不计）：相同；新旧名对照表；有二字公共前缀
    （九思录 / 九思篆、青筠剑意门 / 青筠剑意）；或同长只差一个字（刘云剑法 / 流云剑法
    的误写）。"""
    a, b = _norm_art(a), _norm_art(b)
    if not a or not b:
        return False
    if a == b or (a, b) in ART_SAME or (b, a) in ART_SAME:
        return True
    if len(os.path.commonprefix([a, b])) >= 2:
        return True
    if len(a) >= 2 and len(b) >= 2 and (a.endswith(b) or b.endswith(a)):
        return True  # 报告名把箱族名写在武学名前面（太极拳 / 吉祥福袋太极拳）
    return len(a) == len(b) and sum(x != y for x, y in zip(a, b)) <= 1


def report_art(report_name):
    """报告名里的武学名（箱名解不出时按「层 / 篇 / 包字 / 括注之前」切；引号 / 括注写法不计）。"""
    parsed = parse_name(report_name)
    return _norm_art((parsed[0] or ART_CUT.split(report_name, 1)[0].strip()))


def spec_candidates(name, report_name="", desc="", report_desc=""):
    """→ ([(武学名, kind, spec, 规格出处)], 不填的原因)，按优先级排好，main 逐个试到能给出件为止。

    现行客户端说明写死了规格（「打开可获得梵行剑法第1层书页」）就按说明——箱名会写错
    （…swl_004c9 的名字与说明互换，节名和说明一致；box_book_CS_jh_jhsyd_004 与 _009 同名「9层」，
    说明各自是第 4 / 9 层），也会一族共用一个笼统名（box_drop_tmzhd_01..04 都叫「天魔追魂刀
    1~4层」），说明才是逐箱写的。其次箱名（ini 名＝客户端显示名）；最后才是报告名与报告残句
    （另一代数据的名字与说明）。箱名解出规格而报告名的武学与它对不上就不填；箱名写单层、同一
    节的报告名写区间且区间顶就是这一层（「四至六层」→「6层」，四个节都这样缩写）按区间给。
    说明 / 报告名里的武学要和箱名对得上（同一门武学的不同写法才算），对不上就不拿它的规格；
    但说明与报告名是同一门、只有箱名是另一门时（两票对一票：全真剑法第1层＝无为剑法、
    天魔追魂刀6层的说明与报告名都是泼天风雨刀）箱名写错了，按说明。
    """
    art, kind, spec = parse_name(name)
    if kind == "canjuan":
        return [(art, kind, spec, "箱名")], ""
    other = bool(report_name and report_name != name)
    alt = report_art(report_name) if other else ""
    conflict = "与报告名的武学对不上（%s / %s）" % (art, alt) if art and alt and not same_art(art, alt) else ""
    parsed = parse_name(report_name) if other else None
    mismatch, outvoted = "", False
    # 说明解出的规格：现行说明在前；报告残句（另一代数据的说明）排在箱名之后
    desc_cands, note_cands = [], []
    for label, text, into in (("desc", desc, desc_cands), ("报告 desc", report_desc, note_cands)):
        if not text or text == name:
            continue
        for a, k, sp in desc_specs(text):
            if k not in ("grade", "layer", "range"):
                continue
            if not a and not art:
                continue  # 说明里没切出武学名、箱名也没有：给不出件族
            if a and not looks_like_art(a):
                continue  # 切出来的是套话（「少量镶金令牌（绝技」），不是武学名
            if a and art and not same_art(art, a):
                if alt and same_art(alt, a):
                    outvoted = True  # 说明与报告名同一门、箱名另一门：箱名写的是旧名 / 误名
                else:
                    mismatch = mismatch or "%s的武学对不上（%s / %s）" % (label, art, a)
                    continue
            cand = (a or art, k, sp, label)
            if cand not in into:
                into.append(cand)
    if outvoted:  # 箱名那一票不作数：说明 → 报告名（与说明同一门）的规格 → 报告残句
        cands = list(desc_cands)
        if parsed and parsed[0] and same_art(parsed[0], alt) and parsed[1] in ("layer", "range", "grade"):
            cands.append((parsed[0], parsed[1], parsed[2], "报告名"))
        return cands + note_cands, ""

    if kind in ("layer", "range"):
        if conflict:
            return [], conflict
        if kind == "layer" and parsed and same_art(art, parsed[0]) and parsed[1] == "range" and parsed[2][1] == spec[0]:
            return desc_cands + [(art, "range", parsed[2], "箱名单层＝报告名区间顶")] + note_cands, ""
        return desc_cands + [(art, kind, spec, "箱名")] + note_cands, ""
    if kind == "grade":
        if conflict:
            return [], conflict
        return desc_cands + [(art, "grade", spec, "箱名")] + note_cands, ""

    cands = list(desc_cands)
    if parsed and parsed[1] in ("layer", "range", "grade"):
        a, k, sp = parsed
        if a and art and not same_art(art, a):
            mismatch = mismatch or "报告名的武学对不上（%s / %s）" % (art, a)
        else:
            cands.append((a or art, k, sp, "报告名"))
    cands += note_cands
    if cands:
        return cands, ""
    why = conflict or mismatch
    if kind is None:
        return [], "名字解析不了" + ("（%s）" % why if why else "")
    return [], "无层/篇规格" + ("（%s）" % why if why else "")


def resolve_spec(name, report_name="", desc=""):
    """spec_candidates 的头一个候选 → ((武学名, kind, spec, 规格出处), "")；没有 → (None, 不填的原因)。"""
    cands, why = spec_candidates(name, report_name, desc)
    return (cands[0] if cands else None), why


def grade_of_level(level):
    """层数落在哪个档位书的层带（1-3 入门 / 4-6 进阶 / 7-8 中阶 / 9-10 高阶 / 11-12 精研）。"""
    for top, grade in BAND_OF_LEVEL:
        if level <= top:
            return grade
    return None


def load_items(root):
    """tool_item.ini → {节: {Name, ItemType, script, SkillMaxLevel}}。"""
    out, cur, fields = {}, None, None
    sec_re = re.compile(r"^\[(.+)\]\s*$")
    with io.open(os.path.join(root, "share", "item", "tool_item.ini"), "r",
                 encoding="gbk", errors="replace") as f:
        for line in f:
            m = sec_re.match(line.strip())
            if m:
                if cur:
                    out[cur] = fields
                cur, fields = m.group(1), {}
                continue
            if cur is None or "=" not in line:
                continue
            k, _, v = line.partition("=")
            k = k.lstrip("@").strip()
            if k in ("Name", "ItemType", "script", "SkillMaxLevel"):
                fields[k] = v.strip()
    if cur:
        out[cur] = fields
    return out


def load_descs(root, items):
    """开包族箱的说明全文 → {节: 文本}：text/chineses/desc*.idres 的 desc_<节>_1…_9（逐项
    内容行，按序号）在前、desc_<节>（套话行）在后，去标签。节名自己带数字尾巴的
    （toxicant_10016）是套话行键——按节名反查，不按键名猜。"""
    texts = {}
    tdir = os.path.join(root, "text", "chineses")
    for fn in sorted(os.listdir(tdir)):
        if not (fn.startswith("desc") and fn.endswith(".idres")):
            continue
        with io.open(os.path.join(tdir, fn), "r", encoding="utf-8-sig", errors="replace") as f:
            for line in f:
                if line.startswith("desc_"):
                    k, _, v = line.rstrip("\r\n").partition("=")
                    texts.setdefault(k[5:], v)
    out = {}
    for sec, kv in items.items():
        if kv.get("script") not in df.OPEN_SCRIPTS:
            continue
        parts = [texts["%s_%d" % (sec, n)] for n in range(1, 10) if "%s_%d" % (sec, n) in texts]
        if sec in texts:
            parts.append(texts[sec])
        if parts:
            out[sec] = re.sub(r"<[^>]+>", "", "".join(parts).replace("<br>", "。"))
    return out


def page_of(tail, max_level):
    """页位件的页号：尾段两位数字（…0104＝第 4 页）；或尾段 _gj / _jy＝第 9 / 10 页的另一种
    命名（book_CS_by_xhmdl01_gj「孽海茫茫(高阶)」SkillMaxLevel 9）。"""
    t = tail.lstrip("_").lower()
    if len(t) == 2 and t.isdigit():
        return int(t)
    if t in PAGE_SUFFIX and (not max_level.isdigit() or int(max_level) == PAGE_SUFFIX[t]):
        return PAGE_SUFFIX[t]
    return None


def load_stringnames(root):
    """text/chineses/stringname.idres → {键: 文本}（内功层书的 Name 是键：ng_book_cf_00101 →「天龙劲(第1层)」）。"""
    out = {}
    with io.open(os.path.join(root, "text", "chineses", "stringname.idres"), "r",
                 encoding="utf-8-sig", errors="replace") as f:
        for line in f:
            k, _, v = line.rstrip("\r\n").partition("=")
            if k:
                out[k] = v
    return out


def build_indexes(items, names=None):
    """→ (book, canjuan, fams)。

    book：武学名 → 秘籍件节（ItemType 20，Name「X秘籍」）；canjuan：武学名 → 残卷件节。
    fams：件族 base（小写）→ {"pages": [(招序号, 页, 节)], "books": {档: [节]}}。族＝同一
    base＋两位招序号：页＝节尾是「招序号＋两位页号」（或 _gj / _jy）且 SkillMaxLevel＝页号——
    script 写成 SkillBook 的也算（「立雪求道（第五页）」Max=5；服务端学书链 bookorder.go 同口径）；
    档位书＝其余 SkillBook，档先看后缀、没后缀看 SkillMaxLevel 落的层带（book_CS_jh_qyzf0101
    「兵无常势01」＝3 → 入门）；同一招同一档有几种写法的只留一件（pick_book）。
    names（stringname 表，可缺）：给了就认内功层书——ng_book_…「X(第N层)」（ItemType 2017，
    script 写的是 SkillPage）一门内功单列一族，键 "ng:内功名"，页号＝层号、没有档位书。
    """
    book, canjuan, fams = {}, {}, {}
    for sec, kv in items.items():
        nm = kv.get("Name", "")
        if names and NG_SEC.match(sec) and kv.get("script") == "SkillPage":
            m = NG_LAYER.match(names.get(nm, nm))
            if m:
                fam = fams.setdefault(NG_PREFIX + _norm_art(m.group("art")), {"pages": [], "books": {}, "ng": True})
                fam["pages"].append((1, int(m.group("n")), sec))
                continue
        # 秘籍 / 残卷件按名字认（ItemType 20），先于件族：它们的 script 也可能是 SkillBook
        if kv.get("ItemType") == "20" and (nm.endswith("秘籍") or nm.endswith("秘笈") or nm.endswith("残卷")):
            if nm.endswith("残卷"):
                canjuan.setdefault(nm[:-2], sec)
            else:
                book.setdefault(nm[:-2], sec)
            continue
        script = kv.get("script")
        if script not in ("SkillPage", "SkillBook"):
            continue
        m = MEMBER.match(sec)
        if not m:
            continue
        base, move, tail = m.group("base"), int(m.group("move")), m.group("tail")
        fam = fams.setdefault(base.lower(), {"pages": [], "books": {}})
        max_level = kv.get("SkillMaxLevel", "")
        page = page_of(tail, max_level)
        if script == "SkillBook":
            # 页位件有一批 script 写成了 SkillBook（ItemType 23「立雪求道（第五页）」Max=5、ItemType
            # 2017「疯魔噬日6」Max=7，共 44 族）：节尾两位页号＝SkillMaxLevel 就是第 N 页的件，不按
            # 层带当档位书——否则第 5 / 6 页都算进阶书，每招冒出好几本、整箱「同招同角色重复」不填。
            # 真档位书的页号对不上（book_CS_jh_qyzf0101「兵无常势01」Max=3 ＝ 入门书）。
            page = page if page is not None and max_level.isdigit() and int(max_level) == page else None
        if page:
            fam["pages"].append((move, page, sec))
        elif script == "SkillBook":  # SkillPage 认不出页号的（…0109_fc 这类带后缀的副本）页、书都不算
            grade = GRADE_BOOK_SUFFIX.get(tail.lstrip("_").lower())
            if grade is None and max_level.isdigit():
                grade = grade_of_level(int(max_level)) if 0 < int(max_level) <= MAX_LAYER else None
            if grade:
                fam["books"].setdefault(grade, []).append(sec)
    for fam in fams.values():
        for grade, lst in fam["books"].items():
            by_move = {}
            for s in lst:
                m = MEMBER.match(s)
                by_move.setdefault(int(m.group("move")) if m else 0, []).append(s)
            fam["books"][grade] = sorted(pick_book(one, grade, items, names) for one in by_move.values())
    return book, canjuan, fams


def pick_book(cands, grade, items, names):
    """同一招同一档的几种写法只给一件（12-07）：先要名字里带这一档字样的（「立雪求道进阶篇」压过
    「立雪求道(掌法)」；没给名字表不算扣分），再要 SkillMaxLevel＝该档上限的（乱势八谋招 07 新版
    _fc Max 3 压过旧版「入门篇1-2」Max 2；太极拳 _rm_a），最后取节名最短的（魅泣刺 _zj 压过 _zj_bc）。"""
    def rank(s):
        shown = items[s].get("Name", "")
        shown = names.get(shown, shown) if names else ""
        return bool(shown) and grade not in shown, items[s].get("SkillMaxLevel", "") != str(BAND_LEVEL[grade]), len(s), s

    return sorted(cands, key=rank)[0]


def _live(fams):
    """不是空壳的族（tbook_ / tibook_ 前缀那种没页没书的族不参与「唯一命中」；单测里的 {} 桩不算空壳）。"""
    return [b for b, fam in fams.items()
            if not (isinstance(fam, dict) and "pages" in fam and not fam["pages"] and not fam.get("books"))]


def token_base(sec, fams):
    """节名缩写 → 唯一命中的族（box_jinwu_cjhyy_001 → book_CS_jh_cjhyy）：节名按非字母
    数字切词，词（≥3 位、非停用词）须整段等于族 base 的某一段，且只命中一个族。"""
    live = _live(fams)
    for t in re.split(r"[^A-Za-z0-9]+", sec):
        if len(t) < 3 or t.isdigit() or t.lower() in STOP_TOKENS:
            continue
        hits = sorted(b for b in live if t.lower() in b.split("_"))
        if len(hits) == 1:
            return hits[0]
    return None


def alias_base(toks, fams):
    """分段组合 → 唯一命中的族。"""
    hits = sorted(b for b in _live(fams) if toks and set(toks) <= set(b.split("_")))
    return hits[0] if len(hits) == 1 else None


def one_spec(text):
    """说明只写了一种规格（同一门武学、同一个层 / 篇）：写了几种的是条件箱 / 多武学箱。说明没写
    规格时算「一种」（只能靠箱名）。"""
    specs = [p for p in desc_specs(text) if p[1] in ("grade", "layer", "range")]
    if not specs:
        return True
    a0, k0, s0 = specs[0]
    return all(k == k0 and s == s0 and (not a or not a0 or same_art(a0, a)) for a, k, s in specs)


def learn_aliases(items, descs, fams):
    """从数据里习得「武学名 → 件族」：按节名缩写分组，组里每个开包族箱的箱名武学（箱名带规格时）
    与说明武学都得是同一门，全组也只有这一门，才记（box_jinwu_jgmnc_09「金刚魔吟杵9层一套」→
    book_CS_jh_jgmnc；box_drop_dqd_01 箱名「陪风」、说明「陪风刀诀」→ book_CS_jy_dqd）。
    组里只要有一箱箱名与说明说的不是同一门、或出现了第二门武学，整组不记——节名缩写只说明
    箱子放在哪一族的活动里，不保证它开的就是这一族（xlxf 组里混着提「打狗八绝」的箱子）。
    概率箱 / 条件箱（CHANCE / 多种规格）不参与。一个武学名落在两个族也不记。→ {武学名: base}。"""
    groups = {}
    for sec, kv in items.items():
        text = descs.get(sec, "")
        if kv.get("script") not in df.OPEN_SCRIPTS or CHANCE.search(text) or not one_spec(text):
            continue
        base = token_base(sec, fams)
        if not base:
            continue
        a, k, spec = parse_name(kv.get("Name", ""))
        arts = set()
        if k in ("layer", "range", "grade") and looks_like_art(a):
            arts.add(_norm_art(a))
        for da, _, _ in desc_specs(text):
            if looks_like_art(da):
                arts.add(_norm_art(da))
        if not arts:
            continue
        first = sorted(arts)[0]
        groups.setdefault(base, []).append(arts if all(same_art(first, x) for x in arts) else {None})
    learned = {}
    for base, sets in groups.items():
        arts = set()
        for one in sets:
            arts |= one
        if None in arts:
            continue
        first = sorted(arts)[0]
        if all(same_art(first, x) for x in arts):
            for a in arts:
                learned.setdefault(a, set()).add(base)
    return {a: sorted(b)[0] for a, b in learned.items() if len(b) == 1}


def art_variants(art):
    """同一门武学的各种写法：本体、去括注 / 古谱尾缀、新旧名对照表（ART_SAME）里的另一边。"""
    out = []
    for a in (art or "", _norm_art(art)):
        if a and a not in out:
            out.append(a)
        for x, y in ART_SAME:
            for p, q in ((x, y), (y, x)):
                if a == p and q not in out:
                    out.append(q)
    return out


def ng_base(art, fams):
    """内功层书族（fams 里 "ng:" 开头的键）：内功名要写得上，或同长只差一个字（摩珂心经 / 摩诃心经）；
    不用 same_art 的二字公共前缀规则，多义不猜。"""
    art = art or ""
    if not NG_SUFFIX.search(art):
        return None
    for a in art_variants(art):
        if NG_PREFIX + a in fams:
            return NG_PREFIX + a
    hits = sorted(k for k in fams if k.startswith(NG_PREFIX)
                  and len(k) == len(NG_PREFIX) + len(art) and sum(x != y for x, y in zip(k[len(NG_PREFIX):], art)) <= 1)
    return hits[0] if len(hits) == 1 else None


def find_base(sec, art, book, fams):
    """武学件族：内功层书 → 秘籍件 → 手写别名 → 节名内嵌 base → 节名缩写 → 习得别名（同一门武学的
    新旧名都试一遍）。→ (base, 桥) 或 (None, "")。"""
    art = art or ""
    key = ng_base(art, fams)
    if key:
        return key, "内功层书"
    for a in art_variants(art):
        for name in (a, a + "（古谱）"):
            b = book.get(name)
            if b and b.lower() in fams:
                return b.lower(), "秘籍件"
        b = alias_base(ART_ALIAS.get(a), fams)
        if b:
            return b, "武学名别名"
    m = EMBED_BASE.match(sec)
    if m and m.group(1).lower() in fams:
        return m.group(1).lower(), "节名内嵌"
    b = token_base(sec, fams)
    if b:
        return b, "节名缩写"
    for a in art_variants(art):
        b = LEARNED.get(a)
        if b:
            return b.lower(), "武学名别名"
    return None, ""


def layer_pieces(fam, layer):
    """第 layer 层每招的件：有页给页；没页按层带给档位书。→ (件节列表, 用到的档或 None)。"""
    pages = sorted(s for _, p, s in fam["pages"] if p == layer)
    if pages:
        return pages, None
    grade = grade_of_level(layer) if 1 <= layer <= MAX_LAYER else None
    books = sorted(fam["books"].get(grade, [])) if grade else []
    return books, (grade if books else None)


def spec_items(fam, kind, spec):
    """规格 → 件节列表（每招各 1）。→ (节列表, 依据文案)；给不出 → ([], "")。"""
    if fam.get("ng"):  # 内功层书：只有「第 N 层」、没有档位书；同一层有多个写法的件取节名最小的那个
        layers = [spec[0]] if kind == "layer" else (list(range(spec[0], spec[1] + 1)) if kind == "range" else [])
        by_layer = {}
        for _, p, s in fam["pages"]:
            if p in layers:
                by_layer.setdefault(p, []).append(s)
        if not by_layer:
            return [], ""
        given = sorted(by_layer)
        span = "第%d层" % given[0] if len(given) == 1 else "第%d-%d层" % (given[0], given[-1])
        return [sorted(by_layer[p])[0] for p in given], "内功%s书 %d 本" % (span, len(given))
    if kind == "grade":
        books = sorted(fam["books"].get(spec, []))
        if books:
            return books, "%s篇书 %d 招" % (spec, len(books))
        pages = sorted(s for _, p, s in fam["pages"] if p in GRADE_PAGES.get(spec, ()))
        if pages:
            return pages, "古谱第 %s 页 %d 招" % ("/".join(str(p) for p in GRADE_PAGES[spec]),
                                                 len({mv for mv, p, _ in fam["pages"] if p in GRADE_PAGES[spec]}))
        return [], ""
    layers = [spec[0]] if kind == "layer" else list(range(spec[0], spec[1] + 1))
    secs, parts, given = [], [], []
    for n in layers:
        pieces, grade = layer_pieces(fam, n)
        if not pieces:
            continue
        if grade is None:
            parts.append("第%d页 %d 招" % (n, len(pieces)))
        elif grade not in given:  # 一本书覆盖整个层带，只给一次
            given.append(grade)
            parts.append("%s书 %d 招" % (grade, len(pieces)))
        secs += pieces
    return sorted(set(secs)), "＋".join(parts)


def repeated_moves(fam, secs):
    """选出的件里「同一招同一角色（页号 / 档）给了两件」的 (招, 角色) 列表。

    有的页位件 script 写的是 SkillBook（…fmzf0101「疯魔噬日1」Max=1、…0102 Max=2）：层带把它们
    都认成入门书，「入门篇」就会每招给两件。这种族不猜——给不出干净的「每招各 1 件」就不填。
    """
    role = {s: (mv, "第%d页" % p) for mv, p, s in fam["pages"]}
    for grade, lst in fam["books"].items():
        for s in lst:
            m = MEMBER.match(s)
            if m:
                role[s] = (int(m.group("move")), grade + "书")
    count = {}
    for s in secs:
        if s in role:
            count[role[s]] = count.get(role[s], 0) + 1
    return sorted(k for k, v in count.items() if v > 1)


def resolve(sec, art, kind, spec, book, canjuan, fams):
    """→ ([(件节, 数量)], 依据) 或 (None, 原因)。"""
    if kind == "canjuan":
        cj = canjuan.get(art) or canjuan.get(art + "（古谱）")
        if not cj:  # 名字带修饰的残卷件（【回弓射犬(古谱)武技残卷）包含式唯一命中
            cands = [k for k in canjuan if art in k or k in art]
            if len(cands) == 1:
                cj = canjuan[cands[0]]
        return ([(cj, spec)], "残卷件×%d" % spec) if cj else (None, "无残卷件（%s残卷）" % art)
    base, bridge = find_base(sec, art, book, fams)
    if not base:
        return None, "武学无秘籍/页族（%s）" % art
    secs, basis = spec_items(fams[base], kind, spec)
    if not secs:
        fam = fams[base]
        return None, "规格 %r 无件（现有页 %s / 档位书 %s）" % (
            spec, sorted({p for _, p, _ in fam["pages"]}), sorted(fam["books"]))
    repeat = repeated_moves(fams[base], secs)
    if repeat:
        return None, "同招同角色重复（%s）" % "、".join("招%02d %s" % r for r in repeat[:3])
    return [(s, 1) for s in secs], "%s（%s）" % (basis, bridge)


def _taken(low, status, contents, own, human, fallback):
    """这个箱轮不到本生成器管：人工表写了 / 报告已解析（别人给的清单）/ box_contents 里别人的清单。

    own（本生成器上一版的箱）既不算「box_contents 已有」，也不把报告回显的 fixed/override 当
    已解析——否则拼接 / 全量重建之后重跑会把自己的产物全判成已配置。fallback（分布兜底盖住的箱）
    同样不算「别人已配置」：那是没数据时的通用兜底，说明写明武学规格的由这里接管。
    """
    st = status.get(low, "")
    if low in human:
        return True
    if st.startswith(("fixed/", "rule/")) and not (low in own and st == "fixed/override") and low not in fallback:
        return True
    return low in contents and low not in own and low not in fallback


def collect_todo(named, status, contents, own, human, fallback=frozenset()):
    """待定箱：开包族、名字域专属判招式、报告未解析、box_contents 无清单、人工表没写。"""
    todo = []
    for sec, (name, script) in named.items():
        if script not in df.OPEN_SCRIPTS:
            continue
        low = sec.lower()
        if _taken(low, status, contents, own, human, fallback):
            continue
        if df.domain_tag(sec, name) != "招式":
            continue
        todo.append(sec)
    return sorted(todo)


def collect_desc_todo(items, descs, status, contents, own, human, fallback=frozenset()):
    """说明写明「某门武学第 N 层 / N 篇」的开包族箱（12-07）：名字不带礼包 / 礼盒的不在礼包
    名集里，按说明认；名字本身就是「武学＋层 / 页」的也认。概率箱 / 条件箱（有机会 / 阶段 /
    多句「获得」）不进。"""
    todo = []
    for sec, kv in items.items():
        if kv.get("script") not in df.OPEN_SCRIPTS:
            continue
        low = sec.lower()
        if _taken(low, status, contents, own, human, fallback):
            continue
        text = descs.get(sec, "")
        if CHANCE.search(text) or not one_spec(text):
            continue
        parsed = parse_name(kv.get("Name", ""))
        if parsed[1] in ("layer", "range", "grade") and looks_like_art(parsed[0]):
            todo.append(sec)
            continue
        spec = parse_desc(text)
        if spec and spec[1] in ("grade", "layer", "range"):
            todo.append(sec)
    return sorted(todo)


def load_report(path):
    """boxgen_report.tsv → {箱号（小写）: (报告名, desc)}；desc 取 legacy 之后最后一个非空列。"""
    out = {}
    with io.open(path, encoding="utf-8-sig") as f:
        f.readline()
        for line in f:
            c = line.rstrip("\n").split("\t")
            tail = [x for x in c[4:] if x and x != "none"]
            if len(c) >= 4:
                out[c[0].strip().lower()] = (c[1], tail[-1] if tail else "")
    return out


def xml_text(s):
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace('"', "&quot;")


def render(done):
    """→ overrides 方言文本。done：[(节, 名, [(件, 数量)], 依据)]。"""
    out = ['<?xml version="1.0" encoding="utf-8"?>',
           "<!-- 招式族定稿（tools/boxgen/skill_pack_fill.py 生成；请勿手改）。",
           "     现行说明（没写规格时依次箱名 / 报告名）→ 层/篇规格 → 武学件族，每招各 1 件：",
           "     X篇＝该档档位书全招（没档位书的古谱老族给页）；第N层＝第N页，",
           "     没页的层带落入门/进阶/中阶/高阶/精研书；无层无篇不填。",
           "     重生成：python -I tools/boxgen/skill_pack_fill.py -root 数据根（重跑幂等）。 -->",
           "<Overrides>"]
    for sec, name, rows, basis in done:
        out.append('  <Box id="%s" note="招式族定稿｜%s｜%s">' % (sec, xml_text(name), xml_text(basis)))
        out.append("    <Fixed>")
        for item, amount in rows:
            out.append('      <Item item="%s" amount="%d"/>' % (item, amount))
        out.append("    </Fixed>")
        out.append("  </Box>")
    out.append("</Overrides>")
    return "\n".join(out) + "\n"


def blocks_text(done):
    """→ box_contents 方言块（箱号小写，供拼接）。"""
    out = []
    for sec, _, rows, _ in done:
        out.append('  <Box id="%s">\n%s\n  </Box>\n' % (
            sec.lower(), "\n".join('    <Item item="%s" min="%d" max="%d" />' % (i, n, n) for i, n in rows)))
    return "".join(out)


def write_atomic(path, text):
    tmp = path + ".tmp"
    with io.open(tmp, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)
    os.replace(tmp, path)


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("-root", required=True, help="数据根（读 share/item/tool_item.ini 与 text/chineses）")
    ap.add_argument("-out", default=OUTPUT, help="定稿覆写 XML")
    ap.add_argument("-report", default=df.REPORT, help="boxgen 报告（取报告名与 desc 旁证规格）")
    ap.add_argument("-list", default="", help="无数据清单 TSV（节/名/原因）")
    ap.add_argument("-blocks", default="", help="拼接用 box_contents 方言块输出")
    args = ap.parse_args()

    named = df.load_named(args.root)
    status = df.load_status()
    contents = {k.lower() for k in df.load_contents()}
    own, human = df.load_box_ids(args.out), df.load_box_ids(df.HUMAN)
    report = load_report(args.report)
    items = load_items(args.root)
    descs = load_descs(args.root, items)
    book, canjuan, fams = build_indexes(items, load_stringnames(args.root))
    LEARNED.clear()
    LEARNED.update(learn_aliases(items, descs, fams))
    # 分布兜底（distribution_fill.py）盖住的箱不算「别人已配置」：说明写明武学规格的由这里接管
    fallback = df.load_box_ids(df.OUTPUT)
    name_todo = set(collect_todo(named, status, contents, own, human, fallback))
    desc_todo = set(collect_desc_todo(items, descs, status, contents, own, human, fallback))
    todo = sorted(name_todo | desc_todo)

    done, nolist = [], []
    for sec in todo:
        name = items.get(sec, {}).get("Name") or named.get(sec, ("", ""))[0]
        report_name, report_desc = report.get(sec.lower(), ("", ""))
        cands, why = spec_candidates(name, report_name, descs.get(sec, ""), report_desc)
        rows = first = None
        for art, kind, spec, source in cands:
            rows, info = resolve(sec, art, kind, spec, book, canjuan, fams)
            first = first or info
            if rows:
                done.append((sec, name, rows, "规格←%s｜%s" % (source, info)))
                break
        if rows:
            continue
        if sec not in name_todo and sec in desc_todo and not parse_desc(descs.get(sec, "")):
            continue  # 靠名字里的层数认进来、说明又没写武学的：不是这套的东西，不进清单
        nolist.append((sec, name, why or first))

    done.sort()
    write_atomic(args.out, render(done))
    if args.blocks:
        write_atomic(args.blocks, blocks_text(done))
    if args.list:
        with io.open(args.list, "w", encoding="utf-8") as f:
            f.write("节\t名\t原因\n")
            for sec, name, why in nolist:
                f.write("%s\t%s\t%s\n" % (sec, name, why))
    print("招式族待定 %d：定稿 %d 箱 %d 行；无数据 %d；习得别名 %d" % (
        len(todo), len(done), sum(len(r) for _, _, r, _ in done), len(nolist), len(LEARNED)))
    reasons = {}
    for _, _, why in nolist:
        key = why.split("（")[0]
        reasons[key] = reasons.get(key, 0) + 1
    print("无数据原因:", reasons)


if __name__ == "__main__":
    main()
