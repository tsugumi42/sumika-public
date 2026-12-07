package mcpclient

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"sumika-native/internal/kernel"
)

// ErrDenied 表示当前会话或调用未获 MCP 访问授权。
var ErrDenied = errors.New("不可访问或不存在")

// Access 是经宿主认证的 MCP 访问句柄；模型参数不能构造句柄。
type Access struct {
	scope kernel.Scope
	key   string
	check func(context.Context, string) error
}

// NewAccess 构造经宿主认证的 MCP 访问句柄；不接受非主人本地私聊或残缺身份。
func NewAccess(scope kernel.Scope, check func(context.Context, string) error) (Access, error) {
	if !validOwnerScope(scope) {
		return Access{}, ErrDenied
	}
	return Access{scope: scope, key: digest(scope), check: check}, nil
}

func validOwnerScope(scope kernel.Scope) bool {
	return scope.CharacterID != "" && scope.Conversation != "" && scope.ScopeID != "" &&
		scope.ActorKind == "owner" && scope.ActorID != "" && scope.ActorID != "0" && !scope.ActorIsAccount() &&
		scope.Platform == "local" && scope.Channel == "console" && scope.Scene == "private"
}

func (a Access) Scope() kernel.Scope { return a.scope }
func (a Access) Key() string         { return a.key }

func (a Access) Check(ctx context.Context, capability string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.key == "" {
		return ErrDenied
	}
	if a.check != nil {
		return a.check(ctx, capability)
	}
	return nil
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
