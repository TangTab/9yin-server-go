// expr.go 值位表达式。proppack 里约一千行的值不是常量，而是按当前属性值
// 动态计算的算式：
//
//	r=,MasDefAdd,MasDef$+MasDefAdd$*0.005,0    包注释「阳防御提升 0.5%」
//	r=,StrAdd,Str$+StrAdd$*0.02,0              包注释「全属性加 2%」
//	r=,StrAdd,1$-1$-Str$-StrAdd$*0.5,0         包注释「臂力减少 50%」
//
// 语法：操作数是属性名或数字，规范写法带 $ 后缀（源表也有漏写 $ 的属性名，
// 如 DexAdd$+Dex）；运算符 + - * /，少量括号；没有函数。
//
// 求值是顺序的：同级运算从左到右、没有乘除优先，括号先算。依据是源表的
// 注释——MasDef$+MasDefAdd$*0.005 只有按「(MasDef+MasDefAdd)×0.005」算才
// 是「提升 0.5%」，按常规优先级是 MasDef + MasDefAdd×0.005；「臂力减少 50%」
// 那行开头的 1$-1$- 正是为了让后面的减法先于乘法结合。括号内部是否同样
// 顺序，没有能区分两种算法的样本，按同一规则处理。
//
// 引用的是求值前的累计值还是求值后的，由调用方定——本文件只管解析与求值。
package modifypack

import (
	"fmt"
	"strconv"
	"strings"
)

// Expr 一条已解析的值表达式。
type Expr struct {
	// Text 原文（去首尾空白）。
	Text string
	// Refs 引用的属性名，出现序去重。
	Refs []string

	root *exprNode
}

// exprNode 叶子（常量或属性引用）、二元运算或取负。
type exprNode struct {
	op    byte // 0 叶子；'+' '-' '*' '/' 二元；'n' 取负
	value float64
	name  string
	left  *exprNode
	right *exprNode
}

// ParseExpr 解析一条值表达式。
func ParseExpr(s string) (*Expr, error) {
	p := &exprParser{text: strings.TrimSpace(s)}
	if p.text == "" {
		return nil, fmt.Errorf("空表达式")
	}
	root, err := p.expr()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.text) {
		return nil, fmt.Errorf("第 %d 字符起无法解析: %q", p.pos+1, p.text[p.pos:])
	}
	e := &Expr{Text: p.text, root: root}
	seen := map[string]bool{}
	var walk func(*exprNode)
	walk = func(n *exprNode) {
		if n == nil {
			return
		}
		if n.op == 0 && n.name != "" && !seen[n.name] {
			seen[n.name] = true
			e.Refs = append(e.Refs, n.name)
		}
		walk(n.left)
		walk(n.right)
	}
	walk(root)
	return e, nil
}

// IsConst 不引用任何属性（纯数字算式）。
func (e *Expr) IsConst() bool {
	return e == nil || len(e.Refs) == 0
}

// Eval 求值。ref 给属性名的当前值；nil 或未知名按 0。除零按浮点语义。
func (e *Expr) Eval(ref func(name string) float64) float64 {
	if e == nil {
		return 0
	}
	return e.root.eval(ref)
}

func (n *exprNode) eval(ref func(name string) float64) float64 {
	switch n.op {
	case 0:
		if n.name == "" {
			return n.value
		}
		if ref == nil {
			return 0
		}
		return ref(n.name)
	case 'n':
		return -n.left.eval(ref)
	}
	l, r := n.left.eval(ref), n.right.eval(ref)
	switch n.op {
	case '+':
		return l + r
	case '-':
		return l - r
	case '*':
		return l * r
	}
	return l / r
}

// exprParser 递归下降。运算符不分优先级，一律左结合：
// expr := unary (('+'|'-'|'*'|'/') unary)*；unary := ('-'|'+')? primary；
// primary := (数字 | 属性名) '$'? | '(' expr ')'。
type exprParser struct {
	text string
	pos  int
}

func (p *exprParser) skipSpace() {
	for p.pos < len(p.text) && (p.text[p.pos] == ' ' || p.text[p.pos] == '\t') {
		p.pos++
	}
}

// peek 跳过空白后的当前字符；到末尾返回 0。
func (p *exprParser) peek() byte {
	p.skipSpace()
	if p.pos >= len(p.text) {
		return 0
	}
	return p.text[p.pos]
}

func (p *exprParser) expr() (*exprNode, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		op := p.peek()
		if op != '+' && op != '-' && op != '*' && op != '/' {
			return left, nil
		}
		p.pos++
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		left = &exprNode{op: op, left: left, right: right}
	}
}

func (p *exprParser) unary() (*exprNode, error) {
	switch p.peek() {
	case '-':
		p.pos++
		operand, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &exprNode{op: 'n', left: operand}, nil
	case '+':
		p.pos++
		return p.unary()
	}
	return p.primary()
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

// dollar 操作数之后可选的 $ 后缀（与操作数之间允许空白）。
func (p *exprParser) dollar() {
	if p.peek() == '$' {
		p.pos++
	}
}

func (p *exprParser) primary() (*exprNode, error) {
	p.skipSpace()
	if p.pos >= len(p.text) {
		return nil, fmt.Errorf("第 %d 字符：表达式在此结束", p.pos+1)
	}
	if p.text[p.pos] == '(' {
		p.pos++
		inner, err := p.expr()
		if err != nil {
			return nil, err
		}
		if p.peek() != ')' {
			return nil, fmt.Errorf("第 %d 字符：缺右括号", p.pos+1)
		}
		p.pos++
		return inner, nil
	}
	start := p.pos
	if isIdentStart(p.text[p.pos]) {
		for p.pos < len(p.text) && isIdentChar(p.text[p.pos]) {
			p.pos++
		}
		name := p.text[start:p.pos]
		p.dollar()
		return &exprNode{name: name}, nil
	}
	for p.pos < len(p.text) && (p.text[p.pos] >= '0' && p.text[p.pos] <= '9' || p.text[p.pos] == '.') {
		p.pos++
	}
	if p.pos == start {
		return nil, fmt.Errorf("第 %d 字符：无法识别 %q", p.pos+1, p.text[p.pos:])
	}
	value, err := strconv.ParseFloat(p.text[start:p.pos], 64)
	if err != nil {
		return nil, fmt.Errorf("第 %d 字符：数字 %q 无效", start+1, p.text[start:p.pos])
	}
	p.dollar()
	return &exprNode{value: value}, nil
}
