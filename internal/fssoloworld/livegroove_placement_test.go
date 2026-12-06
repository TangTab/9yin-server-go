package fssoloworld

// livegroove_placement_test.go 历练入槽口径（进度 §102 同日审查）：各条不带档位的来路
// 都从五级槽起放。离线领奖的 addLiveGrooves 在 offlineprize.go（离线系统 §103 的
// 文件），槽下标的断言放这里——offlineprize_test.go 只断言五槽合计，钉不住档位。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestOfflinePrizeLiveGrooveLandsInFifth 离线打工的历练补偿进五级槽：五级放得下就
// 只动五级；五级满了往四级顺延；全满丢弃。
func TestOfflinePrizeLiveGrooveLandsInFifth(t *testing.T) {
	st := &rolestate.RoleState{}
	addLiveGrooves(st, 2736*3) // 0 级每小时 2736 毫 × 3 小时
	if st.LiveGrooves[5] != 8208 {
		t.Fatalf("离线历练应全进五级槽: %+v", st.LiveGrooves)
	}
	for i := 1; i <= 4; i++ {
		if st.LiveGrooves[i] != 0 {
			t.Fatalf("五级放得下时不该动 %d 级槽: %+v", i, st.LiveGrooves)
		}
	}
	// 五级只差 1000 毫：先填满五级，余 2000 进四级，一～三级不动。
	st.LiveGrooves = [6]int32{5: rolestate.LiveGrooveCap - 1000}
	addLiveGrooves(st, 3000)
	if st.LiveGrooves[5] != rolestate.LiveGrooveCap || st.LiveGrooves[4] != 2000 || st.LiveGrooves[1]|st.LiveGrooves[2]|st.LiveGrooves[3] != 0 {
		t.Fatalf("五级满后应往四级顺延: %+v", st.LiveGrooves)
	}
	// 全满丢弃、不溢出。
	st.LiveGrooves = [6]int32{1: rolestate.LiveGrooveCap, 2: rolestate.LiveGrooveCap, 3: rolestate.LiveGrooveCap, 4: rolestate.LiveGrooveCap, 5: rolestate.LiveGrooveCap}
	addLiveGrooves(st, 5000)
	if st.LiveGrooves != [6]int32{0, rolestate.LiveGrooveCap, rolestate.LiveGrooveCap, rolestate.LiveGrooveCap, rolestate.LiveGrooveCap, rolestate.LiveGrooveCap} {
		t.Fatalf("全满应丢弃: %+v", st.LiveGrooves)
	}
}
