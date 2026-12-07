package sqlitesnap

import (
	"context"

	"modernc.org/sqlite"
)

// 测试里所有 SQLite 连接都不等落盘（synchronous=OFF）：测试库都在临时目录，断电丢数据无所谓。
// 本包不引入 internal/store（不触发 store/fastsync_tests.go），仅在测试二进制里登记，不影响生产行为。
func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, _ string) error {
		_, err := conn.ExecContext(context.Background(), "PRAGMA synchronous=OFF", nil)
		return err
	})
}
