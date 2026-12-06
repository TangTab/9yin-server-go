# -*- coding:utf-8 -*-
"""skill_pack_fill.py —— 招式族礼包逐域定稿（2026-12-05 用户裁决；同日审查按 desc 文案
与物品字段订正了选件口径）。

对象：「名字域专属判招式、报告 unresolved、box_contents 无清单」的开包族箱。

  规格 ← 箱名（ini 名＝客户端显示名；解不出层/篇时依次试报告名、desc 文案）
  武学件族 ← 三条桥：秘籍件（ItemType 20「X秘籍」）/ 节名内嵌 base（box_book_…）/
             节名缩写唯一命中页族（box_jinwu_cjhyy_001 → book_CS_jh_cjhyy）
  每招各 1 件：

    规格            → 件
    X篇             族里有档位书 → 该档书全招；没有档位书的古谱老族 → 页常量
                    （入门=第 1-2 页、进阶=第 3 页、中阶=第 9 页；huodong_lzs 先例）
    第N层 / a-b层   逐层并集：有第 N 页给页；1-3 层没页 → 入门书、4-6 → 进阶书、
                    7-8 → 中阶书（每种书只给一次）
    残卷            cjbook 残卷件（名字带（K）则 ×K）
    无层无篇        不填

  层带依据＝物品字段（tool_item.ini）：页 0N 的 SkillMaxLevel＝N（全表一致）；
  档位书入门/进阶/中阶＝3/6/8。desc 实证：「载着全套惊鸿刀法的入门篇」＝入门书全招
  （不是第 1 页）、「惊鸿刀法第一层全招式武学书页」＝第 1 页。

解不了的（武学无件族 / 名字解不出 / 无规格 / 与报告名的武学对不上 / 选出的件里同一招
同一角色给了两件）不改不填，出到 -list 清单留用户裁决。

产物 tools/boxgen/overrides_skill.xml（独立生成文件；boxgen merged_overrides 与人工表
合并、人工胜）。重跑幂等：自己上一版里的箱不因「box_contents 里已有」被当成已配置。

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

# 档位书：SkillMaxLevel 上限 → 档（入门书 3 / 进阶书 6 / 中阶书 8）。
BAND_OF_LEVEL = ((3, "入门"), (6, "进阶"), (8, "中阶"))
# 后缀优先（一部分族的书没写 SkillMaxLevel）：_rm/_1st=入门、_jj/_2nd=进阶、_zj/_3rd=中阶
# （名字实证：无双碎魂 入门 / 鉴影分光（入门篇）/ 兵无常势(进阶篇)）。
GRADE_BOOK_SUFFIX = {"rm": "入门", "jj": "进阶", "zj": "中阶", "1st": "入门", "2nd": "进阶", "3rd": "中阶"}
# 没有档位书的古谱老族（页只有 1/2/3/9-12）：篇 → 页。
GRADE_PAGES = {"入门": (1, 2), "进阶": (3,), "中阶": (9,), "高阶": (10,), "精研": (11, 12)}
# 件族成员：base＋两位招序号＋尾段（页位件尾段＝两位页号；档位书尾段＝_rm/_1st… 或没有）
MEMBER = re.compile(r"^(?P<base>.+?\D)(?P<move>\d{2})(?P<tail>.*)$")

# 节名内嵌 base：box_book_CS_jh_jhsyd_004 / …_1012 / …_rm / …_jj / …_zj → book_CS_jh_jhsyd
EMBED_BASE = re.compile(r"^box_(book_[A-Za-z0-9_]+?)_(?:\d{1,4}|rm|jj|zj|cq|3rd)(?:_a)?$", re.I)
# 节名缩写桥的分词停用词（活动前缀不是武学缩写）。
STOP_TOKENS = {"box", "book", "item", "new", "gift", "sell",
               "huodong", "wnhd", "jinwu", "senluo", "jjgg", "shp"}
# 武学名 → 件族 base 必含的分段：缩写不是拼音首字母、又没有秘籍件当桥的族。证据＝同族箱
# 「名 ↔ 节名」成对出现 40 多箱（Box_Yanm_hyjf_lv07「雪斋剑法7」、box_drop_hyjf_rm
# 「雪斋剑法1至3层武学包」…），招式名也在这个族的节上（惊雪无常 / 锋霜影雪 / 漫天风雪）。
# 光写 hyjf 会同时命中昆仑的两族（book_CS_kl_hyjf / book_CS_kl_tyhg_hyjf），要带上门类段 jh。
# 流云剑法：武技书「武技书·断雨残云【流云剑法】」的招式名都在 jh 族（wd 那族是两仪剑法）。
ART_ALIAS = {"雪斋剑法": ("jh", "hyjf"), "流云剑法": ("jh", "lyjf")}

NAME_PATTERNS = [
    # 惊鸿刀法第一层全招式礼包 / 镜花水月刀9层全招式礼盒 / 镜花水月刀10-12层全招式礼包
    re.compile(r"^(?P<art>.+?)第?(?P<a>%s)(?:[-—到至](?P<b>%s))?层全?招式?礼(?:包|盒)$" % (NUM, NUM)),
    # 天志谱入门全招式礼包 / 永字八法入门篇全招式礼包
    re.compile(r"^(?P<art>.+?)(?P<grade>入门|进阶|中阶|高阶|精研)篇?全?招式?礼(?:包|盒)$"),
    # 回弓射犬(古谱)残卷礼包 / X残卷礼包（2）
    re.compile(r"^(?P<art>.+?)(?:古谱)?残卷(?:[（(]\d+[)）])?礼(?:包|盒)(?:[（(](?P<multi>\d+)[)）])?$"),
    # 青筠剑意门全招式礼包（有武学名、无层无篇）
    re.compile(r"^(?P<art>.+?)(?:全招式|招式|书页)礼(?:包|盒)$"),
    # 刘云剑法礼包 / 炎阳刀法礼盒
    re.compile(r"^(?P<art>.+?)礼(?:包|盒)$"),
    # 括注族：魅影剑法礼包（1-10层）/ 捻花功古谱礼包（入门篇）/
    # 15年88版本礼包（金蛇剑法）（1到3）/ 吉祥福袋武学奖励（断情七绝）
    re.compile(r"^(?P<pre>.+?)(?:[（(](?P<p1>[^（）()]+)[)）])?[（(](?P<p2>[^（）()]+)[)）]$"),
]
BRACKET = NAME_PATTERNS[5]
SPEC_RE = re.compile(r"^(?P<a>%s)(?:[-—到至](?P<b>%s))?层?$" % (NUM, NUM))
GRADE_WORD = re.compile(r"^(入门|进阶|中阶|高阶|精研)篇?$")
INNER = re.compile(r"^(?P<art>.+?)(?P<a>%s)(?:[-—到至](?P<b>%s))?层?$" % (NUM, NUM))
QUOTED = re.compile(r'^["“](?P<art>[^"”]+)["”]')  # "求败棍法"礼盒 / “炎阳刀”礼盒（两代数据的引号写法不同）
QUOTES = str.maketrans("", "", '"“”')
TAIL_BRACKET = re.compile(r"[（(]([^（）()]+)[)）]\s*$")
# 报告名里的武学名：层 / 篇 / 包字 / 括注之前的那段（「九思篆第1层」「浮光引入门全招式宝箱」）。
ART_CUT = re.compile(r"第?%s层|入门|进阶|中阶|高阶|精研|礼(?:包|盒)|宝箱|[（(]" % NUM)

# desc 文案（boxgen_report.tsv 的 note 列）里的规格。层区间有两种语序：「浮光引1至3层全招式
# 武学书页」（武学名在前）和「11-12层流云剑法武学」（层数在前）——pre / rest 各取一边当武学名。
DESC_PATTERNS = [
    re.compile(r"^(?P<pre>.*?)第?(?P<a>%s)(?:至|到|[-—])(?P<b>%s)层(?P<rest>.*)$" % (NUM, NUM)),
    re.compile(r"^(?P<pre>.*?)第(?P<a>%s)层(?P<rest>.*)$" % NUM),
    re.compile(r"载着全套(?P<art>.+?)的(?P<grade>入门|进阶|中阶|高阶|精研)篇"),
    re.compile(r"^(?P<art>.+?)(?P<grade>入门|进阶|中阶|高阶|精研)篇?"),  # 天志谱入门全招式…
]
DESC_TAIL = re.compile(r"(?:全招式|武学|书页|书卷|礼包|礼盒|宝箱|书)$")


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


def _spec_of(text):
    """纯规格串（1-10层 / 入门篇 / 3）→ (kind, spec)；不是规格 → None。"""
    g = GRADE_WORD.match(text)
    if g:
        return "grade", g.group(1)
    m = SPEC_RE.match(text)
    return _span(m.group("a"), m.group("b")) if m else None


def _pre_art(pre):
    """括注前缀剥礼包/礼盒/古谱尾巴 → 武学名。"""
    return re.sub(r"古谱?$", "", re.sub(r"(礼(?:包|盒))+$", "", pre)).strip()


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
    if not m:
        return None, None, None
    p1, p2, pre = m.group("p1"), m.group("p2"), m.group("pre") or ""
    sp = _spec_of(p2)
    if sp:  # 末括注是规格：武学名取前一括注（金蛇剑法）或前缀（捻花功古谱礼包）
        return _pre_art(p1 or pre), sp[0], sp[1]
    if "残卷" in pre:  # 古谱残卷礼包（本身绑定）：括注是注记不是武学名
        return (re.sub(r"(?:古谱)?残卷礼(?:包|盒)$", "", pre).strip() or "古谱"), "canjuan", 1
    im = INNER.match(p2)  # 括注里「武学名＋层数」：金蛇剑法一层 / 雪斋剑法11-12
    if im and im.group("art").strip():
        kind, spec = _span(im.group("a"), im.group("b"))
        return im.group("art").strip(), kind, spec
    return p2.strip(), "bare", None  # 括注整段是武学名（断情七绝）或注记（酒和招式都绑定）


def parse_desc(text):
    """desc 文案 → (武学名或 None, kind, spec)；没有规格 → None。"""
    for pat in DESC_PATTERNS:
        m = pat.search(text)
        if not m:
            continue
        g = m.groupdict()
        if g.get("a"):
            kind, spec = _span(g["a"], g.get("b"))
            art = g.get("pre", "").strip() or DESC_TAIL.sub("", g.get("rest", "")).strip()
            return art or None, kind, spec
        return g["art"].strip(), "grade", g["grade"]
    return None


def same_art(a, b):
    """两个写法指同一门武学（引号写法不计）：相同；或有二字公共前缀（九思录 / 九思篆、
    青筠剑意门 / 青筠剑意）；或同长只差一个字（刘云剑法 / 流云剑法 的误写）。"""
    a, b = (a or "").translate(QUOTES).strip(), (b or "").translate(QUOTES).strip()
    if not a or not b:
        return False
    if a == b or len(os.path.commonprefix([a, b])) >= 2:
        return True
    return len(a) == len(b) and sum(x != y for x, y in zip(a, b)) <= 1


def report_art(report_name):
    """报告名里的武学名（箱名解不出时按「层 / 篇 / 包字 / 括注之前」切；引号写法不计）。"""
    parsed = parse_name(report_name)
    return (parsed[0] or ART_CUT.split(report_name, 1)[0].strip()).translate(QUOTES).strip()


def resolve_spec(name, report_name="", desc=""):
    """→ ((武学名, kind, spec, 规格出处), "") 或 (None, 不填的原因)。

    箱名（ini 名＝客户端显示名）解出层/篇就用它；报告名是另一代数据的名字，武学与
    箱名对不上就不填。箱名只有武学名时依次试报告名、desc；都没有规格 → 不填。
    """
    art, kind, spec = parse_name(name)
    alt = report_art(report_name) if report_name and report_name != name else ""
    conflict = "与报告名的武学对不上（%s / %s）" % (art, alt) if art and alt and not same_art(art, alt) else ""
    if kind in SPECIFIC:
        if conflict:
            return None, conflict
        # 箱名写单层、同一节的报告名写区间且区间顶就是这一层（「四至六层」→「6」，四个节都这样
        # 缩写）：同一件商品的短标签，按区间给。
        parsed = parse_name(report_name) if report_name and report_name != name else None
        if kind == "layer" and parsed and same_art(art, parsed[0]) and parsed[1] == "range" and parsed[2][1] == spec[0]:
            return (art, "range", parsed[2], "箱名单层＝报告名区间顶"), ""
        return (art, kind, spec, "箱名"), ""
    mismatch = ""
    for label, text, parse in (("报告名", report_name, parse_name), ("desc", desc, parse_desc)):
        if not text or text == name:
            continue
        parsed = parse(text)
        if not parsed or parsed[1] not in SPECIFIC:
            continue
        a, k, sp = parsed
        # 报告名 / desc 里的武学要和箱名对得上（同一门武学的不同写法才算）；对不上就不拿它的规格
        if a and art and not same_art(art, a):
            mismatch = mismatch or "%s的武学对不上（%s / %s）" % (label, art, a)
            continue
        return (a or art, k, sp, label), ""
    why = conflict or mismatch
    if kind == "bare":
        return None, "无层/篇规格" + ("（%s）" % why if why else "")
    return None, "名字解析不了" + ("（%s）" % why if why else "")


def grade_of_level(level):
    """层数落在哪个档位书的层带（1-3 入门 / 4-6 进阶 / 7-8 中阶）；9 层以上只有页。"""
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


def build_indexes(items):
    """→ (book, canjuan, fams)。

    book：武学名 → 秘籍件节（ItemType 20，Name「X秘籍」）；canjuan：武学名 → 残卷件节。
    fams：件族 base（小写）→ {"pages": [(招序号, 页, 节)], "books": {档: [节]}}。族＝同一
    base＋两位招序号：页＝SkillPage 且节尾是「招序号＋两位页号」；档位书＝SkillBook，档
    先看后缀、没后缀看 SkillMaxLevel 落的层带（book_CS_jh_qyzf0101「兵无常势01」＝3 → 入门）。
    """
    book, canjuan, fams = {}, {}, {}
    for sec, kv in items.items():
        nm = kv.get("Name", "")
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
        if script == "SkillPage":
            if len(tail) == 2 and tail.isdigit():
                fam["pages"].append((move, int(tail), sec))
            continue
        grade = GRADE_BOOK_SUFFIX.get(tail.lstrip("_").lower())
        if grade is None and kv.get("SkillMaxLevel", "").isdigit():
            grade = grade_of_level(int(kv["SkillMaxLevel"])) if int(kv["SkillMaxLevel"]) > 0 else None
        if grade:
            fam["books"].setdefault(grade, []).append(sec)
    return book, canjuan, fams


def token_base(sec, fams):
    """节名缩写 → 唯一命中的族（box_jinwu_cjhyy_001 → book_CS_jh_cjhyy）：节名按非字母
    数字切词，词（≥3 位、非停用词）须整段等于族 base 的某一段，且只命中一个族。"""
    for t in re.split(r"[^A-Za-z0-9]+", sec):
        if len(t) < 3 or t.isdigit() or t.lower() in STOP_TOKENS:
            continue
        hits = sorted(b for b in fams if t.lower() in b.split("_"))
        if len(hits) == 1:
            return hits[0]
    return None


def find_base(sec, art, book, fams):
    """武学件族：秘籍件 → 节名内嵌 base → 节名缩写 → 武学名别名表。→ (base, 桥) 或 (None, "")。"""
    b = book.get(art) or book.get(art + "（古谱）")
    if b and b.lower() in fams:
        return b.lower(), "秘籍件"
    m = EMBED_BASE.match(sec)
    if m and m.group(1).lower() in fams:
        return m.group(1).lower(), "节名内嵌"
    b = token_base(sec, fams)
    if b:
        return b, "节名缩写"
    toks = ART_ALIAS.get(art)
    hits = sorted(b for b in fams if toks and set(toks) <= set(b.split("_")))
    return (hits[0], "武学名别名") if len(hits) == 1 else (None, "")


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


def collect_todo(named, status, contents, own, human):
    """待定箱：开包族、名字域专属判招式、报告未解析、box_contents 无清单、人工表没写。

    own（本生成器上一版的箱）既不算「box_contents 已有」，也不把报告回显的
    fixed/override 当已解析——否则拼接 / 全量重建之后重跑会把自己的产物全判成已配置。
    """
    todo = []
    for sec, (name, script) in named.items():
        if script not in df.OPEN_SCRIPTS:
            continue
        low = sec.lower()
        st = status.get(low, "")
        if low in human or (st.startswith(("fixed/", "rule/")) and not (low in own and st == "fixed/override")):
            continue
        if low in contents and low not in own:
            continue
        if df.domain_tag(sec, name) != "招式":
            continue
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
           "     箱名（ini 名＝客户端显示名）→ 层/篇规格 → 武学件族，每招各 1 件：",
           "     X篇＝该档档位书全招（没档位书的古谱老族给页）；第N层＝第N页，",
           "     1-3/4-6/7-8 层没页落入门/进阶/中阶书；无层无篇不填。",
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
    ap.add_argument("-root", required=True, help="数据根（读 share/item/tool_item.ini）")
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
    book, canjuan, fams = build_indexes(load_items(args.root))
    todo = collect_todo(named, status, contents, own, human)

    done, nolist = [], []
    for sec in todo:
        name = named[sec][0]
        report_name, desc = report.get(sec.lower(), ("", ""))
        spec, why = resolve_spec(name, report_name, desc)
        if spec:
            rows, info = resolve(sec, spec[0], spec[1], spec[2], book, canjuan, fams)
            if rows:
                done.append((sec, name, rows, "规格←%s｜%s" % (spec[3], info)))
            else:
                why = info
        if not spec or why:
            nolist.append((sec, name, why))

    write_atomic(args.out, render(done))
    if args.blocks:
        write_atomic(args.blocks, blocks_text(done))
    if args.list:
        with io.open(args.list, "w", encoding="utf-8") as f:
            f.write("节\t名\t原因\n")
            for sec, name, why in nolist:
                f.write("%s\t%s\t%s\n" % (sec, name, why))

    print("招式族待定 %d：定稿 %d 箱 %d 行；无数据 %d" % (
        len(todo), len(done), sum(len(r) for _, _, r, _ in done), len(nolist)))
    reasons = {}
    for _, _, why in nolist:
        key = why.split("（")[0]
        reasons[key] = reasons.get(key, 0) + 1
    print("无数据原因:", reasons)


if __name__ == "__main__":
    main()
