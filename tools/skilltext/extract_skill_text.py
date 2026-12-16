#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""从官方客户端文本表抽取「内功」「武学套路」的逐层描述，生成 Markdown 参考文档。

数据源（Res 根见 --res，缺配置文件时自动降级）：
  text/chineses/string_skill_desc.idres  招式名 CS_<套路代码><序号>；逐层描述 desc_CS_<套路代码><序号>_<层>
  text/chineses/string_buff_desc.idres   状态名 buf_CS_<套路代码><序号>[_<子号>]；逐级描述 desc_buf_CS_…_<级>_0
                                         内功状态 buf_ng_…（NPC 的 buf_ng_npc_ 除外）；描述 desc_[mind_]buf_ng_…_<级>[_<尾缀>]，
                                         键形不统一，按名键做锚点归组（见 collect_neigong）
  text/chineses/desc.idres               套路全名 recast_skill_cs_<套路代码>；套路定位 desc_dingwei_<套路代码>；
                                         套路归属兜底 desc_wuji_wj_combo_<招式键>；内功背景 / 修行提示 desc_ng_<势力>_<编号>[_<序号>]
  text/chineses/interface.idres          内功获取方式 ui_shili_ng_<门派>_<序号>_desc；势力名 ui_neigong_category_<代码>；
                                         键名就是套路代码的套名（CS_tls）
  text/chineses/interface.idres          宗派阶位说明 ui_bqyd_<wx|ng>_<宗派缩写><阶>_<页>：每阶的「本门武学」（含门派绝学、
                                         镇派武学与获取途径）、「本门内功」，另有江湖武学 / 古谱武学 / 绝世武学 / 江湖内功页；
                                         desc_school_ng_<势力>_<编号> 是同一份内功获取方式按代码写的
  text/chineses/stringname.idres         套路全名（键名就是套路代码：CS_jh_jyjf，也有小写的 cs_jh_dgjj=无我剑诀）——最准的一处
  text/chineses/desc2.idres, desc3.idres 定位文本 desc_dingwei_<套路代码> 的补充；套路属性 desc_<套路代码>_1（兵器限制 / 套路属性 /
                                         伤害类型 / 套路定位）
  ini/Item/Equipment.xml                 套路名兜底：批注书 pz_[new_]CS_<套路代码>
  ini/Item/SkillBook.xml, ItemUse.xml    套路名兜底：秘籍 book_CS_<套路代码>
  ini/Skill/skill_static.xml             TaoLu 分组（招式 → 套路），配 Skill_StaticToId.xml
  share/skill/neigong/*.ini              内功逐层配置：层 → buff 档位（neigong_varprop.ini 的 BufferID/BufferLevel）；
                                         配置里有、文本表没有状态键的内功（各派会意功）也列成条目

门派（SCHOOLS）：武当、峨眉、丐帮、君子堂、唐门、锦衣卫、极乐谷、少林、天山派、昆仑派、明教、刑天城、巫墟，
各有六内 + 会意功、本门武学 + 绝学 + 镇派。有的门派本门武学的文本键挂在别的代码下（明教、巫墟整套都在 CS_jh_* 下，
天山派的九嶷剑法 / 五灵谱、锦衣卫的追魂爪也是），按宗派阶位说明里的名字归回该门派的册子。
反过来，名字带「古谱」「绝世」「无缺」的套，和阶位说明归在江湖武学 / 古谱武学 / 绝世武学页的套，一律算江湖武学进江湖册
（太极拳（古谱）的键虽然在 CS_wd_ 下，也不进武当册）。
星垂城（跨服战场）：各门派武学 / 内功的星垂版，键里带 <门派>qj（CS_wdqj_tjj、ng_wdqj_001；名称表 CS_qjskill=星垂城套路），
连同它的 kf / lzy 镜像键单独归「星垂城」册，不进门派册，也不混进镜像套册。

输出（--out 目录）：
  README.md          方法说明 + 门派总览 + 覆盖率核对 + 全量索引
  武学-<门派>.md（十三门派各一册，含本门散手）/ 武学-<势力>.md（满 4 套的势力）/ 武学-江湖-N.md / 武学-星垂城.md /
  武学-其他势力-N.md / 武学-镜像套.md / 武学-散手.md / 武学-杂项-N.md
                     每套武学：阶位身份与获取途径、招式总览、逐招逐层描述（相邻层文本相同则合并，差异加粗）、套路状态效果
  内功-<门派>.md（十三门派各一册）/ 内功-星垂城.md / 内功-江湖.md / 内功-其他势力-N.md / 内功-其他buff文本.md
                     每个内功：获取方式、背景、层 → buff 档位 → 效果描述、分档描述、关联状态

用法：
  python tools/skilltext/extract_skill_text.py --out <目录> [--res <Res根>] [--json <文件>]
"""
import argparse
import difflib
import io
import json
import os
import re
import sys
from collections import OrderedDict, defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from idres import RES_DIR, Tables, clean, norm, is_placeholder, load_ini, load_xml_props  # noqa: E402

# ---------- 势力代码 → 名称 ----------
# 以 interface.idres 的 ui_neigong_category_<代码>（内功分类名）为准；分类表里没有的代码只收录别处有直接证据的。
SCHOOL_NAMES = {
    'wd': '武当', 'em': '峨眉', 'gb': '丐帮', 'jz': '君子堂', 'tm': '唐门', 'jy': '锦衣卫', 'jl': '极乐谷', 'sl': '少林',
    'jh': '江湖',
    'yh': '移花宫', 'xj': '徐家庄', 'th': '第一轩', 'ws': '百兽庄', 'wg': '无根门', 'sj': '金针沈家', 'mu': '西山古墓',
    'gm': '西山古墓', 'xd': '血刀堂', 'hs': '华山派', 'dm': '达摩派', 'ss': '神水宫', 'cf': '长风镖局', 'nl': '念萝坝',
    'wx': '五仙教', 'mj': '明教', 'sjy': '神机营', 'ts': '天山派', 'xmg': '星渺阁', 'kl': '昆仑派', 'tl': '天轮寺',
    'qy': '青衣阁', 'xt': '刑天城', 'wxp': '巫墟',
    # 同一势力在别的键里的写法（亮银台 / 内功获取 / 套路名键）。末尾几个散手组的势力名取自名称表
    # stringname.idres（CS_dh=东海散手、CS_sjb=沈家堡散手、CS_gmp=西山古墓散手、CS_xdm=血刀堂散手）
    'wxj': '五仙教', 'nlb': '念萝坝', 'ssg': '神水宫', 'xdm': '血刀堂', 'tyhg': '天涯海阁',
    'sjb': '沈家堡', 'gmp': '西山古墓', 'dh': '东海',
    'whz': '望辉洲', 'xjz': '徐家庄', 'thd': '第一轩', 'wgm': '无根门', 'wssz': '万兽山庄', 'wmp': '无门派',
    'tls': '天轮寺', 'jzt': '君子堂', 'jzsj': '金针沈家', 'jyw': '锦衣卫', 'jlg': '极乐谷', 'cfbj': '长风镖局',
    'hsp': '华山派', 'tsp': '天山派', 'yhg': '移花宫',
    # 只在内功名键里出现、依据夺书 / 刺探 NPC 名对上的
    'qfg': '晴芳宫', 'df': '东方世家', 'mr': '慕容世家', 'ym': '燕门世家', 'wqb': '五气堡',
    # 内功 / 套路键用 bg，宗派阶位说明里叫 shenjihui（大巧若拙经「长乐坊一内」）
    'bg': '长乐坊',
    # 望辉洲的套路键用 wh（内功键用 whz）：宗派阶位说明里望辉洲的本门武学如梦翩跹 / 幻欲剑都是 CS_wh_*
    'wh': '望辉洲',
    # 怒海迷渊玩法：内功蛰龙术（desc_ng_nh_001「习得此内功可在怒海迷渊玩法水中长时间闭气」）、散招惊鸿穿波。不是势力
    'nh': '怒海迷渊（玩法）', 'nhmy': '怒海迷渊（玩法）',
    # 星垂城：跨服战场。各门派武学 / 内功的星垂版，键里带 <门派>qj（名称表 CS_qjskill=星垂城套路）。不是势力
    'xc': '星垂城',
}
# 有旁证但没坐实的，展示时带「?」
SCHOOL_GUESS = {'by': '北原', 'dy': '东瀛'}
# 不成套的技能类别（代码首段 → 类别名）
NONSET_LABEL = {
    'single': '散手 / 秘技', 'base': '基础招式', 'change': '属性转换', 'clone': '克隆技能', 'ng': '内功招式',
    'vipitem': 'VIP 道具技能', 'newdataosha': '玩法道具技能', 'light': '功能技能', 'eqp': '装备技能',
    'fire': '玩法技能', 'shxb': '玩法技能', 'qjss': '禁地师门技能', '3times': '测试技能', 'action': '演示动作',
    'tanshe': '测试技能', 'dhpvp': '活动技能（东海阵营战）', 'npc': 'NPC', '': '无势力代码',
}
# 十三门派：各有六内 + 会意功，宗派阶位说明里有本门武学 / 绝学 / 镇派。各出自成一册。
SCHOOLS = ['wd', 'em', 'gb', 'jz', 'tm', 'jy', 'jl', 'sl', 'ts', 'kl', 'mj', 'xt', 'wxp']
# 门派散手 CS_single_<代码> 里的代码与门派代码写法不同的
SINGLE_ALIAS = {'tsp': 'ts'}
XINGCHUI = 'xc'      # 星垂城（跨服战场）：各门派武学 / 内功的星垂版，键里带 <门派>qj
_XC = re.compile(r'^(?:CS_(?:(?:kf|lzy)_)?|ng_)([a-z]+)qj(?=_|$)')
SCHOOL_ORDER = SCHOOLS + [XINGCHUI, 'jh',
                'gm', 'mu', 'gmp', 'xd', 'xdm', 'hs', 'hsp', 'dm', 'cf', 'cfbj', 'ssg', 'ss', 'wx', 'wxj', 'nl', 'nlb',
                'sjy', 'xmg', 'tyhg', 'whz', 'bg', 'tl', 'tls', 'qy', 'yh', 'yhg', 'th', 'thd', 'wg', 'wgm', 'xj', 'xjz',
                'ws', 'wssz', 'sj', 'jzsj', 'sjb', 'qfg', 'df', 'mr', 'ym', 'wqb', 'wmp', 'nh', 'nhmy',
                'by', 'bh', 'dh', 'dy', 'jw', 'nj', 'jhgp']
MIRROR = ('lzy', 'kf')
_QJ = re.compile(r'^(.+qj)$')

VARIANT_GLOSS = OrderedDict([
    ('sky', '空中版'), ('hide', '变招'), ('npc', 'NPC版'), ('m', '男版'), ('f', '女版'),
])
_VAR_SUFFIX = re.compile(r'(?:(?<=\d)|_)(sky|hide|npc|hs|new|speed|[a-z])$')


def variant_label(var):
    if var in VARIANT_GLOSS:
        return VARIANT_GLOSS[var]
    parts = [VARIANT_GLOSS.get(p, '%s 版' % p) for p in var.split('_')]
    return ' / '.join(parts)


def base_school(code):
    """星垂版的 `<门派>qj` 代码 → 门派代码；其余原样返回。"""
    b = code[:-2] if _QJ.match(code) else code
    return b if b in SCHOOL_NAMES else code


def xingchui_school(code):
    """星垂版的键（`CS_<门派>qj_…`、它的 kf / lzy 镜像键、内功 `ng_<门派>qj_…`）→ 门派代码；不是返回 None。"""
    m = _XC.match(code)
    return m.group(1) if m and m.group(1) in SCHOOL_NAMES else None


def school_label(code):
    if code in SCHOOL_NAMES:
        return SCHOOL_NAMES[code]
    if code in NONSET_LABEL:
        return NONSET_LABEL[code]
    if code in MIRROR:
        return '镜像套（%s）' % code
    if base_school(code) != code:
        return '星垂城（%s）' % SCHOOL_NAMES[base_school(code)]
    if code in SCHOOL_GUESS:
        return SCHOOL_GUESS[code] + '?'
    return '势力代码 %s' % code


def school_sort_key(code):
    b = base_school(code)
    if b in SCHOOL_ORDER:
        return (0, SCHOOL_ORDER.index(b) * 2 + (1 if b != code else 0), code)
    if code in MIRROR:
        return (2, 0, code)
    if code in NONSET_LABEL:
        return (3, sorted(NONSET_LABEL).index(code), code)
    return (1, 0, code)


# 招式总览用的「文本关键词」：全部是描述文本里的字面匹配，只供检索，不代表配置语义。
TAGS = [
    ('冲锋招式', r'冲锋招式|可利用轻功快速接近'),
    ('架招', r'防御状态|防御架势|招架成功时|处于招架状态时|格挡成功时'),
    ('蓄力', r'蓄力'),
    ('霸体', r'霸体'),
    ('怒气', r'怒气'),
    ('击飞', r'击飞|击落|抛飞|砸飞|掀飞|震飞|击上天|击上空'),
    ('击倒', r'击倒|摔倒|跌倒|放倒|撂倒'),
    ('击退', r'击退|震退'),
    ('眩晕', r'眩晕|昏迷|击晕|晕眩'),
    ('定身', r'定身|无法移动|不可移动|限制移动'),
    ('封招', r'封招|无法出招|不可出招|无法使用招式|无法施展招式'),
    ('禁轻功', r'禁轻功|无法(使用|施展)轻功|不可使用轻功|限制轻功'),
    ('减速', r'减速|移动速度(降低|下降|减缓)|降低移动速度'),
    ('缴械', r'缴械'),
    ('僵直', r'僵直|硬直'),
    ('拉近', r'拉近|拉至|拉到|拽近|扯近'),
    ('吸血', r'吸血|汲取.{0,8}(鲜血|血|气血)|吸取.{0,8}(血|气血)'),
    ('回复', r'恢复.{0,8}(气血|内力)|回复.{0,8}(气血|内力)'),
    ('护盾', r'吸收.{0,12}伤害|抵御伤害|护体真气|护盾|免疫伤害|抵消'),
    ('免疫', r'免疫'),
    ('反伤', r'反伤|反噬'),
    ('叠层', r'叠加|层数|每层'),
    ('耗内力', r'消耗.{0,8}内力|流失内力|损耗.{0,8}内力'),
    ('耗气血', r'消耗.{0,8}气血|损耗.{0,8}气血'),
    ('连招', r'再次施展|连续施展|连击|变招|连招|追击|合招'),
    ('反守为攻', r'反守为攻'),
    ('空中', r'空中|凌空|腾空|跃起'),
    ('范围', r'范围内|周围|周身'),
    ('清负面', r'清除.{0,12}(负面|状态)|祛除|驱散|化解'),
    ('破防', r'破防|击破.{0,8}招架|打破.{0,6}招架|破除.{0,6}招架'),
    ('点穴', r'点穴|封穴'),
    ('中毒', r'毒'),
    ('流血', r'流血|淤血'),
]
_TAGS_RX = [(label, re.compile(p)) for label, p in TAGS]


# ---------- 解析 ----------

_TOK = re.compile(r'^[a-z0-9]+(_[a-z0-9]+)*$')


def _parse_rest(rest):
    """desc 键去掉技能名后的尾段 → (层, 变体, 段)；认不出返回 None。"""
    if not rest:
        return None
    if len(rest) == 1 and rest[0].isdigit():
        return (int(rest[0]), '', None)
    if len(rest) == 2 and rest[0].isdigit() and rest[1].isdigit():
        return (int(rest[0]), '', int(rest[1]))
    if rest[-1].isdigit() and _TOK.match('_'.join(rest[:-1])):
        return (int(rest[-1]), '_'.join(rest[:-1]), None)
    return None


def strip_variant(key):
    """技能键剥掉最外一层变体后缀（`_sky` / `_hide` / `04z` / `07_a` …）→ (主招键, 变体)；没有返回 None。"""
    m = _VAR_SUFFIX.search(key)
    if not m:
        return None
    return key[:m.start()], m.group(1)


def resolve_base(key, skills):
    """一路剥变体后缀，找到仍然在册的主招 → (主招, 逐层剥下的变体用 _ 连起来)；找不到返回 None。"""
    chain = []
    while True:
        sv = strip_variant(key)
        if not sv:
            return None
        key, var = sv
        chain.insert(0, var)
        if key in skills:
            return skills[key], '_'.join(chain)


def set_of(key, taolu):
    """技能键 → 套路代码。优先 TaoLu 分组，否则剥掉尾部变体后缀与序号。"""
    t = taolu.get(key)
    if t and t.startswith('CS_') and t != key:
        return t
    while True:
        sv = strip_variant(key)
        if not sv:
            break
        key = sv[0]
    for _ in range(2):           # 两遍：兼容 `…01y_1` 这种带两级数字的
        t = re.sub(r'\d+[a-z]?_?$', '', key)
        if t == key:
            break
        key = t
    return key.rstrip('_') or key


_SK_CACHE = {}


def _skill_keys(skills):
    """技能键按长度从长到短（缓存，避免每个状态键都排一次序）。"""
    k = id(skills)
    if k not in _SK_CACHE:
        _SK_CACHE[k] = sorted(skills, key=len, reverse=True)
    return _SK_CACHE[k]


def key_owner(body, set_codes, skills, skill_first=False):
    """`CS_…` 键身 → 所属套路代码；都没有返回 None。

    两种归属：按套路代码前缀，或按所属招式（招式所在的套路）。状态键默认先按套路代码；
    取名时先按招式，免得把 `CS_hs_kfkj01` 归到同门派的散手组 `CS_hs` 名下。
    套路代码按前缀匹配时跳过没剥干净的 `CS`，免得它把别人的状态都吸走。
    """
    def by_set_code():
        for L in range(len(body), 0, -1):
            c = body[:L]
            if c != 'CS' and c in set_codes and (L == len(body) or body[L].isdigit() or body[L] == '_'):
                return c

    def by_skill():
        for sk in _skill_keys(skills):
            if body.startswith(sk) and (len(sk) == len(body) or body[len(sk)] in '_0123456789') \
                    and skills[sk].set in set_codes:
                return skills[sk].set

    steps = (by_skill, by_set_code) if skill_first else (by_set_code, by_skill)
    for step in steps:
        c = step()
        if c:
            return c
    return None


class Skill(object):
    def __init__(self, key):
        self.key = key
        self.name = None            # 名称键的原文（可能本身就是占位）
        self.set = None
        self.main = OrderedDict()   # 层 → 原文
        self.var = OrderedDict()    # 变体 → OrderedDict(层 → 原文)
        self.var_name = {}          # 变体 → 该变体招自己的名字
        self.var_key = {}           # 变体 → 该变体招的键
        self.stage = OrderedDict()  # (变体, 层, 段) → 原文
        self.unparsed = []          # 认不出层号的描述键

    def idx(self):
        m = re.search(r'(\d+)([a-z]?)(?:_.*)?$', self.key)
        return (m.group(1), m.group(2)) if m else ('', '')

    def title(self):
        return clean(self.name) if not is_placeholder(self.key, self.name) else '（未命名）'

    def sort_key(self):
        n, s = self.idx()
        return (int(n) if n else 999, s, self.key)

    def texts(self):
        return list(self.main.values()) + [t for d in self.var.values() for t in d.values()] + list(self.stage.values())

    def empty(self):
        return not self.main and not self.var and not self.stage and not self.unparsed

    def placeholder_only(self):
        """名字和每一条描述都是占位（值就是键名本身）。"""
        return is_placeholder(self.key, self.name) and \
            all(is_placeholder('', t) for t in self.texts()) and \
            all(is_placeholder('', v) for _, v in self.unparsed)


def collect_skills(T, taolu):
    """skill 表 → OrderedDict(技能键 → Skill)。名称键先登记，描述键按「最长技能名前缀」拆尾段；
    再把 `<主招>_sky` 这类变体招并进主招（同一套路内）。"""
    skills = OrderedDict()

    def get(key):
        s = skills.get(key)
        if s is None:
            s = skills[key] = Skill(key)
            s.set = set_of(key, taolu)
        return s

    for k, v in T.skill.items():
        if k.startswith('CS_'):
            get(k).name = v
    desc_keys = sorted((k for k in T.skill if k.startswith('desc_CS_')), key=len)
    for k in desc_keys:
        body = k[5:]
        parts = body.split('_')
        hit = None
        for i in range(len(parts) - 1, 1, -1):
            cand = '_'.join(parts[:i])
            if cand in skills:
                p = _parse_rest(parts[i:])
                if p:
                    hit = (cand, p)
                    break
        if hit is None:
            # 没有名称键的描述键：末尾数字是层；它前面的词只有认识的变体词才当变体，其余并回技能键
            m = re.match(r'^(.*?)_((?:[a-z0-9]+_)*)(\d+)(?:_(\d+))?$', body)
            if m:
                base, vt = m.group(1), m.group(2).rstrip('_').split('_') if m.group(2) else []
                while vt and not (vt[-1] in VARIANT_GLOSS or re.match(r'^[a-z]$', vt[-1])):
                    base += '_' + vt.pop(0)
                hit = (base, (int(m.group(3)), '_'.join(vt), int(m.group(4)) if m.group(4) else None))
            else:
                hit = (body, (None, '', None))
        key, (layer, var, stage) = hit
        s = get(key)
        if layer is None:
            s.unparsed.append((k, T.skill[k]))
        elif stage is not None:
            s.stage[(var, layer, stage)] = T.skill[k]
        elif var:
            s.var.setdefault(var, OrderedDict())[layer] = T.skill[k]
        else:
            s.main[layer] = T.skill[k]
    # 变体招并入主招（同一套路内）。按键长从短到长处理，`X_sky_hide` 先等 `X_sky` 并进 X，再并成 X 的 sky_hide
    for key in sorted(list(skills), key=len):
        s = skills[key]
        rb = resolve_base(key, skills)
        if not rb:
            continue
        base, var = rb
        if base.set != s.set:
            continue
        tag = var
        while tag in base.var or tag in base.var_key:
            tag += '_'
        base.var.setdefault(tag, OrderedDict()).update(s.main)
        if not is_placeholder(key, s.name):
            base.var_name[tag] = clean(s.name)
        base.var_key[tag] = s.key
        for (v2, layer, stage), raw in s.stage.items():
            base.stage[(tag if not v2 else '%s_%s' % (tag, v2), layer, stage)] = raw
        base.unparsed.extend(s.unparsed)
        del skills[key]
    return skills


def group_layers(d):
    """{层/级: 原文} → [(lo, hi, 原文)]：序号相邻且清洗后文本相同的合并。"""
    out = []
    for n in sorted(d):
        raw = d[n]
        if out and norm(out[-1][2]) == norm(raw):
            out[-1] = (out[-1][0], n, out[-1][2])
        else:
            out.append((n, n, raw))
    return out


class Buff(object):
    def __init__(self, key):
        self.key = key
        self.name = None
        self.set = None
        self.code = None           # 内功：所属 ng_<势力>_<编号>
        self.main = False          # 内功：是不是主 buff（分档描述挂在它名下）
        self.levels = defaultdict(OrderedDict)   # 尾缀 → {级: 原文}

    def has_text(self):
        return any(not is_placeholder(self.key, r) for d in self.levels.values() for r in d.values())

    def named(self):
        return not is_placeholder(self.key, self.name)


def collect_buffs(T, set_codes, skills):
    """buff 表里 CS_ 开头的状态 → (OrderedDict(buff 键 → Buff), 归不到套路的 buff 键列表)。
    状态名键先登记（归属见 owner_of），描述键按「最长状态名前缀」拆出「级_尾缀」。"""
    names = OrderedDict((k, v) for k, v in T.buff.items() if re.match(r'^[bB]uf_CS_', k))
    buffs = OrderedDict()
    orphans = []

    def get(key):
        b = buffs.get(key)
        if b is None:
            b = buffs[key] = Buff(key)
        return b

    for k, v in names.items():
        body = k[4:]
        owner = key_owner(body, set_codes, skills)
        b = get(k)
        b.name = v
        if owner is None:
            owner = set_of(body, {})
            if owner not in set_codes:
                orphans.append(k)
        b.set = owner
    for k, v in T.buff.items():
        m = re.match(r'^desc_([bB]uf_CS_.+)$', k)
        if not m:
            continue
        body = m.group(1)
        hit = None
        for L in range(len(body), 0, -1):
            c = body[:L]
            if c in names and (L == len(body) or body[L] == '_'):
                toks = body[L + 1:].split('_')
                if toks and toks[0].isdigit():
                    hit = (c, toks)
                    break
        if hit is None:
            continue
        key, toks = hit
        get(key).levels['_'.join(toks[1:])][int(toks[0])] = v
    return buffs, orphans


class NeiGong(object):
    def __init__(self, code):
        self.code = code            # ng_<势力>_<编号>
        self.school = code.split('_')[1]
        self.name = None
        self.alias = []             # neigong.ini 里的名字（与文本名不同时）
        self.layers = []            # [(层, 阶段, BufferID, BufferLevel)]，来自 neigong_varprop.ini
        self.obtain = []            # [(层数区间说明, [获取方式行], 来源键)]，interface.idres；见 attach_ng_obtain
        self.obtain_src = None      # 获取方式来自哪些键（展示用）
        self.shili = None           # 兜底的旧版获取方式 (键, 原文)（ui_shili_ng_*_desc）
        self.ui_name = None         # 文本表没给名字时，界面说明里的名字（巫墟会意功）
        self.lore = None            # desc.idres 的 desc_ng_<势力>_<编号>：背景介绍
        self.tips = OrderedDict()   # desc_ng_<势力>_<编号>_<序号>：修行提示
        self.static_id = None
        self.text_only = False      # 没有内功配置、只有 buff 表里的状态文本的条目
        self.family = []            # 只有 buff 文本的条目：同组各族首的名字
        self.cfg_only = False       # 配置里有、文本表里没有任何状态键的条目（各派会意功）
        self.cfg_section = None     # 逐层配置取自 neigong.ini 的哪一节

    def title(self):
        if is_placeholder('', self.name):
            # 文本表没给名字（值就是键名）时，先看界面说明里的名字，再用 neigong.ini 里的名字
            if self.ui_name:
                return self.ui_name
            return (clean(self.alias[0]) + '（配置名）') if self.alias else '（未命名）'
        return clean(self.name)


def collect_neigong(T, cfg):
    """内功：string_buff_desc.idres 里 NPC 以外的全部 buf_ng_… 状态键。

    键形不统一，所以不用正则硬猜，拿名键当锚点：
      · 描述键 desc_[mind_]buf_ng_… 按最长名键前缀归到锚点，剩下的一段是「级[_尾缀]」
        （主 buff 的分档描述是 desc_buf_ng_<代码>_<档>，0 档是总述；子状态是 …_<子号>_<级>）。
      · 名键按「族首」归组：一路去掉末段，直到不再是名键（buf_ng_jh_wwsg01_217 → buf_ng_jh_wwsg）。
      · 族首是 buf_ng_<势力>_<编号> 的就是内功本体；带编号却不是主名键的族挂到同编号的内功名下。
      · 其余族首先按名字对到已有内功（文本名或配置名，如冰玄劲的描述挂在 buf_ng_jh_bxj 下），
        对不上、但族里有描述文本的，自成一条「只有 buff 文本」的条目。
      · 全是子键、没有主名键的不算（如 buf_ng_ss_N_k「书生效果」是批注装备特效）。
    返回 (OrderedDict(代码 → NeiGong), OrderedDict(buff 键 → Buff),
          没按内功收录的 [(代码, 名字)]，只剩名字、没有描述文本的零散键)。
    """
    names = OrderedDict((k, v) for k, v in T.buff.items()
                        if re.match(r'^buf_ng_(?![nN]pc_)[A-Za-z0-9_]+$', k))
    nbuffs = OrderedDict()
    for k, v in names.items():
        nbuffs[k] = Buff(k)
        nbuffs[k].name = v
    for k, v in T.buff.items():
        m = re.match(r'^desc_(mind_)?(buf_ng_(?![nN]pc_)[A-Za-z0-9_]+)$', k)
        if not m:
            continue
        body = m.group(2)
        hit = None
        for L in range(len(body), 0, -1):
            c = body[:L]
            if c in names and (L == len(body) or body[L] == '_'):
                toks = body[L + 1:].split('_')
                if toks and toks[0].isdigit():
                    hit = (c, int(toks[0]), '_'.join(toks[1:]))
                    break
        if hit is None:
            continue
        key, level, tail = hit
        d = nbuffs[key].levels[tail]
        if m.group(1) and level in d:      # mind_ 副本与正本同在时取正本
            continue
        d[level] = v

    heads = {}

    def head_of(k):
        """族首：先去掉末尾的数字（buf_ng_jh_wwsg01 → buf_ng_jh_wwsg），再去掉末段，直到不再是名键。"""
        if k not in heads:
            h = k
            stripped = re.sub(r'\d+$', '', k)
            i = k.rfind('_')
            for cand in (stripped, k[:i] if i > 6 else ''):
                if cand and cand != k and cand in names:
                    h = head_of(cand)
                    break
            heads[k] = h
        return heads[k]

    families = OrderedDict()
    for k in names:
        families.setdefault(head_of(k), []).append(k)

    def attach(members, code, main_key=None):
        for k in members:
            nbuffs[k].code, nbuffs[k].main = code, (k == main_key)

    ngs = OrderedDict()
    attach_later, other_heads = [], []
    for h, members in families.items():
        m = re.match(r'^buf_ng_([a-z0-9]+)_(\d+)$', h)
        if m:
            code = 'ng_%s_%s' % (m.group(1), m.group(2))
            if h == 'buf_' + code:
                ngs[code] = NeiGong(code)
                ngs[code].name = names[h]
                attach(members, code, h)
            else:
                attach_later.append((h, members, code))
        else:
            other_heads.append((h, members))
    def section_of(code):
        sec = cfg.get('ng')
        return (sec.get('mind_' + code) or sec.get(code)) if sec else None

    def cfg_layers(sec):
        """neigong.ini 的一节 → (逐层配置 [(层, 阶段, BufferID, 档)], 静态数据号)；读不出返回 (None, None)。"""
        if not sec or not (cfg.get('static') and cfg.get('varprop')):
            return None, None
        st = cfg['static'].get(sec.get('StaticData', ''))
        if not st or 'MinVarPropNo' not in st:
            return None, None
        try:
            a, b = int(st['MinVarPropNo']), int(st['MaxVarPropNo'])
        except ValueError:
            return None, None
        if b < a or b - a > 400:
            return None, None
        rows = []
        for no in range(a, b + 1):
            r = cfg['varprop'].get(str(no))
            try:
                lvl = int(r['Level'])
            except (TypeError, KeyError, ValueError):
                continue
            blv = r.get('BufferLevel', '')
            bid = r.get('BufferID') or None
            rows.append((lvl, r.get('Stage'), bid[5:] if bid and bid.startswith('mind_') else bid,
                         int(blv) if blv.isdigit() else None))
        return (rows or None), sec.get('StaticData')

    for ng in ngs.values():
        sec = section_of(ng.code)
        rows, sid = cfg_layers(sec)
        if rows:
            ng.layers, ng.static_id = rows, sid
            if sec.get('Name') and norm(sec['Name']) != norm(ng.name):
                ng.alias.append(sec['Name'])

    skipped, loose = [], []
    for h, members, code in attach_later:
        if code in ngs:
            attach(members, code)
        elif not any(c == code for c, _ in skipped):
            skipped.append((code, names[h]))
    by_name = defaultdict(list)
    for ng in ngs.values():
        for nm in [ng.name] + ng.alias:
            if nm and not is_placeholder('', nm):
                by_name[norm(nm)].append(ng)

    def rich(h):
        """自己名下有两个及以上档的描述文本，算一个独立的效果（像 buf_ng_shp_pt_001「幻影」的 1、2 档）。"""
        return sum(1 for raw in nbuffs[h].levels.get('', {}).values() if not is_placeholder(h, raw)) >= 2

    # 不带编号的族：去掉末尾编号后基名相同的并成一组（buf_ng_hsp_gdj_xyc_01…_07 → 「御剑诀」一组）。
    # 组里有分档描述的族首各自独立，其余挂在它前面最近的那个族首名下；都没有分档描述就全挂在第一个族首名下。
    groups = OrderedDict()
    for h, members in other_heads:
        m = re.match(r'^buf_ng_([a-z0-9]+)_(\d+)', h)
        if m:
            # 形如 buf_ng_jl_003s：同编号内功的关联状态；带编号却没有主名键的不算内功
            code = 'ng_%s_%s' % (m.group(1), m.group(2))
            if code in ngs:
                attach(members, code)
            elif not any(c == code for c, _ in skipped):
                skipped.append((code, names[h]))
            continue
        groups.setdefault(re.sub(r'_\d+[a-z]?$', '', h), []).append(h)
    entries = []      # (族首, [从属族首…])
    for base, hs in groups.items():
        lead, rest = None, []
        for h in hs:
            if lead is None or rich(h):
                if lead is not None:
                    entries.append((lead, rest))
                lead, rest = h, []
            else:
                rest.append(h)
        if lead is not None:
            entries.append((lead, rest))
    for main_h, rest in entries:
        members = [k for h in [main_h] + rest for k in families[h]]
        cands = by_name.get(norm(names[main_h])) if not is_placeholder(main_h, names[main_h]) else None
        if cands:
            ng = sorted(cands, key=lambda n: n.school != main_h.split('_')[2])[0]
            attach(members, ng.code, main_h)
        elif any(nbuffs[k].has_text() for k in members):
            code = 'ng_' + main_h[7:]
            ngs[code] = NeiGong(code)
            ngs[code].name, ngs[code].text_only = names[main_h], True
            ngs[code].family = [clean(names[h]) for h in [main_h] + rest if not is_placeholder(h, names[h])]
            attach(members, code, main_h)
        else:
            loose.extend([main_h] + rest)

    # 背景介绍 desc_ng_<势力>_<编号>、修行提示 desc_ng_<势力>_<编号>_<序号>（desc.idres）
    lore = defaultdict(OrderedDict)
    for k, v in T.desc.items():
        m = re.match(r'^desc_ng_([a-z0-9]+)_(\d+)(?:_(\d+))?$', k)
        if m and not is_placeholder(k, v):
            lore[(m.group(1), m.group(2))][int(m.group(3) or 0)] = v

    # 只有 buff 文本的条目：配置节的 Name 字段直接写成状态键的（buf_ng_shp_pt_001 ↔ mind_ng_shp_001），把逐层配置接上
    if cfg.get('ng'):
        by_key = defaultdict(list)
        for s, sec in cfg['ng'].items():
            if sec.get('Name', '').startswith('buf_ng_'):
                by_key[sec['Name']].append(s)
        for ng in list(ngs.values()):
            if ng.text_only and not ng.layers:
                for s in by_key.get('buf_' + ng.code, []):
                    rows, sid = cfg_layers(cfg['ng'][s])
                    if rows:
                        ng.layers, ng.static_id, ng.text_only, ng.cfg_section = rows, sid, False, s
                        break
        # 配置里有、文本表没有任何状态键的内功（唐门 / 极乐谷 / 少林 / 天山 / 昆仑的会意功等）：名字是真名的、
        # 势力代码认得的、而且背景介绍或获取方式文本里提到过的才收（经脉开通心法、测试数据不收）
        for s, sec in cfg['ng'].items():
            m = re.match(r'^(?:mind_)?(ng_(?!npc_)[a-z0-9]+_\d+[a-z0-9]*)$', s)
            if not m or m.group(1) in ngs or is_placeholder('', sec.get('Name', '')):
                continue
            m2 = re.match(r'^ng_([a-z0-9]+)_(\d+)$', m.group(1))
            sch, num = m2.group(1), m2.group(2)
            mentioned = lore.get((sch, num)) or ('desc_school_ng_%s_%s' % (sch, num)) in T.ui
            if not mentioned or not (sch in SCHOOL_NAMES or sch in SCHOOL_GUESS):
                continue
            ng = ngs[m.group(1)] = NeiGong(m.group(1))
            ng.alias, ng.cfg_only, ng.cfg_section = [sec['Name']], True, s
            ng.layers, ng.static_id = cfg_layers(sec)

    # 获取方式：旧版界面文本 ui_shili_ng_<门派>_<序号>_desc 按内功名字对应，只作兜底；
    # 宗派阶位说明（ui_bqyd_ng_* / desc_school_ng_*）在 attach_ng_obtain 里按代码 / 名字对
    shili = {}
    for k, v in T.ui.items():
        if k.startswith('ui_shili_ng_') and (k + '_desc') in T.ui:
            shili.setdefault(norm(v), (k + '_desc', T.ui[k + '_desc']))
    for ng in ngs.values():
        ng.shili = shili.get(norm(ng.name)) if not is_placeholder('', ng.name) else None
        m = re.match(r'^ng_([a-z0-9]+)_(\d+)$', ng.code)
        d = lore.get((m.group(1), m.group(2)), OrderedDict()) if m else OrderedDict()
        ng.lore, ng.tips = d.get(0), OrderedDict((k, v) for k, v in d.items() if k)
    return ngs, nbuffs, skipped, loose


def buff_level_text(nbuffs, key, level, tail=''):
    b = nbuffs.get(key)
    if not b or level is None:
        return None
    return b.levels.get(tail, {}).get(level)


# ---------- 渲染辅助 ----------

_GH_PUNCT = re.compile(r'[\u2000-\u206F\u2E00-\u2E7F\\\'!"#$%&()*+,./:;<=>?@\[\]^`{|}~]')


def slug(text):
    """模拟 GitHub 的标题锚点：去掉标点，每个空白变一个「-」，转小写。"""
    return re.sub(r'\s', '-', _GH_PUNCT.sub('', text).lower())


def _mark(prev, cur):
    """在 cur 上把相对 prev 变化的片段加粗；没法标（没变化、改动面太大、和原有粗体标记粘在一起）返回 None。"""
    cc, pos = [], []
    for i, ch in enumerate(cur):
        if not ch.isspace():
            cc.append(ch)
            pos.append(i)
    cc = ''.join(cc)
    pc = ''.join(ch for ch in prev if not ch.isspace())
    if pc == cc:
        return None
    sm = difflib.SequenceMatcher(None, pc, cc, autojunk=False)
    if sm.ratio() < 0.5:
        return None
    out, last, marked = [], 0, False
    for tag, i1, i2, j1, j2 in sm.get_opcodes():
        if tag in ('replace', 'insert') and 0 < (j2 - j1) <= 24:
            while j1 > 0 and cc[j1 - 1].isdigit():
                j1 -= 1
            while j2 < len(cc) and cc[j2].isdigit():
                j2 += 1
            a = pos[j1]
            b = pos[j2 - 1] + 1
            if '*' in cur[a:b] or cur[max(0, a - 2):a] == '**' or cur[b:b + 2] == '**':
                return None
            if not re.search(r'[\w\u4e00-\u9fff]', cur[a:b]):    # 只变了标点（全角半角括号之类）不标
                continue
            if a < last:                                        # 扩成整个数字后和上一段重合（786→983 的两位都变了）
                continue
            out.append(cur[last:a])
            out.append('**' + cur[a:b] + '**')
            last = b
            marked = True
    return ''.join(out) + cur[last:] if marked else None


def mark_diff(prev, cur):
    """相邻两档文本做字符级 diff，把变化的片段加粗。

    diff 在去掉空白的串上做，再映射回原文下标，所以原文的换行与空格都保留。
    变化的片段若落在数字里，扩成整个数字（30→40 时加粗「40」而不是只加粗「4」）。
    原文自带的 `**粗体**`（客户端的彩色强调）照常保留；变化片段正好和它粘在一起时，
    为了不把标记弄乱，这一格改成去掉双方粗体再比。
    """
    if prev is None or not cur:
        return cur
    out = _mark(prev, cur)
    if out is not None:
        return out
    if '**' in cur or '**' in (prev or ''):
        out = _mark(prev.replace('**', ''), cur.replace('**', ''))
        if out is not None:
            return out
    return cur


def strip_header(raw, name):
    """buff 描述的第一行若就是状态名（客户端用它做标题），去掉——名称已经在「名称」列。"""
    if raw is None:
        return None
    lines = clean(raw).split('\n')
    if len(lines) > 1 and name and norm(lines[0]) == norm(name):
        return '\n'.join(lines[1:])
    return raw


def cell(raw, prev=None, key=None):
    """表格单元格：先清富文本，在清洗后的文本上做层间 diff；换行写成 <br>，竖线转义。占位给提示。"""
    if is_placeholder(key, raw):
        return '（占位，无文本）'
    s = mark_diff(clean(prev) if prev is not None else None, clean(raw))
    return s.replace('|', '\\|').replace('\n', '<br>')


def quote(raw, key=None):
    if is_placeholder(key, raw):
        return ['> （占位，无文本）']
    return ['> ' + ln for ln in clean(raw).split('\n')]


def mech_tags(texts):
    joined = '\n'.join(clean(t) for t in texts if t and not is_placeholder('', t))
    return [label for label, rx in _TAGS_RX if rx.search(joined)]


def ranges(nums):
    """[1,2,3,7] → '1–3、7'"""
    nums = sorted(set(nums))
    out, lo, hi = [], None, None
    for n in nums + [None]:
        if n is not None and hi is not None and n == hi + 1:
            hi = n
            continue
        if lo is not None:
            out.append(str(lo) if lo == hi else '%d–%d' % (lo, hi))
        lo = hi = n
    return '、'.join(out)


def span(lo, hi):
    return str(lo) if lo == hi else '%d–%d' % (lo, hi)


def write(path, lines):
    d = os.path.dirname(path)
    if d and not os.path.isdir(d):
        os.makedirs(d)
    text = '\n'.join(lines) + '\n'
    text = re.sub(r'\n{3,}', '\n\n', text)     # 连续空行压成一个
    with io.open(path, 'w', encoding='utf-8', newline='\n') as f:
        f.write(text)


# ---------- 配置 / 名称 ----------

def load_config(res):
    """可选配置：TaoLu 分组、内功逐层配置。缺文件时返回空并记录。"""
    cfg = {'taolu': {}, 'ng': None, 'static': None, 'varprop': None, 'missing': []}
    if not res:
        return cfg

    def optional(rel, loader):
        p = os.path.join(res, *rel.split('/'))
        if not os.path.exists(p):
            cfg['missing'].append(rel)
            return None
        return loader(p)

    s2i = optional('ini/Skill/Skill_StaticToId.xml',
                   lambda p: {r['SkillId']: r['ID'] for r in load_xml_props(p, r'.+', ('ID', 'SkillId'))})
    static = optional('ini/Skill/skill_static.xml',
                      lambda p: {r['ID']: r.get('TaoLu', '') for r in load_xml_props(p, r'.+', ('ID', 'TaoLu'))})
    if s2i and static:
        cfg['taolu'] = dict((sid, static[num]) for sid, num in s2i.items() if static.get(num))
    cfg['ng'] = optional('share/skill/neigong/neigong.ini', load_ini)
    cfg['static'] = optional('share/skill/neigong/neigong_static.ini', load_ini)
    cfg['varprop'] = optional('share/skill/neigong/neigong_varprop.ini', load_ini)
    return cfg


def collect_set_names(T, res, set_codes, skills):
    """{套路代码: [名字…]}，按可靠度排序：名称表 → recast → 批注书 / 图解本 → 秘籍 → 键名就是套路代码的 → 套路归属。"""
    names = defaultdict(list)

    def add(code, nm):
        nm = re.sub(r'\s+', '', clean(re.sub(r'<[^>]+>', ' ', nm or '')))
        nm = nm.strip('【】')
        if nm and nm != code and nm not in names[code]:
            names[code].append(nm)

    # 名称表 stringname.idres 里键名就是套路代码的（CS_jh_jyjf，也有小写的 cs_jh_dgjj）：最准，排第一
    for code in sorted(set_codes):
        v = T.name_of(code)
        if v is not None and not is_placeholder(code, v):
            add(code, v)
    for k, v in T.desc.items():
        m = re.match(r'^recast_skill_(CS_.+)$', k, re.I)
        if m and not is_placeholder(k, v):
            add('CS_' + m.group(1)[3:], v)
    if res:
        for row in load_xml_props(os.path.join(res, 'ini', 'Item', 'Equipment.xml'),
                                  r'^pz_(?:new_)?CS_.+$', ('ID', 'Name')):
            add(re.sub(r'^pz_(?:new_)?', '', row['ID']), re.sub(r'批注书$|图解本$', '', row['Name']))
        for fn in ('SkillBook.xml', 'ItemUse.xml'):
            for row in load_xml_props(os.path.join(res, 'ini', 'Item', fn),
                                      r'^(?:cw_)?book_CS_.+$', ('ID', 'Name')):
                code = re.sub(r'^(?:cw_)?book_', '', row['ID'])
                if code in set_codes:
                    add(code, re.sub(r'秘籍$', '', re.sub(r'^//', '', row['Name'])))
    # 文本表里键名正好是套路代码的（interface.idres 的 CS_tls=天轮寺散手 之类）；招式名键不算套路名。
    # 小写的也认（cs_single_ts=天山派禁地散招、cs_tlssz=天轮寺散招）
    for code in sorted(set_codes):
        if code in skills:
            continue
        v = T.get(code)
        if v is None and code.lower() != code:
            v = T.ui.get(code.lower())
        if v is not None and not is_placeholder(code, v):
            add(code, v)
    # 无极武技说明里的「套路归属：**X**」（desc_wuji_wj_combo_<招式键>[_power]），只给还没名字的套路用
    need = set(c for c in set_codes if not names.get(c))
    if need:
        for k, v in T.desc.items():
            m = re.match(r'^desc_wuji_wj_combo_(CS_.+?)(_power)?$', k)
            if not m or is_placeholder(k, v):
                continue
            t = re.search(r'套路归属[：:]\s*\**(.+?)\**\s*$', clean(v))
            if not t:
                continue
            c = key_owner(m.group(1), need, skills, skill_first=True)
            if c in need:
                add(c, t.group(1))
    return names


def collect_set_positions(T, set_codes):
    """{套路代码: 一句话定位}（desc_dingwei_<代码>，如「防守恢复，爆发团控」；desc.idres 和补充的 desc2 / desc3 都查）。"""
    pos = {}
    for code in set_codes:
        k = 'desc_dingwei_' + code
        v = T.desc.get(k) if k in T.desc else T.desc_more.get(k)
        if v is not None and not is_placeholder(k, v):
            pos[code] = clean(v, table=True)
    return pos


def collect_set_attrs(T, set_codes):
    """{套路代码: 属性行}：补充表 desc3.idres 里的 desc_<套路代码>_1，如「兵器限制：单剑 / 套路属性：阴属性 /
    伤害类型：内功伤害 / 套路定位：远程控制，群体输出」。"""
    out = {}
    for code in set_codes:
        k = 'desc_%s_1' % code
        v = T.desc_more.get(k)
        if v is None or is_placeholder(k, v):
            continue
        lines = [ln.strip() for ln in clean(v).split('\n') if ln.strip()]
        if lines:
            out[code] = lines
    return out


# ---------- 宗派阶位说明（interface.idres 的 ui_bqyd_*）----------

# 键 ui_bqyd_<wx|ng>_<宗派缩写><阶>_<页>：每个宗派六阶，每阶几页。缩写和势力代码对不上的在这里对。
BQYD_ABBR = {
    'wd': 'wd', 'em': 'em', 'gb': 'gb', 'jz': 'jz', 'tm': 'tm', 'jy': 'jy', 'jl': 'jl', 'sl': 'sl',
    'tianshan': 'ts', 'kunlun': 'kl', 'mj': 'mj', 'xingtian': 'xt', 'wuxu': 'wxp',
    'gm': 'gm', 'xd': 'xd', 'hs': 'hs', 'dm': 'dm', 'cf': 'cf', 'ss': 'ss', 'nl': 'nl', 'nlb': 'nl', 'wx': 'wx',
    'th': 'th', 'thd': 'th', 'wg': 'wg', 'wgm': 'wg', 'ws': 'ws', 'wssz': 'ws', 'xj': 'xj', 'xjz': 'xj',
    'jinz': 'sj', 'jzsj': 'sj', 'shenji': 'sjy', 'shenjihui': 'bg', 'xingmiao': 'xmg', 'wanghui': 'whz',
    'tianya': 'tyhg', 'qingyi': 'qy', 'tianlun': 'tl', 'yh': 'yh', 'yhg': 'yh',
}
BQYD_TABS = {
    'wx': {1: '本门武学', 2: '江湖武学', 3: '古谱武学', 4: '绝世武学'},
    'ng': {1: '本门内功', 3: '江湖内功'},
}
BQYD_SKIPPED = {('ng', 2)}      # 内功的 _002「其他门派内功」讲的是别派弟子怎么学，不收
_BQ_KEY = re.compile(r'^ui_bqyd_(wx|ng)_([a-z0-9]+?)([1-6])_00([1-4])$')
_BQ_ROLE = re.compile(r'^\**([^*【】：:\s]{2,8})[：:]\s*\**【([^】]+)】\**\s*[：:]?\s*(.*)$')
_BQ_LIST = re.compile(r'^\**((?:【[^】]+】)+)\**\s*[；;]?\s*(.*)$')
_BQ_NUM = re.compile(r'^\d+\s*[.、．]\s*')
_BQ_HEADS = ('本门武学', '本门内功', '江湖武学', '古谱武学', '绝世武学', '其他门派内功', '江湖内功')


def _tidy(s):
    """去掉行首尾的粗体标记、冒号和「获取途径：」这类引导语。"""
    s = re.sub(r'^[\*：:；;，,\s]+', '', s or '')
    s = re.sub(r'^(?:其他)?获取途径[：:]?\s*', '', s)
    return s.strip('*：:；; \u3000')


def parse_bqyd_text(raw):
    """一页宗派阶位说明 → ([(名字列表, 身份, 说明行)], 页注, 其他获取途径行)。

    行首 `**【甲】【乙】**…`（可带 `1.` 序号）或 `**身份：【甲】**…` 开启新的一段，后面的普通行并入当前段；
    `**其他获取途径**：…` 对本页所有「本门武学」都适用，单独返回，由调用方并到各段末尾；
    `**【江湖武学】**：…` 是页头，冒号后的是页注。
    """
    blocks, cur, note, tail = [], None, '', []
    for ln in clean(raw).split('\n'):
        ln = ln.strip()
        if not ln:
            continue
        body = _BQ_NUM.sub('', ln) if _BQ_NUM.match(ln) else ln
        role, names, rest = None, None, ''
        m = _BQ_ROLE.match(body)
        if m:
            role, names, rest = m.group(1).strip(), [m.group(2)], m.group(3)
        else:
            m = _BQ_LIST.match(body)
            if m:
                names, rest = re.findall(r'【([^】]+)】', m.group(1)), m.group(2)
        if names is None:
            # 普通行：带序号的续行（古谱的 1. 2. 3.）原样保留序号
            if re.match(r'^\**其他获取途径\**', ln):
                tail.append(_tidy(ln))
            elif cur is not None:
                cur[2].append(_tidy(ln) if re.match(r'^获取途径[：:]', ln) else ln)
        else:
            if len(names) == 1 and names[0] in _BQ_HEADS:
                note, cur = _tidy(rest), None
                continue
            rest = _tidy(rest)
            if role in ('获取途径', '其他获取途径'):
                role = None
            cur = [names, role, [rest] if rest else []]
            blocks.append(cur)
    return [tuple(b) for b in blocks], note, [t for t in tail if t]


def collect_bqyd(T):
    """文本表里全部宗派阶位说明页 → [(势力代码, wx / ng, 页序号, 阶, 键, 段落列表, 页注, 其他获取途径行)]。

    缩写不在 BQYD_ABBR 里的页没法归属；没对上的由 bqyd_unmapped 报出来，免得数据更新后新宗派被悄悄跳过。
    """
    out = []
    for k, v in T.ui.items():
        m = _BQ_KEY.match(k)
        if not m or is_placeholder(k, v) or not clean(v).strip():
            continue
        kind, ab, tier, idx = m.group(1), m.group(2), int(m.group(3)), int(m.group(4))
        if ab not in BQYD_ABBR or idx not in BQYD_TABS[kind]:
            continue
        blocks, note, tail = parse_bqyd_text(v)
        if blocks:
            out.append((BQYD_ABBR[ab], kind, idx, tier, k, blocks, note, tail))
    return out


def bqyd_unmapped(T):
    """宗派阶位说明里没对上的宗派缩写和页序号 → (缩写集合, (类别, 页序号) 集合)；BQYD_SKIPPED 里有意不收的页不算。"""
    abbrs, idxs = set(), set()
    for k, v in T.ui.items():
        m = _BQ_KEY.match(k)
        if not m or is_placeholder(k, v) or not clean(v).strip():
            continue
        page = (m.group(1), int(m.group(4)))
        if m.group(2) not in BQYD_ABBR:
            abbrs.add(m.group(2))
        elif page[1] not in BQYD_TABS[page[0]] and page not in BQYD_SKIPPED:
            idxs.add(page)
    return abbrs, idxs


def _nkey(s):
    """比较武学 / 内功名字用的归一化：去空白、粗体标记和常见标点。"""
    return re.sub(r'[\s*（）()\[\]【】·、，,。:：;；]+', '', clean(s))


def _range_label(rng):
    """「6-24层」「（1到36层）」→「第 6–24 层」；认不出返回原串。"""
    m = re.search(r'(\d+)\D+(\d+)', rng)
    return '第 %s 层' % span(int(m.group(1)), int(m.group(2))) if m else rng


def page_rank(p):
    """宗派阶位说明页的新旧：阶高的优先；同阶取门派顺序里靠前的（武当那份文本最新）。"""
    return (p[3], -(SCHOOLS.index(p[0]) if p[0] in SCHOOLS else len(SCHOOLS)))


class Decl(object):
    """一套武学在宗派阶位说明里的身份（本门武学 / 门派绝学 / 镇派武学 / 江湖武学 …）与获取途径。"""

    def __init__(self, school, role, order, lines, key, idx):
        self.school = school        # 声明它的宗派（势力代码）；江湖 / 古谱页没有
        self.role = role
        self.order = order          # 在该宗派「本门武学」页里出现的先后
        self.lines = lines          # 获取途径的说明行
        self.key = key              # 取自哪个键
        self.idx = idx              # 页序号：1 是本门页


SET_DECL = {}       # 套路代码 → Decl（主流程里填）
ROLE_RANK = OrderedDict([('本门武学', 0), ('门派绝学', 1), ('镇派武学', 2)])
# 名字带这些词的套算江湖武学，不按文本键归门派
JIANGHU_MARKS = ('古谱', '绝世', '无缺')
JIANGHU_MARKED = set()      # 按这条规则算江湖武学的全部套（主流程里填）
JIANGHU_MOVED = set()       # 其中文本键不在 CS_jh_ 下、从门派 / 势力册挪进江湖册的（标题后标「江湖武学」）


def resolve_set_decls(pages, all_sets, set_names, titles):
    """宗派阶位说明里的武学名字对到套路代码 → {套路代码: Decl}。

    同一个名字对上好几套时挑正主：不是镜像键、不是只写门派代码的散手组、套名正好对上的优先。
    「本门武学」页以该宗派最高一阶为准；江湖 / 古谱 / 绝世页各宗派内容基本相同，只取阶最高的那一页
    （同阶取门派顺序里靠前的，武当那份文本最新）。本门页的身份优先于江湖 / 古谱页。
    """
    index, first = defaultdict(set), {}
    for c in all_sets:
        nm = set_names.get(c, [])
        if nm:
            first[c] = _nkey(nm[0])
        for x in nm + [titles[c][0]]:
            index[_nkey(x)].add(c)

    def pick(name, hint):
        """名字 → 套路代码。对不上时在该宗派自己的套里找最像的（说明里写「金鼎绵掌」，套名是「金顶绵掌」）。"""
        want = _nkey(name)
        cands = index.get(want)
        if not cands:
            best, ratio = None, 0.0
            for c in all_sets:
                head = c[3:].split('_')[0]
                if hint:
                    ok = base_school(head) == hint
                else:
                    # 江湖 / 古谱页：说明里的名字和套名差个错别字的（焚天令秘籍 ↔ 焚天令秘笈），只在门派以外的套里找
                    ok = base_school(head) not in SCHOOLS and head not in NONSET_LABEL
                if not ok:
                    continue
                r = max(difflib.SequenceMatcher(None, want, _nkey(x), autojunk=False).ratio()
                        for x in set_names.get(c, []) + [titles[c][0]])
                if r > ratio:
                    best, ratio = c, r
            return best if ratio >= 0.75 else None

        def rank(c):
            head = c[3:].split('_')[0]
            return (head in MIRROR or base_school(head) != head, len(c[3:].split('_')) == 1,
                    0 if first.get(c) == want else 1, len(c))
        return min(cands, key=rank)

    decl = OrderedDict()

    def take(school, p):
        """一页 → 并进 decl。p 是 collect_bqyd 的一页；school 是声明它的宗派（江湖 / 古谱页没有）。"""
        role_default = BQYD_TABS['wx'][p[2]]
        page = OrderedDict()       # 套路代码 → [身份, 获取途径行]
        for names, role, lines in p[5]:
            role = role or role_default
            for nm in names:
                code = pick(nm, school)
                if not code:
                    continue
                entry = page.setdefault(code, [role, []])
                if role != role_default:
                    entry[0] = role      # 显式写了身份的（门派绝学 / 镇派武学）盖过页默认的「本门武学」
                if p[6] and p[6] not in entry[1]:
                    entry[1].append(p[6])
                entry[1].extend(ln for ln in lines if ln not in entry[1])
        for role, lines in page.values():
            if role == role_default:
                lines.extend(t for t in p[7] if t not in lines)      # 「其他获取途径」排在最后
        for order, (code, (role, lines)) in enumerate(page.items()):
            decl[code] = Decl(school, role, order, lines, p[4], p[2])

    # 江湖 / 古谱 / 绝世页：各宗派内容基本相同，每种页只取一页
    best = {}
    for p in pages:
        if p[1] != 'wx' or p[2] == 1:
            continue
        if (p[1], p[2]) not in best or page_rank(p) > page_rank(best[(p[1], p[2])]):
            best[(p[1], p[2])] = p
    for p in sorted(best.values(), key=lambda p: p[2]):
        take(None, p)
    for p in sorted((p for p in pages if p[2] == 1 and p[1] == 'wx'), key=lambda p: (p[0], p[3])):
        take(p[0], p)
    return decl


def attach_ng_obtain(ngs, T, pages):
    """给每个内功挂获取方式：ng.obtain = [(层数区间说明, [说明行], 来源键)]。来源按可靠度：

    1. desc_school_ng_<势力>_<编号>（interface.idres）：按代码对，最准；
    2. 宗派阶位说明的本门内功页 ui_bqyd_ng_<宗派缩写><阶>_001：按名字对，带层数区间的行（「太阴玄鉴6-24层」）单列；
    3. 江湖内功页 ui_bqyd_ng_…_003：同上，对到江湖内功名下（各宗派一样，只取一页）；
    4. 都没有的用旧版 ui_shili_ng_<门派>_<序号>_desc。
    名字对不上时在同名势力的内功里找最像的（说明里写「摩珂心经」，文本名是「摩诃心经」）。
    """
    by_text, by_alias = defaultdict(list), defaultdict(list)
    for ng in ngs.values():
        if not is_placeholder('', ng.name):
            by_text[norm(ng.name)].append(ng)
        for a in ng.alias:
            by_alias[norm(a)].append(ng)

    def find(name, school):
        for idx in (by_text, by_alias):
            hit = idx.get(norm(name))
            if hit:
                return sorted(hit, key=lambda n: n.school != school)[0]
        best, ratio = None, 0.0
        for ng in ngs.values():
            if ng.school == school and not ng.text_only:
                r = difflib.SequenceMatcher(None, name, ng.title(), autojunk=False).ratio()
                if r > ratio:
                    best, ratio = ng, r
        return best if ratio >= 0.6 else None

    def bounds(label):
        m = re.match(r'^第 (\d+)–(\d+) 层$', label)
        return (int(m.group(1)), int(m.group(2))) if m else None

    def add(ng, label, lines, src, exact=False):
        """exact：按代码对上的那份，顶替掉之前按名字凑的（带层数区间的补充行留着），排在最前。"""
        lines = [t for t in (_tidy(ln) for ln in lines) if t]
        if not lines:
            return
        if exact:
            ng.obtain = [(l, ls, s) for l, ls, s in ng.obtain if l]
            ng.obtain.insert(0, (label, lines, src))
            return
        b = bounds(label)
        if b and any(bounds(l) and bounds(l)[0] <= b[1] and b[0] <= bounds(l)[1] for l, _, _ in ng.obtain):
            return          # 层数区间和已收的重叠：高阶的先收，低阶的旧说法不要
        if label or not any(not l for l, _, _ in ng.obtain):
            ng.obtain.append((label, lines, src))

    def take_page(p):
        school = 'jh' if p[2] == 3 else p[0]
        for names, _, lines in p[5]:
            for nm in names:
                m = re.match(r'^(.+?)(\d+\s*[-~到至]\s*\d+\s*层?|（[^）]*）|\([^()]*\))$', nm)
                base, rng = (m.group(1), m.group(2)) if m else (nm, '')
                ng = find(base, school)
                if ng is not None:
                    add(ng, _range_label(rng) if rng else '', lines, p[4])

    best = None
    for p in sorted((p for p in pages if p[1] == 'ng'), key=lambda p: (p[2] != 1, p[0], -p[3])):
        # 本门内功页按宗派、从高阶往低阶走（高阶的最全）；江湖内功页各宗派一样，只留一页
        if p[2] == 1:
            take_page(p)
        elif best is None or page_rank(p) > page_rank(best):
            best = p
    if best:
        take_page(best)
    for k, v in T.ui.items():
        m = re.match(r'^desc_school_ng_([a-z0-9]+)_(\d+)$', k)
        ng = ngs.get('ng_%s_%s' % (m.group(1), m.group(2))) if m else None
        if ng is None or is_placeholder(k, v):
            continue
        blocks, _, _ = parse_bqyd_text(v)
        if not blocks:
            continue
        names, _, lines = blocks[0]
        if is_placeholder('', ng.name) and names and not is_placeholder('', names[0]):
            ng.ui_name = names[0]
        add(ng, '', lines, k, exact=True)
    for ng in ngs.values():
        if not ng.obtain and ng.shili:
            ng.obtain = [('', [ln.strip() for ln in clean(ng.shili[1]).split('\n') if ln.strip()], ng.shili[0])]
        ng.obtain = [e for e in ng.obtain if not e[0]] + sorted(
            (e for e in ng.obtain if e[0]), key=lambda e: bounds(e[0]) or (0, 0))      # 基础的一份在前，层数区间从小到大
        ng.obtain_src = '、'.join('`%s`' % s for s in OrderedDict((s, 1) for _, _, s in ng.obtain))


BUFF_ONLY = set()      # 只有 buff 表里的状态、没有招式文本的「套」（主流程里填）
SET_ATTR = {}          # 套路代码 → 属性行（补充表 desc3.idres 的 desc_<代码>_1；主流程里填）


def set_role(code):
    """宗派阶位说明里给这套的身份（本门武学 / 门派绝学 / 镇派武学）；江湖 / 古谱页的身份不进标题。"""
    d = SET_DECL.get(code)
    return d.role if d and d.idx == 1 else ''


def set_rank(code):
    """同一势力册子里的先后：本门武学 → 门派绝学 → 镇派武学（各按阶位说明里的次序）→ 其余 → 散手。"""
    d = SET_DECL.get(code)
    if d and d.idx == 1 and d.role in ROLE_RANK:
        return (ROLE_RANK[d.role], d.order)
    if code[3:].split('_')[0] == 'single':
        return (9, 0)
    return (5, 0)


def set_heading(code, title):
    """套路段落标题（不含 `###`）；目录锚点也按它算。"""
    kind = set_kind(code) or set_role(code) or ('只有状态文本' if code in BUFF_ONLY else '')
    return '%s `%s`%s' % (title, code, ('　' + kind) if kind else '')


def single_school(code):
    """CS_single_<代码> → 门派代码；不是十三门派的散手返回 None。"""
    parts = code[3:].split('_')
    if parts[0] == 'single' and len(parts) == 2:
        s = SINGLE_ALIAS.get(parts[1], parts[1])
        if s in SCHOOLS:
            return s
    return None


def set_title(code, names, skills=(), ngs=None):
    """(标题, 兜底说明)。查得到套路名就用；查不到时按代码结构借一个可读的名字。"""
    nm = names.get(code, [])
    if nm:
        return nm[0], ''
    parts = code[3:].split('_')
    sch = parts[0]
    # 配置 TaoLu 直接拿门派代码当套路代码（CS_hs、CS_single_gb）：该门派的散手归在一组
    sch_name = SCHOOL_NAMES.get(sch) or (SCHOOL_GUESS[sch] + '?' if sch in SCHOOL_GUESS else None)
    if len(parts) == 1 and sch_name:
        return '%s散手' % sch_name, '文本表没有套路名；配置 `TaoLu` 把它归在该门派名下，这里按「门派散手」称呼'
    if sch == 'single' and len(parts) == 2 and parts[1] in SCHOOL_NAMES:
        return '%s散手' % SCHOOL_NAMES[parts[1]], '文本表没有套路名；配置 `TaoLu` 把它归在该门派名下，这里按「门派散手」称呼'
    if code == 'CS_single':
        return '散手 / 秘技（不分门派）', ''
    # 镜像：CS_kf_<门派>qj_<名> / CS_lzy_<…> / CS_<门派>qj_<名> → 原套路的名字
    cands = []
    stripped = re.sub(r'^CS_(?:kf|lzy)_', 'CS_', code)
    if stripped != code:
        cands.append(stripped)
    m = re.match(r'^CS_([a-z]+)qj_(.+)$', stripped)
    if m and m.group(1) in SCHOOL_NAMES:
        cands.append('CS_%s_%s' % (m.group(1), m.group(2)))
    for c in cands:
        if names.get(c):
            return names[c][0], '镜像键，文本表没有单独的套路名，借用原套路 `%s` 的名字' % c
    # 按变体后缀单独成套的：CS_jh_cqgf_m → CS_jh_cqgf
    sv = strip_variant(code)
    if sv and names.get(sv[0]):
        return names[sv[0]][0], '按变体后缀 `%s` 单独成套，借用 `%s` 的名字' % (sv[1], sv[0])
    # 只有一招：按招式名称呼
    if len(skills) == 1 and not is_placeholder(skills[0].key, skills[0].name):
        return clean(skills[0].name), '只有一招、又查不到套路名，按招式名称呼'
    # 内功招式 CS_ng_<势力>_<编号>：借用同编号内功的名字
    m = re.match(r'^CS_ng_([a-z]+)_(\d+)$', code)
    if m and ngs and 'ng_%s_%s' % (m.group(1), m.group(2)) in ngs:
        return ngs['ng_%s_%s' % (m.group(1), m.group(2))].title() + '（招式）', '内功 `%s` 的招式，借用内功名' % (
            'ng_%s_%s' % (m.group(1), m.group(2)))
    return '（未命名）', ''


def set_kind(code):
    """套路代码 → 类别标注；正式套路返回空串。"""
    sch = code[3:].split('_')[0]
    if sch in NONSET_LABEL:
        return NONSET_LABEL[sch]
    xc = xingchui_school(code)
    if xc:
        # 星垂城（跨服战场）里各门派套路的星垂版；kf / lzy 是它们的镜像键
        return '星垂城镜像套（%s）' % sch if sch in MIRROR else '星垂城（%s）' % SCHOOL_NAMES[xc]
    if sch in MIRROR:
        return '镜像套（%s）' % sch
    if re.match(r'^CS_[a-z]+zp_', code):
        return '镇派套'
    if code in JIANGHU_MOVED:
        return '江湖武学'
    return ''


# ---------- 武学渲染 ----------

def blank(out):
    """保证块与块之间有空行（表格后紧跟段落会被 Markdown 当成表格续行）。"""
    if out and out[-1] != '':
        out.append('')


def render_layers(out, d, differ=None):
    """{层: 原文} → 只有一段文本就引用，否则一张逐层表。"""
    g = group_layers(d)
    if len(g) == 1:
        lo, hi, raw = g[0]
        out.append('**第 %s 层%s：**' % (span(lo, hi), '，各层文本相同' if hi > lo else ''))
        blank(out)
        out.extend(quote(raw))
    else:
        out.append('| 文本层号 | 描述%s |' % ('（%s）' % differ if differ else ''))
        out.append('|---|---|')
        prev = None
        for lo, hi, raw in g:
            out.append('| %s | %s |' % (span(lo, hi), cell(raw, prev)))
            prev = raw
    blank(out)


def render_skill(out, s):
    """一招：主版本逐层描述 + 各变体 + 分段描述。"""
    idx, suf = s.idx()
    head = ('%s%s ' % (idx, suf)) if idx else ''
    blank(out)
    out.append('#### %s%s `%s`' % (head, s.title(), s.key))
    blank(out)
    if s.name is None:
        out.append('> 文本表没有该招式的名称键（只有描述键）。')
        blank(out)
    if s.empty():
        out.append('> 文本表没有该招式的描述键。')
        return
    if s.main:
        render_layers(out, s.main, differ='相邻层变化的片段**加粗**')
    for var, d in s.var.items():
        blank(out)
        where = '`%s`' % s.var_key[var] if s.var_key.get(var) else '键尾 `_%s_`' % var
        out.append('**变体「%s」**（%s）' % (s.var_name.get(var) or variant_label(var), where))
        blank(out)
        render_layers(out, d)
    if s.stage:
        blank(out)
        out.append('**分段描述**（同一层里按出招段落另给的描述，键尾再多一段数字）：')
        blank(out)
        for (var, layer, stage), raw in sorted(s.stage.items(), key=lambda kv: (kv[0][1], kv[0][0], kv[0][2])):
            tag = '第 %d 层' % layer + ('·%s' % var if var else '') + '·第 %d 段' % stage
            out.append('- %s：%s' % (tag, cell(raw)))
    if s.unparsed:
        blank(out)
        for k, v in s.unparsed:
            out.append('- 认不出层号的描述键 `%s`：%s' % (k, cell(v)))
    blank(out)


def render_buffs(out, buffs):
    rows = [b for b in buffs if b.has_text()]
    named_only = [b for b in buffs if not b.has_text() and b.named()]
    if not rows and not named_only:
        return
    blank(out)
    out.append('**套路状态效果**（`string_buff_desc.idres`；级号相邻且文本相同则合并）：')
    blank(out)
    if rows:
        out.append('| buff 键 | 名称 | 级 | 描述 |')
        out.append('|---|---|---|---|')
        for b in rows:
            first = True
            for tail in sorted(b.levels):
                g = [(lo, hi, raw) for lo, hi, raw in group_layers(b.levels[tail])
                     if not is_placeholder(b.key, raw)]
                prev = None
                for lo, hi, raw in g:
                    raw = strip_header(raw, clean(b.name))
                    out.append('| %s | %s | %s | %s |' % (
                        ('`%s`' % b.key) if first else '', clean(b.name, table=True) if first else '',
                        span(lo, hi) + (('（`%s`）' % tail) if tail else ''), cell(raw, prev)))
                    prev = raw
                    first = False
    if named_only:
        blank(out)
        out.append('- 只有名称、没有描述文本的状态：%s' % '；'.join(
            '`%s` %s' % (b.key, clean(b.name)) for b in named_only))
    blank(out)


def visible_skills(skills):
    """名字和全部描述都是占位的招式不展示。"""
    return [s for s in skills if not s.placeholder_only()]


def set_visible(code, skills, buffs):
    """整套只有占位键（招式没名没描述，状态也没文本）时整套不展示。"""
    return bool(visible_skills(skills)) or any(b.has_text() or b.named() for b in buffs)


def render_set(out, code, skills, buffs, names, positions, stats, ngs=None):
    if not set_visible(code, skills, buffs):
        return
    skills = visible_skills(skills)
    title, note = set_title(code, names, skills, ngs)
    nm = names.get(code, [])
    blank(out)
    out.append('### ' + set_heading(code, title))
    blank(out)
    if note:
        out.append('> %s' % note)
        blank(out)
    if len(nm) > 1:
        out.append('> 其他出处名称：%s' % '；'.join(nm[1:]))
        blank(out)
    if code in positions:
        out.append('> 定位：%s' % positions[code])
        blank(out)
    d = SET_DECL.get(code)
    if d:
        if d.idx == 1:
            head = '%s**%s**（宗派阶位说明 `%s`）' % (SCHOOL_NAMES.get(d.school, d.school), d.role, d.key)
        else:
            head = '获取途径（宗派阶位说明的「%s」页 `%s`）' % (d.role, d.key)
        if d.lines:
            if len(d.lines) == 1:
                out.append('> %s：%s' % (head, d.lines[0]))
            else:
                out.append('> %s：' % head)
                out.append('>')
                out.extend('> - %s' % ln for ln in d.lines)
        else:
            out.append('> %s' % head)
        blank(out)
    if code in SET_ATTR:
        out.append('> 套路属性（补充表 `desc3.idres` 的 `desc_%s_1`）：%s' % (code, '；'.join(SET_ATTR[code])))
        blank(out)
    if not skills:
        out.append('文本表里没有这套的招式名和逐层描述，只有 buff 表里的状态文本。')
        blank(out)
    else:
        out.append('| # | 招式 | 键 | 文本层 | 逐层有别 | 变体 | 文本关键词 |')
        out.append('|---|---|---|---|---|---|---|')
        for s in skills:
            idx, suf = s.idx()
            if s.main:
                ls = sorted(s.main)
                lay = '%s（%d 层）' % (span(ls[0], ls[-1]), len(ls))
                diff = len(group_layers(s.main)) > 1
            else:
                lay, diff = '—', False
            vs = [s.var_name.get(v) or variant_label(v) for v in s.var] + (['分段'] if s.stage else [])
            tags = mech_tags(s.texts())
            out.append('| %s%s | %s | `%s` | %s | %s | %s | %s |' % (
                idx, suf, s.title().replace('|', '\\|'), s.key, lay, '是' if diff else '否',
                '、'.join(vs) if vs else '—', '、'.join(tags) if tags else '—'))
            stats['skills'] += 1
            stats['layer_texts'] += len(s.main)
            stats['skills_diff'] += 1 if diff else 0
        blank(out)
        if all(s.empty() for s in skills):
            out.append('（这套全部是未翻译的占位，没有可用文本。）')
            blank(out)
        for s in skills:
            render_skill(out, s)
    render_buffs(out, buffs)
    stats['sets'] += 1


# ---------- 内功渲染 ----------

def render_neigong(out, ng, nbuffs, stats):
    blank(out)
    out.append('### %s `%s`' % (ng.title(), ng.code))
    blank(out)
    meta = []
    if ng.alias and not is_placeholder('', ng.name):
        meta.append('配置名：%s' % '、'.join(ng.alias))
    if ng.layers:
        lv = [r[0] for r in ng.layers]
        meta.append('共 %d 层（第 %d–%d 层；`neigong_varprop.ini`，静态节 `%s`）' % (
            len(lv), min(lv), max(lv), ng.static_id))
        st = OrderedDict()
        for lvl, stage, _, _ in ng.layers:
            st.setdefault(stage, []).append(lvl)
        if len(st) > 1:
            meta.append('阶段 Stage：%s' % '；'.join('%s = 第 %s 层' % (k or '—', ranges(v)) for k, v in st.items()))
    else:
        meta.append('没有逐层配置（配置节没有静态数据）' if ng.cfg_only
                    else '没有逐层配置（`neigong.ini` 里无对应节），按描述档位列出')
    if ng.text_only:
        meta.append('只有 buff 表里的状态文本，没有内功配置' + (
            '；同组的状态头：%s' % '、'.join(ng.family[1:]) if len(ng.family) > 1 else ''))
    if ng.cfg_only:
        meta.append('只有配置（`neigong.ini` 的 `%s` 节），文本表里没有自己的状态键%s' % (
            ng.cfg_section, '；效果描述取自逐层配置给它挂的 buff（见下表）' if any(r[2] for r in ng.layers)
            else '，也没有效果描述'))
    elif ng.cfg_section:
        meta.append('逐层配置挂在 `neigong.ini` 的 `%s` 节（该节的 Name 字段写的就是状态键）' % ng.cfg_section)
    out.append('- %s' % '　｜　'.join(meta))
    if ng.obtain:
        out.append('- 获取方式（`interface.idres` 的 %s）：' % ng.obtain_src)
        for label, lines, _ in ng.obtain:
            out.extend('  - %s%s' % ('%s：' % label if label else '', ln) for ln in lines)
    if ng.lore:
        out.append('- 背景（`desc.idres` 的 `desc_ng_%s`）：%s' % (
            re.sub(r'^ng_', '', ng.code), clean(ng.lore)))
    if ng.tips:
        out.append('- 修行提示（`desc_ng_…_<序号>`）：')
        for v in ng.tips.values():
            out.append('  - %s' % clean(v))
    blank(out)
    stats['neigong'] += 1
    any_text = False
    own = [b for b in nbuffs.values() if b.code == ng.code]
    primary = nbuffs.get('buf_' + ng.code)
    own_name = clean(ng.name)

    def tier_text(bid, blv):
        """某一层挂的 buff 档 → 清洗后的描述；占位或缺失返回 None。"""
        raw = buff_level_text(nbuffs, bid, blv)
        if raw is None or is_placeholder(bid, raw):
            return None
        return strip_header(raw, clean(nbuffs[bid].name) if bid in nbuffs else own_name)

    # 总述（档 0）只在还有更高档的描述时单列；只有 0 档有文本时直接进下面的分档表
    if primary and primary.levels.get(''):
        overview = strip_header(primary.levels[''].get(0), own_name)
        higher = any(not is_placeholder(primary.key, raw) for lv, raw in primary.levels[''].items() if lv)
        if overview and higher and not is_placeholder(primary.key, overview) and norm(overview) != norm(own_name):
            out.append('- 总述（档 0）：%s' % clean(overview))
            blank(out)
    used = set()      # 逐层配置里挂过的 (buff 键, 档)
    if ng.layers:
        merged = []   # (lo, hi, 阶段, BufferID, 档, 原文)
        for lvl, stage, bid, blv in ng.layers:
            used.add((bid, blv))
            raw = tier_text(bid, blv) if bid else None
            if merged and merged[-1][3:5] == (bid, blv) and norm(merged[-1][5] or '') == norm(raw or ''):
                merged[-1] = (merged[-1][0], lvl, merged[-1][2], bid, blv, merged[-1][5])
            else:
                merged.append((lvl, lvl, stage, bid, blv, raw))
        out.append('| 层 | 阶段 | buff 档 | 效果描述（相邻档变化的片段**加粗**） |')
        out.append('|---|---|---|---|')
        prev = None
        for lo, hi, stage, bid, blv, raw in merged:
            bufs = (('`%s`' % bid) + ('　%d 档' % blv if blv else '')) if bid else '—'
            if not bid:
                t = '（不挂 buff：文本无效果描述，只有逐层属性加成）'
            elif raw is None:
                t = '（该档没有文本描述）'
            else:
                t = cell(raw, prev)
                prev = raw
                any_text = True
            out.append('| %s | %s | %s | %s |' % (span(lo, hi), stage or '—', bufs, t))
        blank(out)
        stats['neigong_layers'] += len(ng.layers)

    def tier_table(b, lead):
        rows = [(lo, hi, raw) for lo, hi, raw in group_layers(b.levels.get('', {}))
                if not is_placeholder(b.key, raw)]
        if not rows:
            return False
        out.append(lead)
        blank(out)
        out.append('| 档 | 效果描述（相邻档变化的片段**加粗**） |')
        out.append('|---|---|')
        prev = None
        for lo, hi, raw in rows:
            raw = strip_header(raw, clean(b.name))
            out.append('| %s | %s |' % (span(lo, hi), cell(raw, prev)))
            prev = raw
        blank(out)
        return True

    # 主 buff 的分档描述：没有逐层配置、或逐层配置没把它挂全时，直接按档位列出
    for b in own:
        if not b.main:
            continue
        levels = b.levels.get('', {})
        if ng.layers and all(is_placeholder(b.key, levels.get(lv)) or (b.key, lv) in used for lv in levels):
            continue
        if b is primary:
            lead = '**分档描述**（逐层配置没有挂到这些档位，按文本表的档位列出）：'
        else:
            lead = ('**分档描述**（文本表把效果描述挂在 `%s` 这个键下；逐层配置里没有挂它，层 → 档的对应未知）：'
                    % b.key)
        any_text = tier_table(b, lead) or any_text

    subs = [b for b in own if not b.main and b.has_text()]
    named_only = [b for b in own if not b.main and not b.has_text() and b.named()]
    if subs:
        out.append('**关联状态**（同一个内功名下的其他 `buf_ng_…` 键；「配置挂载层」= 逐层配置里 `BufferID` 直接挂了该状态的层）：')
        blank(out)
        out.append('| buff 键 | 名称 | 级 | 配置挂载层 | 描述 |')
        out.append('|---|---|---|---|---|')
        for b in subs:
            first = True
            for tail in sorted(b.levels):
                prev = None
                for lo, hi, raw in group_layers(b.levels[tail]):
                    if is_placeholder(b.key, raw):
                        continue
                    raw = strip_header(raw, clean(b.name))
                    mounted = [lvl for lvl, _, bid, blv in ng.layers
                               if bid == b.key and blv is not None and lo <= blv <= hi]
                    out.append('| %s | %s | %s | %s | %s |' % (
                        ('`%s`' % b.key) if first else '',
                        (clean(b.name, table=True) if b.named() else '（未命名）') if first else '',
                        span(lo, hi) + (('（`%s`）' % tail) if tail else ''),
                        ranges(mounted) if mounted else '—', cell(raw, prev)))
                    prev = raw
                    first = False
                    any_text = True
        blank(out)
    if named_only:
        out.append('- 只有名称、没有描述文本的状态：%s' % '；'.join(
            '`%s` %s' % (b.key, clean(b.name)) for b in named_only))
        blank(out)
    if not any_text:
        out.append('（文本表里没有该内功的效果描述%s。）' % (
            '：没有名称键，也没有任何状态键，只有 `neigong.ini` 的配置节' if ng.cfg_only else '，只有名称键'))
        blank(out)
        stats['neigong_notext'] += 1


# ---------- 主流程 ----------

INTRO_WX = ('> 由 `tools/skilltext/extract_skill_text.py` 从官方文本表自动生成，请勿手改。'
            '「文本层号」是描述键 `desc_CS_…_<层>` 里的层号，层与层文本不同才分行，相邻层变化的片段**加粗**；'
            '`{@0:伤害包}` 是客户端运行期代入的伤害占位符，文本里没有数值。')
INTRO_NG = ('> 由 `tools/skilltext/extract_skill_text.py` 从官方文本表自动生成，请勿手改。'
            '内功描述在文本表里按「档」存放（`desc_buf_ng_…_<档>`，0 档是总述），层 → 档的对应取自'
            ' `share/skill/neigong/neigong_varprop.ini` 每层的 `BufferID` / `BufferLevel`。')
MAX_SETS = 26      # 武学：每册最多多少套
MAX_NG = 40        # 内功：每册最多多少个
CN_NUM = '一二三四五六七八九十'


def split_parts(items, per_file):
    """按每册上限切块，块数取最少，再把块大小摊匀（27 套 → 14 + 13，而不是 26 + 1）。"""
    n = len(items)
    if not n:
        return []
    parts = -(-n // per_file)
    size = -(-n // parts)
    return [items[i:i + size] for i in range(0, n, size)]


def part_name(prefix, title, i, total):
    if total == 1:
        return '%s.md' % prefix, title
    return '%s-%d.md' % (prefix, i + 1), '%s（%d）' % (title, i + 1)


def main():
    ap = argparse.ArgumentParser(description='抽取内功 / 武学套路的逐层文本描述')
    ap.add_argument('--res', default=RES_DIR, help='官方 Res 根目录')
    ap.add_argument('--out', required=True, help='输出目录')
    ap.add_argument('--json', help='可选：另存结构化 JSON')
    args = ap.parse_args()
    res = args.res if os.path.isdir(args.res) else None
    if not os.path.isdir(args.out):
        os.makedirs(args.out)

    T = Tables(os.path.join(res, 'text', 'chineses'))
    cfg = load_config(res)
    skills = collect_skills(T, cfg['taolu'])
    set_codes = set(s.set for s in skills.values())
    buffs, orphan_buffs = collect_buffs(T, set_codes, skills)
    ngs, nbuffs, ng_skipped, ng_loose = collect_neigong(T, cfg)
    # 归不到任何招式 / 套路的状态：按键身头两段（去掉尾号）凑成「只有状态文本」的套，跟别的套一样渲染，不丢文本
    buff_only = OrderedDict()
    for k in orphan_buffs:
        code = 'CS_' + '_'.join(k[4:].split('_')[1:3])
        code = re.sub(r'\d+$', '', code).rstrip('_')
        buffs[k].set = code
        if code not in set_codes:
            buff_only[code] = 1
    set_codes |= set(buff_only)
    BUFF_ONLY.clear()
    BUFF_ONLY.update(buff_only)
    set_names = collect_set_names(T, res, set_codes, skills)
    positions = collect_set_positions(T, set_codes)
    SET_ATTR.clear()
    SET_ATTR.update(collect_set_attrs(T, set_codes))
    pages = collect_bqyd(T)
    # 数据更新后可能冒出新宗派 / 新页：对不上的报出来，别悄悄跳过
    unmapped_abbrs, unmapped_idx = bqyd_unmapped(T)
    bqyd_warn = '、'.join(["`%s`" % a for a in sorted(unmapped_abbrs)] +
                          ["%s 第 %s 页" % (k, i) for k, i in sorted(unmapped_idx)])
    if bqyd_warn:
        sys.stderr.write('警告：宗派阶位说明里有没对上的宗派缩写 / 页，没有归位：%s\n' % bqyd_warn)

    by_set = defaultdict(list)
    for s in skills.values():
        by_set[s.set].append(s)
    buffs_by_set = defaultdict(list)
    for b in buffs.values():
        buffs_by_set[b.set].append(b)

    def sorted_skills(code):
        return sorted(by_set[code], key=lambda s: s.sort_key())

    def sorted_buffs(code):
        return sorted(buffs_by_set.get(code, []), key=lambda b: (b.key[4:].lower(), b.key))

    all_sets = sorted(set(by_set) | set(buff_only))
    titles = OrderedDict((c, set_title(c, set_names, visible_skills(sorted_skills(c)), ngs)) for c in all_sets)
    # 宗派阶位说明：每套武学的身份（本门 / 绝学 / 镇派）与获取途径。声明为本门武学、文本键却挂在别的代码下的
    # （明教、巫墟整套都在 CS_jh_* 下，天山派的九嶷剑法 / 五灵谱、丐帮的镇派打狗八绝也是）归回该门派的册子。
    SET_DECL.clear()
    SET_DECL.update(resolve_set_decls(pages, all_sets, set_names, titles))
    owner = {}
    for code, d in SET_DECL.items():
        own = code[3:].split('_')[0]
        if d.idx == 1 and d.school in SCHOOL_NAMES and own not in NONSET_LABEL and own != d.school \
                and own not in MIRROR and base_school(own) == own:
            owner[code] = d.school
    # 算江湖武学的，不按文本键首段归门派，排进江湖册：
    #  · 名字带「古谱」「绝世」「无缺」的（太极拳（古谱）的键在 CS_wd_ 下，但它不是武当的本门武学）；
    #  · 宗派阶位说明归在「江湖武学」「古谱武学」「绝世武学」页的（傲雪凌霜掌的键在 CS_em_ 下，也是江湖武学）。
    # 同一套既在江湖页又被某门派列为本门武学的，以本门为准。
    JIANGHU_MARKED.clear()
    JIANGHU_MOVED.clear()
    for code in all_sets:
        own = code[3:].split('_')[0]
        if own in NONSET_LABEL or own in MIRROR or base_school(own) != own:
            continue
        d = SET_DECL.get(code)
        named = any(m in nm for nm in set_names.get(code, []) + [titles[code][0]] for m in JIANGHU_MARKS)
        if named or (d and d.idx in (2, 3, 4)):
            JIANGHU_MARKED.add(code)
            if own != 'jh':
                owner[code] = 'jh'
                JIANGHU_MOVED.add(code)
    attach_ng_obtain(ngs, T, pages)

    def school_of(code):
        if code in owner:
            return owner[code]
        return XINGCHUI if xingchui_school(code) else code[3:].split('_')[0]

    all_sets = sorted(all_sets, key=lambda c: (school_sort_key(school_of(c)), set_rank(c), c))
    # 整套只有占位键的（没招式名、没描述、状态也没文本）不展示
    hidden = [c for c in all_sets if not set_visible(c, sorted_skills(c), sorted_buffs(c))]
    shown_sets = [c for c in all_sets if c not in hidden]
    per_school = defaultdict(list)
    for code in all_sets:
        per_school[school_of(code)].append(code)

    # ---- 武学分册 ----
    # 十三门派各一册（本门的散手也并进去）；江湖按 MAX_SETS 分册；星垂城一册（各门派套路的星垂版，含它的 kf / lzy 镜像键）；
    # 其余查得到势力名且满 4 套的每势力一册，剩下的并进「其他势力」；散手、别的镜像套（kf / lzy）、不成套的杂项各归各的册。
    # 最后断言每个套路恰好落进一册。
    files = OrderedDict()
    singles, junk, mirror, others = [], [], [], []
    for sch in sorted(per_school, key=school_sort_key):
        codes = per_school[sch]
        if sch in SCHOOLS:
            files['武学-%s.md' % SCHOOL_NAMES[sch]] = codes
        elif sch == XINGCHUI:
            files['武学-星垂城.md'] = codes        # 各门派套路的星垂版（含 kf / lzy 镜像键）
        elif sch == 'jh':
            for i, p in enumerate(split_parts(codes, MAX_SETS)):
                fn, _ = part_name('武学-江湖', '江湖', i, -(-len(codes) // MAX_SETS))
                files[fn] = p
        elif sch in NONSET_LABEL:
            (singles if sch == 'single' else junk).extend(codes)
        elif sch in MIRROR or base_school(sch) != sch:
            mirror.extend(codes)
        elif sch in SCHOOL_NAMES and len(codes) >= 4:
            files['武学-%s.md' % SCHOOL_NAMES[sch]] = codes
        else:
            # 「只有状态文本」又认不出势力代码的进杂项，其余进其他势力
            for c in codes:
                (junk if c in buff_only and sch not in SCHOOL_NAMES else others).append(c)
    # 门派散手 CS_single_<门派> 从「散手」册挪进该门派的册子。名称表给了名字的以名字为准：
    # CS_single_ts 叫「平衡散手」，并不是天山派的（天山派的禁地散招是 CS_single_tsp）
    mine, rest = defaultdict(list), []
    for c in singles:
        s = single_school(c)
        if s and set_names.get(c) and SCHOOL_NAMES[s] not in titles[c][0]:
            s = None
        (mine[s] if s else rest).append(c)
    singles = rest
    for sch, codes in mine.items():
        files.setdefault('武学-%s.md' % SCHOOL_NAMES[sch], []).extend(codes)
    for prefix, title, codes in (('武学-其他势力', '其他势力', others), ('武学-镜像套', '镜像套', mirror),
                                 ('武学-散手', '散手', singles), ('武学-杂项', '杂项', junk)):
        parts = split_parts(codes, MAX_SETS)
        for i, p in enumerate(parts):
            files[part_name(prefix, title, i, len(parts))[0]] = p
    placed = [c for v in files.values() for c in v]
    assert sorted(placed) == sorted(all_sets) and len(placed) == len(set(placed)), '套路分册有遗漏或重复'
    assert len(set(files)) == len(files), '分册文件名重复'

    stats = defaultdict(int)
    file_of = {}
    for fn, codes in files.items():
        lines = ['# 武学套路机制文本 · %s' % fn[3:-3], '', INTRO_WX, '']
        lines.append('**本文件目录：**' + '、'.join(
            '[%s `%s`](#%s)' % (titles[c][0], c, slug(set_heading(c, titles[c][0])))
            for c in codes if c not in hidden))
        lines.append('')
        for code in codes:
            render_set(lines, code, sorted_skills(code), sorted_buffs(code), set_names, positions, stats, ngs)
        write(os.path.join(args.out, fn), lines)
        for c in codes:
            file_of[c] = fn

    # ---- 内功分册 ----
    def ng_key(ng):
        m = re.search(r'_(\d+)$', ng.code)
        return (int(m.group(1)) if m else 999, ng.code)

    # 十三门派各一册（一内到六内 + 会意功），星垂城一册（各门派内功的星垂版），江湖一册，其余势力并册
    def ng_home(ng):
        """内功归册用的势力代码：星垂版归星垂城，其余按势力代码（<门派>qj 也折回门派）。"""
        return XINGCHUI if xingchui_school(ng.code) else base_school(ng.school)

    ng_by_school = defaultdict(list)
    for ng in ngs.values():
        if not ng.text_only:
            ng_by_school[ng_home(ng)].append(ng)
    ng_parts = []
    for s in SCHOOLS:
        items = sorted(ng_by_school.get(s, []), key=ng_key)
        if items:
            ng_parts.append(('内功-%s.md' % SCHOOL_NAMES[s], SCHOOL_NAMES[s], items))
    xc_ng = sorted(ng_by_school.get(XINGCHUI, []), key=ng_key)
    if xc_ng:
        ng_parts.append(('内功-星垂城.md', '星垂城', xc_ng))
    jh_ng = sorted(ng_by_school.get('jh', []), key=ng_key)
    rest_ng = [ng for s in sorted(ng_by_school, key=school_sort_key) if s not in SCHOOLS + [XINGCHUI, 'jh']
               for ng in sorted(ng_by_school[s], key=ng_key)]
    if jh_ng:
        ng_parts.append(('内功-江湖.md', '江湖', jh_ng))
    parts = split_parts(rest_ng, MAX_NG)
    for i, p in enumerate(parts):
        ng_parts.append(part_name('内功-其他势力', '其他势力', i, len(parts)) + (p,))
    # 没有内功配置、只在 buff 表里有状态文本的键族单独成册
    buff_ng = sorted((ng for ng in ngs.values() if ng.text_only), key=lambda n: (school_sort_key(n.school), ng_key(n)))
    for i, p in enumerate(split_parts(buff_ng, MAX_NG)):
        ng_parts.append(part_name('内功-其他buff文本', '只有 buff 文本的状态键族', i, -(-len(buff_ng) // MAX_NG)) + (p,))
    ng_file_of = {}
    for fn, title, items in ng_parts:
        lines = ['# 内功逐层机制文本 · %s' % title, '', INTRO_NG, '']
        lines.append('**本文件目录：**' + '、'.join(
            '[%s `%s`](#%s)' % (ng.title(), ng.code, slug('%s `%s`' % (ng.title(), ng.code))) for ng in items))
        lines.append('')
        for ng in items:
            render_neigong(lines, ng, nbuffs, stats)
            ng_file_of[ng.code] = fn
        write(os.path.join(args.out, fn), lines)

    # ---- README ----
    L = ['# 武学与内功机制文本（逐层描述抽取）', '',
         '> 本目录全部由 `tools/skilltext/extract_skill_text.py` 从官方客户端文本表自动生成，**请勿手改**；要更新就改脚本后重跑。', '',
         '再生：`python tools/skilltext/extract_skill_text.py --out "docs/reference/武学与内功机制" [--res <Res 根>]`'
         '（默认读 `%s`）。' % RES_DIR, '',
         '## 一、这是什么', '',
         '把文本表里每个内功、每套武学的逐层 / 逐档效果描述原样抽出来，整理成可检索的参考：层与层文本不同就分开列，'
         '相邻层文本相同就合并成一行，相邻层之间变化的片段**加粗**。招式描述里引用的状态（如「傲雪」「惊雪」）'
         '定义在 buff 表，一并收进每套的「套路状态效果」表。', '',
         '文本只描述机制、不含数值公式：`{@0:伤害包}` 是客户端运行期代入的伤害占位符。', '',
         '门派按十三个算：武当、峨眉、丐帮、君子堂、唐门、锦衣卫、极乐谷、少林，加上天山派、昆仑派、明教、刑天城、巫墟，'
         '每个门派的武学、内功各成一册（见第五节总览）。各门派套路的星垂版（跨服战场「星垂城」）单独归星垂城册，江湖武学归江湖册。', '',
         '## 二、数据来源与键名规律', '',
         '| 来源 | 键名 | 含义 |', '|---|---|---|',
         '| `stringname.idres` | 键名就是套路代码（`CS_jh_jyjf`、`cs_jh_dgjj`） | 套路全名，第一来源（无我剑诀、各势力散手的名字都在这） |',
         '| `string_skill_desc.idres` | `CS_<套路代码><序号>` | 招式名；带 `_sky` / `_hide` / `_npc` 等后缀的是同一招的空中版、变招、NPC 版 |',
         '| `string_skill_desc.idres` | `desc_CS_<套路代码><序号>_<层>` | 招式逐层描述；中间可带 `_sky_` 空中版、`_hide_` 变招、`_m_` / `_f_` 性别版等中缀；末尾再多一段数字是同一层里的分段描述 |',
         '| `string_buff_desc.idres` | `buf_CS_<套路代码><序号>[_<子号>]`、`desc_buf_CS_…_<级>_0` | 套路状态名与逐级描述 |',
         '| `string_buff_desc.idres` | `buf_ng_…`、`desc_[mind_]buf_ng_…_<级>[_<尾缀>]` | 内功的状态名与逐级描述。带编号的 `buf_ng_<势力>_<编号>` 是内功本体，0 档是总述；名键后再带 `<子号>` 的是关联状态。其余键形按名键当锚点归组 |',
         '| `desc.idres` | `recast_skill_cs_<套路代码>` | 套路全名（第二来源） |',
         '| `ini/Item/Equipment.xml`、`SkillBook.xml`、`ItemUse.xml` | `pz_[new_]CS_<套路代码>`、`book_CS_<套路代码>` | 套路名第三来源（批注书 / 图解本 / 秘籍） |',
         '| `interface.idres` | 键名就是套路代码（`CS_tls`、`CS_jh_yszd`） | 套路名第四来源 |',
         '| `desc.idres` | `desc_wuji_wj_combo_<招式键>[_power]` | 「套路归属：X」，前几处都查不到名字时兜底 |',
         '| `desc.idres` + `desc2.idres` | `desc_dingwei_<套路代码>` | 套路一句话定位（数据更新后新套的定位在 `desc2`） |',
         '| `desc3.idres` | `desc_<套路代码>_1` | 套路属性：兵器限制 / 套路属性 / 伤害类型 / 套路定位 |',
         '| `interface.idres` | `ui_bqyd_wx_<宗派缩写><阶>_001` | 宗派阶位说明的「本门武学」页：本门武学 / 门派绝学 / 镇派武学的身份与获取途径。各阶内容累加，取最高一阶 |',
         '| `interface.idres` | `ui_bqyd_wx_<宗派缩写><阶>_002` / `_003` / `_004` | 同一界面的「江湖武学」「古谱武学」「绝世武学」页：身份与获取途径。各宗派内容基本相同，只取一页；页上的套都算江湖武学 |',
         '| `interface.idres` | `desc_school_ng_<势力>_<编号>`、`ui_bqyd_ng_<宗派缩写><阶>_001` | 本门内功获取方式：前者按代码对，后者按名字对（带层数区间的行单列） |',
         '| `interface.idres` | `ui_bqyd_ng_<宗派缩写><阶>_003` | 「江湖内功」页：江湖内功的获取途径 |',
         '| `interface.idres` | `ui_shili_ng_<门派>_<序号>_desc` | 旧版门派内功获取方式（按名字对应），上面都没有时兜底 |',
         '| `desc.idres` | `desc_ng_<势力>_<编号>[_<序号>]` | 内功背景介绍、修行提示 |',
         '| `interface.idres` | `ui_neigong_category_<代码>` | 势力代码 → 势力名的依据 |',
         '| `share/skill/neigong/neigong_varprop.ini` | 每层 `BufferID` / `BufferLevel` | 内功「层 → 档」对应 |',
         '| `share/skill/neigong/neigong.ini` | 配置节 `[mind_]ng_<势力>_<编号>` | 内功配置。文本表里没有状态键的内功（唐门 / 极乐谷 / 少林 / 天山 / 昆仑的会意功等）只有这里有 |',
         '| `ini/Skill/skill_static.xml` | `TaoLu` | 招式 → 套路的分组（兜底） |', '']
    if cfg['missing']:
        L += ['本次运行没读到这些配置文件，相关字段已降级：`%s`' % '`、`'.join(cfg['missing']), '']
    if bqyd_warn:
        L += ['**宗派阶位说明里有没对上的宗派缩写 / 页**（这些页没有归位，要在脚本的 `BQYD_ABBR` / `BQYD_TABS` 里补）：%s' % bqyd_warn, '']
    L += ['## 三、怎么读', '',
          '- **武学**：每套先给出阶位身份与获取途径（见下），有的再一行「套路属性」（补充表 `desc3.idres` 的兵器限制 / 套路属性 / 伤害类型 / 套路定位），'
          '再一张招式总览（文本层数、逐层是否有别、变体、文本关键词），再逐招给逐层描述，最后是套路状态效果表。',
          '- **阶位身份与获取途径**：套开头的引用块「天山派**本门武学**（宗派阶位说明 `ui_bqyd_wx_tianshan1_001`）」是客户端宗派阶位界面的原文，'
          '说明这套在该门派算本门武学、门派绝学还是镇派武学，以及怎么获得；各阶内容是累加的，取的是最高一阶。'
          '标题后面跟的「本门武学 / 门派绝学 / 镇派武学」也是这个身份。'
          '「获取途径（宗派阶位说明的「江湖武学」页 …）」则是各宗派界面里都一样的江湖 / 古谱武学获取途径，只取了一页。'
          '没有引用块的套是阶位说明里没提到的。',
          '- **归回门派的本门武学**：有的门派本门武学的文本键不挂在自己的代码下——明教、巫墟的本门武学整套都在 `CS_jh_*`（江湖）下，'
          '天山派的九嶷剑法 / 五灵谱、锦衣卫的追魂爪也是。这些按宗派阶位说明里的名字认回来，排进该门派的册子（标题里照旧标着 `CS_jh_…` 的键），江湖册里不再重复。',
          '- **江湖武学**：名字带「古谱」「绝世」「无缺」的套，以及宗派阶位说明归在「江湖武学」「古谱武学」「绝世武学」页的套，'
          '一律排进江湖册，不按文本键归门派。所以太极拳（古谱）`CS_wd_tjq`、打狗八绝（古谱）`CS_gb_dgbf`、捻花功（古谱）`CS_sl_lzs` '
          '在江湖册而不在武当 / 丐帮 / 少林册；傲雪凌霜掌 `CS_em_pxcyz`、陪风刀诀 `CS_jy_dqd`、天魔追魂刀 `CS_tm_tmzhd` '
          '都列在阶位说明的「江湖武学」页，也进了江湖册。文本键首段不是 `CS_jh_` 的，标题后标着「江湖武学」。',
          '- **星垂城**（跨服战场）：各门派武学 / 内功的星垂版，键里带 `<门派>qj`（`CS_wdqj_tjj` 太极剑(星垂)、`ng_wdqj_001` 两仪护心功（星垂）），'
          '名称表叫「星垂城套路」（`CS_qjskill`）。连同它的 `kf` / `lzy` 镜像键一起归星垂城册，标题后标着「星垂城（武当）」「星垂城镜像套（kf）」；'
          '不进门派册，也不和其他镜像套混排。',
          '- **内功**：逐层表「层 → 阶段 → buff 档 → 效果描述」。不挂 buff 的层只有逐层属性加成、文本无效果描述。'
          '有的内功效果描述挂在另一个同名的键下（如冰玄劲的 `buf_ng_jh_bxj`，配置的层没有挂它），另给一张「分档描述」表。'
          '关联状态表里的「配置挂载层」是逐层配置里直接挂了该状态的层；子状态到底在哪一层触发，更多挂在 `buff_static` 的逻辑包里，不在本文范围。'
          '标题所在条目注明「只有 buff 表里的状态文本」的，是没有内功配置、只在 buff 表里有状态描述的键族；'
          '注明「只有配置」的相反——`neigong.ini` 里有这一节（唐门 / 极乐谷 / 少林 / 天山 / 昆仑的会意功），文本表里没有自己的状态键；'
          '它逐层表里的效果描述取自配置给它挂的本派其他内功的 buff，挂不到的层就没有文本。'
          '内功条目的「获取方式」取自 `interface.idres` 的 `desc_school_ng_<势力>_<编号>`（按代码）或宗派阶位说明的本门内功页（按名字），'
          '带「第 x–y 层」前缀的行是按层区间另给的获取方式。',
          '- **文本关键词**是脚本按字面正则从描述里匹配出来的（规则见脚本 `TAGS`），只供检索；没匹配到不等于没有该机制，一切以逐层描述原文为准。',
          '- 状态 / 内功描述的第一行如果就是它自己的名字（客户端拿它当标题），已去掉，名字在「名称」列或标题里。',
          '- 「（占位，无文本）」表示文本表里该键的值就是键名本身，客户端没翻译。',
          '- 势力名以 `ui_neigong_category_<代码>` 为准；`势力代码 xxx` 是没查到中文名的，带 `?` 的是有旁证没坐实的。'
          '内功标题带「（配置名）」的是文本表没给名字、用 `neigong.ini` 里的名字顶上的。',
          '- 套路名以名称表 `stringname.idres` 为准（键名就是套路代码的）；查不到时依次用套路全名、批注书 / 秘籍、`interface.idres` 的同名键，'
          '都没有再按代码结构借名，标题下有一行引用说明：「X散手」是配置 `TaoLu` 把某门派的散手归在一组；'
          '「镜像键」是同一套武学在文本里的另一份键（`kf_*`、`lzy_*`），借用原套路的名字；'
          '「按变体后缀单独成套」是形如 `CS_jh_cqgf_m` 的键；「只有一招」的按招式名称呼；`CS_ng_<势力>_<编号>` 借用同编号内功的名字。'
          '仍然叫「（未命名）」的见第四节清单。',
          '- 标题带「只有状态文本」的套，是 buff 表里有状态描述、招式名和逐层描述却不在文本表里的（按键身头两段归组），只列状态效果表。'
          '「镇派套」是 `*zp_*`（如镇派打狗棒法，逐层数值与普通版不同）；「散手 / 秘技」是不成套的单个技能。', '',
          '没有收录的文本（不是逐层机制描述）：招式语录 `desc_wx_…` / `desc_cs_…` / `desc.idres` 里的 `desc_CS_…`（每招一句文艺化的招式简介，不分层），'
          '招式书页说明 `desc_book_CS_…`，内功书页说明 `desc_ng_book_…`。', '',
          '## 四、规模', '',
          '| 项 | 数量 |', '|---|---|',
          '| 武学套（含镜像 / 散手 / 杂项 / 只有状态文本） | %d |' % stats['sets'],
          '| 招式 | %d |' % stats['skills'],
          '| 招式逐层描述条数 | %d |' % stats['layer_texts'],
          '| 主版本逐层文本有别的招式 | %d |' % stats['skills_diff'],
          '| 套路状态（有描述文本） | %d |' % sum(1 for b in buffs.values() if b.has_text()),
          '| 有定位文本的套路 | %d |' % sum(1 for c in all_sets if c in positions),
          '| 有套路属性（`desc3.idres`）的套 | %d |' % sum(1 for c in shown_sets if c in SET_ATTR),
          '| 星垂城的武学 / 内功（各门派套路的星垂版） | %d / %d |' % (
              len([c for c in shown_sets if xingchui_school(c)]),
              len([n for n in ngs.values() if not n.text_only and xingchui_school(n.code)])),
          '| 阶位说明里列为本门武学 / 门派绝学 / 镇派武学的套 | %d |' % sum(
              1 for c in shown_sets if set_role(c)),
          '| 文本键不在本门代码下、按阶位说明归回门派的套 | %d |' % len(
              [c for c in owner if c in shown_sets and c not in JIANGHU_MOVED]),
          '| 阶位说明给了获取途径的套 | %d |' % sum(1 for c in shown_sets if c in SET_DECL and SET_DECL[c].lines),
          '| 算作江湖武学的套 | %d（名字带古谱 / 绝世 / 无缺，或列在阶位说明的江湖武学 / 古谱武学 / 绝世武学页；'
          '其中 %d 套的文本键不在 `CS_jh_` 下，是从门派 / 势力册挪进江湖册的） |' % (
              len([c for c in shown_sets if c in JIANGHU_MARKED]), len([c for c in shown_sets if c in JIANGHU_MOVED])),
          '| 内功 | %d |' % stats['neigong'],
          '| 其中只有 buff 文本、没有内功配置的条目 | %d |' % sum(1 for n in ngs.values() if n.text_only),
          '| 其中只有配置、文本表没有状态键的条目 | %d |' % sum(1 for n in ngs.values() if n.cfg_only),
          '| 有获取方式文本的内功 | %d |' % sum(1 for n in ngs.values() if n.obtain),
          '| 内功逐层配置行数 | %d |' % stats['neigong_layers'],
          '| 有背景介绍的内功 | %d |' % sum(1 for n in ngs.values() if n.lore),
          '| 无任何效果描述的内功 | %d |' % stats['neigong_notext'], '']
    unnamed = [c for c in shown_sets if titles[c][0] == '（未命名）']
    L += ['套路名查不到、也没法借名的代码（%d 个，标题为「（未命名）」，各招式的名字照常列出）：%s' % (
        len(unnamed), '、'.join('`%s`' % c for c in unnamed) or '无'), '']
    if hidden:
        L += ['整套只有占位键（招式没名没描述、状态也没文本）、没有展示的代码（%d 个）：%s' % (
            len(hidden), '、'.join('`%s`' % c for c in hidden)), '']
    if ng_skipped:
        L += ['`buf_ng_…` 里带编号却没有主名键、没按内功收录的代码（全是「%s」一类的子键，属于批注装备特效，不是内功）：%s' % (
            clean(ng_skipped[0][1]), '、'.join('`%s`' % c for c, _ in ng_skipped)), '']
    if ng_loose:
        L += ['只剩名字、没有描述文本的零散 `buf_ng_` 键（%d 个，未收录）：%s' % (
            len(ng_loose), '、'.join('`%s`' % k for k in ng_loose)), '']
    if orphan_buffs:
        L += ['归不到任何招式 / 套路的 buff 键有 %d 个：按键身头两段凑成 %d 个「只有状态文本」的套（排在对应势力的分册里，认不出势力的进杂项），没有丢弃。' % (
                  len(orphan_buffs), len([c for c in buff_only if c not in hidden])), '']

    # ---- 门派总览 ----
    L += ['## 五、门派总览', '',
          '每个门派六内（外加会意功），本门武学在宗派阶位说明里分三档：**本门武学**（入门后学）、**门派绝学**、**镇派武学**。'
          '下表按 `interface.idres` 的宗派阶位说明整理（`ui_bqyd_wx_<宗派缩写><阶>_001`，取最高一阶），名字后面是文本键的套路代码。'
          '标着 `CS_jh_…` 的是文本键挂在江湖代码下、按阶位说明归回门派的本门武学。', '',
          '| 门派 | 本门武学 | 门派绝学 | 镇派武学 | 内功 | 册子 |', '|---|---|---|---|---|---|']
    for s in SCHOOLS:
        cells = defaultdict(list)
        for code in shown_sets:
            d = SET_DECL.get(code)
            if d and d.idx == 1 and d.school == s and school_of(code) == s:
                cells[d.role].append('%s `%s`' % (titles[code][0], code))
        ng_cells = []
        for ng in sorted(ng_by_school.get(s, []), key=ng_key):
            n = int(re.search(r'_(\d+)$', ng.code).group(1))
            if n == 101:
                ng_cells.append('会意功 %s%s' % (ng.title(), '（无自身状态键）' if ng.cfg_only else ''))
            else:
                ng_cells.append('%s内 %s' % (CN_NUM[n - 1] if 1 <= n <= 6 else '编号 %d' % n, ng.title()))
        links = []
        for fn in ('武学-%s.md' % SCHOOL_NAMES[s], '内功-%s.md' % SCHOOL_NAMES[s]):
            if os.path.isfile(os.path.join(args.out, fn)):
                links.append('[%s](%s)' % (fn[:-3], fn))
        L.append('| %s | %s | %s | %s | %s | %s |' % (
            SCHOOL_NAMES[s], '、'.join(cells['本门武学']) or '—', '、'.join(cells['门派绝学']) or '—',
            '、'.join(cells['镇派武学']) or '—', '、'.join(ng_cells) or '—', ' · '.join(links) or '—'))
    L += ['', '各门派册子里另外还有本门代码下的其他套（如明教的日月连环枪、天英破阵刀）、门派散手（`CS_single_<门派>`）和只有状态文本的套，'
          '按「本门武学 → 门派绝学 → 镇派武学 → 其他 → 散手」排。',
          '各门派套路的星垂版（跨服战场「星垂城」，键带 `<门派>qj`）不在这里，见 [武学-星垂城](武学-星垂城.md)、[内功-星垂城](内功-星垂城.md)。', '',
          '其他势力（无根门、百兽庄、金针沈家、天涯海阁……）的阶位说明同样处理，身份列在第七节索引的「阶位说明」列。', '']

    # ---- 覆盖率：文本表里相关的键是不是都归了位（前五行对不上会直接断言失败）----
    folded = sum(len(s.var_key) for s in skills.values())
    sk_names = sum(1 for k in T.skill if k.startswith('CS_') and not k.startswith('desc_'))
    sk_desc = sum(1 for k in T.skill if k.startswith('desc_CS_'))
    sk_unparsed = sum(len(s.unparsed) for s in skills.values())
    sk_main = sum(len(s.main) for s in skills.values())
    sk_parsed = sk_main + sk_unparsed + sum(
        len(d) + len(s.stage) for s in skills.values() for d in s.var.values())
    bf_names = sum(1 for k in T.buff if re.match(r'^[bB]uf_CS_', k))
    bf_desc = sum(1 for k in T.buff if re.match(r'^desc_[bB]uf_CS_', k))
    bf_matched = sum(len(d) for b in buffs.values() for d in b.levels.values())
    ng_names = sum(1 for k in T.buff if re.match(r'^buf_ng_(?![nN]pc_)', k))
    ng_desc = sum(1 for k in T.buff if re.match(r'^desc_buf_ng_(?![nN]pc_)', k))
    mind_all = sum(1 for k in T.buff if re.match(r'^desc_mind_buf_ng_(?![nN]pc_)', k))
    mind_only = sum(1 for k in T.buff if re.match(r'^desc_mind_buf_ng_(?![nN]pc_)', k)
                    and ('desc_' + k[10:]) not in T.buff)
    ng_stored = sum(len(d) for b in nbuffs.values() for d in b.levels.values())
    assert len(skills) + folded == sk_names and sk_parsed == sk_desc, '招式表有键没归位'
    assert len(buffs) == bf_names and bf_matched == bf_desc, 'buff 表有键没归位'
    assert len(nbuffs) == ng_names and 0 <= ng_desc + mind_only - ng_stored <= 20, '内功状态键没归位'
    L += ['## 六、覆盖率', '',
          '生成时逐键核对：下表前五行的「键数」和「已归入」对不上会直接报错中止。', '',
          '| 文本表 | 键 | 键数 | 已归入 | 说明 |', '|---|---|---|---|---|',
          '| `string_skill_desc.idres` | 招式名 `CS_…` | %d | %d | %d 个独立招式，另 %d 个作为变体并进了主招 |' % (
              sk_names, len(skills) + folded, len(skills), folded),
          '| `string_skill_desc.idres` | 招式描述 `desc_CS_…_<层>` | %d | %d | 主版本 %d 条、变体 / 分段 %d 条；%d 条是单招的介绍语（没有层号），照常列在招式下 |' % (
              sk_desc, sk_parsed, sk_main, sk_parsed - sk_unparsed - sk_main, sk_unparsed),
          '| `string_buff_desc.idres` | 套路状态名 `buf_CS_…` | %d | %d |  |' % (bf_names, len(buffs)),
          '| `string_buff_desc.idres` | 套路状态描述 `desc_buf_CS_…_<级>` | %d | %d |  |' % (bf_desc, bf_matched),
          '| `string_buff_desc.idres` | 内功状态名 `buf_ng_…`（NPC 除外） | %d | %d | 另有 NPC 用的 `buf_ng_npc_…` 没收 |' % (
              ng_names, len(nbuffs)),
          '| `string_buff_desc.idres` | 内功状态描述 `desc_buf_ng_…_<级>`（NPC 除外） | %d | %d | 另有 `desc_mind_` 副本 %d 条：正本在的不重复收，只有副本的 %d 条已收；没归入的 %d 条是测试键 |' % (
              ng_desc, ng_stored, mind_all, mind_only, ng_desc + mind_only - ng_stored), '']

    def label_of(code):
        sch = school_of(code)
        if code in buff_only and sch not in SCHOOL_NAMES:
            return '未归势力（只有状态文本）'
        return school_label(sch)

    index_rows = []
    for code in shown_sets:
        kind = set_kind(code) or ('只有状态文本' if code in BUFF_ONLY else '')
        index_rows.append('| %s | %s%s | `%s` | %d | %s | %s | [%s](%s) |' % (
            label_of(code), titles[code][0], ('（%s）' % kind) if kind else '', code,
            len(visible_skills(sorted_skills(code))), positions.get(code, '—'),
            SET_DECL[code].role if code in SET_DECL else '—',
            file_of[code], file_of[code]))
    assert len(index_rows) == len(shown_sets), '武学索引行数不对'
    L += ['## 七、武学索引', '', '| 势力 | 套路 | 代码 | 招式 | 定位 | 阶位说明 | 文档 |',
          '|---|---|---|---|---|---|---|'] + index_rows
    L += ['', '## 八、内功索引', '', '| 势力 | 内功 | 代码 | 层数 | 文档 |', '|---|---|---|---|---|']
    for ng in sorted(ngs.values(), key=lambda n: (school_sort_key(ng_home(n)), ng_key(n))):
        tag = '（只有 buff 文本）' if ng.text_only else ('（只有配置）' if ng.cfg_only else '')
        L.append('| %s | %s%s | `%s` | %s | [%s](%s) |' % (
            school_label(ng.school), ng.title(), tag, ng.code,
            str(len(ng.layers)) if ng.layers else '—', ng_file_of.get(ng.code, '—'), ng_file_of.get(ng.code, '—')))
    write(os.path.join(args.out, 'README.md'), L)

    # 上次运行留下、这次没有再生成的分册：只认带本脚本横幅的 武学-/内功- 文件，删掉免得和索引对不上
    written = set(files) | set(fn for fn, _, _ in ng_parts) | {'README.md'}
    for fn in os.listdir(args.out):
        if fn in written or not re.match(r'^(武学|内功)-.*\.md$', fn):
            continue
        p = os.path.join(args.out, fn)
        try:
            with io.open(p, encoding='utf-8') as f:
                head = f.read(400)
        except (IOError, UnicodeDecodeError):
            continue
        if 'extract_skill_text.py' in head and '自动生成' in head:
            os.remove(p)

    if args.json:
        def sdict(s):
            return dict(key=s.key, name=s.title(), set=s.set,
                        main={str(k): v for k, v in s.main.items()},
                        var={v: {str(k): r for k, r in d.items()} for v, d in s.var.items()},
                        stage={'%s|%d|%d' % k: v for k, v in s.stage.items()})
        data = {
            'sets': [dict(code=c, name=titles[c][0], name_note=titles[c][1], other_names=set_names.get(c, [])[1:],
                          position=positions.get(c),
                          role=SET_DECL[c].role if c in SET_DECL else None,
                          role_school=SET_DECL[c].school if c in SET_DECL else None,
                          acquire=SET_DECL[c].lines if c in SET_DECL else [],
                          skills=[sdict(s) for s in visible_skills(sorted_skills(c))],
                          buffs=[dict(key=b.key, name=clean(b.name) if b.named() else None,
                                      levels={t: {str(k): v for k, v in d.items()} for t, d in b.levels.items()})
                                 for b in sorted_buffs(c)])
                    for c in shown_sets],
            'neigong': [dict(code=n.code, name=n.title(), school=n.school, school_name=school_label(n.school),
                             text_only=n.text_only, cfg_only=n.cfg_only,
                             obtain=[dict(layers=l, lines=ls, src=s) for l, ls, s in n.obtain],
                             lore=clean(n.lore) if n.lore else None,
                             layers=[list(r) + [buff_level_text(nbuffs, r[2], r[3]) if r[2] else None] for r in n.layers],
                             buffs={b.key: {t: {str(k): v for k, v in d.items()} for t, d in b.levels.items()}
                                    for b in nbuffs.values() if b.code == n.code})
                        for n in ngs.values()],
        }
        with io.open(args.json, 'w', encoding='utf-8') as f:
            json.dump(data, f, ensure_ascii=False, indent=1)

    print('sets=%d skills=%d layer_texts=%d skills_diff=%d buffs=%d neigong=%d ng_layers=%d ng_notext=%d '
          'orphan_buffs=%d unnamed=%d hidden=%d files=%d roles=%d moved=%d cfg_only=%d jianghu=%d' % (
              stats['sets'], stats['skills'], stats['layer_texts'], stats['skills_diff'],
              sum(1 for b in buffs.values() if b.has_text()), stats['neigong'], stats['neigong_layers'],
              stats['neigong_notext'], len(orphan_buffs), len(unnamed), len(hidden), len(files) + len(ng_parts) + 1,
              sum(1 for c in shown_sets if set_role(c)),
              len([c for c in owner if c in shown_sets and c not in JIANGHU_MOVED]),
              sum(1 for n in ngs.values() if n.cfg_only), len(JIANGHU_MOVED)))


if __name__ == '__main__':
    main()
