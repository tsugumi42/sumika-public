package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sumika-native/internal/config"
	"sumika-native/internal/paths"
)

// bareBackupApp 是只带路径、配置、备份服务的最小 App：数据目录不当临时目录（TempRoots 给空），这样配置里的 backup.dir 才生效。
func bareBackupApp(t *testing.T, mut func(base string, cfg *config.Config)) (a *App, base string, warns *[]string) {
	t.Helper()
	base = t.TempDir()
	p, err := paths.Init(filepath.Join(base, "data"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	if mut != nil {
		mut(base, &cfg)
	}
	var logs []string
	a = &App{paths: p, cfg: cfg, now: time.Now, opt: Options{Mode: Receive, BackupTempRoots: []string{}, Logf: func(f string, args ...any) { logs = append(logs, fmt.Sprintf(f, args...)) }}}
	a.openBackup()
	return a, base, &logs
}

// 记忆开写前的 memory.db 副本放在 backup.ResolveDir 的结果里：相对路径按数据目录上一级解，不是原样的相对路径；配错了（在数据目录里 / 太宽）算不出来，
// 连同原因交给 memwrite（它不开写，不会把副本放进数据目录或到处乱放）
func TestMemoryWriteInputUsesResolvedBackupDir(t *testing.T) {
	t.Parallel()
	a, base, _ := bareBackupApp(t, func(base string, cfg *config.Config) { cfg.Backup.Dir = "相对备份" })
	dir, err := a.backupDirForCopies()
	if err != nil || dir != filepath.Join(base, "相对备份") {
		t.Fatalf("相对路径该按数据目录的上一级解：%q %v", dir, err)
	}
	for name, cfgDir := range map[string]string{"写进数据目录里": filepath.Join(base, "data", "备份"), "数据目录的上级": base} {
		a.backup = nil // 换一份配置重新建
		a.cfg.Backup.Dir = cfgDir
		a.openBackup()
		if d, err := a.backupDirForCopies(); err == nil {
			t.Errorf("%s：该算不出来：%q", name, d)
		}
	}
}

// 整个后台装起来以后，memwrite 拿到的备份目录就是每天备份在用的那个（配置没写 = 数据目录旁边的默认位置，不是空串）
func TestMemoryWriteInputWiredToBackupService(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a := e.open()
	defer a.Close()
	dir, err := a.backup.Dir()
	if err != nil {
		t.Fatal(err)
	}
	in := a.memoryWriteInput("example", a.paths.MemoryDB("example"))
	if in.BackupDir != dir || in.BackupDirErr != nil {
		t.Fatalf("memwrite 该拿到每天备份的目录 %s：%q %v", dir, in.BackupDir, in.BackupDirErr)
	}
}

// 备份目录算不出来时，记忆开写前的 Warn 同一个原因只记一次（每个角色、每次装配都会问，原样都记会刷屏），
// 文案写明是哪种原因；换一种原因再记一次
func TestBackupDirForCopiesWarnsOncePerReason(t *testing.T) {
	t.Parallel()
	a, base, warns := bareBackupApp(t, func(base string, cfg *config.Config) { cfg.Backup.Dir = filepath.Join(base, "data", "备份") })
	for range 3 {
		if _, err := a.backupDirForCopies(); err == nil {
			t.Fatal("前提：写进数据目录里该算不出来")
		}
	}
	count := func(sub string) int {
		n := 0
		for _, w := range *warns {
			if strings.Contains(w, sub) {
				n++
			}
		}
		return n
	}
	if count("记忆开写前的备份没地方放") != 1 || count("写在了数据目录里面") != 1 {
		t.Fatalf("同一个原因该只记一次且说明原因：%v", *warns)
	}
	a.backup = nil
	a.cfg.Backup.Dir = base // 数据目录的上级：换了一种原因
	a.openBackup()
	for range 2 {
		_, _ = a.backupDirForCopies()
	}
	if count("记忆开写前的备份没地方放") != 2 || count("是盘符根或数据目录的上级") != 1 {
		t.Fatalf("换一种原因再记一次：%v", *warns)
	}
}
