package turn

import (
	"context"
	"fmt"
	"slices"
	"time"

	"sumika-native/internal/audience"
	"sumika-native/internal/jsjson"
	"sumika-native/internal/kernel"
	"sumika-native/internal/store"
	"sumika-native/internal/tools"
)

// prepareCall 是内置桌面工具与插件工具共用的准入路径。
func prepareCall(ctx context.Context, cfg Config, contextID string, plugs *plugins, c Call, stop, characterID, conversation, turnID string, full audience.Audience, decls []tools.Declaration, regs map[string]*toolReg, in kernel.Invocation, inputSeqs []int64) (PreparedCall, *tools.Result, error) {
	pc := PreparedCall{Invocation: in, Name: c.Name, Args: c.Args, Spec: builtinSpec(c.Name, c.Args)}
	fail := func(text string) (PreparedCall, *tools.Result, error) {
		return pc, &tools.Result{Text: text, IsError: true}, nil
	}
	if stop == "length" {
		return fail(fmt.Sprintf(`Tool call "%s" was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments.`, c.Name))
	}
	if c.ArgsErr != "" {
		return fail(fmt.Sprintf(`Invalid arguments for tool "%s": %s`, c.Name, c.ArgsErr))
	}
	if !known(decls, c.Name) {
		return fail(fmt.Sprintf("Tool %s not found", c.Name))
	}
	pc.Args = tools.Prepare(c.Name, c.Args)
	pc.Spec = builtinSpec(c.Name, pc.Args)
	call := ToolCall{InputSeqs: slices.Clone(inputSeqs), Name: c.Name, Identity: in, CharacterID: characterID, Conversation: conversation, TurnID: turnID, Audience: full, Args: pc.Args, ContextID: contextID}
	reg := regs[c.Name]
	if reg != nil {
		pc.Spec = reg.spec
		pc.Binding = fmt.Sprintf("%s:%p", c.Name, reg)
		// 没走到 runTool 就拒掉的（插件停了或换了、听众不能用）也在插件日志里记一行 host.tool
		refuse := func(kind, text string) (PreparedCall, *tools.Result, error) {
			res := tools.Result{Text: text, IsError: true}
			plugs.traceTool(ctx, reg, time.Now(), kind, res)
			return pc, &res, nil
		}
		if current := plugs.tool(c.Name); current != reg {
			why := "停掉了"
			if current != nil {
				why = "变了"
			}
			return refuse("gone", fmt.Sprintf("工具 %s 没有执行：提供它的插件%s。", c.Name, why))
		}
		allowed := func() bool {
			return (reg.spec.Audience != AudienceOwnerConsole || ownerConsoleAudience(full)) && (reg.t.For == nil || reg.t.For(full))
		}
		if !allowed() {
			return refuse("denied", fmt.Sprintf("工具 %s 没有执行：当前听众不能用。", c.Name))
		}
		pc.Valid = func() bool {
			kind := ""
			switch {
			case plugs.tool(c.Name) != reg || reg.ctx.Err() != nil:
				kind = "gone"
			case !allowed():
				kind = "denied"
			}
			if kind != "" {
				plugs.traceTool(ctx, reg, time.Now(), kind, tools.Result{Text: invalidText, IsError: true})
			}
			return kind == ""
		}
		pc.Execute = func(ctx context.Context) (tools.Result, error) {
			call.Args = pc.Args
			return plugs.runTool(ctx, reg, call), nil
		}
	} else {
		if pc.Spec.Audience == AudienceOwnerConsole && !ownerConsoleAudience(full) {
			return fail(fmt.Sprintf("工具 %s 没有执行：当前听众不能用。", c.Name))
		}
		exec := cfg.ExecTool
		if exec == nil {
			exec = tools.Execute
		}
		pc.Execute = func(ctx context.Context) (tools.Result, error) {
			return exec(ctx, cfg.Workdir, c.Name, pc.Args)
		}
	}
	if cfg.Gate != nil {
		reason := cfg.Gate.Allow(kernel.WithInvocation(ctx, in), call)
		if ctx.Err() != nil {
			return fail("Operation aborted")
		}
		if reason != "" {
			return fail(reason)
		}
	} else if reg == nil && needsDesktopConfirm(c.Name, pc.Args) {
		return fail("工具没有接上确认，没有执行。")
	}
	if pc.Execute == nil {
		return pc, nil, fmt.Errorf("prepared tool %s has no execution body", c.Name)
	}
	return pc, nil, nil
}

// needsDesktopConfirm 判定内置桌面工具中哪些写/执行操作必须经确认门放行。
func needsDesktopConfirm(name string, args jsjson.Value) bool {
	switch name {
	case "open":
		return true
	case "clipboard":
		if v, ok := args.Obj["action"]; ok && v.Kind == jsjson.String && v.Str == "read" {
			return false
		}
		return true
	default:
		return false
	}
}

func toolInvocation(ctx context.Context, c Call, turnID string, cfg Config) kernel.Invocation {
	in := kernel.InvocationFromContext(ctx)
	in.RunID = turnID
	if in.RootID == "" {
		in.RootID = turnID
		in.Kind = kernel.KindForeground
	}
	in.ToolID = c.ToolID
	if in.ToolID == "" {
		in.ToolID = "tool:" + storeID(cfg)
	}
	in.ProviderCallID = c.ID
	return in
}

func storeID(cfg Config) string {
	now := time.Now
	if cfg.Now != nil {
		now = cfg.Now
	}
	return store.NewID(now())
}

// sharedCall 仅认显式 Parallel 且非修改类工具。
func sharedCall(pc PreparedCall) bool {
	return pc.Spec.Parallel && !pc.Spec.Mutating
}
