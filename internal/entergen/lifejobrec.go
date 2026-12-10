package entergen

// lifejobrec.go 生活职业行（job_rec）的编码：登录整块、拜师追加、升级 / 攒熟练度逐格改、
// 放弃删行共用同一份行体。
//
// 官方表 125 号、九列（串 + 八个 int32）。行体（参考服 protocol-probe life_job.go 真机
// 实测定版；客户端读法 form_job_main_new.lua）：
//
//	0 职业 ID（sh_kg）   1 等级   2 本级已攒熟练度   3 本级需求（经验条 Value / Maximum）
//	4 / 5 保留 0        6 每日熟练度上限（job.ini GivePoint）  7 今日已用
//
// 客户端按 6−7 算「今日已得」（on_pbar_empirical_get_capture），刚学的行两列同值＝今日 0。
// 寻址用 target 0（玩家对象记录）——参考服真机：target 1 行能查到、主界面生活钮却
// 点不亮。

import (
	"fmt"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordJobRec job_rec 的官方记录号（按名取）。
func RecordJobRec() uint16 { return clientdata.MustRecordIndexByName("job_rec") }

// LifeJobCells job_rec 一行的九列。
func LifeJobCells(job rolestate.LifeJob) []RecordCell {
	return []RecordCell{
		RecordString(job.ID), RecordInt(uint32(job.Level)), RecordInt(uint32(job.Exp)), RecordInt(uint32(job.NextExp)),
		RecordInt(0), RecordInt(0), RecordInt(uint32(job.Daily)), RecordInt(uint32(job.Daily)), RecordInt(0),
	}
}

// LifeJobRowFrame 运行期追加一行的 0x11 帧（row＝已有行数）。
func LifeJobRowFrame(objectID, ownerID uint32, row int, job rolestate.LifeJob) ([]byte, error) {
	if row < 0 || row > 0xFFFF {
		return nil, fmt.Errorf("job_rec row %d outside u16", row)
	}
	return RecordAddRowFrame(objectID, ownerID, RecordJobRec(), uint16(row), LifeJobCells(job))
}

// LifeJobRowUpdateFrame 等级 / 熟练度变化：第 1–3 列逐格改（0x13）。
func LifeJobRowUpdateFrame(objectID, ownerID uint32, row int, job rolestate.LifeJob) ([]byte, error) {
	if row < 0 || row > 0xFFFF {
		return nil, fmt.Errorf("job_rec row %d outside u16", row)
	}
	return RecordGridFrame(objectID, ownerID, RecordJobRec(), uint16(row),
		GridInt(1, uint32(job.Level)), GridInt(2, uint32(job.Exp)), GridInt(3, uint32(job.NextExp)))
}

// LifeJobRowDeleteFrame 放弃：删该行（0x12），其后各行行号前移。
func LifeJobRowDeleteFrame(objectID, ownerID uint32, row int) ([]byte, error) {
	if row < 0 || row > 0xFFFF {
		return nil, fmt.Errorf("job_rec row %d outside u16", row)
	}
	return RecordDelRowFrame(objectID, ownerID, RecordJobRec(), uint16(row)), nil
}

// lifeJobRows job_rec 登录整块：0x11 多行帧从第 0 行起按学会序整表建。没有行零帧。
func lifeJobRows(ctx Context, recordIndex uint16) ([][]byte, error) {
	jobs := ctx.State.Life.Jobs
	if len(jobs) == 0 {
		return nil, nil
	}
	cells := make([][]RecordCell, 0, len(jobs))
	for _, job := range jobs {
		cells = append(cells, LifeJobCells(job))
	}
	frame, err := RecordAddCellsRowsFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID, recordIndex, 0, cells)
	if err != nil {
		return nil, err
	}
	return [][]byte{frame}, nil
}
