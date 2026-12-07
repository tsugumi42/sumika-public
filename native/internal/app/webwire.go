package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"sumika-native/internal/audience"
	"sumika-native/internal/config"
	"sumika-native/internal/kernel"
	"sumika-native/internal/secrets"
	"sumika-native/internal/store"
	"sumika-native/internal/turn"
	"sumika-native/internal/web"
	"sumika-native/internal/web/wiki"
)

func (a *App) bindLocalInput(ctx context.Context, in kernel.Invocation) (kernel.Invocation, error) {
	if err := ctx.Err(); err != nil {
		return in, err
	}
	s := in.Scope
	if audience.IsThread(s.Conversation) || s.Platform != "local" || s.Channel != "console" || s.Scene != "private" || s.ActorKind != "owner" || strings.Contains(s.Conversation, ":group:") {
		return in, nil
	}
	if s.AccountID == "" {
		s.AccountID = "desktop"
	}
	in.Scope = s
	return in, nil
}

func (a *App) openWeb(ctx context.Context) error {
	a.hub.Cfg.BindInput = a.bindLocalInput
	c := a.cfg.Web
	if !c.Enabled {
		return nil
	}
	webKeys, webKeyErrs := map[string]string{}, map[string]error{}
	for service, keyRef := range map[string]string{
		"tavily":    c.KeyRef,
		"exa":       c.ExaKeyRef,
		"brave":     c.BraveKeyRef,
		"firecrawl": c.FirecrawlKeyRef,
		"deepseek":  c.DeepSeekKeyRef,
	} {
		if keyRef == "" {
			continue
		}
		ref := strings.TrimSuffix(strings.TrimPrefix(keyRef, "${"), "}")
		kind, name, ok := strings.Cut(ref, ":")
		if !ok {
			webKeyErrs[service] = fmt.Errorf("web %s 的密钥引用必须是 env 或 secret", service)
			continue
		}
		v, err := a.resolveSecretRef(kind, name)
		if err != nil {
			webKeyErrs[service] = err
			continue
		}
		webKeys[service] = v
	}
	balances := web.NewBalances()
	if a.logf != nil {
		balances.OnUpdate = func(id string, b web.Balance) { a.logf("联网：%s", web.BalanceLine(id, b)) }
	}
	order := web.NewOrder(
		orderOrDefault(c.SearchOrder, config.DefaultSearchOrder()),
		orderOrDefault(c.FetchOrder, config.DefaultFetchOrder()),
	)
	provider, fetch, err := chooseWebProviders(c, webKeys, webKeyErrs, nil, balances, order)
	if err != nil {
		return err
	}
	svc, err := web.New(web.Options{
		Enabled:              true,
		Lifetime:             a.hub.Cfg.Lifetime,
		Timeout:              time.Duration(c.TimeoutMs) * time.Millisecond,
		Policy:               web.URLPolicy{},
		Journal:              store.EcosystemStore{DB: a.set.TraceStore().Trace},
		DailySearch:          c.DailySearch,
		DailyFetch:           c.DailyFetch,
		MonthlyMicroCredits:  c.MonthlyMicroCredits,
		Timezone:             c.Timezone,
		ResponseMaxBytes:     c.ResponseMaxBytes,
		MaxInflight:          c.MaxInflight,
		MaxInflightPerTask:   c.MaxInflightPerTask,
		MaxQueriesPerTask:    c.MaxQueriesPerTask,
		MaxFetchesPerTask:    c.MaxFetchesPerTask,
		MaxDispatchesPerTask: c.MaxDispatchesPerTask,
		SearchCacheSeconds:   c.SearchCacheSeconds,
		FetchCacheSeconds:    c.FetchCacheSeconds,
		CacheBytes:           c.CacheBytes,
		CacheEntries:         c.CacheEntries,
	}, provider, fetch)
	if err != nil {
		return err
	}
	svc.SetWiki(wiki.New(orderOrDefault(c.Wiki.MoegirlHosts, config.DefaultWeb().Wiki.MoegirlHosts), nil))
	host := web.Host{
		Visible: func(aud audience.Audience, _ string) bool {
			return a.cfg.Web.Enabled && aud.Channel == "console" && aud.Scene != "group" && aud.PrivateOK && !strings.Contains(aud.Conversation, ":group:") && !audience.IsThread(aud.Conversation)
		},
		Authorize: func(ctx context.Context, call turn.ToolCall, _ string) (kernel.Invocation, error) {
			if err := a.hub.CheckInvocation(ctx, call.Identity); err != nil {
				return kernel.Invocation{}, err
			}
			s := call.Identity.Scope
			if audience.IsThread(s.Conversation) || s.Platform != "local" || s.Channel != "console" || s.Scene != "private" || s.ActorKind != "owner" || strings.Contains(s.Conversation, ":group:") {
				return kernel.Invocation{}, web.ErrDenied
			}
			return call.Identity, nil
		},
	}
	if err := a.hub.Use(&web.Plugin{Service: svc, Host: host}); err != nil {
		_ = svc.Close(ctx)
		return err
	}
	a.webSvc = svc
	a.webBalances = balances
	a.webOrder = order
	return nil
}

func (a *App) closeWeb(ctx context.Context) error {
	if a.hub != nil {
		a.hub.StopPlugin("web")
	}
	if a.webSvc == nil {
		return nil
	}
	return a.webSvc.Close(ctx)
}

func (a *App) resolveSecretRef(kind, name string) (string, error) {
	if kind == "env" {
		value, ok := os.LookupEnv(name)
		if !ok || value == "" {
			return "", fmt.Errorf("凭据环境变量不可用")
		}
		return value, nil
	}
	if kind != "secret" {
		return "", fmt.Errorf("凭据引用类型无效")
	}
	secret, err := secrets.Open(a.paths.SecretsFile())
	if err != nil {
		return "", fmt.Errorf("密钥不可用：%w", err)
	}
	value, ok := secret.Get(name)
	if !ok || value == "" {
		return "", fmt.Errorf("密钥不存在")
	}
	return value, nil
}
