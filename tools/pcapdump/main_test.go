package main

import "testing"

// 重组：同序号的重复段先到先得，但官服丢包时先发 6 字节全零的探测段、随后才重传——重叠区里
// 先到的零让给后到的真数据；迟到的探测段整段忽略；探测段比它替的那一段长时截掉多出来的零。
func TestReassembleZeroProbe(t *testing.T) {
	seg := func(seq uint32, b string) segRun { return segRun{seq: seq, b: []byte(b), ts: 1, abs: 1} }
	const probe = "\x00\x00\x00\x00\x00\x00"
	const real = "AB\x00CD\x01EF" // 真数据里也有零字节
	cases := []struct {
		name string
		segs []segRun
		want string
	}{
		{"按序拼接", []segRun{seg(100, "AB"), seg(102, "CD"), seg(104, "EF")}, "ABCDEF"},
		{"探测段先到、真数据后到", []segRun{seg(100, probe), seg(100, real)}, real},
		{"真数据先到、探测段迟到", []segRun{seg(100, real), seg(100, probe)}, real},
		{"重传的那一段比探测段短", []segRun{seg(100, probe), seg(100, "A")}, "A"},
		{"重传分两段到", []segRun{seg(100, probe), seg(100, "AB"), seg(102, "CD")}, "ABCD"},
		{"迟到的探测段盖在短真数据上", []segRun{seg(100, "A"), seg(100, probe)}, "A"},
		{"探测段夹在已收数据之后", []segRun{seg(100, "12"), seg(102, probe), seg(102, real)}, "12" + real},
		{"探测段盖住了下一段的序号", []segRun{seg(100, probe), seg(102, "ZZ"), seg(100, "ab")}, "abZZ"},
		{"同序号同内容的重传", []segRun{seg(100, real), seg(100, real)}, real},
		{"跨段重传盖住已收数据", []segRun{seg(100, "ABCD"), seg(102, "EF"), seg(100, "ABCDEF")}, "ABCDEF"},
	}
	for _, c := range cases {
		data, ts, abs := reassemble(append([]segRun(nil), c.segs...))
		if string(data) != c.want || len(ts) != len(data) || len(abs) != len(data) {
			t.Fatalf("%s：data=%q want %q（时间戳 %d / %d，字节 %d）", c.name, data, c.want, len(ts), len(abs), len(data))
		}
	}
}
