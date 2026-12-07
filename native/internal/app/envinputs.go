package app

import (
	"context"
	"database/sql"
	"sync"

	"sumika-native/internal/envcheck"
	"sumika-native/internal/selfcheck"
	"sumika-native/internal/turn"
)

// envInputsState 是环境自检运行部分要用的只读连接。
type envInputsState struct {
	mu    sync.Mutex
	trace *sql.DB
}

// EnvInputs 给桌面宿主算环境快照的运行部分：模型来源、模型资料库、嵌入、内核、插件、备份。
// 只读，不起外部程序；后台不在接收模式时返回零值，宿主会把运行部分记 unknown 并写原因。
func (a *App) EnvInputs(ctx context.Context) envcheck.Inputs {
	if a == nil || a.opt.Mode != Receive {
		return envcheck.Inputs{}
	}
	in := envcheck.Inputs{}

	source, readAt, catalogErr := a.CatalogState()
	in.Gateway = envcheck.GatewayInput{Available: true, Source: source, ReadAt: readAt, Err: catalogErr}

	if a.modelDev != nil {
		st := a.modelDev.State()
		in.Catalog = envcheck.CatalogInput{Available: true, Enabled: st.Enabled, Entries: st.Entries,
			FetchedAt: st.FetchedAt, FromCache: st.FromCache, Err: st.Error}
	} else {
		in.Catalog = envcheck.CatalogInput{Available: true}
	}

	if a.hub != nil {
		in.Plugins = envcheck.PluginsInput{Available: true, Failed: failedPlugins(a.hub.PluginStatuses())}
	}

	env := a.selfcheckEnvInputs(ctx)
	res := selfcheck.EvalNow(ctx, env, a.selfcheckThresholds(),
		"embed.unavailable", "kernel.faulted", "backup.daily_stale", "backup.drill_stale")
	byID := make(map[string]envcheck.CheckResult, len(res))
	for id, r := range res {
		byID[id] = checkResultOf(r)
	}
	in.Embed = checkInputFor(byID, "embed.unavailable")
	in.Kernel = checkInputFor(byID, "kernel.faulted")
	in.Backup = envcheck.BackupInput{Available: true,
		Daily: byID["backup.daily_stale"], Drill: byID["backup.drill_stale"]}
	return in
}

func checkResultOf(r selfcheck.Result) envcheck.CheckResult {
	return envcheck.CheckResult{State: string(r.State), Note: r.Note, Next: r.Next, Example: r.Example}
}

func checkInputFor(m map[string]envcheck.CheckResult, id string) envcheck.CheckInput {
	return envcheck.CheckInput{Available: true, CheckResult: m[id]}
}

func failedPlugins(statuses []turn.PluginStatus) []envcheck.PluginFailure {
	var out []envcheck.PluginFailure
	for _, st := range statuses {
		if st.State == "failed" {
			out = append(out, envcheck.PluginFailure{ID: st.ID, Err: st.Err})
		}
	}
	return out
}

func (a *App) selfcheckEnvInputs(context.Context) *selfcheck.Env {
	return &selfcheck.Env{
		Now:    a.now(),
		Backup: a.backupSelfcheck,
		Drill:  a.drillSelfcheck,
		Faults: a.kernelFaultsSelfcheck,
		StrayEnds: func() int {
			if a.hub == nil {
				return 0
			}
			return a.hub.StrayEndFailures()
		},
		Embed: a.embedSelfcheck,
	}
}

func (a *App) notifyEnvChanged() {
	if a != nil && a.opt.EnvChanged != nil {
		a.opt.EnvChanged()
	}
}

func (a *App) closeEnvInputs() {
	a.envInputs.mu.Lock()
	defer a.envInputs.mu.Unlock()
	if a.envInputs.trace != nil {
		a.envInputs.trace.Close()
		a.envInputs.trace = nil
	}
}
