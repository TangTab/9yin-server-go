package entergen

// taskborn_test.go 引导接取横幅 m1 [2, Borninfo_*] 与教学动画窗 m344 对拍官服
// 「初始账号登陆-完整引导-女」原帧字节（帧号是该会话 S2C 流内的 0 基序号）。

import "testing"

func TestTaskBorninfoFrameOfficial(t *testing.T) {
	// 四个接取簇的横幅（#2848 1341、#4422 1342、#5604 1343、#7232 1344）。
	for _, key := range []string{"Borninfo_1341_11", "Borninfo_1342_11", "Borninfo_1343_11", "Borninfo_1344_11"} {
		got, err := TaskBorninfoFrame(key)
		want := "1e 03 00 02 01 00 00 00 02 02 00 00 00 06 11 00 00 00"
		for _, b := range []byte(key) {
			want += " " + hexByte(b)
		}
		assertOfficial(t, got, err, want+" 00", "m1 Borninfo "+key)
	}
}

func TestTaskPlayAnimationFrameOfficial(t *testing.T) {
	got, err := TaskPlayAnimationFrame("", 5)
	assertOfficial(t, got, err,
		"1e 03 00 02 58 01 00 00 06 01 00 00 00 00 02 05 00 00 00",
		"m344 1347 步骤 561 教学动画窗")
	got, err = TaskPlaySkillAnimationFrame("normal_anqi_attack")
	assertOfficial(t, got, err,
		"1e 03 00 02 58 01 00 00 06 13 00 00 00 6e 6f 72 6d 61 6c 5f 61 6e 71 69 5f 61 74 74 61 63 6b 00 06 06 00 00 00 73 6b 69 6c 6c 00",
		"m344 1343 接取教学动画窗")
}

func hexByte(b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[b>>4], digits[b&0x0f]})
}
