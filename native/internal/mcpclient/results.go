package mcpclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"unicode/utf8"

	"sumika-native/internal/kernel"
)

const (
	defaultResultMaxBytes = 8 << 20  // 单条结果上限 8 MiB
	defaultStoreMaxBytes  = 32 << 20 // 总内存上限 32 MiB
	defaultStoreMaxItems  = 128
	defaultReadLimit      = 16 << 10
	maxReadLimit          = 64 << 10
)

type storedResult struct {
	ref  kernel.ResultRef
	data []byte
}

// MemoryResultStore 是按会话 Scope 隔离的有界内存结果仓，供 mcp_result_read 按 UTF-8 字节边界续读全文。
type MemoryResultStore struct {
	mu            sync.Mutex
	items         map[string]storedResult
	order         []string
	totalBytes    int64
	maxResultByte int64
	maxTotalBytes int64
	maxItems      int
}

var _ kernel.ResultStore = (*MemoryResultStore)(nil)

func NewMemoryResultStore() *MemoryResultStore {
	return &MemoryResultStore{
		items:         map[string]storedResult{},
		maxResultByte: defaultResultMaxBytes,
		maxTotalBytes: defaultStoreMaxBytes,
		maxItems:      defaultStoreMaxItems,
	}
}

func (s *MemoryResultStore) Put(ctx context.Context, inv kernel.Invocation, media string, body io.Reader, complete bool) (kernel.ResultRef, error) {
	if err := ctx.Err(); err != nil {
		return kernel.ResultRef{}, err
	}
	if !validOwnerScope(inv.Scope) || inv.RunID == "" {
		return kernel.ResultRef{}, ErrDenied
	}
	data, err := io.ReadAll(io.LimitReader(body, s.maxResultByte+1))
	if err != nil {
		return kernel.ResultRef{}, err
	}
	limited := int64(len(data)) > s.maxResultByte
	if limited {
		data = data[:s.maxResultByte]
		data = trimIncompleteUTF8(data)
	}
	sum := sha256.Sum256(data)
	ref := kernel.ResultRef{
		ID:        newID(),
		SHA256:    hex.EncodeToString(sum[:]),
		MediaType: media,
		Owner:     inv.Scope,
		RunID:     inv.RunID,
		StepID:    inv.StepID,
		ToolID:    inv.ToolID,
		Bytes:     int64(len(data)),
		Complete:  complete && !limited,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[string]storedResult{}
	}
	s.items[ref.ID] = storedResult{ref: ref, data: data}
	s.order = append(s.order, ref.ID)
	s.totalBytes += int64(len(data))
	for len(s.order) > 1 && (len(s.order) > s.maxItems || s.totalBytes > s.maxTotalBytes) {
		oldest := s.order[0]
		s.order = s.order[1:]
		if prev, ok := s.items[oldest]; ok {
			s.totalBytes -= int64(len(prev.data))
			delete(s.items, oldest)
		}
	}
	return ref, nil
}

func (s *MemoryResultStore) Read(ctx context.Context, scope kernel.Scope, id string, offset, limit int64) (kernel.ResultPage, error) {
	if err := ctx.Err(); err != nil {
		return kernel.ResultPage{}, err
	}
	if offset < 0 {
		return kernel.ResultPage{}, fmt.Errorf("offset 不能为负")
	}
	if limit == 0 {
		limit = defaultReadLimit
	}
	if limit < 1 || limit > maxReadLimit {
		return kernel.ResultPage{}, fmt.Errorf("limit 越界")
	}
	s.mu.Lock()
	item, ok := s.items[id]
	s.mu.Unlock()
	if !ok || item.ref.Owner != scope {
		return kernel.ResultPage{}, ErrDenied
	}
	total := int64(len(item.data))
	if offset >= total {
		return kernel.ResultPage{Ref: item.ref, Start: total, End: total, Next: total, EOF: true}, nil
	}
	start := int(offset)
	for start < len(item.data) && !utf8.RuneStart(item.data[start]) {
		start++
	}
	if start >= len(item.data) {
		return kernel.ResultPage{Ref: item.ref, Start: total, End: total, Next: total, EOF: true}, nil
	}
	end := min(len(item.data), start+int(limit))
	if end < len(item.data) {
		for end > start && !utf8.RuneStart(item.data[end]) {
			end--
		}
		if end == start {
			_, size := utf8.DecodeRune(item.data[start:])
			if size <= 0 {
				size = 1
			}
			end = min(len(item.data), start+size)
		}
	}
	return kernel.ResultPage{
		Ref:   item.ref,
		Text:  string(item.data[start:end]),
		Start: int64(start),
		End:   int64(end),
		Next:  int64(end),
		EOF:   end >= len(item.data),
	}, nil
}

func trimIncompleteUTF8(b []byte) []byte {
	if len(b) == 0 {
		return b
	}
	start := len(b) - 1
	for i := 0; i < utf8.UTFMax && start > 0 && !utf8.RuneStart(b[start]); i++ {
		start--
	}
	if !utf8.FullRune(b[start:]) {
		return b[:start]
	}
	return b
}
