package market

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	ProviderKeyFuyao    = "fuyao"
	ProviderKeyTickFlow = "tickflow"

	providerKeysDiskVer     = 1
	providerKeysMaxFileSize = 64 << 10
)

type providerKeysDisk struct {
	Version int               `json:"version"`
	Keys    map[string]string `json:"keys"`
}

var (
	providerKeysMu     sync.Mutex
	providerKeysPath   string
	providerKeysLoaded bool
	providerKeysLocal  = map[string]string{}
)

// ProviderKeyEnvVar 返回数据源对应的环境变量名。
func ProviderKeyEnvVar(provider string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProviderKeyFuyao:
		return "FUYAO_API_KEY", true
	case ProviderKeyTickFlow:
		return "TICKFLOW_API_KEY", true
	default:
		return "", false
	}
}

// ConfigureProviderKeysFile 配置行情数据源 API Key 本地存储路径（独立于 stock.db）。
func ConfigureProviderKeysFile(path string) {
	path = strings.TrimSpace(path)
	if path != "" {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	providerKeysMu.Lock()
	if providerKeysPath != path {
		providerKeysPath = path
		providerKeysLoaded = false
		providerKeysLocal = map[string]string{}
	}
	providerKeysMu.Unlock()
}

func UseProviderKeysFile(path string) func() {
	providerKeysMu.Lock()
	oldPath, oldLoaded, oldKeys := providerKeysPath, providerKeysLoaded, providerKeysLocal
	providerKeysMu.Unlock()
	ConfigureProviderKeysFile(path)
	return func() {
		providerKeysMu.Lock()
		defer providerKeysMu.Unlock()
		providerKeysPath, providerKeysLoaded, providerKeysLocal = oldPath, oldLoaded, oldKeys
	}
}

func loadProviderKeysDiskLocked() {
	if providerKeysLoaded || providerKeysPath == "" {
		return
	}
	providerKeysLoaded = true
	disk, err := readProviderKeysFile(providerKeysPath)
	if err != nil {
		return
	}
	for k, v := range disk.Keys {
		norm := strings.ToLower(strings.TrimSpace(k))
		if _, ok := ProviderKeyEnvVar(norm); !ok {
			continue
		}
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			providerKeysLocal[norm] = trimmed
		}
	}
}

// ProviderKeysConfigError checks the same parser used at startup.
func ProviderKeysConfigError(path string) error {
	_, err := readProviderKeysFile(path)
	return err
}

func readProviderKeysFile(path string) (providerKeysDisk, error) {
	var disk providerKeysDisk
	raw, err := os.ReadFile(path)
	if err != nil {
		return disk, err
	}
	if len(raw) == 0 || len(raw) > providerKeysMaxFileSize || json.Unmarshal(raw, &disk) != nil || disk.Version != providerKeysDiskVer {
		return disk, fmt.Errorf("market-api-keys.json 无法解析或版本不受支持")
	}
	return disk, nil
}

func writeProviderKeysDiskLocked() error {
	if providerKeysPath == "" {
		return nil
	}
	disk := providerKeysDisk{
		Version: providerKeysDiskVer,
		Keys:    providerKeysLocal,
	}
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(providerKeysPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "market-api-keys-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, providerKeysPath); err != nil {
		_ = os.Remove(providerKeysPath)
		if err := os.Rename(tmpPath, providerKeysPath); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
	}
	return nil
}

// ProviderAPIKey 返回生效的 API Key：本地界面保存优先，环境变量兜底。
func ProviderAPIKey(provider string) string {
	key, _ := ProviderAPIKeyWithSource(provider)
	return key
}

// ProviderAPIKeyWithSource 返回生效的 API Key 及其来源（"local" | "env" | "none"）。
func ProviderAPIKeyWithSource(provider string) (key, source string) {
	norm := strings.ToLower(strings.TrimSpace(provider))
	envVar, ok := ProviderKeyEnvVar(norm)
	if !ok {
		return "", "none"
	}
	providerKeysMu.Lock()
	loadProviderKeysDiskLocked()
	localKey := providerKeysLocal[norm]
	providerKeysMu.Unlock()
	if localKey != "" {
		return localKey, "local"
	}
	if envKey := strings.TrimSpace(os.Getenv(envVar)); envKey != "" {
		return envKey, "env"
	}
	return "", "none"
}

// ProviderAPIKeyFlags 返回本地存储与环境变量是否分别已配置（不暴露明文）。
func ProviderAPIKeyFlags(provider string) (hasLocal, hasEnv bool) {
	norm := strings.ToLower(strings.TrimSpace(provider))
	envVar, ok := ProviderKeyEnvVar(norm)
	if !ok {
		return false, false
	}
	providerKeysMu.Lock()
	loadProviderKeysDiskLocked()
	hasLocal = providerKeysLocal[norm] != ""
	providerKeysMu.Unlock()
	hasEnv = strings.TrimSpace(os.Getenv(envVar)) != ""
	return hasLocal, hasEnv
}

// SetLocalProviderAPIKey 将已核验的 API Key 写入本地文件并立即生效。
func SetLocalProviderAPIKey(provider, rawKey string) error {
	norm := strings.ToLower(strings.TrimSpace(provider))
	if _, ok := ProviderKeyEnvVar(norm); !ok {
		return fmt.Errorf("不支持的数据源: %s", provider)
	}
	key := strings.TrimSpace(rawKey)
	if key == "" {
		return fmt.Errorf("API Key 不能为空")
	}
	if strings.ContainsAny(key, "\r\n\t ") {
		return fmt.Errorf("API Key 包含空白或换行字符")
	}
	providerKeysMu.Lock()
	defer providerKeysMu.Unlock()
	loadProviderKeysDiskLocked()
	prev, hadPrev := providerKeysLocal[norm]
	providerKeysLocal[norm] = key
	if err := writeProviderKeysDiskLocked(); err != nil {
		if hadPrev {
			providerKeysLocal[norm] = prev
		} else {
			delete(providerKeysLocal, norm)
		}
		return err
	}
	return nil
}

// ClearLocalProviderAPIKey 清除本地保存的 API Key（不影响系统环境变量）。
func ClearLocalProviderAPIKey(provider string) error {
	norm := strings.ToLower(strings.TrimSpace(provider))
	if _, ok := ProviderKeyEnvVar(norm); !ok {
		return fmt.Errorf("不支持的数据源: %s", provider)
	}
	providerKeysMu.Lock()
	defer providerKeysMu.Unlock()
	loadProviderKeysDiskLocked()
	prev, hadPrev := providerKeysLocal[norm]
	delete(providerKeysLocal, norm)
	if err := writeProviderKeysDiskLocked(); err != nil {
		if hadPrev {
			providerKeysLocal[norm] = prev
		}
		return err
	}
	return nil
}

// MaskProviderAPIKey 生成脱敏显示串，界面绝不回显明文。
func MaskProviderAPIKey(key string) string {
	key = strings.TrimSpace(key)
	n := len(key)
	switch {
	case n == 0:
		return ""
	case n <= 4:
		return "••••"
	case n <= 10:
		return key[:2] + "••••" + key[n-2:]
	default:
		return key[:4] + "••••" + key[n-4:]
	}
}
