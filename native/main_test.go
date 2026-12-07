package main

import (
	"os"
	"testing"
)

// TestMain 把能指到真实数据的两个环境变量整个测试进程一次清空。
// 测试只用临时数据目录，不读用户机器上的配置；放在这里而不是每条测试里 t.Setenv，
// 因为 t.Setenv 不能和 t.Parallel 一起用，而这两个变量所有测试都要同一个值（空）。
func TestMain(m *testing.M) {
	os.Setenv("SUMIKA_CONFIG", "")
	os.Setenv("SUMIKA_DATA_DIR", "")
	os.Exit(m.Run())
}
