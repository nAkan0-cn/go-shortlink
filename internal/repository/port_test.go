package repository

// 辅助测试（AI 编写，不要改）：12/6 移植 CreateTable。真实数据库，需要 GO_LEARNING_DSN（只读取、不打印）。
// 第 4 步跑：go test -count=1 -run CreateTable -v ./internal/repository
// 表名是 links，CREATE TABLE IF NOT EXISTS 遇到已有的表什么都不做，不会动里面的数据。

import (
	"testing"
)

func TestCreateTable(t *testing.T) {
	db := testDB(t)
	r := New(db)
	for i := 1; i <= 2; i++ {
		if err := r.CreateTable(ctx5(t)); err != nil {
			t.Fatalf("第 %d 次调用 CreateTable 返回错误 %v（要能重复执行：表已存在时什么都不做）", i, err)
		}
	}
	var n int
	err := db.QueryRowContext(ctx5(t),
		"SELECT COUNT(*) FROM information_schema.statistics "+
			"WHERE table_schema = DATABASE() AND table_name = 'links' AND column_name = 'code' AND non_unique = 0").Scan(&n)
	if err != nil {
		t.Fatalf("查表结构失败: %v", err)
	}
	if n == 0 {
		t.Error("links 表的 code 列上没有唯一索引（要写 UNIQUE）")
	}
}
