# -*- coding: utf-8 -*-
"""boxgen.py — 包裹类物品开包内容物还原（箱 → 内容物 / 条件分支规则 → Lua）。

为什么要重建：官方掉落包正文从未随客户端发布（drops_mvp.json 自述「MVP engineered
drop packs」，是 2433 线合成的 3～4 条药品阶梯，不采信）。客户端 desc_*.idres 的箱子
描述文案（「内含 X*N」「男性角色可获得…」「右键打开可获得 X 第 9 层书页」）是唯一
可靠的「箱 → 内容物」来源。

源（-root 数据根；-text 文本目录可给多处，先给的优先）：
  share/item/*.ini               物品模板行（script=BoxItem/CompensateItem…）
  text/chineses/stringname.idres 物品显示名
  text/chineses/desc*.idres      物品描述（desc_<cfg> / desc_<cfg>_N 分页）
  share/rule/condition*.ini      条件号语义（@CompensateItemRec 的条件门）
  share/drop/box_contents.xml    上一版对照表（本工具解不出的箱按「legacy」沿用；数据根里只有旧版 .json 的照读）

还原手法（按优先序）：
  1. 数据分支  @CompensateItemRec 的条件号 → condition.ini 翻成判定；ref 是物品 /
               箱子号的直接成支（ref 是 drop_* 掉落包的正文缺失，解不出）
  2. 文案分支  「男性角色可获得 A，女性角色可获得 B」「九阴志 X 开启后可随机获得 A、B」
               一类条件句 → 分支 / 随机规则（box_conditional.xml → Lua）
  3. 文案清单  给予动词之后的内容段做物品名词典最长匹配，量词取名字前后的 *N / N个
  4. 书页包    「X 第 N 层书页」「第 A-B 层书页」按武学 / 内功书页目录展开
  5. 箱名直配  箱名（剥「礼包/礼盒/锦盒…」）＝某件非箱物品的本名 → 开出本体
  6. legacy     上一版对照表里的条目（含当年的手工 / 贵重兜底，不冒充还原）

分支的取值口径：条件属性宿主读不到（门派 / 九阴志阶段一类未建模）时取 fallback
指定的那一支（生成器只给「全部分支都建立在读不到的属性上」的箱设 fallback＝首支），
读得到但都不匹配（如无门派开按门派分支的箱）则不开——不白扣件。

输出（-out 目录，缺省仓内 testdata）：
  share/drop/box_contents.xml        固定全发清单（item_boxes.xml 的箱内容源）
  share/drop/box_conditional.xml     条件分支 / 随机箱的规则表（Lua 的生成源，也是人读的还原结论）
  lua/item/box/<箱id>.lua            条件箱的物品脚本（can_use / on_use；共用 box_runtime.lua）
  lua/item/box/box_runtime.lua       共用运行时（tools/boxgen/box_runtime.lua 原样拷贝）
  share/drop/boxgen_report.tsv       逐箱还原状态（source / 未解析片段），抽样复核用
  ini/Item/item_boxes.xml            服务端礼盒内容物配置（固定清单 + drops_mvp.json 权重包 + 缺包兜底
                                     阶梯；internal/itembox 读它。build 自动生成，也可单跑 itemboxes）

两张表的 XML 方言：箱是 <Box id>，开出物是 <Item item min max>（固定清单）/ <Item item
amount name>（规则表）；判定树是 <When>——else / 属性比较（prop 与 eq|ne|ge|le）/ unk 写成
属性，all / any / not 是 <All> <Any> <Not> 子组。读写互逆（when_el / when_dict、put_rule /
rule_dict），人工覆写表 overrides.xml 用同一套方言。

用法：
  python -I tools/boxgen/boxgen.py -root <Res> -text <Res>/text/chineses -text <另一处 text/chineses> -out testdata
  python -I tools/boxgen/boxgen.py itemboxes -root <Res>    只重建 item_boxes.xml（手里已有 box_contents.xml 时）
"""
import argparse
import bisect
import collections
import csv
import glob
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import xml.etree.ElementTree as ET

sys.stdout.reconfigure(encoding="utf-8", errors="replace")

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
DEFAULT_ROOT = r"E:/Game/9yin/9yin-server-go2/Res"
DEFAULT_OUT = os.path.join(REPO_ROOT, "testdata")
DEFAULT_EXTRA_TEXTS = [r"E:/Workspace/project/game/resources/text/chineses"]
DEFAULT_OVERRIDES = os.path.join(HERE, "overrides.xml")
# 分布兜底覆写（distribution_fill.py 生成）：与 overrides.xml 同方言，同键时人工表胜。
DEFAULT_OVERRIDES_DISTRIBUTION = os.path.join(HERE, "overrides_distribution.xml")
# 招式族定稿覆写（skill_pack_fill.py 生成）：同上；与分布兜底不重叠（域专属箱不进分布兜底）。
DEFAULT_OVERRIDES_SKILL = os.path.join(HERE, "overrides_skill.xml")

# Box 族逻辑类。GCBoxItem（限时多用匣）/ ChoiceBoxItem（自选窗）/ TreasureChest /
# FurnitureBox 走各自的界面链路，不是「开了就发」，单列排除。
BOX_SCRIPTS = {"BoxItem", "CompensateItem", "GCBoxItem", "ChoiceBoxItem", "FurnitureBox", "TreasureChest"}
OPEN_SCRIPTS = {"BoxItem", "CompensateItem"}  # 进还原范围的
PAGE_SCRIPTS = {"SkillPage", "SkillBook", "SkillScroll", "SetWuXueLevelItem", "SiNeiItem"}
ITEM_FILES = ["equipment.ini", "tool_item.ini", "tool_item_hw.ini", "giftbox.ini"]  # 后面的覆盖前面的同名节

# 辨识宝物（treasure_* 装备域走鉴定链路），不进开箱对照。
SKIP_ID = re.compile(r"^(?:tdropbox|tdrop_|treasure_hht_\d+$)", re.I)

_BR = str.maketrans("（）【】〔］［］｛}", "()[][][]{}")
_PLAIN = str.maketrans("", "", "()[]{}【】（）「」“”\"'《》〈〉·_- ")
_WS = str.maketrans("", "", " \u3000\xa0\t\r")


def norm(s):
    """比较用归一：全角括号→半角、去空白。物品名与描述文案同口径。"""
    return s.translate(_BR).translate(_WS)


def plain(s):
    """更宽的归一：再去掉一切括号 / 连接符（箱名直配用）。"""
    return norm(s).translate(_PLAIN)


def read_text(path):
    raw = open(path, "rb").read()
    try:
        return raw.decode("utf-8-sig")
    except UnicodeDecodeError:
        return raw.decode("gb18030", errors="replace")


def load_idres(path, out):
    """idres 文本表（k=v，先出现的优先；键小写）。"""
    if not os.path.exists(path):
        return 0
    n = 0
    for line in read_text(path).splitlines():
        if "=" in line:
            k, v = line.split("=", 1)
            k = k.strip().lower()
            if k and k not in out:
                out[k] = v.strip()
                n += 1
    return n


def parse_ini(path, multi=False):
    """ini 节表 {节: {键: 值}}；multi=True 时 @ 开头的键收成列表（同名多行）。"""
    items, cur = {}, None
    if not os.path.exists(path):
        return items
    for line in read_text(path).splitlines():
        s = line.strip()
        if not s or s.startswith(";") or s.startswith("//"):
            continue
        if s.startswith("[") and "]" in s:
            sec = s[1:s.find("]")].strip()
            cur = None if sec.startswith("//") else items.setdefault(sec, {})
        elif "=" in s and cur is not None:
            k, v = s.split("=", 1)
            k, v = k.strip(), v.strip()
            if multi and k.startswith("@"):
                cur.setdefault(k, []).append(v)
            else:
                cur[k] = v
    return items


def clean_html(text):
    text = re.sub(r"<br\s*/?>", "\n", text, flags=re.I)
    text = re.sub(r"<[^>]+>", "", text)
    for a, b in (("&nbsp;", " "), ("&lt;", "<"), ("&gt;", ">"), ("&amp;", "&"), ("&quot;", '"')):
        text = text.replace(a, b)
    return text


def key_of(cfg):
    """配置号统一小写输出（运行时查表不分大小写；模板行大小写不一）。"""
    return cfg.lower()


# ---- 量词 ----
UNIT = (r"(?:个|张|颗|枚|本|套|份|件|粒|瓶|袋|块|片|匹|根|把|页|卷|次|天|小时|日|月|年|周|锭|两|文|金|"
        r"点|捆|包|盒|坛|箱|对|双|组|副|条|串|朵|株|棵|斤|尺|丈|升|斗|石|味|种|支|枝|杆|柄|门|座|间|处|声|回|度|级|层|重|倍|成|分)")
_CN = {"零": 0, "一": 1, "二": 2, "两": 2, "三": 3, "四": 4, "五": 5, "六": 6, "七": 7, "八": 8, "九": 9}
_CN_DIG = "零一二三四五六七八九"


def cn2int(s):
    """中文数字（～百位）→ 整数；不是中文数字返回 None。"""
    if not s or any(ch not in _CN and ch not in "十百" for ch in s):
        return None
    total, num = 0, 0
    for ch in s:
        if ch in _CN:
            num = _CN[ch]
        elif ch == "十":
            total += (num or 1) * 10
            num = 0
        elif ch == "百":
            total += (num or 1) * 100
            num = 0
    return total + num


