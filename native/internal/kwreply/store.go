package kwreply

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store manages thread-safe loading, hot-reloading, and atomic JSON persistence of keyword-reply rules.
type Store struct {
	path string

	mu       sync.RWMutex
	compiled *compiledSet
}

// NewStore opens or initializes a Store at path. If the file does not exist yet,
// DefaultConfig is kept in memory without creating files on disk until the first Save.
func NewStore(path string) (*Store, error) {
	s := &Store{path: path}
	cfg := DefaultConfig()
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("读取关键词回复配置失败：%w", err)
			}
		} else if len(raw) > 0 {
			var parsed Config
			if err := json.Unmarshal(raw, &parsed); err != nil {
				return nil, fmt.Errorf("解析关键词回复配置失败：%w", err)
			}
			valid, err := NormalizeAndValidate(parsed)
			if err != nil {
				return nil, fmt.Errorf("校验关键词回复配置失败：%w", err)
			}
			cfg = valid
		}
	}
	s.compiled = compileConfig(cfg)
	return s, nil
}

// Get returns a copy of the active Config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.compiled.cfg.Clone()
}

func (s *Store) snapshot() *compiledSet {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.compiled
}

// Save validates, atomically writes to disk (when a path is set), and swaps the live matcher.
func (s *Store) Save(in Config) (Config, error) {
	valid, err := NormalizeAndValidate(in)
	if err != nil {
		return Config{}, fmt.Errorf("%w：%s", ErrInvalidConfig, err.Error())
	}
	next := compileConfig(valid)
	if s.path != "" {
		data, err := json.MarshalIndent(valid, "", "  ")
		if err != nil {
			return Config{}, err
		}
		data = append(data, '\n')
		dir := filepath.Dir(s.path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Config{}, err
		}
		tmp, err := os.CreateTemp(dir, "keyword-reply-*.tmp")
		if err != nil {
			return Config{}, err
		}
		tmpName := tmp.Name()
		if _, err := tmp.Write(data); err != nil {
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
	s.compiled = next
	s.mu.Unlock()
	return valid.Clone(), nil
}
