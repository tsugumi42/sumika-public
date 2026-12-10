package extbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Store persists Config in JSON and enforces per-conversation rate limit and dedupe cooldown.
type Store struct {
	path string

	mu         sync.RWMutex
	cfg        Config
	lastSent   map[string]time.Time
	dedupeSent map[string]time.Time
}

// NewStore opens or initializes a Store at path without writing disk until Save is called.
func NewStore(path string) (*Store, error) {
	st := &Store{
		path:       path,
		cfg:        DefaultConfig(),
		lastSent:   map[string]time.Time{},
		dedupeSent: map[string]time.Time{},
	}
	if strings.TrimSpace(path) == "" {
		return st, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return nil, err
	}
	var parsed Config
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析外部桥接配置失败：%w", err)
	}
	valid, err := NormalizeAndValidate(parsed)
	if err != nil {
		return nil, fmt.Errorf("外部桥接配置无效：%w", err)
	}
	st.cfg = valid
	return st, nil
}

// Get returns a defensive copy of the active Config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	cp.Conversations = append([]string(nil), s.cfg.Conversations...)
	return cp
}

// Save validates, atomically writes, and hot-reloads cfg.
func (s *Store) Save(cfg Config) (Config, error) {
	valid, err := NormalizeAndValidate(cfg)
	if err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(s.path) != "" {
		dir := filepath.Dir(s.path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Config{}, err
		}
		buf, err := json.MarshalIndent(valid, "", "  ")
		if err != nil {
			return Config{}, err
		}
		buf = append(buf, '\n')
		tmp, err := os.CreateTemp(dir, "ext-bridge-*.tmp")
		if err != nil {
			return Config{}, err
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(buf); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
			return Config{}, err
		}
		if err := tmp.Close(); err != nil {
			_ = os.Remove(tmpName)
			return Config{}, err
		}
		if err := os.Rename(tmpName, s.path); err != nil {
			_ = os.Remove(tmpName)
			return Config{}, err
		}
	}
	s.mu.Lock()
	s.cfg = valid
	s.mu.Unlock()
	return s.Get(), nil
}

// CheckAndReserve verifies per-conversation rate limit and dedupe cooldown, reserving the slot on success.
func (s *Store) CheckAndReserve(conv, dedupeKey string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := s.cfg
	if cfg.MinGapSec > 0 {
		gap := time.Duration(cfg.MinGapSec) * time.Second
		if prev, ok := s.lastSent[conv]; ok && now.Sub(prev) < gap {
			wait := (gap - now.Sub(prev)).Round(time.Second)
			if wait < time.Second {
				wait = time.Second
			}
			return fmt.Errorf("外部回复触发频率限制，请在 %v 后重试", wait)
		}
	}

	dk := strings.TrimSpace(dedupeKey)
	if dk != "" && cfg.CooldownSec > 0 {
		cool := time.Duration(cfg.CooldownSec) * time.Second
		fullKey := conv + "\x00" + dk
		if prev, ok := s.dedupeSent[fullKey]; ok && now.Sub(prev) < cool {
			return errors.New("相同去重键在冷却窗口内已发送过回复")
		}
		s.pruneLocked(now, cool)
		s.dedupeSent[fullKey] = now
	}
	s.lastSent[conv] = now
	return nil
}

// Release rolls back a reservation when downstream submission fails before reaching the wire.
func (s *Store) Release(conv, dedupeKey string, reservedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.lastSent[conv]; ok && prev.Equal(reservedAt) {
		delete(s.lastSent, conv)
	}
	if dk := strings.TrimSpace(dedupeKey); dk != "" {
		fullKey := conv + "\x00" + dk
		if prev, ok := s.dedupeSent[fullKey]; ok && prev.Equal(reservedAt) {
			delete(s.dedupeSent, fullKey)
		}
	}
}

func (s *Store) pruneLocked(now time.Time, cool time.Duration) {
	if len(s.dedupeSent) < 256 {
		return
	}
	for k, ts := range s.dedupeSent {
		if now.Sub(ts) >= cool {
			delete(s.dedupeSent, k)
		}
	}
}
