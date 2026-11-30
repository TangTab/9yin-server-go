package entergen

// titlerecords.go 头衔记录行（title_rec，official2433 记录表 idx 98、三列
// [i32,u8,i64]）：
//
//	col0 称号ID（i32）  col1 分类（u8，1=江湖 2=门派 3=生活 4=临时 5..8 其它）
//	col2 到期 unix 毫秒（i64，0=永久）
//
// 列语义按现行客户端 lua 定版（form_stage_main/form_new_role_info/
// form_new_title.lua）：GetTitles(type) 以 col1==type 过滤页签、col0 取称号
// ID；佩戴状态不读行——读玩家属性 TitleID（QueryProp("TitleID")）。2433 线
// "col1=佩戴标记"的注释是 fork 客户端口径，现行客户端不适用。行变更方言与
// 邮箱同款：0x12 删行 + 0x11 尾插，服务端切片与客户端行序 1:1。

import (
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// RecordTitle title_rec 官方记录表下标（2433 实测 98；导出供 fssoloworld 侧
// 帧序断言同源）。
var RecordTitle = clientdata.MustRecordIndexByName("title_rec")

// TitleRowFrame 单条已拥有称号 → 0x11 行帧（三列按官方 schema 写满）。
func TitleRowFrame(objectID, ownerID uint32, row rolestate.TitleRow) ([]byte, error) {
	return RecordAddCellsFrame(objectID, ownerID, RecordTitle, []RecordCell{
		RecordInt(uint32(row.ID)),    // 0 称号ID（i32 列）
		RecordByte(uint32(row.Type)), // 1 分类（u8 列）
		RecordInt64(row.ExpireMs),    // 2 到期毫秒（i64 列，0=永久）
	})
}

// TitleRowFrames 整表重放（空表零帧）。
func TitleRowFrames(objectID, ownerID uint32, rows []rolestate.TitleRow) ([][]byte, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	frames := make([][]byte, 0, len(rows))
	for i := range rows {
		frame, err := TitleRowFrame(objectID, ownerID, rows[i])
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TitleDelRowFrame 0x12 删行（row=记录内 0 基行号=Titles 切片下标）。
func TitleDelRowFrame(objectID, ownerID uint32, row int) []byte {
	return RecordDelRowFrame(objectID, ownerID, RecordTitle, uint16(row))
}
