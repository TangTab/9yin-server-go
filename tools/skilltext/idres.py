# -*- coding: utf-8 -*-
"""idres 文本表与相关配置的只读加载工具（extract_skill_text.py 用）。

idres = UTF-8(可带 BOM) 的 key=value 行，CRLF 换行；ini/xml 多为 UTF-8，少数 ini 是 GBK。
"""
import io
import os
import re
import xml.etree.ElementTree as ET
from collections import OrderedDict

RES_DIR = r'E:\Game\9yin\9yin-server-go2\Res'


def load_idres(path):
    """读成有序 dict。重复键以首次出现为准，返回 (dict, 重复键数)。"""
    d = OrderedDict()
    dup = 0
    with io.open(path, 'r', encoding='utf-8-sig', errors='replace') as f:
        for line in f:
            line = line.rstrip('\r\n')
            if not line or line.startswith('//') or '=' not in line:
                continue
            k, v = line.split('=', 1)
            if k in d:
                dup += 1
                continue
            d[k] = v
    return d, dup


class Tables(object):
    """四张文本表：skill / buff / desc / ui，外加两样可选的：

    name      stringname.idres：名称表。键名就是套路代码的键（CS_jh_jyjf，也有小写的 cs_jh_dgjj）是套路全名
    desc_more desc2.idres + desc3.idres：数据更新后从 desc 里拆出来的补充表（套路定位、套路属性在这里）
    可选表缺文件时不报错，记在 self.missing 里。
    """

    def __init__(self, text_dir):
        self.skill, d1 = load_idres(os.path.join(text_dir, 'string_skill_desc.idres'))
        self.buff, d2 = load_idres(os.path.join(text_dir, 'string_buff_desc.idres'))
        self.desc, d3 = load_idres(os.path.join(text_dir, 'desc.idres'))
        self.ui, d4 = load_idres(os.path.join(text_dir, 'interface.idres'))
        self.dups = {'skill': d1, 'buff': d2, 'desc': d3, 'ui': d4}
        self.missing = []
        self.name, _ = self._optional(text_dir, 'stringname.idres')
        self.desc_more = OrderedDict()
        for fn in ('desc2.idres', 'desc3.idres'):
            d, _ = self._optional(text_dir, fn)
            for k, v in d.items():            # 两张表都有的键以 desc2 为准
                self.desc_more.setdefault(k, v)

    def _optional(self, text_dir, fn):
        p = os.path.join(text_dir, fn)
        if not os.path.exists(p):
            self.missing.append(fn)
            return OrderedDict(), 0
        return load_idres(p)

    def get(self, key):
        for t in (self.skill, self.buff, self.desc, self.ui):
            if key in t:
                return t[key]
        return None

    def name_of(self, code):
        """名称表里键名就是这个代码的值（大小写不一分两种写法）；没有返回 None。"""
        if not self.name:
            return None
        v = self.name.get(code)
        return v if v is not None else self.name.get(code.lower())


# ---------- 富文本清洗 ----------

_LINK_A = re.compile(r'<a\s+[^>]*>|</a>', re.I)
_BR = re.compile(r'<br\s*/?>', re.I)
_FONT = re.compile(r'<font[^>]*>(.*?)</font>', re.I | re.S)
_TAG = re.compile(r'</?[a-zA-Z][^>]*>')
_WS = re.compile(r'[ \t\u3000]+')


def clean(v, table=False):
    """客户端富文本 → Markdown 纯文本。

    <font> 包裹的内容在原表里是彩色强调（状态名、红字特效说明），统一转成 **粗体**；
    <br> 转成换行；table=True 时（要放进 Markdown 表格单元格）换行写成 <br> 并转义竖线。
    占位符 {@N:伤害包} 原样保留。
    """
    if not v:
        return ''
    s = _LINK_A.sub('', v)
    s = _BR.sub('\n', s)

    def _bold(m):
        inner = m.group(1)
        return inner if not inner.strip() else '**' + inner + '**'

    s = _FONT.sub(_bold, s)
    s = _TAG.sub('', s)
    s = (s.replace('&nbsp;', ' ').replace('&lt;', '<').replace('&gt;', '>')
         .replace('&quot;', '"').replace('&amp;', '&'))
    lines = [_WS.sub(' ', ln).strip() for ln in s.split('\n')]
    # 去掉空行，合并连续换行
    lines = [ln for ln in lines if ln]
    s = '\n'.join(lines)
    if table:
        s = s.replace('|', '\\|').replace('\n', '<br>')
    return s


def norm(v):
    """用于比较两层文本是否相同：清洗 + 去掉全部空白 + 去掉粗体标记。"""
    return re.sub(r'[\s*]+', '', clean(v))


_IDENT = re.compile(r'^[A-Za-z_][A-Za-z0-9_]*$')


def is_placeholder(key, v):
    """未本地化的占位：值为空、等于键名本身，或整个值就是一个标识符（如 desc_buf_xxx_1_0）。"""
    if v is None:
        return True
    v = v.strip()
    return (not v) or v == key or bool(_IDENT.match(v))


# ---------- ini / xml 配置 ----------

def read_text_any(path):
    """UTF-8 优先，失败回退 GBK。"""
    with open(path, 'rb') as f:
        raw = f.read()
    for enc in ('utf-8-sig', 'gbk'):
        try:
            return raw.decode(enc)
        except UnicodeDecodeError:
            continue
    return raw.decode('gbk', errors='replace')


def load_ini(path):
    """ini → {节名: {键: 值}}；同名键重复时收集为列表。"""
    d = {}
    cur = None
    for line in read_text_any(path).splitlines():
        line = line.strip()
        if not line or line.startswith(';') or line.startswith('//'):
            continue
        m = re.match(r'^\[(.*)\]$', line)
        if m:
            cur = m.group(1)
            d.setdefault(cur, OrderedDict())
            continue
        if '=' in line and cur is not None:
            k, v = line.split('=', 1)
            d[cur][k.strip()] = v.strip()
    return d


def load_xml_props(path, id_regex, attrs):
    """遍历 xml 的 <Property>，返回 [attr dict]（只收 ID 匹配的）。不存在则返回 []。"""
    if not os.path.exists(path):
        return []
    rx = re.compile(id_regex)
    out = []
    try:
        for ev, el in ET.iterparse(path, events=('end',)):
            if el.tag != 'Property':
                continue
            d = el.attrib
            if rx.search(d.get('ID', '')):
                out.append(dict((k, d.get(k, '')) for k in attrs))
            el.clear()
    except ET.ParseError:
        pass
    return out
