package market

import (
	"path/filepath"
	"testing"
)

func TestProviderKeysLocalPrecedencePersistenceAndMasking(t *testing.T) {
	file := filepath.Join(t.TempDir(), "market-api-keys.json")
	ConfigureProviderKeysFile(file)
	t.Cleanup(func() { ConfigureProviderKeysFile("") })

	t.Setenv("FUYAO_API_KEY", "example-test")
	key, src := ProviderAPIKeyWithSource(ProviderKeyFuyao)
	if key != "example-test" || src != "env" {
		t.Fatalf("expected env fallback, got key=%q src=%q", key, src)
	}

	if err := SetLocalProviderAPIKey(ProviderKeyFuyao, "local-fuyao-99998888"); err != nil {
		t.Fatal(err)
	}
	key, src = ProviderAPIKeyWithSource(ProviderKeyFuyao)
	if key != "local-fuyao-99998888" || src != "local" {
		t.Fatalf("local key should override env, got key=%q src=%q", key, src)
	}

	// Simulate restart by resetting in-memory cache and re-pointing to the same file.
	ConfigureProviderKeysFile("")
	ConfigureProviderKeysFile(file)
	key, src = ProviderAPIKeyWithSource(ProviderKeyFuyao)
	if key != "local-fuyao-99998888" || src != "local" {
		t.Fatalf("persisted local key did not survive reload: key=%q src=%q", key, src)
	}

	if err := ClearLocalProviderAPIKey(ProviderKeyFuyao); err != nil {
		t.Fatal(err)
	}
	key, src = ProviderAPIKeyWithSource(ProviderKeyFuyao)
	if key != "example-test" || src != "env" {
		t.Fatalf("clearing local key should fall back to env: key=%q src=%q", key, src)
	}

	if got := MaskProviderAPIKey("fy_live_abcdef1234"); got != "fy_l••••1234" {
		t.Fatalf("unexpected mask: %q", got)
	}
	if got := MaskProviderAPIKey("abcd"); got != "••••" {
		t.Fatalf("unexpected short mask: %q", got)
	}
	if err := SetLocalProviderAPIKey(ProviderKeyFuyao, "bad key with space"); err == nil {
		t.Fatal("key with whitespace should be rejected")
	}
}
