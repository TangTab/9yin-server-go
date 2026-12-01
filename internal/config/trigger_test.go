package config

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const triggerSample = `<?xml version="1.0" encoding="utf-8"?>
<trigger>
  <!-- 学江湖内功（非坐忘功）→ 开阴跷/阳跷 -->
  <trigger id="qiao_on_jianghu" source="player:OnLearnNeiGong" desc="学江湖内功开跷脉">
    <condition kind="book" text="family=ng_jh,id!=ng_jh_001"/>
    <behavior kind="jingmai" op="open" text="jm_yinqiao,jm_yangqiao"/>
  </trigger>
  <trigger id="qiao_backfill" source="player:OnReady | player:OnEntry" once="false" desc="存量档补开">
    <condition kind="learned" text="family=ng_jh,id!=ng_jh_001"/>
    <behavior kind="jingmai" op="open" text="jm_yinqiao,jm_yangqiao"/>
  </trigger>
  <trigger id="points_100" source="player:OnNeiGongPointsChanged|player:OnReady">
    <condition kind="arg" prop="points" op="&gt;=" value="100"/>
    <condition kind="prop" prop="PowerLevel" op="&gt;=" value="10"/>
    <condition kind="rule" prop="107318"/>
    <behavior kind="mail" op="send" prop="内功小有所成" text="百尺竿头">
      <item id="item_a" num="2"/>
      <item id="item_b"/>
    </behavior>
    <behavior kind="item" op="give"><item id="item_c" num="3"/></behavior>
    <behavior kind="common" op="add" prop="money" value="500"/>
  </trigger>
  <trigger id="disabled_one" source="player:OnReady" enabled="false">
    <behavior kind="item" op="give"><item id="item_d"/></behavior>
  </trigger>
</trigger>`

func TestParseTrigger(t *testing.T) {
	doc, err := ParseTrigger([]byte(triggerSample))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Triggers) != 4 {
		t.Fatalf("触发器数 = %d，want 4", len(doc.Triggers))
	}
	qiao := doc.Triggers[0]
	if qiao.ID != "qiao_on_jianghu" || qiao.Source != "player:OnLearnNeiGong" || !qiao.Once || !qiao.Enabled ||
		qiao.Desc != "学江湖内功开跷脉" || len(qiao.Conditions) != 1 || len(qiao.Behaviors) != 1 {
		t.Fatalf("qiao_on_jianghu 解析错位：%+v", qiao)
	}
	if c := qiao.Conditions[0]; c.Kind != "book" || c.Text != "family=ng_jh,id!=ng_jh_001" || c.Prop != "" || c.Value != 0 {
		t.Fatalf("book 条件 = %+v", c)
	}
	if b := qiao.Behaviors[0]; b.Kind != "jingmai" || b.Op != "open" || b.Text != "jm_yinqiao,jm_yangqiao" || len(b.Items) != 0 {
		t.Fatalf("jingmai 行为 = %+v", b)
	}
	// once="false"；source 两侧空白裁掉、内部的 " | " 原样留给 SourceMatches。
	back := doc.Triggers[1]
	if back.Once || back.Source != "player:OnReady | player:OnEntry" || back.Conditions[0].Kind != "learned" {
		t.Fatalf("qiao_backfill = %+v", back)
	}
	// 多条件 / 多行为 / 物品清单（num 缺省 1）/ value / desc 缺省。
	points := doc.Triggers[2]
	if !points.Once || !points.Enabled || points.Desc != "" || len(points.Conditions) != 3 || len(points.Behaviors) != 3 {
		t.Fatalf("points_100 = %+v", points)
	}
	if c := points.Conditions[0]; c.Kind != "arg" || c.Prop != "points" || c.Op != ">=" || c.Value != 100 {
		t.Fatalf("arg 条件 = %+v（&gt; 应解回 >）", c)
	}
	if c := points.Conditions[2]; c.Kind != "rule" || c.Prop != "107318" || c.Op != "" {
		t.Fatalf("rule 条件 = %+v", c)
	}
	mail := points.Behaviors[0]
	if mail.Kind != "mail" || mail.Prop != "内功小有所成" || mail.Text != "百尺竿头" ||
		len(mail.Items) != 2 || mail.Items[0] != (TriggerItem{ID: "item_a", Num: 2}) || mail.Items[1] != (TriggerItem{ID: "item_b", Num: 1}) {
		t.Fatalf("mail 行为 = %+v items=%+v", mail, mail.Items)
	}
	if give := points.Behaviors[1]; give.Kind != "item" || len(give.Items) != 1 || give.Items[0].Num != 3 {
		t.Fatalf("item 行为 = %+v", give)
	}
	if add := points.Behaviors[2]; add.Kind != "common" || add.Op != "add" || add.Prop != "money" || add.Value != 500 {
		t.Fatalf("common 行为 = %+v", add)
	}
	if off := doc.Triggers[3]; off.Enabled || !off.Once {
		t.Fatalf("enabled=false 应关：%+v", off)
	}
}

func TestParseTriggerGBK(t *testing.T) {
	// 部署根的手写配置多半是 GBK：按 toUTF8 自适应解回。
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(
		`<trigger><trigger id="g" source="player:OnReady"><behavior kind="mail" op="send" prop="欢迎" text="初入江湖"/></trigger></trigger>`))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParseTrigger(gbk)
	if err != nil {
		t.Fatal(err)
	}
	if b := doc.Triggers[0].Behaviors[0]; b.Prop != "欢迎" || b.Text != "初入江湖" {
		t.Fatalf("GBK 解码错位：%+v", b)
	}
}

func TestParseTriggerErrors(t *testing.T) {
	cases := map[string]string{
		"没有 id":     `<trigger><trigger source="player:OnReady"/></trigger>`,
		"重复 id":     `<trigger><trigger id="a" source="player:OnReady"/><trigger id="a" source="player:OnReady"/></trigger>`,
		"没有 source": `<trigger><trigger id="a"/></trigger>`,
		"条件没有 kind": `<trigger><trigger id="a" source="player:OnReady"><condition prop="x"/></trigger></trigger>`,
		"行为没有 kind": `<trigger><trigger id="a" source="player:OnReady"><behavior op="add"/></trigger></trigger>`,
		"value 非整数": `<trigger><trigger id="a" source="player:OnReady"><condition kind="prop" prop="x" value="ten"/></trigger></trigger>`,
		"物品没有 id":   `<trigger><trigger id="a" source="player:OnReady"><behavior kind="item"><item num="1"/></behavior></trigger></trigger>`,
		"物品件数为负":    `<trigger><trigger id="a" source="player:OnReady"><behavior kind="item"><item id="i" num="-1"/></behavior></trigger></trigger>`,
		"op 写错":     `<trigger><trigger id="a" source="player:OnReady"><condition kind="prop" prop="x" op="=>"/></trigger></trigger>`,
		"不是 XML":    `<trigger><trigger id="a"`,
	}
	for name, raw := range cases {
		if _, err := ParseTrigger([]byte(raw)); err == nil || !strings.Contains(err.Error(), "trigger.xml") {
			t.Errorf("%s：应报带 trigger.xml 前缀的错，got %v", name, err)
		}
	}
	// 空档合法（没有触发器）。
	doc, err := ParseTrigger([]byte(`<trigger></trigger>`))
	if err != nil || len(doc.Triggers) != 0 {
		t.Fatalf("空档应解析为 0 个触发器：%v %+v", err, doc)
	}
}