def int2cn(n):
    """1～999 → 中文数字（与书页命名同款：七十三 / 十五 / 八 / 一百零八）。"""
    if n < 10:
        return _CN_DIG[n]
    if n < 20:
        return "十" + (_CN_DIG[n % 10] if n % 10 else "")
    if n < 100:
        return _CN_DIG[n // 10] + "十" + (_CN_DIG[n % 10] if n % 10 else "")
    rest = n % 100
    head = _CN_DIG[n // 100] + "百"
    if rest == 0:
        return head
    if rest < 10:
        return head + "零" + _CN_DIG[rest]
    if rest < 20:
        return head + "一" + int2cn(rest)
    return head + int2cn(rest)


# 词条头部的量：`10个` / `一份`，可跟「不绑定的」「珍贵的」一类修饰（名字本体之前）。
_QUANT_HEAD = re.compile(r"^(?:(?P<n>\d{1,5}|[一二两三四五六七八九十百]{1,4})\s*(?P<u>" + UNIT + r"))?(?:[^，。、；:：\s]{0,6}?的)?")
# 词条尾部的量：`*10` / `×10` / `10个`，前面可夹「(绑定)」一类后缀；光秃秃的数字只认三位以内。
_QUANT_TAIL = re.compile(r"(?:(?P<b>\((?:绑定|已绑定|不绑定|限时|永久)\)))?"
                         r"(?:[＊*×xX](?P<n1>\d{1,6})|(?<!第)(?P<n2>\d{1,6})(?P<u2>" + UNIT + r")|(?<!第)(?P<n3>\d{1,3}))?$")
# 「A、B 各 3 个」。
_EACH = re.compile(r"各\s*(\d{1,5})\s*" + UNIT)
# 货币 / 点数（不是物品，清单里出现只记账）。
CAPITAL_WORD = re.compile(r"^(?:绑定|不绑定)?(?:碎银|官银|黄金|银子|银两|金子|铜钱|金币|修为|真气|声望|贡献|积分|经验|潜能|侠义|恶行|chk|check)")
# 词条分隔：顿号 / 逗号 / 斜杠 / 加号 / 连接词。
SEPARATORS = "、，,/|＋+;；"
CONNECTORS = ("以及", "和", "及", "或", "与")
# 给予动词：其后到句末是内容段。
_LEAD = re.compile(r"(?:随机|概率|几率|有机会|额外|必定|必得|则)?"
                   r"(?:获得|取得|得到|开出|发放|赠送|赠予|给予|送出|派发|内含|含有|包含|内有|装有|装着|内置|"
                   r"附送|附赠|附带|内含有一|含有一|含|里面有|里面装|里有|里装)")
_LEAD_TAIL = re.compile(r"^[：:，,\s]*(?:以下|如下|下列|其中)?[：:]?(?:一[份个套种张枚颗粒瓶](?:[^，。、；\s]{0,4}的)?)?")
# 内容段里的「后话」：从这些词起不再是清单。
_TRAIL = re.compile(r"(?:获得方式|获取途径|获得途径|道具获得途径|道具来源|来源[：:]|注[:：]|打开条件|使用条件|"
                    r"需要|需玩家|需将|需先|方可|可在|可前往|可用于|用于|仅限|有效期|过期|每天|每日|每周|每月|"
                    r"活动(?:时间|期间)|江湖名俊|仅|每个|每份|每人|每次|打开需|使用需|详情|请|建议)")
# 备注括号（括号里是说明而不是清单）。
_NOTE = re.compile(r"[(（]([^()（）]{0,80})[)）]")
_NOTE_WORD = re.compile(r"(?:注|通过|需|方可|每|最多|仅|限|有效|过期|活动|时间|兑换|可|不|将|后|前|才|即|含|其中|"
                        r"非江湖名俊|江湖名俊|有几率|概率|使用后|打开后|未|无法|不能|不会|有)")
# 多选一的措辞（清单里取一件）；「几率 / 概率 / 有机会」是另一档：每件都可能出，
# 语义不明，按随机取一处理并在规则上留 prob 痕。
_PICK_WORD = re.compile(r"随机|之一|一种|任一|其中一个|其中一种|任意一|的一种|其一")
_PROB_WORD = re.compile(r"几率|概率|有机会")
# 行文词（出现在词条里就不是物品名，只用于筛「没认出来的名字」）。
_FLAVOR_WORD = re.compile(r"(?:看看|打开|里面|吧|哦|呢|啊|制成|贵重|只有|知道|存在时间|奖励道具|阶段|点数达到|九阴志：|嘉奖|身份|"
                          r"很多|少量|大量|不同奖励|物品奖励|这份礼盒|全部获取|名俊|当前|将有|可获得|使用|额外|奖励包|"
                          r"机会|可能|角色|玩家|侠士|宗派|门派|称号|可以|能够)")
# 条件句式（在整篇描述上先于清单解析；命中的片段从清单解析里摘掉）。
_SEX = re.compile(
    r"(?P<a>男|女)(?:性)?(?:角色|玩家|侠士|号)?(?:使用后|打开后|打开|使用|开启)?(?:可(?:以)?|将|即)?(?:获得|得到)"
    r"(?P<xa>[^，。；\n]+?)[，,；。\s]*"
    r"(?P<b>女|男)(?:性)?(?:角色|玩家|侠士|号)?(?:使用后|打开后|打开|使用|开启)?(?:可(?:以)?|将|即)?(?:获得|得到)"
    r"(?P<xb>[^，。；\n]+)")
_STAGE = re.compile(
    r"(?:九阴志[“\"]?(?P<ev>[^””，。；\n]{1,24})[”\"]?(?:事件)?(?:开启|完成|开放)后|根据九阴志的?不同)[，,]?\s*"
    r"(?:可(?:以)?|将|会|有)?(?:极)?(?P<rand>随机|有机会|概率|几率|极大概率)?(?:额外|再|有)?(?:获得|得到|开启)"
    r"(?P<x>[^，。；\n]+(?:[、，,][^，。；\n]+)*)")
_SCHOOL = re.compile(r"根据(?:所处|所属|所在|玩家|角色|当前的?|本身的?)*(?:的)?(?:门派|势力|宗派|师门|职业)(?:不同|而定|相异)?"
                     r"[^，。；\n]{0,12}(?:获得|得到|发放|赠送|开出|派发)(?P<x>[^。；\n]*)")
_VIP_BOUND = re.compile(r"非江湖名俊(?:用户|玩家|侠士)?[^，。；\n]{0,8}(?:获得|得到)(?P<x>[^，。；\n]+)")
# 书页包：「X 第 N 层 / 页」「第 A-B 层书页」。
_PAGE_ONE = re.compile(r"(?P<base>[^，。、；：:（）()\s]{1,14}?)第(?P<n>\d{1,3}|[一二两三四五六七八九十百]{1,5})(?:层|页|篇)(?:书页|秘籍|秘笈)?")
_PAGE_RANGE = re.compile(r"第(?P<a>\d{1,3})\s*[-~～至到]\s*(?P<b>\d{1,3})(?:层|页)(?:的)?书页?")
_BASE_STRIP = re.compile(r"^(?:获得|得到|开启|开出|随机|有|的|一整套|整套|一套|对应|完整|一卷|全部|所有)+")
# 名字变体：头部动词 / 尾部修饰括号 / 时限括号 / 品级尾字。
_HEAD_STRIP = re.compile(r"^(?:披风类|防具类|武器类|坐骑类|饰品类|风物志类|风物志|时装类|发型类|获得|得到|开启|开出|随机|有机会|一个|一份|一套|一整套|整套|对应的|完整的|不绑定的|绑定的|精美的|珍贵的|" +
                         r"打开后|使用后|并|且|还|另|再|也|可|将|的)+")
_TAIL_MOD = re.compile(r"[(（](?:绑定|已绑定|不绑定|限时|永久|活动)[)）]")
_TIME_BOX = re.compile(r"[(（][0-9一二三四五六七八九十半]+(?:天|小时|周|个月|点积分)[)）]?$")
_GRADE_TAIL = re.compile(r"(?:上等|中等|下等|上品|中品|下品)$")

# 纯泛称的箱名：箱名直配不认（「一个包裹」「包袱」剥完只剩量词或本身就是容器词）。
GENERIC_BOX_NAME = re.compile(
    r"^(?:[一二三四五六七八九十]+个)?(?:的)?(?:包裹|包袱|锦盒|礼盒|礼包|宝盒|宝箱|木匣|匣子|盒子|布袋|锦囊|福袋|礼匣|袋子|"
    r"奖励|宝袋|神秘礼包|精美礼包|豪华礼包|大礼包|活动奖励礼盒|活动礼包|活动礼盒|新手礼包|超值礼包)$")
BOX_WORD = re.compile(r"(?:大礼包|礼包|礼盒|锦盒|宝盒|幸运包|包裹|奖励包|礼匣|宝匣|福袋|秘籍盒|秘笈包|秘笈盒|盒子|布袋|锦袋|"
                      r"宝箱|匣子|武学书卷|书卷|武学包|内功包|秘籍包|残卷包|书页包|奖励|赠礼|豪礼)$")
BOX_PAREN = re.compile(r"(?:[(](?:贵重箱|礼盒|礼包|锦盒|宝箱|包裹|绑定|已绑定|限时)[)])$")

# 不进词典的词：货币 / 泛称（清单里出现也不是物品）。
STOP_NAMES = {
    "碎银", "官银", "黄金", "银子", "银两", "钱币", "金币", "铜钱", "修为", "真气", "声望", "贡献", "积分", "经验", "潜能",
    "包裹", "锦盒", "礼盒", "礼包", "宝盒", "宝箱", "材料包", "奖励包", "福袋", "锦囊", "盒子", "礼匣", "宝匣", "奖励", "秘籍盒",
    "碎银子", "道具", "物品", "东西", "奖励物品", "神秘奖励", "随机奖励", "一份", "一个", "一些", "若干", "随机", "秘笈",
    "武学秘籍", "武功秘籍", "内功秘籍", "秘籍残页", "古谱残卷", "进阶篇", "入门篇", "中阶篇", "高阶篇", "套装", "锦囊袋",
    "秘籍", "残卷", "书页", "宝物", "秘籍残页", "饰品", "材料", "药品", "丹药", "装备", "武器", "时装", "称号", "配方", "表情",
}
# 泛称：不带数量的裸提及是行文（「获得药物」「装有配方」），带数量才是清单项。
GENERIC_BARE = {
    "药物", "装备", "武器", "秘籍", "配方", "材料", "道具", "奖励", "礼包", "物品", "丹药", "卷轴", "图纸", "坐骑", "时装", "称号",
    "宝石", "工具", "药品", "食物", "佳肴", "卡片", "令牌", "凭证", "兑换券", "礼券", "宝箱", "钥匙", "碎片", "残页", "残卷", "书页",
    "秘笈", "锦囊", "福袋", "包裹", "礼物", "礼盒", "锦盒", "内丹", "丹方", "图谱", "批注书", "批注", "真气", "修为丹", "灌注丹",
}
# 人工别名：文案写法与登记名对不上的错别字 / 别称（沿用 2433 线 boxgen_rebuild.py 的裁决，
# 取值都是模板行实存的号）。箱名括注里只有一个物品的（「奖励包（授业自习丹）」）由程序自动补成别名。
ALIAS = {
    "授业自习丹": "box_20240919_dmfs_fc_001",            # 奖励包（授业自习丹）
    "仓库扩充凭证": "bag_expand_01",                      # 扩充包裹锦盒
    "浣洗卷": "box_spring_festival_huanxijuan",           # 【浣洗卷】礼包
    "宝物技能洗练券": "treasure_skill_reset",             # 宝物技能洗炼券（练 / 炼）
    "打造台锦盒": "box_hd_dzt",                           # 【打造台】锦盒
    "乐山嫩豆花": "cs_shejian_1002",                      # 佳肴·乐山嫩豆花
    "煎饼卷大葱": "cs_shejian_1001",                      # 佳肴·煎饼卷大葱
    "大侠很忙折扣券": "box_item_zhanling_dy_001",         # “大侠很忙折扣券”礼包
    "混元易经丹": "faculty_event_02",                     # 混元易筋丹（文案错别字）
}
# 套装包括注：篇章 / 层号区间 / 指定页。
_SET_NAME = re.compile(r"^(?P<art>.{2,14}?)(?:古谱)?(?:礼包|礼盒|锦盒|包裹|书卷)[（(](?P<part>[^（）()]{1,10})[)）]$")
_SET_GRADE = re.compile(r"[“\"](?P<art>[^”\"]{2,16}?)[””\"）)]所有(?P<grade>入门|进阶|中阶|高阶)篇")
_SET_PAGE = re.compile(r"[“\"](?P<art>[^”\"]{2,16}?)[””\"）)]第(?P<a>[一二两三四五六七八九十]{1,3})(?:[、，,](?P<b>[一二两三四五六七八九十]{1,3}))?(?:层|页)")
_GRADES = ("入门", "进阶", "中阶", "高阶")
# 旧表（2433 线）的「贵重标准包」：当年给无清单贵重箱编的兜底，不算还原。
RARITY_PACK = {("item_lzy_cbt_dhdj003", 3), ("zhenqi_item_009", 1), ("item_jqsjy_zyb006", 1), ("item_2108_dy_18", 1)}


CANON = {}  # 小写号 → 模板行原样大小写（Context 建词典时填）

# 特殊行白名单（官网公告口径的非道具授予；与服务端 internal/itembox 的
# specialKinds 同集）：vip＝江湖名俊天数、faculty＝修为点数、zhenqi＝真气点数、
# money＝碎银两数。box_contents.xml / item_boxes.xml 里写成 <Special kind amount/>。
SPECIAL_KINDS = {"vip": "江湖名俊天数", "faculty": "修为点数", "zhenqi": "真气点数", "money": "碎银两数"}


class Grant(object):
    """一件开出物。item 是模板行原样大小写的号（Lua 里发它、物品目录查找是精确匹配）；
    key 是小写号（对照表的键、同件合并都按它）。kind 非空＝特殊行（item 空，不查物品
    目录、不占包位，语义随 kind）。"""

    __slots__ = ("item", "key", "amount", "how", "kind")

    def __init__(self, item, amount, how, kind=""):
        low = key_of(item)
        self.item, self.key = CANON.get(low, item), low
        self.amount, self.how = max(int(amount), 1), how
        self.kind = kind


class Recon(object):
    """一个箱的还原结果。"""

    def __init__(self, cfg, name, script, desc):
        self.cfg, self.name, self.script, self.desc = cfg, name, script, desc
        self.status, self.source, self.note, self.residual = "", "", "", []
        self.fixed = []      # [Grant] 固定清单
        self.rule = None     # dict：分支 / 随机规则
        self.legacy = "none"  # none / same / diff / used
        self.how = set()

    @property
    def key(self):
        return key_of(self.cfg)


class Context(object):
    """全部源数据 + 索引。"""

    def __init__(self, root, text_dirs):
        self.root = root
        item_dir = os.path.join(root, "share", "item")
        self.items = {}
        for fn in ITEM_FILES:
            self.items.update(parse_ini(os.path.join(item_dir, fn), multi=True))
        self.lower = {c.lower(): c for c in self.items}  # 小写号 → 模板行原样大小写
        CANON.clear()
        CANON.update(self.lower)

        # 文本：名字 / 描述（先给的目录优先）。
        self.name, self.desc = {}, {}
        for d in text_dirs:
            load_idres(os.path.join(d, "stringname.idres"), self.name)
        for d in text_dirs:
            for fn in ("desc.idres", "desc2.idres", "desc3.idres", "static_desc.idres"):
                load_idres(os.path.join(d, fn), self.desc)
        for k, v in self.name.items():
            if k.startswith("desc_") and k not in self.desc:
                self.desc[k] = v

        conds = parse_ini(os.path.join(root, "share", "rule", "condition.ini"))
        self.conds = {k: v for k, v in conds.items() if k}
        formulas = parse_ini(os.path.join(root, "share", "rule", "condition_formula.ini"))
        self.formula = {k: v["Formula"].strip() for k, v in formulas.items() if k and v.get("Formula", "").strip()}

        # 显示名：stringname 优先，缺则模板行 Name。
        self.display = {cfg: (self.name.get(cfg.lower()) or kv.get("Name", "")) for cfg, kv in self.items.items()}

        # 物品名词典（归一后 → 号）：非箱物品优先于箱；同名多条取先到者。
        self.index = collections.defaultdict(list)  # 名字前两字 → [(名, 号)]，按长度降序
        self.index1 = {}                           # 单字名
        self.by_name, self.by_plain = {}, {}
        for cfg in sorted(self.items, key=lambda c: (self.items[c].get("script") in BOX_SCRIPTS, c)):
            nm = norm(self.display[cfg])
            if not nm or len(nm) > 48 or nm in STOP_NAMES:
                continue
            self.by_plain.setdefault(plain(nm), cfg)
            if nm in self.by_name:
                continue
            self.by_name[nm] = cfg
            if len(nm) == 1:
                self.index1[nm] = cfg
            else:
                self.index[nm[:2]].append((nm, cfg))
        # 去括号的变体名（「【魅影剑法】残卷」也能以「魅影剑法残卷」命中）：已被别的物品原样名占用的不覆盖。
        for nm, cfg in list(self.by_name.items()):
            if "(" in nm or "[" in nm:
                pn = nm.translate(_PLAIN)
                if len(pn) >= 2 and pn not in self.by_name and pn not in STOP_NAMES:
                    self.by_name[pn] = cfg
                    self.index[pn[:2]].append((pn, cfg))
        # 整段括注去掉的变体（「【捻花功(古谱)】残卷」↔「捻花功残卷」）：只在唯一时收——
        # 「无名(男)」与「无名(女)」去掉括注都成「无名」，两件物品抢一个键就不收。
        dropped, clash = {}, set()
        for nm, cfg in list(self.by_name.items()):
            if "(" not in nm:
                continue
            dn = re.sub(r"\([^()]*\)", "", nm).translate(_PLAIN)
            if len(dn) < 3 or dn in self.by_name or dn in STOP_NAMES:
                continue
            if dropped.setdefault(dn, cfg) != cfg:
                clash.add(dn)
        for dn, cfg in dropped.items():
            if dn not in clash:
                self.by_name[dn] = cfg
                self.index[dn[:2]].append((dn, cfg))
        for lst in self.index.values():
            lst.sort(key=lambda p: -len(p[0]))
        # 箱名括注别名：「奖励包（授业自习丹）」里的「授业自习丹」不是物品名时指向这个箱
        # （同一括注对应多个箱的不算）。
        self.paren_alias = {}
        for cfg, kv in self.items.items():
            if kv.get("script") not in BOX_SCRIPTS:
                continue
            m = re.search(r"[（(]([\u4e00-\u9fff]{3,12})[)）]$", self.display[cfg])
            if not m or m.group(1) in self.by_name or m.group(1) in ALIAS:
                continue
            self.paren_alias.setdefault(m.group(1), cfg)
            if self.paren_alias[m.group(1)] != cfg:
                self.paren_alias[m.group(1)] = ""
        # 近似匹配用：同长同首字的名字一组（一字之差的唯一候选才算命中）。
        self.by_len = collections.defaultdict(set)
        for nm in self.by_name:
            self.by_len[(len(nm), nm[0])].add(nm)
        # 前缀查找用：去括号形态的名字排序表（二分取前缀区间）。
        self.plain_sorted = sorted(self.by_plain)
        self.by_plain = dict(self.by_plain)

        self.page_index = collections.defaultdict(list)  # 书页类物品：名前两字 → [(名, 号)]
        for cfg, kv in self.items.items():
            if kv.get("script") in PAGE_SCRIPTS:
                nm = norm(self.display[cfg])
                if len(nm) >= 2:
                    self.page_index[nm[:2]].append((nm, cfg))

        self.boxes = {c: kv for c, kv in self.items.items() if kv.get("script") in BOX_SCRIPTS}
        self.legacy = load_legacy(root)

    def plain_index(self, prefix, left):
        """排序表里以 prefix 开头的区间端点（二分）。"""
        key = prefix if left else prefix[:-1] + chr(ord(prefix[-1]) + 1)
        return bisect.bisect_left(self.plain_sorted, key)

    # ---- 取值 ----
    def display_of(self, cfg):
        return self.display.get(cfg) or self.display.get(self.lower.get(key_of(cfg)), "")

    def desc_of(self, cfg):
        """描述全页（去标签）。分页键与别的物品自身的键撞车时不取（…_001 与 …_001_1 各是物品）。"""
        low = key_of(cfg)
        pages = []
        if "desc_" + low in self.desc:
            pages.append(self.desc["desc_" + low])
        for n in range(10):
            key = "desc_%s_%d" % (low, n)
            if key in self.desc and ("%s_%d" % (low, n)) not in self.lower:
                pages.append(self.desc[key])
        return clean_html("\n".join(pages))

    def name_of(self, cfg):
        return self.display_of(cfg) or cfg

    # ---- 条件号 → 判定树 ----
    def cond_tree(self, cid, depth=0):
        """condition.ini 的基础条件 / condition_formula 的公式 → when 判定。

        Type 1（玩家属性比较）翻成 {prop, eq|ne|ge, le}；Not=1 套 not；公式按
        & 与、| 或、括号组合。其余类型（Func 19 九阴志阶段一类）翻成 {unk}。"""
        cid = (cid or "").strip()
        if cid in ("", "0"):
            return "else"
        row = self.conds.get(cid)
        if cid in self.formula:
            return self._formula(cid, depth)
        if not row:
            return {"unk": "cond %s 缺行" % cid}
        typ, name = row.get("Type", "").strip(), row.get("Name", "").strip()
        if typ == "1":
            p1 = row.get("Para1", "").strip()
            node = {"prop": name}
            if p1 == "==":
                node["eq"] = self._val(row.get("min", ""))
            elif p1 == "!=":
                node["ne"] = self._val(row.get("min", ""))
            elif p1 == "<>":
                if row.get("min", "").strip():
                    node["ge"] = self._val(row["min"])
                if row.get("max", "").strip():
                    node["le"] = self._val(row["max"])
            else:
                return {"unk": "%s %s %s %s" % (typ, name, p1, row.get("min", ""))}
            return {"not": node} if row.get("Not", "").strip() == "1" else node
        return {"unk": " ".join(x for x in (typ, name, row.get("Para1", ""), row.get("Para2", ""),
                                               row.get("Para3", ""), row.get("min", "")) if x)}

    @staticmethod
    def _val(v):
        v = v.strip()
        try:
            return int(v)
        except ValueError:
            return v

    def _formula(self, cid, depth):
        if depth > 12:
            return {"unk": "cond %s 嵌套过深" % cid}
        tokens = re.findall(r"\d+|[&|()]", self.formula[cid])
        pos = [0]

        def peek():
            return tokens[pos[0]] if pos[0] < len(tokens) else None

        def take():
            t = peek()
            pos[0] += 1
            return t

        def parse_or():
            left = [parse_and()]
            while peek() == "|":
                take()
                left.append(parse_and())
            return left[0] if len(left) == 1 else {"any": left}

        def parse_and():
            left = [parse_atom()]
            while peek() == "&":
                take()
                left.append(parse_atom())
            return left[0] if len(left) == 1 else {"all": left}

        def parse_atom():
            t = take()
            if t == "(":
                inner = parse_or()
                if peek() == ")":
                    take()
                return inner
            if t and t.isdigit():
                return self.cond_tree(t, depth + 1)
            return {"unk": "cond %s 公式残缺" % cid}

        return self.simplify(parse_or())

    def simplify(self, node):
        """判定树整理：and 里出现 unk——其余成立则整支判不了，否则不成立；or 里丢掉 unk
        叶子（剩下的仍能判），全 unk 才整支判不了。两种情况都留 partial 痕。"""
        if isinstance(node, str):
            return node
        if "all" in node or "any" in node:
            is_all = "all" in node
            kids = [self.simplify(k) for k in node["all" if is_all else "any"]]
            unks = [k for k in kids if isinstance(k, dict) and "unk" in k]
            known = [k for k in kids if not (isinstance(k, dict) and "unk" in k)]
            if is_all and not known:
                return {"unk": " & ".join(k["unk"] for k in unks)}
            if not known:
                return {"unk": " | ".join(k["unk"] for k in unks)}
            out = known[0] if len(known) == 1 else {"all" if is_all else "any": known}
            if unks:
                out = dict(out)
                out["unk"] = " & ".join(k["unk"] for k in unks) if is_all else " | ".join(k["unk"] for k in unks)
                if len(known) == 1 and not isinstance(known[0], dict):
                    out = {"all" if is_all else "any": known, "unk": out["unk"]}
            return out
        if "not" in node:
            inner = self.simplify(node["not"])
            return inner if isinstance(inner, dict) and "unk" in inner and "not" not in inner else {"not": inner}
        return node

    # ---- 清单解析 ----
    def match_at(self, text, pos):
        """位置上最长的物品名 → (号, 长度)；没有 → None。"""
        best = None
        if pos + 2 <= len(text):
            for nm, cfg in self.index.get(text[pos:pos + 2], ()):
                if text.startswith(nm, pos):
                    best = (cfg, len(nm))
                    break  # 已按长度降序
        if best is None:
            cfg = self.index1.get(text[pos])
            if cfg is not None:
                best = (cfg, 1)
        return best

    def pages_of(self, base, n):
        """「<base> 第 n 页 / 层 / 篇」→ 书页物品。同名多变体（…_fc / …_jh_2y）取号最短的基样。"""
        bn = norm(base)
        if not bn or n <= 0 or n > 999:
            return []
        pat = re.compile(r"第(?:%d|%s)(?:页|层|篇)" % (n, int2cn(n)))
        hits = [cfg for nm, cfg in self.page_index.get(bn[:2], ()) if nm.startswith(bn) and pat.search(nm)]
        return self.base_variants(hits)

    def layer_pages(self, cfg, a, b):
        """「第 a-b 层书页」：按箱号里的内功书前缀取层页（ng_book_cf_00273_fc_jh_2y 一类）。"""
        m = re.search(r"(ng_book_[a-z0-9]+)", key_of(cfg))
        if not m or b < a or b - a > 200:
            return []
        prefix = m.group(1) + "_"
        pat = re.compile(re.escape(prefix) + r"(\d{3,6})(?:_|$)")

        def layer(c):
            # 号里的数字段：3 位＝层号；5 位＝书号 3 位 + 层号 2 位（ng_book_cf_00273_fc_jh_2y）
            mm = pat.match(key_of(c))
            if not mm:
                return None
            d = mm.group(1)
            return int(d[3:]) if len(d) >= 5 else int(d)

        hits = [c for c, kv in self.items.items()
                if kv.get("script") in PAGE_SCRIPTS and layer(c) is not None and a <= layer(c) <= b]
        # 「第 N 层」写法的层页优先（同层的「第 N 页」是另一套变体）
        layered = [c for c in hits if "层" in self.display[c]]
        return sorted(self.base_variants(layered or hits), key=self._layer_no)

    def _layer_no(self, cfg):
        m = re.search(r"_(\d{3,6})(?:_|$)", key_of(cfg))
        if not m:
            return 0
        d = m.group(1)
        return int(d[3:]) if len(d) >= 5 else int(d)

    def base_variants(self, hits):
        """同显示名的多变体取号最短的一件。"""
        byname = {}
        for c in hits:
            k = norm(self.display[c]).translate(_PLAIN)
            if k not in byname or len(c) < len(byname[k]):
                byname[k] = c
        return list(byname.values())

    def expand_pages(self, region, cfg):
        """内容段里的书页包先展开：命中片段抹掉，书页直接进清单。"""
        grants, notes = [], []
        m = _PAGE_RANGE.search(region)
        if m:
            found = self.layer_pages(cfg, int(m.group("a")), int(m.group("b")))
            if found:
                grants.extend(Grant(c, 1, "pages") for c in found)
                region = region[:m.start()] + "，" + region[m.end():]
        while True:
            m = _PAGE_ONE.search(region)
            if not m:
                break
            base = _BASE_STRIP.sub("", m.group("base"))
            n = int(m.group("n")) if m.group("n").isdigit() else cn2int(m.group("n"))
            found = self.pages_of(base, n) if base and n else []
            if not found:
                break  # 解不出就留给词典（可能本就是别的清单）
            grants.extend(Grant(c, 1, "pages") for c in found)
            region = region[:m.start()] + "，" + region[m.end():]
        return region, grants, notes

    def trail_at(self, sentence, start):
        """内容段的「后话」起点：第一个不在物品名内部的后话词（名字里带「需」「可」一类字眼也不截）。"""
        protected = self.protected(sentence[start:])
        for m in _TRAIL.finditer(sentence, start):
            if not any(s + start < m.end() and m.start() < e + start for s, e in protected):
                return m
        return None

    def protected(self, region):
        """词典最长匹配命中的名字区间（分词时不在名字内部切）。"""
        spans, pos = [], 0
        while pos < len(region):
            m = self.match_at(region, pos)
            if m:
                spans.append((pos, pos + m[1]))
                pos += m[1]
            else:
                pos += 1
        return spans

    def resolve(self, core, loose=False):
        """一个词条的名字 → 物品号：原样 / 别名 → 括号 / 修饰变体；（loose）唯一近似（一字之差）
        与「前缀唯一」（登记名以它开头、后面只多一段括注）。

        近似只对带数字数量的词条开放：行文里的「获得的精美礼包」没有数量，不能靠一字之差
        撞到「精美礼物」上。命中靠的是剥时限括号（「X（14天）」→「X」）时记一笔
        self.timed：宿主没有时限发放，按永久物品发，报告里要看得到。"""
        self.timed = False
        variants = name_variants(core)
        plains = []
        for v in variants:
            pv = plain(v)
            if pv not in plains:
                plains.append(pv)
            cfg = ALIAS.get(v) or ALIAS.get(pv) or self.paren_alias.get(v) or self.by_name.get(v) or self.by_plain.get(pv)
            if cfg:
                self.timed = v != variants[0] and bool(_TIME_BOX.search(variants[0]))
                return cfg
        if not loose:
            return None
        for pv in plains:
            if len(pv) >= 3:
                # 一字之差且唯一（「体型丹药锦盒」→「体型丹药礼盒」）
                near = {self.by_name[nm] for nm in self.by_len.get((len(pv), pv[0]), ())
                        if sum(a != b for a, b in zip(nm, pv)) == 1}
                if len(near) == 1:
                    return near.pop()
            if len(pv) >= 4:
                # 前缀唯一：登记名以它开头、后面只多一段括注（「豹胎易经丸（活动）」），且只对应一件物品。
                # 箱子不算：「捻花功残卷」不能配到「捻花功残卷礼包」上（开出 10 个箱不是文案说的）。
                head = {self.by_plain[nm] for nm in self.plain_sorted[self.plain_index(pv, True):self.plain_index(pv, False)]
                        if len(nm) <= len(pv) + 8 and not self.is_box(self.by_plain[nm])}
                if len(head) == 1:
                    return head.pop()
        return None

    def scan(self, region, cfg, allow_bare=True):
        """内容段 → ([Grant], 没认出来的名字)。

        按分隔符切成词条，逐条剥量词后解析名字。裸提及（词条没有数量）只在有给予
        动词的句子里算数；没给予动词的句子只认带数量的（行文里顺带提到的名字不算）。
        「A、B 各 3 个」给没写数量的词条补 3。"""
        region, page_grants, _ = self.expand_pages(region, cfg)
        low = key_of(cfg)
        each = _EACH.search(region)
        each = int(each.group(1)) if each else 0
        out, unknown = [], []
        self.timed_names = getattr(self, "timed_names", [])
        for token in split_tokens(region, self.protected(region)):
            amount, core, quantified = split_quant(token)
            if not core:
                continue
            loose = quantified and amount is not None and amount > 1
            item = self.resolve(core, loose)
            if item is None:
                if (quantified or allow_bare) and core not in STOP_NAMES and not CAPITAL_WORD.match(core) \
                        and not _FLAVOR_WORD.search(core):
                    unknown.append(core)
                continue
            if key_of(item) == low:
                continue  # 箱子自己（描述里复述箱名）
            if not quantified:
                if not allow_bare or core in GENERIC_BARE:
                    continue  # 行文里顺带提到的名字 / 泛称（「获得药物」）
                amount = each or 1
            if self.timed:
                self.timed_names.append(core)
            out.append(Grant(item, amount, "desc"))
        return self.merge(page_grants + out), unknown

    def content_regions(self, sentence):
        """一句话里的内容段：[(段, 措辞)]。从给予动词起到下一个给予动词 / 后话词 / 句末止。

        措辞：pick＝多选一（随机 / 之一 / 一种），prob＝几率 / 概率，''＝普通清单。
        物品名内部的字眼不算（「VIP7尊享随机礼包」里的「随机」）。"""
        regions, leads = [], list(_LEAD.finditer(sentence))
        for i, m in enumerate(leads):
            # ^ 锚的 match 不认 pos 参数（切片后再匹配）
            start = m.end() + _LEAD_TAIL.match(sentence[m.end():]).end()
            stop = self.trail_at(sentence, start)
            end = leads[i + 1].start() if i + 1 < len(leads) else len(sentence)
            if stop is not None:
                end = min(end, stop.start())
            region = sentence[start:end]
            masked = mask_spans(region, self.protected(region))
            wording = ""
            if _PICK_WORD.search(m.group(0)) or _PICK_WORD.search(masked):
                wording = "pick"
            elif _PROB_WORD.search(m.group(0)) or _PROB_WORD.search(masked):
                wording = "prob"
            regions.append((region, wording))
        return regions

    def parse_regions(self, text, cfg):
        """一句话（带给予动词）→ 各内容段的 (固定, 多选一, 没认出来的名字)。"""
        out = []
        for region, wording in self.content_regions(strip_notes(norm(text))):
            found, rest = self.scan(region, cfg, True)
            out.append(([], found, rest) if wording and len(found) >= 2 else (found, [], rest))
        return out

    def parse_list(self, text, cfg):
        """一段清单文案 → ([Grant] 固定, [Grant] 多选一, 没认出来的名字)。"""
        grants, picks, unknown = [], [], []
        for s in re.split(r"[。；;\n]", norm(text)):
            s = strip_notes(s)
            if not s:
                continue
            regions = self.content_regions(s)
            allow_bare = True
            if not regions:
                regions, allow_bare = [(s, "")], False
            for region, wording in regions:
                found, rest = self.scan(region, cfg, allow_bare)
                if wording and len(found) >= 2:
                    picks.extend(found)
                else:
                    grants.extend(found)
                unknown.extend(rest)
        return self.merge(grants), picks, unknown

    # ---- 逐箱还原 ----
    def reconstruct(self, cfg, kv):
        script = kv.get("script", "")
        name = self.display_of(cfg)
        desc = self.desc_of(cfg)
        r = Recon(cfg, name, script, desc)
        low = key_of(cfg)
        if SKIP_ID.match(cfg) or "未辨识" in name:
            r.status = "excluded/treasure"
            return r
        if script not in OPEN_SCRIPTS:
            r.status = "excluded/" + script.lower()
            return r

        packed = self.set_pack(name, desc)
        if packed:
            legacy = self.legacy_grants(low)
            if legacy:
                r.legacy = "same" if sig(legacy) == sig(packed) else "diff"
            r.fixed, r.status = packed, "fixed/pages"
            return r

        self.timed_names = []
        text = norm(desc)
        used, branches, school_note = [], [], ""
        # ---- (2) 文案条件句（先于清单；命中的片段从清单解析里摘掉）----
        for m in _SEX.finditer(text):
            male = m.group("a") == "男"
            sides = self.parse_regions(m.group(0), cfg)  # 两段各带给予动词；少于两段的空着
            for i, (when, label) in enumerate((({"prop": "Sex", "eq": 1 if male else 0}, "男性角色" if male else "女性角色"),
                                               ({"prop": "Sex", "eq": 0 if male else 1}, "女性角色" if male else "男性角色"))):
                g, p, rest = sides[i] if i < len(sides) else ([], [], [])
                branches.append({"when": when, "label": label, "grants": g, "pick": p, "residual": rest})
            r.how.add("sex")
            used.append((m.start(), m.end()))
        for m in _STAGE.finditer(text):
            sides = self.parse_regions(m.group(0), cfg)
            g, p, rest = sides[0] if sides else ([], [], [])
            ev = m.group("ev") or "不同"
            branches.append({"when": {"unk": "九阴志" + ev}, "label": "九阴志“%s”后" % ev,
                             "grants": g, "pick": p, "residual": rest})
            r.how.add("stage")
            used.append((m.start(), m.end()))
        for m in _SCHOOL.finditer(text):
            school_note = m.group(0)
            used.append((m.start(), m.end()))
        for m in _VIP_BOUND.finditer(text):
            r.note = "非名俊应发绑定版（宿主未建模绑定，同发）"
            used.append((m.start(), m.end()))
        # ---- (3) 清单 ----
        fixed, picks, residual = self.parse_list(blank(text, used), cfg)
        for b in branches:
            residual.extend(b.pop("residual"))
        r.residual = residual
        # ---- (1) 数据分支 ----
        data = self.data_branches(cfg, kv)

        rule = None
        if data and all(b["grants"] for b in data):
            rule = {"on": "data", "source": "data", "branches": data}
        elif branches and any(b["grants"] or b["pick"] for b in branches):
            kind = "sex" if "sex" in r.how else "stage"
            rule = {"on": kind, "source": kind, "branches": branches}
        elif data and any(b["grants"] for b in data):
            rule = {"on": "data", "source": "data-partial", "branches": data}
        elif len(picks) >= 2:
            rule = {"on": "pick", "source": "pick",
                    "branches": [{"when": "else", "label": "随机取一", "grants": [], "pick": picks}]}

        if rule is not None:
            self_drop(rule["branches"], low)
            if not any(b["grants"] or b["pick"] for b in rule["branches"]):
                r.status = "unresolved/cond"
                r.note = "条件句解析不出物品" + ("；" + school_note if school_note else "")
                return r
            if same_branches(rule):
                first = rule["branches"][0]  # 各支结果一样：规则没有意义，退化成固定箱
                fixed = self.merge(fixed + first["grants"] + first["pick"][:1])
            else:
                rule["base"] = fixed
                if all(unk_only(b["when"]) for b in rule["branches"]):
                    # 条件全建立在读不到的属性上：取第一支有东西可发的
                    for i, b in enumerate(rule["branches"]):
                        if b["grants"] or b["pick"]:
                            rule["fallback"] = i
                            break
                r.rule, r.status = rule, "rule/" + rule["source"]
                r.legacy = "n/a"
                return r

        if self.timed_names:
            note = "时限版本按永久物品发（宿主未建模时限发放）：" + "、".join(dict.fromkeys(self.timed_names))
            r.note = (r.note + "；" + note) if r.note else note
        # ---- (5) 箱名直配 / (6) legacy ----
        if not fixed:
            hit = self.name_match(name, desc)
            if hit:
                fixed = [hit]
        legacy = self.legacy_grants(low)
        if not fixed and legacy:
            fixed, r.legacy = legacy, "used"
        elif fixed and legacy:
            r.legacy = "same" if sig(legacy) == sig(fixed) else "diff"
        r.fixed = [g for g in self.merge(fixed) if g.key != low]
        if not r.fixed:
            if school_note:
                r.status, r.note = "unresolved/school", school_note
            elif data:
                r.status = "unresolved/drop"
                r.note = "CompensateItemRec 引用的掉落包正文缺失：" + ",".join(b["unknown"] for b in data if b["unknown"])
            else:
                r.status = "unresolved/flavor" if desc else "unresolved/no-desc"
            return r
        hows = {g.how for g in r.fixed}
        r.status = "fixed/" + ("legacy" if hows == {"legacy"} else "pages" if hows == {"pages"} else
                               "name" if hows == {"name"} else "desc")
        if residual:
            r.status += "+partial"
        return r

    def set_pack(self, name, desc):
        """武学套装包 → 套路全部招式的指定书页。

        「捻花功古谱礼包（入门篇）」的箱名括注，与描述「打开后获得“捻花功(古谱)”所有入门篇
        书籍」「第九、十层书页」给的是同一组信息：套路 + 篇章 / 层号。套路 → 记载它的秘籍行
        （【X(古谱)】秘籍，book_CS_<门派>_<套路>）→ 同前缀的全部书页（…<招式 2 位><页 2 位>），
        按篇章名（入门 / 进阶 / 中阶 / 高阶第 N 篇）或页号筛。"""
        art = grade = None
        nums = None
        m = _SET_NAME.match(norm(name))
        if m:
            art, part = m.group("art"), norm(m.group("part"))
            g = [x for x in _GRADES if x in part]
            if g:
                grade = g[0]
            elif re.match(r"^\d+-\d+层?$", part):
                a, b = part.split("-")
                nums = range(int(a), int(b.split("层")[0]) + 1)
            else:
                nums = [cn2int(x) for x in re.findall(r"[一二两三四五六七八九十]{1,3}", part)]
        else:
            text = norm(desc)
            m = _SET_GRADE.search(text)
            if m:
                art, grade = m.group("art"), m.group("grade")
            else:
                m = _SET_PAGE.search(text)
                if m:
                    art = m.group("art")
                    nums = [cn2int(m.group("a"))] + ([cn2int(m.group("b"))] if m.group("b") else [])
        if not art:
            return []
        want = plain(art)
        # 「【X(古谱)】秘籍」与「【X(古谱)】残卷」同是 ItemType=20；书页挂在秘籍行的前缀下。
        rows = [c for c, kv in self.items.items()
                if kv.get("ItemType") == "20" and plain(self.display[c]).startswith(want) and plain(self.display[c]).endswith("秘籍")]
        if len(rows) != 1:
            return []  # 套路对不上秘籍行（或对上多行）：不猜
        base = rows[0]
        pages = []
        for c, kv in self.items.items():
            tail = key_of(c)[len(base):] if key_of(c).startswith(key_of(base)) else ""
            if kv.get("script") != "SkillPage" or not tail.isdigit() or len(tail) > 4:
                continue
            nm = norm(self.display[c])
            if grade is not None:
                if grade in nm:
                    pages.append(c)
            elif nums and int(tail[-2:]) in nums:
                pages.append(c)
        return [Grant(c, 1, "pages") for c in sorted(self.base_variants(pages))]

    def data_branches(self, cfg, kv):
        """@CompensateItemRec「条件号,引用」→ 分支。引用是真实物品号的直接成支；
        drop_* 掉落包或「同名壳子 BoxItem（自身 DropID == 自身 ID）」指向的是缺失
        掉落包正文（记入 unknown，交给运行时 DropID / 权重包链路）。无条件＝ else 支。"""
        low, out = key_of(cfg), []
        for rec in kv.get("@CompensateItemRec", []):
            parts = rec.split(",")
            cond, ref = (parts[0].strip(), parts[-1].strip()) if len(parts) > 1 else ("", "")
            when = self.cond_tree(cond)
            ref_low = key_of(ref)
            ref_cfg = self.lower.get(ref_low, "") if ref_low else ""
            ref_kv = self.items.get(ref_cfg) if ref_cfg else None
            shell_drop = bool(ref_kv and self.is_box(ref_cfg) and key_of(ref_kv.get("DropID", "")) == ref_low)
            grants = [Grant(ref, 1, "data")] if ref_cfg and ref_low != low and not shell_drop else []
            out.append({"when": when, "label": when_label(when, cond), "grants": grants, "pick": [],
                        "unknown": "" if grants else ref})
        return out

    def name_match(self, name, desc):
        """箱名直配：箱名（剥「礼包 / 礼盒 / 锦盒…」与括注）＝某件非箱物品的本名 → 开出本体。"""
        if GENERIC_BOX_NAME.match(norm(name)):
            return None
        for cand in name_candidates(name):
            cfg = self.by_name.get(cand) or self.by_plain.get(plain(cand))
            if cfg and not self.is_box(cfg):
                m = re.search(re.escape(norm(self.display[cfg])) + r"\s*(\d{1,4})" + UNIT, norm(desc))
                return Grant(cfg, int(m.group(1)) if m else 1, "name")
        return None

    def is_box(self, cfg):
        row = self.items.get(cfg) or self.items.get(self.lower.get(key_of(cfg), "")) or {}
        return row.get("script") in BOX_SCRIPTS

    def legacy_grants(self, low):
        """上一版对照表的条目（当年编的贵重兜底不算还原）。"""
        out = []
        for e in self.legacy.get(low, []):
            item = key_of(e.get("item", ""))
            if item and item in self.lower and item != low:
                out.append(Grant(item, int(e.get("max", e.get("min", 1)) or 1), "legacy"))
        return [] if sig(out) == RARITY_PACK else out

    @staticmethod
    def merge(grants):
        """同件合并（数量相加）。特殊行按 kind 区分——item 都是空串，不能按 item 键并。"""
        out, idx = [], {}

        def key_of_grant(g):
            return "special:" + g.kind if g.kind else g.key

        for g in grants:
            k = key_of_grant(g)
            if k in idx:
                out[idx[k]].amount += g.amount
            else:
                idx[k] = len(out)
                out.append(Grant(g.item, g.amount, g.how, g.kind))
        return out


def sig(grants):
    return {(g.key, g.amount) for g in grants}


def self_drop(branches, low):
    """开出箱子自己＝开了扣 1 件又发回自身，剔掉。"""
    for b in branches:
        b["grants"] = [g for g in b["grants"] if g.key != low]
        b["pick"] = [g for g in b["pick"] if g.key != low]


def same_branches(rule):
    """各支（含多选一）结果完全一样 → 规则没有意义。"""
    return len({(tuple(sorted(sig(b["grants"]))), tuple(sorted(sig(b["pick"])))) for b in rule["branches"]}) == 1 \
        and all(len(b["pick"]) <= 1 for b in rule["branches"])


def unk_only(when):
    """判定只建立在读不到的条件上（九阴志阶段一类）。"""
    return isinstance(when, dict) and set(when) == {"unk"}


def when_label(when, cond):
    """判定的人读标签。"""
    if when == "else":
        return "else"
    text = when_text(when)
    return text + ("（条件 %s）" % cond if cond and cond not in text else "")


def when_text(when):
    if when == "else":
        return "else"
    if "unk" in when and len(when) == 1:
        return "判不了：" + when["unk"]
    if "all" in when or "any" in when:
        kids = when.get("all") or when.get("any")
        text = ("且 " if "all" in when else "或 ").join(when_text(k) for k in kids)
        return text + ("〔另有判不了的条件：" + when["unk"] + "〕" if "unk" in when else "")
    if "not" in when:
        return "非 " + when_text(when["not"])
    cmp = ""
    if "eq" in when:
        cmp = "== %s" % when["eq"]
    elif "ne" in when:
        cmp = "!= %s" % when["ne"]
    else:
        cmp = "，".join(x for x in (">= %s" % when["ge"] if "ge" in when else "", "<= %s" % when["le"] if "le" in when else "") if x)
    return "%s %s" % (when.get("prop", "?"), cmp)


def blank(text, spans):
    """把已消费的片段抹成等长的空白（保下标，便于再解析）。"""
    chars = list(text)
    for s, e in spans:
        for i in range(s, e):
            chars[i] = " "
    return "".join(chars)


def mask_spans(text, spans):
    """把名字区间抹掉（判措辞时不看物品名内部的字眼）。"""
    chars = list(text)
    for s, e in spans:
        for i in range(s, min(e, len(chars))):
            chars[i] = " "
    return "".join(chars)


def split_tokens(region, protected=()):
    """内容段切成词条：分隔符与连接词处切，括号内、词典已命中的名字内不切。"""
    tokens, depth, start, inside = [], 0, 0, set()
    for s, e in protected:
        inside.update(range(s, e))
    i, n = 0, len(region)
    while i < n:
        ch = region[i]
        if ch in "([":
            depth += 1
        elif ch in ")]":
            depth = max(depth - 1, 0)
        cut = 0
        if depth == 0 and i not in inside:
            if ch in SEPARATORS or ch.isspace():
                cut = 1
            else:
                for c in CONNECTORS:
                    if region.startswith(c, i):
                        cut = len(c)
                        break
        if cut:
            tokens.append(region[start:i])
            start = i + cut
        i += cut or 1
    tokens.append(region[start:])
    return [t.strip(" :：	") for t in tokens]


# 名字前的修饰语（「10 个不绑定的」「一份珍贵的」）：这些「的」不算领格定语。
_MOD_WORD = re.compile(r"(?:不绑定|绑定|对应|完整|限时|永久|珍贵|精美|精致|随机|豪华|对应|同款|专属|限定|新版|一[份个套种张枚颗粒瓶])的$")
_TAIL_PHRASE = re.compile(r"(?:等)?(?:卡片|物品|道具|奖励|东西)?(?:当中|其中|中)(?:的)?(?:任意)?(?:一种|之一|一个|任一|其一)$")
_TAIL_ONE = re.compile(r"(?:等)?(?:之一|的一种|其一)$")


def split_quant(token):
    """词条 → (数量 | None, 名字本体, 带没带数量)。头尾的量词与行文都剥掉。

    「一卷武学秘籍」「一份精美的礼包」里的「一卷 / 一份」是不定指，不算带数量：
    行文里顺带提到的名字靠这一条挡在清单外。"""
    token = token.strip("“”‘’「」\"'")
    m = _QUANT_HEAD.match(token)
    core = token[m.end():]
    # 「太极图印的香盒」：领格前是长定语（不是「不绑定的 / 一份珍贵的」一类修饰），说的是别的东西
    descriptive = m.end() > 0 and token[:m.end()].endswith("的") and len(token[:m.end()]) > 2 \
        and not _MOD_WORD.search(token[:m.end()])
    n = m.group("n")
    amount = int(n) if n and n.isdigit() else (cn2int(n) if n else None)
    quantified = n is not None and (n.isdigit() or (amount or 0) > 1)
    m = _QUANT_TAIL.search(core)
    if m and (m.group("n1") or m.group("n2") or m.group("n3")):
        amount, quantified = int(m.group("n1") or m.group("n2") or m.group("n3")), True
        core = core[:m.start()]
    core = _TAIL_PHRASE.sub("", core)
    core = _TAIL_ONE.sub("", core)
    if descriptive and not quantified:
        core = ""
    if core.startswith("的"):
        core = ""  # 「…的香盒」：领格开头是在描述别的东西，不是清单项
    core = core.strip("()（）[]【】") if core else core
    return amount, core, quantified


def name_variants(core):
    """名字本体 → 逐级放宽的候选（先严格后宽松，去重保序）。

    「百晓生兵录（上等）」「十香返生丸」「体型丹药锦盒」这类写法与登记名有出入的，
    靠括号补全 / 剥修饰 / 近似兜住；时限括号（7天）是独立物品名的一部分，只作为
    最后一级候选剥掉。"""
    out = [core]
    fixed = close_parens(core)
    if fixed != core:
        out.append(fixed)
    # 引号：整体去掉；或只取引号里的（前后可带原名字的其余部分）
    mq = re.search(r"[“「]([^”」]{1,24})[”」]", core)
    if mq:
        head, tail = core[:mq.start()], core[mq.end():]
        for cand in (core.replace("“", "").replace("”", "").replace("「", "").replace("」", ""),
                     mq.group(1), head + mq.group(1) + tail):
            if cand and cand not in out:
                out.append(cand)
    for base in list(out):
        s = base
        while True:
            before = s
            s = _HEAD_STRIP.sub("", s)
            s = _TAIL_MOD.sub("", s)
            s = _TIME_BOX.sub("", s)
            s = _GRADE_TAIL.sub("", s)
            if s == before:
                break
        s = s.strip("·-— ")
        if s and s != base:
            out.append(s)
    seen, uniq = set(), []
    for c in out:
        if c and c not in seen:
            seen.add(c)
            uniq.append(c)
    return uniq


def close_parens(name):
    """修复文案里被截断的括号（「（7天」→「（7天）」）。"""
    fixed = name
    for op, cl in (("（", "）"), ("(", ")"), ("【", "】"), ("[", "]")):
        if fixed.count(op) > fixed.count(cl):
            fixed += cl * (fixed.count(op) - fixed.count(cl))
    return fixed


_NOTE_OPEN = re.compile(r"[(（]([^()（）]*)$")


def strip_notes(sentence):
    """去掉说明性括号（括号里是「注 / 通过 / 需…」一类说明）；句尾没闭合的括号
    是文案被截断的备注（「(打开此礼包获得的奖励为绑定」），同样去掉。"""
    m = _NOTE_OPEN.search(sentence)
    if m and _NOTE_WORD.search(m.group(1)) and len(m.group(1)) >= 4:
        sentence = sentence[:m.start()]
    prev = None
    while prev != sentence:
        prev = sentence
        sentence = _NOTE.sub(lambda m: "，" if _NOTE_WORD.search(m.group(1)) else m.group(0), sentence)
    return sentence


def name_candidates(name):
    """箱名 → 逐级剥离的候选名（「无妄神功入门篇(贵重箱)」→「无妄神功入门篇」）。"""
    n = norm(name)
    out = [n]
    while True:
        n2 = BOX_PAREN.sub("", BOX_WORD.sub("", n)).strip()
        if n2 == n or not n2:
            break
        out.append(n2)
        n = n2
    return [x for x in out if len(x) >= 2]


# ---- 输出 ----
LUA_DIR = os.path.join("lua", "item", "box")
GEN_MARKER = "tools/boxgen/boxgen.py"
_INT_ATTR = ("min", "max", "amount")  # 清单条目里取整数的属性


def grants_text(ctx, grants):
    return "; ".join("%s×%d" % (grant_label(ctx, g), g.amount) for g in grants)


def grant_label(ctx, g):
    """一件开出物的显示：道具＝名(号)；特殊行＝「江湖名俊天数」(kind)——没有物品号。"""
    if g.kind:
        return "%s(%s)" % (SPECIAL_KINDS.get(g.kind, g.kind), g.kind)
    return "%s(%s)" % (ctx.name_of(g.item), g.item)


# ---- XML 方言（写 / 读互逆） ----

def write_xml(root, path):
    """规范写出：UTF-8、带声明、两格缩进、LF。写完回读自检——描述里混进 XML 1.0 装不下的
    字符（控制字符一类）时 ElementTree 写出不拦，这里让它响亮失败，不落坏档。返回写出的字节。"""
    tree = ET.ElementTree(root)
    ET.indent(tree, space="  ")
    buf = io.BytesIO()
    tree.write(buf, encoding="utf-8", xml_declaration=True)
    buf.write(b"\n")
    data = buf.getvalue()
    ET.fromstring(data)
    with open(path, "wb") as f:
        f.write(data)
    return data


def num(v):
    """属性值：整数字面量转 int，其余去首尾空白原样（Context._val 同款，比较值两边同口径）。"""
    v = v.strip()
    try:
        return int(v)
    except ValueError:
        return v


def item_dict(el):
    """<Item> → 清单条目：属性原样（min / max / amount 转整数）；没写 item 属性的拿文本当物品号。"""
    out = {k: num(v) if k in _INT_ATTR else v for k, v in el.attrib.items()}
    if "item" not in out and (el.text or "").strip():
        out["item"] = el.text.strip()
    return out


def items_of(el, path):
    """el 下 path（Fixed / Base / Grants / Pick）处的清单条目；没有该节点就是空。"""
    return [item_dict(x) for x in el.findall(path + "/Item")]


def item_el(grant, name):
    """一件开出物 → <Item item amount name>。"""
    return ET.Element("Item", {"item": grant.item, "amount": str(grant.amount), "name": name})


def when_el(when):
    """判定树 → <When>：else / 属性比较 / unk 写成属性，all / any / not 是子组。"""
    if when == "else":
        return ET.Element("When", {"else": "1"})
    el = ET.Element("When")
    for k in ("prop", "eq", "ne", "ge", "le", "unk"):
        if k in when:
            el.set(k, str(when[k]))
    for k, tag in (("all", "All"), ("any", "Any")):
        if k in when:
            ET.SubElement(el, tag).extend(when_el(x) for x in when[k])
    if "not" in when:
        ET.SubElement(el, "Not").append(when_el(when["not"]))
    return el


def when_dict(el):
    """<When> → 判定树（when_el 的逆）。"""
    if el.get("else"):
        return "else"
    when = {}
    for k in ("prop", "eq", "ne", "ge", "le", "unk"):
        if el.get(k) is not None:
            when[k] = el.get(k) if k in ("prop", "unk") else num(el.get(k))
    for k, tag in (("all", "All"), ("any", "Any")):
        group = el.find(tag)
        if group is not None:
            when[k] = [when_dict(x) for x in group.findall("When")]
    inner = el.find("Not")
    if inner is not None:
        if inner.find("When") is None:
            raise ValueError("<Not> 里缺 <When>")
        when["not"] = when_dict(inner.find("When"))
    return when


def put_rule(el, rule, ctx):
    """规则写到 el（<Box> 或 <Rule>）上：on / fallback 是属性，各支都发 <Base>，每支一个
    <Branch label unknown><When/>…<Grants/>…<Pick/>…；空清单不写节点。"""
    el.set("on", rule["on"])
    if rule.get("fallback") is not None:
        el.set("fallback", str(rule["fallback"]))
    if rule["base"]:
        ET.SubElement(el, "Base").extend(item_el(g, ctx.name_of(g.item)) for g in rule["base"])
    for b in rule["branches"]:
        branch = ET.SubElement(el, "Branch", {"label": b["label"] or ""})
        if b.get("unknown"):
            branch.set("unknown", b["unknown"])
        branch.append(when_el(b["when"]))
        for tag, grants in (("Grants", b["grants"]), ("Pick", b["pick"])):
            if grants:
                ET.SubElement(branch, tag).extend(item_el(g, ctx.name_of(g.item)) for g in grants)


def rule_dict(el):
    """el（<Box> 或 <Rule>）上的规则 → dict（put_rule 的逆）：on / fallback / base / branches；
    没写 <When> 的分支是 else。"""
    fallback = el.get("fallback")
    rule = {"on": el.get("on", ""), "fallback": None if fallback is None else num(fallback),
            "base": items_of(el, "Base"), "branches": []}
    for branch in el.findall("Branch"):
        when = branch.find("When")
        rule["branches"].append({"when": "else" if when is None else when_dict(when), "label": branch.get("label", ""),
                                 "grants": items_of(branch, "Grants"), "pick": items_of(branch, "Pick"),
                                 "unknown": branch.get("unknown", "")})
    return rule


def contents_doc(fixed):
    """固定全发清单 → <BoxContents>；fixed 是 {箱号: [Grant]}（特殊行写 <Special kind min max/>）。"""
    root = ET.Element("BoxContents", {"note": "箱子→内容物对照（tools/boxgen/boxgen.py 按客户端 desc 描述还原，固定全发；"
                                             "legacy 条目沿用 2433 线旧表；<Special> 是公告口径的非道具授予——"
                                             "名俊天数 / 修为 / 真气 / 碎银）。条件 / 随机箱见 box_conditional.xml 与 lua/item/box/。"})
    for key in sorted(fixed):
        box = ET.SubElement(root, "Box", {"id": key})
        for g in fixed[key]:
            if g.kind:
                ET.SubElement(box, "Special", {"kind": g.kind, "min": str(g.amount), "max": str(g.amount)})
            else:
                ET.SubElement(box, "Item", {"item": g.item, "min": str(g.amount), "max": str(g.amount)})
    return root


def read_contents(path):
    """box_contents.xml → {箱号: [清单条目]}（上一版对照表 / verify 用）。"""
    return contents_of(ET.parse(path).getroot())


def contents_of(root):
    """<BoxContents> 根 → {箱号: [清单条目]}：同号后到者胜。条目按文档序收
    <Item> 与 <Special>（Special 记成 {"special": kind, min, max}）。"""
    out = {}
    for box in root.findall("Box"):
        entries = []
        for x in box:
            if x.tag == "Item":
                entries.append(item_dict(x))
            elif x.tag == "Special":
                kind = (x.get("kind") or "").strip()
                if kind not in SPECIAL_KINDS:
                    fail("box_contents.xml: Box %s 特殊行 kind %r 不在白名单" % (box.get("id", ""), kind))
                entries.append({"special": kind,
                                "min": num(x.get("min", x.get("amount", "0"))),
                                "max": num(x.get("max", x.get("amount", "0")))})
        out[box.get("id", "")] = entries
    return out


def load_legacy(root):
    """上一版对照表 {箱号: [清单条目]}（本工具解不出的箱按它沿用）：先读数据根 share/drop/box_contents.xml，
    只有旧版 box_contents.json 的读它；都没有就是空表，解不动也当空表但留一笔痕。"""
    for ext in ("xml", "json"):
        path = os.path.join(root, "share", "drop", "box_contents." + ext)
        if not os.path.exists(path):
            continue
        try:
            if ext == "xml":
                return read_contents(path)
            with open(path, encoding="utf-8") as f:
                return json.load(f).get("boxes", {})
        except (ValueError, ET.ParseError) as e:
            print("警告: 上一版对照表 %s 读不了，按没有旧表处理: %s" % (path, e), file=sys.stderr)
            return {}
    return {}


def conditional_doc(ctx, conds):
    """条件 / 随机箱的规则表 → <BoxConditional>；conds 是 {箱号: Recon}（rule 非空）。"""
    root = ET.Element("BoxConditional", {"note": "条件开包箱的规则表（tools/boxgen/boxgen.py 生成；lua/item/box/ 下各箱 .lua 的源）。"
                                                "when 判定树写在 When 元素上：属性比较用 prop 与 eq|ne|ge|le，unk 是读不到的条件，"
                                                "else=\"1\" 是无条件支；All / Any / Not 是子组。"})
    for key in sorted(conds):
        r = conds[key]
        box = ET.SubElement(root, "Box", {"id": key, "name": r.name})
        ET.SubElement(box, "Desc").text = r.desc[:400]
        put_rule(box, r.rule, ctx)
        if r.note:
            ET.SubElement(box, "Note").text = r.note
    return root


def read_rules(path):
    """box_conditional.xml → {箱号: 规则 + name / desc / note}（conditional_doc 的逆；verify 用）。"""
    out = {}
    for box in ET.parse(path).getroot().findall("Box"):
        desc, note = box.find("Desc"), box.find("Note")
        rule = rule_dict(box)
        rule.update(name=box.get("name", ""), desc="" if desc is None else desc.text or "",
                    note="" if note is None else note.text or "")
        out[box.get("id", "")] = rule
    return out


# ---- item_boxes.xml：礼盒内容物配置（原独立工具 tools/gen_item_boxes，并入本工具）----
#
# 三源合成服务端开包配置（internal/itembox 读它，包头注释就是格式说明）：
#   <Box>      box_contents.xml 的固定全发——键小写合并，开出物 ID 按模板行规范大小写；
#   <Package>  数据根 share/drop/drops_mvp.json 的权重包，只保留被箱类行引用到的
#              （ini/Item/ItemBox.xml 的 DropID ∪ CompensateItemRec 的 ref；ItemBox.xml 缺席就不按引用过滤）；
#   <Fallback> 缺包兜底阶梯（2433 线 dropFallbackLadder 原样；空表＝未配置的箱拒收）。
# 条目校验：箱条目物品号非空且数量 ≥1（>999 的大额条目照录，放不放得下由使用链整单容量预检判）；
# 包条目 weight>0、min≥1、max≥min、max≤999。箱子互含成环的条目剔除（drop_box_cycles）。输出按键
# 排序，同一份源两次生成逐字节一致；XML 头带三份源的 md5。

ITEM_BOXES_REL = os.path.join("ini", "Item", "item_boxes.xml")
# 缺包兜底阶梯：2433 DropPacks（item_drop_packs.go 的 dropFallbackLadder 原样）。
FALLBACK_LADDER = [("yaopin_00100", 1, 2, 50), ("yaopin_00300", 1, 2, 30),
                   ("yaopin_00500", 1, 1, 15), ("yaopin_00700", 1, 1, 5)]


def fail(msg):
    sys.exit("boxgen: " + str(msg))


def read_bytes(path, missing_ok=False):
    """整档读成字节；读不了响亮退出（missing_ok 时缺档返回 None）。"""
    try:
        with open(path, "rb") as f:
            return f.read()
    except OSError as e:
        if missing_ok and isinstance(e, FileNotFoundError):
            return None
        fail("读 %s: %s" % (path, e))


def md5(data):
    return hashlib.md5(data).hexdigest()


def read_properties(source, visit):
    """流式读模板档的行属性：只认 Property 元素（任意深度），边读边清——十几 MB 的大档不整棵进内存。"""
    for event, el in ET.iterparse(source, events=("start", "end")):
        if event == "end":
            el.clear()
        elif el.tag == "Property":
            visit(el.attrib)


def drop_box_cycles(boxes):
    """剔除箱子互含成环的条目：内容物里的箱子若能沿内容物回到本箱（含直接列出自身的），这条就是环——
    开了扣 1 件又发回自身，无限刷。原地改 boxes（{箱号: [(物品号, 数量[, kind])]}, 特殊行
    没有物品号不参与），剔空的箱一并删；返回「箱 → 物品」。"""
    def reachables(start):
        seen, stack = set(), [start]
        while stack:
            for entry in boxes[stack.pop()]:
                if len(entry) > 2 and entry[2]:
                    continue  # 特殊行：无物品号，不成环
                nxt = key_of(entry[0])
                if nxt in boxes and nxt not in seen:
                    seen.add(nxt)
                    stack.append(nxt)
        return seen

    reaches = {box: reachables(box) for box in boxes}
    dropped = []
    for box in list(boxes):
        kept = []
        for entry in boxes[box]:
            if box in reaches.get(key_of(entry[0]), ()):
                dropped.append("%s → %s" % (box, entry[0]))
            else:
                kept.append(entry)
        if kept:
            boxes[box] = kept
        else:
            del boxes[box]
    return sorted(dropped)


def xml_attr(value):
    """XML 属性值：本表的值只有 ASCII 标识符与整数，出现要转义的字符（引号 / 尖括号 / & / 控制字符）直接报错。"""
    if any(c in '"<>&' or ord(c) < 0x20 or ord(c) == 0x7f for c in value):
        fail("属性值 %r 含需转义字符" % value)
    return value


def pack_entry(raw):
    """drops_mvp.json 的一条权重条目 → (物品号, min, max, weight)；缺的字段当 0，不是整数是坏档。"""
    if not isinstance(raw, dict):
        fail("drops_mvp.json 的权重条目不是对象: %r" % (raw,))
    vals = []
    for k in ("min", "max", "weight"):
        v = raw.get(k)
        v = 0 if v is None else v
        if isinstance(v, bool) or not isinstance(v, int):
            fail("drops_mvp.json 的权重条目 %r 的 %s 不是整数" % (raw, k))
        vals.append(v)
    return (raw.get("item") or "",) + tuple(vals)


def pack_item(entry):
    item, lo, hi, weight = entry
    return '    <Item id="%s" min="%d" max="%d" weight="%d"/>\n' % (xml_attr(item), lo, hi, weight)


def item_boxes_xml(fixed, contents_md5, root, extra_packs=None):
    """box_contents 的固定清单 + 数据根 → (item_boxes.xml 文本, 统计)。fixed 是 {箱号:
    [(物品号, 数量[, kind])]}（kind 非空＝特殊行），contents_md5 是那张表写出字节的 md5（进
    XML 头）。extra_packs 是人工覆写权重包 {包号: [(物品号, min, max, weight)]}，合入后
    覆盖 drops_mvp.json 的同键包。"""
    stats = {"boxes": 0, "entries": 0, "specials": 0, "dropped": 0, "merged": 0, "cycles": [], "items": 0, "rewritten": 0,
             "missing": [], "packs": 0, "pack_entries": 0, "pack_dropped": 0, "pack_clash": 0, "packs_read": 0,
             "pack_entries_read": 0, "referenced": 0, "packs_missing": 0, "box_err": None}
    item_dir = os.path.join(root, "ini", "Item")
    # 模板行：全物品 ID（开出物规范大小写 / 目录缺席统计）+ 箱类引用集。
    canonical, items, missing = {}, set(), []

    def remember(attrs):
        if attrs.get("ID"):
            canonical[key_of(attrs["ID"])] = attrs["ID"]

    for path in sorted(glob.glob(os.path.join(item_dir, "*.xml"))):
        read_properties(path, remember)

    def item_id(item):
        """开出物 ID 按模板行规范大小写；模板里没有的原样保留（运行时跳过不发）。"""
        known = canonical.get(key_of(item))
        absent = known is None
        if absent:
            known = item
        elif known != item:
            stats["rewritten"] += 1
        if known not in items:
            items.add(known)
            if absent:
                missing.append(item)
        return known

    # ItemBox.xml 缺席就不按引用过滤（权重包保留全量），并记下来提示。
    box_path = os.path.join(item_dir, "ItemBox.xml")
    box_raw = read_bytes(box_path, missing_ok=True)
    referenced = None
    if box_raw is None:
        stats["box_err"] = "缺档"
    else:
        referenced = set()

        def collect(attrs):
            drop_id = attrs.get("DropID", "").strip()
            if drop_id:
                referenced.add(key_of(drop_id))
            for pair in attrs.get("CompensateItemRec", "").split(";"):
                _, sep, ref = pair.partition(",")
                if sep and ref.strip():
                    referenced.add(key_of(ref.strip()))

        read_properties(io.BytesIO(box_raw), collect)

    # 箱内容对照：键小写，条目按源表顺序；键按序处理——小写后撞键的合并顺序才不随迭代序漂。
    boxes = {}
    for key in sorted(fixed):
        kept = []
        for row in fixed[key]:
            item, amount = row[0], row[1]
            kind = row[2] if len(row) > 2 else ""
            if kind:
                if kind not in SPECIAL_KINDS:
                    fail("item_boxes.xml: 箱 %s 特殊行 kind %r 不在白名单" % (key, kind))
                if amount < 1:
                    stats["dropped"] += 1
                    continue
                kept.append(("", amount, kind))
                continue
            if not item or amount < 1:
                stats["dropped"] += 1
                continue
            kept.append((item_id(item), amount, ""))
        if not kept:
            continue
        lower = key_of(key)
        if lower in boxes:
            stats["merged"] += 1
        boxes[lower] = boxes.get(lower, []) + kept
    stats["cycles"] = drop_box_cycles(boxes)
    stats["boxes"], stats["entries"] = len(boxes), sum(len(v) for v in boxes.values())
    stats["specials"] = sum(1 for v in boxes.values() for e in v if len(e) > 2 and e[2])

    # 权重包：只保留被箱类行引用到的（键按序处理，撞键先到者胜）。
    packs_raw = read_bytes(os.path.join(root, "share", "drop", "drops_mvp.json"))
    try:
        packs_doc = json.loads(packs_raw.decode("utf-8-sig"))
    except ValueError as e:
        fail("drops_mvp.json 解析: %s" % e)
    packs = packs_doc.get("packages", {}) if isinstance(packs_doc, dict) else None
    if not isinstance(packs, dict):
        fail("drops_mvp.json 的 packages 不是对象")
    packages = {}
    for key in sorted(packs):
        lst = packs[key]
        if not isinstance(lst, list):
            fail("drops_mvp.json 的包 %s 不是数组" % key)
        stats["packs_read"] += 1
        stats["pack_entries_read"] += len(lst)
        if referenced is not None and key_of(key) not in referenced:
            continue
        kept = []
        for raw in lst:
            entry = pack_entry(raw)
            if not entry[0] or entry[3] <= 0 or entry[1] < 1 or entry[2] < entry[1] or entry[2] > 999:
                stats["pack_dropped"] += 1
                continue
            kept.append((item_id(entry[0]),) + entry[1:])
        if not kept:
            continue
        lower = key_of(key)
        if lower in packages:
            stats["pack_clash"] += 1  # 小写撞键（运行时查表不分大小写，只能留一份）：先到者胜
            continue
        packages[lower] = kept
        stats["pack_entries"] += len(kept)
    # 人工覆写权重包：绕过引用过滤（覆写的键就是想让运行时查到的），同键覆盖。
    stats["pack_overridden"] = 0
    for key in sorted(extra_packs or {}):
        kept = []
        for entry in extra_packs[key]:
            if not entry[0] or entry[3] <= 0 or entry[1] < 1 or entry[2] < entry[1] or entry[2] > 999:
                fail("overrides 的权重包 %s 条目 %r 非法" % (key, entry))
            kept.append((item_id(entry[0]),) + entry[1:])
        if key in packages:
            stats["pack_overridden"] += 1
        packages[key] = kept
        stats["pack_entries"] += len(kept)
    stats["packs"] = len(packages)
    if referenced is not None:
        stats["referenced"] = len(referenced)
        stats["packs_missing"] = sum(1 for ref in referenced if ref not in packages)
    ladder = [(item_id(entry[0]),) + entry[1:] for entry in FALLBACK_LADDER]
    stats["items"], stats["missing"] = len(items), missing

    out = ['<?xml version="1.0" encoding="utf-8"?>\n',
           "<!-- 礼盒内容物配置（tools/boxgen/boxgen.py 生成；请勿手改）：share/drop/box_contents.xml\n"
           "     （箱 → 固定全发，tools/boxgen 按客户端 desc 描述还原）+ drops_mvp.json 中被箱类行引用的权重包 +\n"
           "     缺包兜底阶梯。键小写；\n"
           "     箱条目数量照录源表（含 >999 的大额条目），放不放得下由使用链整单容量预检判；\n"
           "     箱子互含成环的条目剔除 %d 条（源表重建缺陷，开了会无限刷）。 -->\n" % len(stats["cycles"]),
           '<ItemBoxes boxes="%d" entries="%d" packages="%d" packEntries="%d" '
           'source="box_contents.xml md5=%s; drops_mvp.json md5=%s; ItemBox.xml md5=%s">\n' % (
               stats["boxes"], stats["entries"], stats["packs"], stats["pack_entries"],
               contents_md5, md5(packs_raw), md5(box_raw or b""))]
    for key in sorted(boxes):
        out.append('  <Box id="%s">\n' % xml_attr(key))
        for item, amount, kind in boxes[key]:
            if kind:
                out.append('    <Special kind="%s" amount="%d"/>\n' % (xml_attr(kind), amount))
            else:
                out.append('    <Item id="%s" amount="%d"/>\n' % (xml_attr(item), amount))
        out.append("  </Box>\n")
    for key in sorted(packages):
        out.append('  <Package id="%s">\n' % xml_attr(key))
        out.extend(pack_item(entry) for entry in packages[key])
        out.append("  </Package>\n")
    out.append("  <Fallback>\n")
    out.extend(pack_item(entry) for entry in ladder)
    out.append("  </Fallback>\n</ItemBoxes>\n")
    return "".join(out), stats


def write_item_boxes(fixed, contents_md5, root, out, extra_packs=None):
    """合成 item_boxes.xml 写到 out 并打印统计。"""
    text, stats = item_boxes_xml(fixed, contents_md5, root, extra_packs)
    os.makedirs(os.path.dirname(os.path.abspath(out)), exist_ok=True)  # 散目录平时不存在，写出前建好
    with open(out, "wb") as f:
        f.write(text.encode("utf-8"))
    if stats["box_err"]:
        print("item boxes: %s 不可读（%s）——权重包未按引用过滤，保留全量" % (os.path.join(root, "ini", "Item", "ItemBox.xml"), stats["box_err"]))
    print("item boxes: 箱 %d（条目 %d，特殊行 %d，丢弃无效 %d，键合并 %d，成环剔除 %d）" % (
        stats["boxes"], stats["entries"], stats["specials"], stats["dropped"], stats["merged"], len(stats["cycles"])))
    for cycle in stats["cycles"]:
        print("item boxes:   成环剔除 %s" % cycle)
    print("item boxes: 箱类引用 %d 个 → 权重包命中 %d / 缺失 %d（读入 %d 包 %d 条目，丢弃无效条目 %d，小写撞键 %d，覆写 %d）" % (
        stats["referenced"], stats["packs"], stats["packs_missing"], stats["packs_read"], stats["pack_entries_read"],
        stats["pack_dropped"], stats["pack_clash"], stats["pack_overridden"]))
    print("item boxes: 开出物 %d 种，大小写规范化 %d 处，模板行缺席 %d 种" % (stats["items"], stats["rewritten"], len(stats["missing"])))
    if stats["missing"]:
        print("item boxes: 模板行缺席的开出物（运行时跳过不发）：%s" % " ".join(sorted(stats["missing"])))
    print("item boxes: → %s" % out)
    return stats


def fixed_pairs(entries):
    """box_contents 的清单条目 → [(物品号, 数量[, kind])]（固定全发取 max；没写的当 0，
    后面按无效条目丢弃；<Special> 条目记 (特殊行 kind, 数量)）。"""
    out = []
    for entry in entries:
        if entry.get("special"):
            out.append(("", entry.get("max", 0), entry["special"]))
        else:
            out.append((entry.get("item", ""), entry.get("max", 0)))
    return out


def lua_str(s):
    return '"' + str(s).replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n") + '"'


def lua_value(v):
    return str(v) if isinstance(v, int) else lua_str(v)


def lua_when(when):
    if when == "else":
        return '"else"'
    parts = ["%s = %s" % (k, lua_value(when[k])) for k in ("prop", "eq", "ne", "ge", "le") if k in when]
    if "unk" in when:
        parts.append("unk = %s" % lua_str(when["unk"]))
    for k in ("all", "any"):
        if k in when:
            parts.append("%s = { %s }" % (k, ", ".join(lua_when(x) for x in when[k])))
    if "not" in when:
        parts.append('["not"] = %s' % lua_when(when["not"]))
    return "{ %s }" % ", ".join(parts)


def lua_grants(grants):
    return "{ %s }" % ", ".join("{ %s, %d }" % (lua_str(g.item), g.amount) for g in grants)


def lua_script(ctx, r):
    rule, lines = r.rule, []
    desc = " / ".join(x.strip() for x in r.desc.splitlines() if x.strip())
    lines += ["-----------------------------------------",
              "-- @ 脚本名称: item/box/%s.lua" % r.key,
              "-- @ 脚本功能: %s（条件开包；%s 按描述还原生成，请勿手改）" % (r.name, GEN_MARKER),
              "-----------------------------------------",
              "-- 描述：" + desc[:300],
              "-- 分支（%s）：" % {"sex": "按性别", "stage": "按九阴志阶段", "data": "按模板行 @CompensateItemRec",
                                   "data-partial": "按模板行 @CompensateItemRec（部分引用的掉落包正文缺失）",
                                   "pick": "随机取一", "override": "人工覆写规则"}.get(rule["on"], rule["on"])]
    for b in rule["branches"]:
        got = grants_text(ctx, b["grants"])
        if b["pick"]:
            got += ("；" if got else "") + "随机取一：" + grants_text(ctx, b["pick"])
        lines.append("--   %s → %s" % (b["label"], got or "〔内容未公布：%s〕" % b.get("unknown", "?")))
    if rule["base"]:
        lines.append("-- 各支都发：" + grants_text(ctx, rule["base"]))
    if "fallback" in rule and rule["fallback"] is not None:
        lines.append("-- 条件值宿主读不到时取第 %d 支（fallback = %d）" % (rule["fallback"] + 1, rule["fallback"]))
    lines += ['require("item/box/box_runtime")', "", "local RULE = {", '    on = %s,' % lua_str(rule["on"])]
    if "fallback" in rule and rule["fallback"] is not None:
        lines.append("    fallback = %d," % rule["fallback"])
    if rule["base"]:
        lines.append("    base = %s," % lua_grants(rule["base"]))
    lines.append("    branches = {")
    for b in rule["branches"]:
        lines.append("        { when = %s," % lua_when(b["when"]))
        if b["grants"]:
            lines.append("          grants = %s," % lua_grants(b["grants"]))
        if b["pick"]:
            lines.append("          pick = %s," % lua_grants(b["pick"]))
        lines.append("        },")
    lines += ["    },", "}", "",
              "function can_use(item, target)",
              "    return BoxRuntime.can_use(item, target, RULE)",
              "end", "",
              "function on_use(item, target)",
              '    return BoxRuntime.on_use(%s, item, target, RULE)' % lua_str(r.key),
              "end", ""]
    return "\n".join(lines)


def load_overrides(path):
    """可选人工覆写表（tools/boxgen/overrides.xml）：给未还原或需微调的箱补固定清单或条件规则。
    格式：<Overrides><Box id note><Fixed><Item item amount/></Fixed> | <Rule>（同 box_conditional.xml
    的 <Box>：Base / Branch / When / Grants / Pick）</Rule></Box></Overrides>"""
    if not path or not os.path.isfile(path):
        return {}
    out = {}
    for box in ET.parse(path).getroot().findall("Box"):
        if not (box.get("id") or "").strip():
            raise ValueError("overrides 里有 Box 没写 id")
        spec = {"note": box.get("note", "")}
        rule = box.find("Rule")
        if rule is not None:
            spec["rule"] = rule_dict(rule)
        elif box.find("Fixed") is not None:
            spec["fixed"] = items_of(box, "Fixed")
            specials = [{"kind": sp.get("kind", ""), "amount": num(sp.get("amount", 0))}
                        for sp in box.find("Fixed").findall("Special")]
            if specials:
                spec["specials"] = specials
        out[key_of(box.get("id"))] = spec
    return out


def load_override_packs(path):
    """overrides.xml 里的 <Pack id note><Item item [min max weight]/>…</Pack>：人工权重包
    （公告口径的「五选一」概率包），键小写；item 须在物品表里。"""
    if not path or not os.path.isfile(path):
        return {}
    out = {}
    for pk in ET.parse(path).getroot().findall("Pack"):
        pid = (pk.get("id") or "").strip()
        if not pid:
            raise ValueError("overrides 里有 Pack 没写 id")
        entries = []
        for it in pk.findall("Item"):
            item = (it.get("item") or "").strip()
            if not item:
                continue
            entries.append(pack_entry({"item": item,
                                       "min": num(it.get("min", "1")),
                                       "max": num(it.get("max", it.get("min", "1"))),
                                       "weight": num(it.get("weight", "1"))}))
        out[key_of(pid)] = entries
    return out


def merged_overrides(primary):
    """人工覆写表＋两张生成表（招式族定稿、分布兜底；缺档当没有）；同键人工表胜，
    生成表之间不重叠（招式族是域专属箱，不进分布兜底）。"""
    out = load_overrides(primary)
    for path in (DEFAULT_OVERRIDES_SKILL, DEFAULT_OVERRIDES_DISTRIBUTION):
        for key, spec in load_overrides(path).items():
            out.setdefault(key, spec)
    return out


def merged_override_packs(primary):
    """两份覆写表里的 <Pack> 合并（人工表胜）。"""
    out = load_override_packs(primary)
    for key, entries in load_override_packs(DEFAULT_OVERRIDES_DISTRIBUTION).items():
        out.setdefault(key, entries)
    return out


def apply_override(ctx, r, spec):
    """把人工覆写套到 Recon 上（覆盖自动还原结论，供后续补充风味箱 / 门派箱）。"""
    def to_grants(entries):
        out = []
        for e in entries or []:
            item = e.get("item", "").strip() if isinstance(e, dict) else str(e).strip()
            amt = int(e.get("amount", 1) or 1) if isinstance(e, dict) else 1
            if not item or amt < 1:
                continue
            if key_of(item) not in ctx.lower:
                raise ValueError("overrides 中箱 %s 引用了不存在的物品 %s" % (r.key, item))
            if key_of(item) == r.key:
                raise ValueError("overrides 中箱 %s 不能引用自身" % r.key)
            out.append(Grant(item, amt, "override"))
        return ctx.merge(out)

    r.fixed, r.rule, r.residual = [], None, []
    note = spec.get("note", "")
    if "rule" in spec:
        raw = spec["rule"]
        branches = []
        for b in raw.get("branches", []):
            when = b.get("when", "else")
            branches.append({
                "when": when,
                "label": b.get("label") or when_label(when, ""),
                "grants": to_grants(b.get("grants")),
                "pick": to_grants(b.get("pick")),
                "unknown": b.get("unknown", ""),
            })
        rule = {"on": raw.get("on") or "override", "base": to_grants(raw.get("base")), "branches": branches}
        if raw.get("fallback") is not None:
            rule["fallback"] = int(raw["fallback"])
        r.rule = rule
        r.status = "rule/override"
    elif "fixed" in spec:
        r.fixed = to_grants(spec["fixed"])
        for sp in spec.get("specials") or []:
            kind = sp["kind"]
            if kind not in SPECIAL_KINDS:
                raise ValueError("overrides 中箱 %s 特殊行 kind %r 不在白名单" % (r.key, kind))
            if sp["amount"] < 1:
                raise ValueError("overrides 中箱 %s 特殊行 %s 数量 %d 非法" % (r.key, kind, sp["amount"]))
            r.fixed.append(Grant("", sp["amount"], "override", kind))
        r.status = "fixed/override"
    else:
        raise ValueError("overrides 中箱 %s 缺少 Fixed 或 Rule 节点" % r.key)
    r.note = ("人工覆写" + ("：" + note if note else ""))


def write_outputs(ctx, results, out, write_lua=True, item_boxes_root=None, pack_overrides=None):
    """落盘全部产物；item_boxes_root 给了数据根就顺带重建 ini/Item/item_boxes.xml（None＝不重建）。
    pack_overrides 是取 <Pack> 权重包的那份人工覆写表（None＝tools/boxgen/overrides.xml）。"""
    drop_dir = os.path.join(out, "share", "drop")
    os.makedirs(drop_dir, exist_ok=True)
    fixed = {r.key: r.fixed for r in results if r.status.startswith("fixed/") and r.fixed}
    conds = {r.key: r for r in results if r.rule is not None}
    contents = write_xml(contents_doc(fixed), os.path.join(drop_dir, "box_contents.xml"))
    write_xml(conditional_doc(ctx, conds), os.path.join(drop_dir, "box_conditional.xml"))
    if item_boxes_root is not None:
        # 同一份清单直接进 item_boxes.xml（XML 头记的就是刚写出字节的 md5）
        write_item_boxes({key: [(g.item, g.amount, g.kind) for g in grants] for key, grants in fixed.items()},
                         md5(contents), item_boxes_root, os.path.join(out, ITEM_BOXES_REL),
                         extra_packs=merged_override_packs(pack_overrides))
    with open(os.path.join(drop_dir, "boxgen_report.tsv"), "w", encoding="utf-8-sig", newline="") as f:
        w = csv.writer(f, delimiter="\t")
        w.writerow(["id", "name", "script", "status", "legacy", "grants", "residual", "note"])
        for r in results:
            grants = grants_text(ctx, r.fixed)
            if r.rule is not None:
                grants = " ".join("[%s] %s%s%s" % (b["label"], grants_text(ctx, b["grants"]),
                                                   (" + 随机:" + grants_text(ctx, b["pick"])) if b["pick"] else "",
                                                   (" ?? " + b["unknown"]) if b.get("unknown") else "") for b in r.rule["branches"])
                if r.rule["base"]:
                    grants = "(各支都发 %s) " % grants_text(ctx, r.rule["base"]) + grants
            w.writerow([r.key, r.name, r.script, r.status, r.legacy, grants, " | ".join(dict.fromkeys(r.residual))[:300], r.note])

    if not write_lua:
        return None
    box_dir = os.path.join(out, LUA_DIR)
    os.makedirs(box_dir, exist_ok=True)
    keep = set()
    for r in results:
        if r.rule is None:
            continue
        path = os.path.join(box_dir, r.key + ".lua")
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(lua_script(ctx, r))
        keep.add(os.path.normcase(os.path.abspath(path)))
    runtime = os.path.join(box_dir, "box_runtime.lua")
    shutil.copyfile(os.path.join(HERE, "box_runtime.lua"), runtime)
    keep.add(os.path.normcase(os.path.abspath(runtime)))
    stale = clean_stale_lua(box_dir, keep)
    return {"scripts": len(keep) - 1, "stale_removed": stale}


def clean_stale_lua(box_dir, keep):
    """只清理本工具先前生成、本次已不再生成的 .lua，绝不碰手写脚本。"""
    stale = 0
    if not os.path.isdir(box_dir):
        return 0
    for fn in os.listdir(box_dir):
        path = os.path.join(box_dir, fn)
        if os.path.normcase(os.path.abspath(path)) in keep or not fn.endswith(".lua"):
            continue
        with open(path, encoding="utf-8", errors="replace") as f:
            head = f.read(600)
        if GEN_MARKER in head:
            os.remove(path)
            stale += 1
    return stale


def box_category(cfg, name):
    """按名称与 ID 粗分三类，供 stats / search 汇总。"""
    low = cfg.lower()
    if any(w in name for w in ("内功", "心经", "心法", "真经")) or "ng_book" in low or "_ng_" in low:
        return "内功类包"
    if any(w in name for w in ("武学", "古谱", "残卷", "招式", "拳", "剑法", "刀法", "掌法", "腿法", "双刺", "双剑", "棍法", "匕首", "暗器", "奇门")) or "_cs_" in low or "wuxue" in low:
        return "武学类包"
    return "普通包裹/礼盒"


def resolve_text_dirs(root, extra):
    """自动拼出文本目录列表：先给的优先；未指定 -text 时取 <root>/text/chineses + 默认附加文本库。"""
    if extra:
        return extra
    dirs = [os.path.join(root, "text", "chineses")]
    for d in DEFAULT_EXTRA_TEXTS:
        if os.path.isdir(d) and os.path.normcase(os.path.abspath(d)) not in {os.path.normcase(os.path.abspath(x)) for x in dirs}:
            dirs.append(d)
    return dirs


def run_reconstruct(ctx, overrides):
    results = []
    for cfg, kv in sorted(ctx.boxes.items(), key=lambda p: key_of(p[0])):
        r = ctx.reconstruct(cfg, kv)
        if r.key in overrides:
            apply_override(ctx, r, overrides[r.key])
        results.append(r)
    return results


def print_box_detail(ctx, cfg, overrides):
    r = ctx.reconstruct(cfg, ctx.boxes[cfg])
    if r.key in overrides:
        apply_override(ctx, r, overrides[r.key])
    print("=" * 72)
    print("%s | %s | script=%s | 类=%s → %s | legacy=%s" % (
        cfg, r.name, ctx.boxes[cfg].get("script"), box_category(cfg, r.name), r.status, r.legacy))
    print("描述:", r.desc.replace("\n", " / ")[:600])
    if r.fixed:
        print("固定:", ", ".join("%s×%d" % (grant_label(ctx, g), g.amount) for g in r.fixed))
    else:
        print("固定: (无)")
    if r.residual:
        print("残余:", " | ".join(dict.fromkeys(r.residual)))
    if r.rule is not None:
        print("规则: on=%s fallback=%s" % (r.rule["on"], r.rule.get("fallback")))
        if r.rule["base"]:
            print("  各支都发:", ", ".join("%s×%d" % (grant_label(ctx, g), g.amount) for g in r.rule["base"]))
        for b in r.rule["branches"]:
            gtxt = ", ".join("%s×%d" % (grant_label(ctx, g), g.amount) for g in b["grants"])
            ptxt = ", ".join("%s×%d" % (grant_label(ctx, g), g.amount) for g in b["pick"])
            print("  支 [%s] %s → %s%s%s" % (
                when_text(b["when"]), b["label"], gtxt or "(无)",
                (" + 随机:" + ptxt) if ptxt else "",
                (" ?? " + b["unknown"]) if b.get("unknown") else ""))
        print("Lua:", os.path.join(LUA_DIR, r.key + ".lua"))
    if r.note:
        print("备注:", r.note)


def cmd_build(args):
    text_dirs = resolve_text_dirs(args.root, args.text)
    out = args.out or DEFAULT_OUT
    overrides = merged_overrides(args.overrides)
    ctx = Context(args.root, text_dirs)
    results = run_reconstruct(ctx, overrides)
    written = write_outputs(ctx, results, out, not args.no_lua, None if args.no_xml else args.root,
                            pack_overrides=args.overrides)

    cnt = collections.Counter(r.status for r in results)
    print("箱类物品 %d（物品名词典 %d 名，人工覆写 %d 个）→ %s" % (len(results), len(ctx.by_name), len(overrides), out))
    for k, v in sorted(cnt.items()):
        print("  %-26s %6d" % (k, v))
    legacy = collections.Counter(r.legacy for r in results if r.legacy != "n/a")
    print("与旧表对照：" + "，".join("%s %d" % (k, v) for k, v in sorted(legacy.items())))
    if written:
        print("Lua：%d 个箱脚本，清理过期 %d 个" % (written["scripts"], written["stale_removed"]))


def cmd_itemboxes(args):
    """只做最后一步：手里已有 box_contents.xml（build 会自动做，这里单用）。"""
    out = args.out or os.path.join(DEFAULT_OUT, ITEM_BOXES_REL)
    path = args.contents or os.path.join(args.root, "share", "drop", "box_contents.xml")
    raw = read_bytes(path)
    try:
        contents = contents_of(ET.fromstring(raw))
    except ET.ParseError as e:
        fail("%s: %s" % (path, e))
    for key in contents:
        if not key.strip():
            fail("%s: Box %r 缺 id" % (path, key))
    write_item_boxes({key: fixed_pairs(entries) for key, entries in contents.items()}, md5(raw), args.root, out,
                     extra_packs=merged_override_packs(getattr(args, "overrides", "") or None))


def cmd_inspect(args):
    text_dirs = resolve_text_dirs(args.root, args.text)
    overrides = merged_overrides(args.overrides)
    ctx = Context(args.root, text_dirs)
    for want in args.targets:
        cfg = ctx.lower.get(want.lower())
        if cfg and cfg in ctx.boxes:
            print_box_detail(ctx, cfg, overrides)
            continue
        # 找不到精确 ID 时按 ID / 名称子串兜底匹配（最多展开前 5 个）
        hits = [c for c in sorted(ctx.boxes, key=key_of) if want.lower() in c.lower() or want in ctx.display.get(c, "")]
        if not hits:
            print(want, "未匹配到任何箱类物品")
            continue
        if len(hits) > 5:
            print("%s 匹配到 %d 个箱（仅展开前 5 个；可用 search 查看全部）：" % (want, len(hits)))
        for c in hits[:5]:
            print_box_detail(ctx, c, overrides)


def load_report_rows(out):
    path = os.path.join(out, "share", "drop", "boxgen_report.tsv")
    if not os.path.isfile(path):
        sys.exit("未找到 %s，请先运行 build 生成报告" % path)
    with open(path, encoding="utf-8-sig") as f:
        return list(csv.DictReader(f, delimiter="\t"))


def cmd_search(args):
    rows = load_report_rows(args.out or DEFAULT_OUT)
    q = (args.query or "").lower()
    hits = []
    for r in rows:
        cat = box_category(r["id"], r["name"])
        if args.status and not r["status"].startswith(args.status):
            continue
        if args.category and args.category not in cat:
            continue
        if q and q not in r["id"].lower() and q not in r["name"].lower() and q not in r["grants"].lower() and q not in r["residual"].lower():
            continue
        hits.append((r, cat))
    print("命中 %d 条（显示前 %d 条）：" % (len(hits), min(len(hits), args.limit)))
    for r, cat in hits[:args.limit]:
        body = r["grants"] or ("〔残余：" + r["residual"] + "〕" if r["residual"] else r["note"])
        print("  %-34s %-16s %-18s %s" % (r["id"], r["name"][:14], r["status"], body[:90]))


def cmd_stats(args):
    rows = load_report_rows(args.out or DEFAULT_OUT)
    by_status = collections.Counter(r["status"] for r in rows)
    by_script = collections.Counter(r["script"] for r in rows)
    c_tot, c_fixed, c_rule, c_excl, c_unres = [collections.Counter() for _ in range(5)]
    for r in rows:
        c = box_category(r["id"], r["name"])
        c_tot[c] += 1
        st = r["status"]
        if st.startswith("fixed/"):
            c_fixed[c] += 1
        elif st.startswith("rule/"):
            c_rule[c] += 1
        elif st.startswith("excluded/"):
            c_excl[c] += 1
        else:
            c_unres[c] += 1
    print("总箱数：%d（按脚本：%s）" % (len(rows), " / ".join("%s %d" % p for p in by_script.most_common())))
    print("\n按分类：")
    print("  %-14s %6s %8s %8s %8s %8s" % ("分类", "总数", "固定XML", "规则Lua", "排除", "未还原"))
    for c in ("普通包裹/礼盒", "武学类包", "内功类包"):
        print("  %-14s %6d %8d %8d %8d %8d" % (c, c_tot[c], c_fixed[c], c_rule[c], c_excl[c], c_unres[c]))
    print("\n按状态：")
    for k, v in sorted(by_status.items()):
        print("  %-26s %6d" % (k, v))


def cmd_verify(args):
    # 0. 编解码回归（tools/boxgen/test_boxgen.py）：判定树的嵌套形态真实数据里少见，靠它兜
    sys.stdout.flush()
    res = subprocess.run([sys.executable, "-I", os.path.join(HERE, "test_boxgen.py"), "-q"])
    if res.returncode != 0:
        sys.exit(res.returncode)

    out = args.out or DEFAULT_OUT
    item_dir = os.path.join(args.root, "ini", "Item")
    cat_ids = set()
    for p in glob.glob(os.path.join(item_dir, "*.xml")):
        if os.path.basename(p).lower() in ("item_boxes.xml", "path_config.xml"):
            continue
        for _, el in ET.iterparse(p, events=("end",)):
            if el.tag == "Property" and "ID" in el.attrib:
                cat_ids.add(el.attrib["ID"])
                el.clear()
    if not cat_ids:
        sys.exit("未从 %s 读到物品模板目录" % item_dir)
    cat_low = {c.lower(): c for c in cat_ids}

    errors = []
    # 1. 核对 box_contents.xml（固定清单）与 box_conditional.xml（各支的发放 / 随机取一）
    rules = read_rules(os.path.join(out, "share", "drop", "box_conditional.xml"))
    tables = [("box_contents", read_contents(os.path.join(out, "share", "drop", "box_contents.xml"))),
              ("box_conditional", {box_id: rule["base"] + [g for b in rule["branches"] for g in b["grants"] + b["pick"]]
                                   for box_id, rule in rules.items()})]
    for label, boxes in tables:
        for box_id, entries in boxes.items():
            for e in entries:
                if e.get("special"):
                    continue  # 特殊行：无物品号，语义在 kind 白名单（装载面已校验）
                item = e["item"]
                if item.lower() == box_id.lower():
                    errors.append("%s 自引用: %s" % (label, box_id))
                if item not in cat_ids:
                    errors.append("%s 物品 %s(%s) 不在模板目录（匹配 %s）" % (label, item, box_id, cat_low.get(item.lower(), "无")))

    # 2. 核对全部生成的 lua/item/box/*.lua
    box_dir = os.path.join(out, LUA_DIR)
    lua_files = sorted(glob.glob(os.path.join(box_dir, "*.lua")))
    script_cnt = 0
    for p in lua_files:
        bn = os.path.basename(p)[:-4]
        if bn == "box_runtime":
            continue
        script_cnt += 1
        txt = open(p, encoding="utf-8").read()
        pairs = re.findall(r'\{\s*"([^"]+)"\s*,\s*(\d+)\s*\}', txt)
        if not pairs:
            errors.append("Lua 脚本 %s 无任何发放物" % bn)
        for item_id, _ in pairs:
            if item_id.lower() == bn:
                errors.append("Lua 脚本 %s 自引用 %s" % (bn, item_id))
            if item_id not in cat_ids:
                errors.append("Lua 脚本 %s 物品 %s 不在模板目录（匹配 %s）" % (bn, item_id, cat_low.get(item_id.lower(), "无")))

    print("verify: 模板目录 %d 件，box_contents %d 箱，box_conditional %d 箱，Lua 脚本 %d 份，异常 %d 处" % (
        len(cat_ids), len(tables[0][1]), len(rules), script_cnt, len(errors)))
    for e in errors[:20]:
        print("  [ERR]", e)
    if errors:
        sys.exit(1)

    if args.go_test:
        sys.stdout.flush()
        cmd = ["go", "test", "./internal/itembox/", "./internal/script/", "./internal/fssoloworld/",
               "-run", "TestRepoTable|TestContainerItemGiverAPIs|TestUseItemBox|TestAllRepoBoxLuaScriptsLoad|TestPlayerCondProps"]
        res = subprocess.run(cmd, cwd=REPO_ROOT)
        if res.returncode != 0:
            sys.exit(res.returncode)


def cmd_deploy(args):
    src = args.out or DEFAULT_OUT
    dst = args.to
    src_xml = os.path.join(src, "ini", "Item", "item_boxes.xml")
    src_lua = os.path.join(src, LUA_DIR)
    if not os.path.isfile(src_xml) or not os.path.isdir(src_lua):
        sys.exit("产物不完整（缺少 %s 或 %s），请先运行 build" % (src_xml, src_lua))
    dst_xml = os.path.join(dst, "ini", "Item", "item_boxes.xml")
    dst_lua = os.path.join(dst, LUA_DIR)
    lua_names = sorted(fn for fn in os.listdir(src_lua) if fn.endswith(".lua"))

    if not args.apply:
        print("[DRY-RUN] 加 --apply 才会实际写入目标目录：%s" % dst)
        print("  将复制: %s → %s" % (src_xml, dst_xml))
        print("  将同步: %s（%d 份 .lua）→ %s（并清理已下线的旧生成脚本）" % (src_lua, len(lua_names), dst_lua))
        return

    os.makedirs(os.path.dirname(dst_xml), exist_ok=True)
    shutil.copyfile(src_xml, dst_xml)
    os.makedirs(dst_lua, exist_ok=True)
    keep = set()
    for fn in lua_names:
        target = os.path.join(dst_lua, fn)
        shutil.copyfile(os.path.join(src_lua, fn), target)
        keep.add(os.path.normcase(os.path.abspath(target)))
    stale = clean_stale_lua(dst_lua, keep)
    print("deploy 完成 → %s（item_boxes.xml + %d 份 .lua，清理过期 %d 份）" % (dst, len(lua_names), stale))


def add_common_args(p):
    p.add_argument("-root", default=DEFAULT_ROOT, help="数据根（含 share/、ini/Item/ 与 text/）")
    p.add_argument("-text", action="append", default=[], help="文本目录 text/chineses（可多处，先给的优先；缺省自动拼）")
    p.add_argument("-out", default=DEFAULT_OUT, help="产物输出目录（默认仓内 testdata）")
    p.add_argument("-overrides", default=DEFAULT_OVERRIDES, help="可选人工覆写 XML（默认 tools/boxgen/overrides.xml）")


def main():
    # 兼容旧调用形态（无子命令时直接走 build / -show 走 inspect）
    subcmds = {"build", "itemboxes", "inspect", "search", "stats", "verify", "deploy"}
    argv = sys.argv[1:]
    if argv and argv[0] == "-show":
        argv = ["inspect"] + [a for a in argv[1:] if a != "-show"]
    elif not argv or (argv[0] not in subcmds and argv[0] not in ("-h", "--help")):
        argv = ["build"] + argv

    ap = argparse.ArgumentParser(prog="boxgen.py", description="九阴包裹/武学包/内功包还原与条件脚本工具")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p_build = sub.add_parser("build", help="全量还原：box_contents.xml + box_conditional.xml + Lua 脚本 + item_boxes.xml")
    add_common_args(p_build)
    p_build.add_argument("-no-lua", "--no-lua", action="store_true", help="不写 Lua 脚本")
    p_build.add_argument("-no-xml", "--no-xml", action="store_true", help="不重建 ini/Item/item_boxes.xml")
    p_build.set_defaults(func=cmd_build)

    p_ib = sub.add_parser("itemboxes", help="只重建 ini/Item/item_boxes.xml：box_contents.xml + 数据根的 drops_mvp.json / "
                                            "ItemBox.xml（build 会自动做；手里只有现成对照表时单用）")
    p_ib.add_argument("-root", default=DEFAULT_ROOT, help="数据根（含 share/drop 与 ini/Item）")
    p_ib.add_argument("-contents", default="", help="箱内容对照 XML（默认 <root>/share/drop/box_contents.xml）")
    p_ib.add_argument("-out", default="", help="输出文件（默认 testdata/ini/Item/item_boxes.xml）")
    p_ib.add_argument("-overrides", default=DEFAULT_OVERRIDES, help="人工覆写 XML（取其中的 <Pack> 权重包；Box 的 Fixed/Special 走 build 链路）")
    p_ib.set_defaults(func=cmd_itemboxes)

    p_insp = sub.add_parser("inspect", help="查看单个或多个箱的还原详情（支持 ID 或名称子串）")
    add_common_args(p_insp)
    p_insp.add_argument("targets", nargs="+", help="箱 ID 或名称关键字")
    p_insp.set_defaults(func=cmd_inspect)

    p_search = sub.add_parser("search", help="按 ID/名称/内容物/状态/分类检索已生成的报告")
    p_search.add_argument("query", nargs="?", default="", help="搜索关键字（可空）")
    p_search.add_argument("-out", default=DEFAULT_OUT, help="产物目录（默认 testdata）")
    p_search.add_argument("--status", default="", help="按状态前缀过滤（如 fixed / rule / rule/sex / unresolved/school）")
    p_search.add_argument("--category", default="", help="按分类过滤（普通 / 武学 / 内功）")
    p_search.add_argument("--limit", type=int, default=30, help="最多显示条数（默认 30）")
    p_search.set_defaults(func=cmd_search)

    p_stats = sub.add_parser("stats", help="打印分类与状态汇总统计")
    p_stats.add_argument("-out", default=DEFAULT_OUT, help="产物目录（默认 testdata）")
    p_stats.set_defaults(func=cmd_stats)

    p_ver = sub.add_parser("verify", help="先跑编解码回归（test_boxgen.py），再校验还原结果 XML 与 Lua 脚本的物品 ID / 自引用 / 可选跑 Go 测试")
    p_ver.add_argument("-root", default=DEFAULT_ROOT, help="数据根（读 ini/Item/*.xml 模板目录）")
    p_ver.add_argument("-out", default=DEFAULT_OUT, help="产物目录（默认 testdata）")
    p_ver.add_argument("--go-test", action="store_true", help="同步运行 Go 侧箱包与脚本装载测试")
    p_ver.set_defaults(func=cmd_verify)

    p_dep = sub.add_parser("deploy", help="同步 item_boxes.xml 与 lua/item/box/ 到目标 Res 目录（默认 dry-run）")
    p_dep.add_argument("-out", default=DEFAULT_OUT, help="源产物目录（默认 testdata）")
    p_dep.add_argument("-to", default=DEFAULT_ROOT, help="目标部署 Res 目录")
    p_dep.add_argument("--apply", action="store_true", help="确认实际写入目标目录（不加此参数仅预览）")
    p_dep.set_defaults(func=cmd_deploy)

    args = ap.parse_args(argv)
    args.func(args)


if __name__ == "__main__":
    main()
