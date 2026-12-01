package logicclass

// registry.go 按类分派：处理挂在类上，取用时沿类的继承链（自身→根）找最近
// 登记的处理——子类不挂就继承父类的，族上挂一次全族生效，根上挂的是缺省。

import "errors"

// ErrNotRegistered 类树里没有这个类（On 的手误在启动期暴露，不等到线上零应答）。
var ErrNotRegistered = errors.New("logicclass: 类未登记")

// Registry 一棵类树上的处理表（H = 处理类型：函数或带方法的小结构）。
type Registry[H any] struct {
	tree    *Tree
	byClass map[string]H
}

// NewRegistry 在类树上建处理表。
func NewRegistry[H any](tree *Tree) *Registry[H] {
	return &Registry[H]{tree: tree, byClass: map[string]H{}}
}

// Tree 处理表所属的类树。
func (r *Registry[H]) Tree() *Tree { return r.tree }

// On 给类挂处理（同类的后挂覆盖先挂）。类须已登记，否则 ErrNotRegistered。
func (r *Registry[H]) On(class string, handler H) error {
	if !r.tree.Has(class) {
		return ErrNotRegistered
	}
	r.byClass[class] = handler
	return nil
}

// Resolve 取类（或其最近祖先）上的处理：matched = 命中的类名（"" = 整条链
// 都没挂）。
func (r *Registry[H]) Resolve(class string) (handler H, matched string, ok bool) {
	for _, id := range r.tree.Chain(class) {
		if h, hit := r.byClass[id]; hit {
			return h, id, true
		}
	}
	return handler, "", false
}

// Classes 已挂处理的类名（诊断面；顺序不保证）。
func (r *Registry[H]) Classes() []string {
	out := make([]string, 0, len(r.byClass))
	for class := range r.byClass {
		out = append(out, class)
	}
	return out
}
