package config

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// TriggerDef 触发器定义（trigger.xml；官方 stagemodule 管线 StageTrigger 的
// 配置面——源事件 + 条件链 + 行为链 + 单发闸）。词汇与
// internal/eventbus/trigger.go 同名同义；宿主（fssoloworld/trigger.go）把它
// 登记成 StageTrigger。条件 / 行为的 Kind 词汇由宿主定义（config 只认结构）。
//
//	<trigger>
//	  <trigger id="…" source="player:OnReady" once="true" enabled="true" desc="…">
//	    <condition kind="prop" prop="PowerLevel" op=">=" value="10"/>
//	    <behavior kind="mail" op="send" prop="标题" text="正文">
//	      <item id="item_x" num="1"/>
//	    </behavior>
//	  </trigger>
//	</trigger>
type TriggerDef struct {
	ID         string
	Source     string
	Once       bool
	Enabled    bool
	Desc       string
	Conditions []TriggerCondition
	Behaviors  []TriggerBehavior
}

// TriggerCondition 条件（AND；Kind 见宿主词汇）。
type TriggerCondition struct {
	Kind  string
	Prop  string
	Op    string
	Value int32
	Text  string
}

// TriggerItem 行为携带的一件物品。
type TriggerItem struct {
	ID  string
	Num int32
}

// TriggerBehavior 行为（按序执行；Kind 见宿主词汇）。
type TriggerBehavior struct {
	Kind   string
	Op     string
	Prop   string
	Value  int32
	Text   string
	Items  []TriggerItem
	// Deliver 物品发放方式（item give）：auto / bag / mail；空＝auto。
	Deliver string
}

// TriggerDoc trigger.xml 整档（文件序）。
type TriggerDoc struct {
	Triggers []TriggerDef
	// Source 来源描述（路径 / "embedded"）；ParseTrigger 不填。
	Source string
}

type xmlTriggerDoc struct {
	Triggers []xmlTrigger `xml:"trigger"`
}

type xmlTrigger struct {
	ID         string         `xml:"id,attr"`
	Source     string         `xml:"source,attr"`
	Once       string         `xml:"once,attr"`
	Enabled    string         `xml:"enabled,attr"`
	Desc       string         `xml:"desc,attr"`
	Conditions []xmlCondition `xml:"condition"`
	Behaviors  []xmlBehavior  `xml:"behavior"`
}

type xmlCondition struct {
	Kind  string `xml:"kind,attr"`
	Prop  string `xml:"prop,attr"`
	Op    string `xml:"op,attr"`
	Value string `xml:"value,attr"`
	Text  string `xml:"text,attr"`
}

type xmlBehavior struct {
	Kind    string    `xml:"kind,attr"`
	Op      string    `xml:"op,attr"`
	Prop    string    `xml:"prop,attr"`
	Value   string    `xml:"value,attr"`
	Text    string    `xml:"text,attr"`
	Deliver string    `xml:"deliver,attr"`
	Items   []xmlItem `xml:"item"`
}

type xmlItem struct {
	ID  string `xml:"id,attr"`
	Num string `xml:"num,attr"`
}

