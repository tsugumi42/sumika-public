package memory

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 测试程序里每次打开记忆库都要从零建表（BaseSchema + memory 迁移 + memory-v2.db 的两张 FTS5 虚表），
// 在 Windows 上每个库反复建表与落盘占掉大量时间（规范-测试耗时）。沿用 internal/store/fresh_template_tests.go 的做法：
// 同一结构在测试进程里只建一次，做成干净空库字节模板，后续新建空库直接拷贝字节；正式程序（非 .test 二进制）不走这里。
var (
	memTplEnabled bool
	memTplMu      sync.Mutex
	memTpls       = map[string][]byte{}
	memTplBuildMu = map[string]*sync.Mutex{}
)

func lockMemoryTemplateBuild(key string) func() {
	if !canUseMemoryTemplate(key) {
		return func() {}
	}
	memTplMu.Lock()
	if _, have := memTpls[key]; have {
		memTplMu.Unlock()
		return func() {}
	}
	m := memTplBuildMu[key]
	if m == nil {
		m = &sync.Mutex{}
		memTplBuildMu[key] = m
	}
	memTplMu.Unlock()
	m.Lock()
	return m.Unlock
}

func init() {
	name := strings.ToLower(filepath.Base(os.Args[0]))
	memTplEnabled = strings.HasSuffix(name, ".test") || strings.HasSuffix(name, ".test.exe")
}

func canUseMemoryTemplate(key string) bool {
	if !memTplEnabled {
		return false
	}
	if key == "memory" && migrationFS != migrationsFS {
		return false
	}
	return true
}

func memoryTemplate(key string) []byte {
	if !canUseMemoryTemplate(key) {
		return nil
	}
	memTplMu.Lock()
	defer memTplMu.Unlock()
	return memTpls[key]
}

// saveMemoryTemplate 在新建的干净空库完成迁移/建表后缓存其主文件字节；失败则静默跳过，后续照旧正常建库。
func saveMemoryTemplate(db *sql.DB, file, key string) {
	if !canUseMemoryTemplate(key) {
		return
	}
	memTplMu.Lock()
	_, have := memTpls[key]
	memTplMu.Unlock()
	if have {
		return
	}
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return
	}
	b, err := os.ReadFile(file)
	if err != nil || len(b) == 0 {
		return
	}
	memTplMu.Lock()
	memTpls[key] = b
	memTplMu.Unlock()
}
