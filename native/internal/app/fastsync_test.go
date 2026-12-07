package app

import (
	"sumika-native/internal/store"
)

// 测试的共用加速：库不等落盘
func init() {
	store.UseFastSyncForTests()
}