// LoadTrigger 读并解析 trigger.xml（UTF-8/GBK 自适应）。
func LoadTrigger(path string) (*TriggerDoc, error) {
	raw, err := res.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := ParseTrigger(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	doc.Source = path
	return doc, nil
}

// ParseTrigger 解析 trigger.xml 文档。缺省：once=true（每玩家一次）、
// enabled=true、item num=1。id 空 / 重复、source 空、kind 空、value 非整数
// 都是错误（整档拒收——宿主回落内嵌缺省并记日志）。
func ParseTrigger(raw []byte) (*TriggerDoc, error) {
	utf8, err := toUTF8(raw)
	if err != nil {
		return nil, fmt.Errorf("trigger.xml: GBK 转码失败: %w", err)
	}
	var xo xmlTriggerDoc
	dec := xml.NewDecoder(bytes.NewReader(utf8))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) { return input, nil }
	if err := dec.Decode(&xo); err != nil {
		return nil, fmt.Errorf("trigger.xml: %w", err)
	}
	doc := &TriggerDoc{}
	seen := map[string]bool{}
	for i, xt := range xo.Triggers {
		id := strings.TrimSpace(xt.ID)
		if id == "" {
			return nil, fmt.Errorf("trigger.xml: 第 %d 个触发器没有 id", i+1)
		}
		if seen[id] {
			return nil, fmt.Errorf("trigger.xml: 触发器 %s 重复", id)
		}
		seen[id] = true
		def := TriggerDef{
			ID: id, Source: strings.TrimSpace(xt.Source), Desc: strings.TrimSpace(xt.Desc),
			Once: attrTrue(xt.Once, true), Enabled: attrTrue(xt.Enabled, true),
		}
		if def.Source == "" {
			return nil, fmt.Errorf("trigger.xml: 触发器 %s 没有 source", id)
		}
		for j, xc := range xt.Conditions {
			c := TriggerCondition{
				Kind: strings.TrimSpace(xc.Kind), Prop: strings.TrimSpace(xc.Prop),
				Op: strings.TrimSpace(xc.Op), Text: strings.TrimSpace(xc.Text),
			}
			if c.Kind == "" {
				return nil, fmt.Errorf("trigger.xml: %s 第 %d 个条件没有 kind", id, j+1)
			}
			// op 写错（如 "=>"）不会报错、只会让条件永远不满足——装载期就拒。
			if c.Op != "" && !triggerOps[c.Op] {
				return nil, fmt.Errorf("trigger.xml: %s 条件 %s.%s: 不认识的 op %q（= == != > >= < <=）", id, c.Kind, c.Prop, c.Op)
			}
			if c.Value, err = attrInt(xc.Value); err != nil {
				return nil, fmt.Errorf("trigger.xml: %s 条件 %s.%s: %w", id, c.Kind, c.Prop, err)
			}
			def.Conditions = append(def.Conditions, c)
		}
		for j, xb := range xt.Behaviors {
			b := TriggerBehavior{
				Kind: strings.TrimSpace(xb.Kind), Op: strings.TrimSpace(xb.Op),
				Prop: strings.TrimSpace(xb.Prop), Text: strings.TrimSpace(xb.Text),
			}
			if b.Kind == "" {
				return nil, fmt.Errorf("trigger.xml: %s 第 %d 个行为没有 kind", id, j+1)
			}
			if b.Value, err = attrInt(xb.Value); err != nil {
				return nil, fmt.Errorf("trigger.xml: %s 行为 %s.%s: %w", id, b.Kind, b.Op, err)
			}
			// deliver 只对 item 有意义：写错值装载期就拒（否则静默按 auto 发）。
			b.Deliver = strings.ToLower(strings.TrimSpace(xb.Deliver))
			if b.Deliver != "" && !triggerDelivers[b.Deliver] {
				return nil, fmt.Errorf("trigger.xml: %s 行为 %s.%s: 不认识的 deliver %q（auto / bag / mail）", id, b.Kind, b.Op, b.Deliver)
			}
			for k, xi := range xb.Items {
				item := TriggerItem{ID: strings.TrimSpace(xi.ID), Num: 1}
				if item.ID == "" {
					return nil, fmt.Errorf("trigger.xml: %s 行为 %s 第 %d 件物品没有 id", id, b.Kind, k+1)
				}
				if item.Num, err = attrInt(xi.Num); err != nil || item.Num < 0 {
					if err == nil {
						err = fmt.Errorf("件数不能为负")
					}
					return nil, fmt.Errorf("trigger.xml: %s 物品 %s: %w", id, item.ID, err)
				}
				if item.Num == 0 {
					item.Num = 1
				}
				b.Items = append(b.Items, item)
			}
			def.Behaviors = append(def.Behaviors, b)
		}
		doc.Triggers = append(doc.Triggers, def)
	}
	return doc, nil
}

// triggerOps 条件比较符词汇（宿主 condCompare 同一套）。
var triggerOps = map[string]bool{"=": true, "==": true, "!=": true, ">": true, ">=": true, "<": true, "<=": true}

// triggerDelivers item give 的发放方式词汇。
var triggerDelivers = map[string]bool{"auto": true, "bag": true, "mail": true}

// attrTrue 布尔属性："false"/"0"/"no" 为假，其余（含缺省）取 def。
func attrTrue(v string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "0", "no", "off":
		return false
	}
	return def
}

// attrInt 整数属性：空串 0；非整数报错。
func attrInt(v string) (int32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q 不是 32 位整数", v)
	}
	return int32(n), nil
}
