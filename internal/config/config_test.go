package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMissingReturnsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "does-not-exist.yaml"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.AutoSaveIntervalSec != 30 {
		t.Fatalf("expected 30s default interval, got %d", cfg.AutoSaveIntervalSec)
	}
	if cfg.MaxSnapshots != 10 {
		t.Fatalf("expected 10 snapshots default, got %d", cfg.MaxSnapshots)
	}
	if cfg.Updater.GitHubRepo != "gzp233/goWrite" {
		t.Fatalf("unexpected repo: %s", cfg.Updater.GitHubRepo)
	}
}

func TestLoadAndNormalizeClampsBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.local.yaml")
	content := `
save_mode: interval-and-close
auto_save_interval_sec: 1
max_snapshots: 5
ai:
  deepseek:
    api_key: "sk-test-secret"
sync:
  oss:
    access_key_id: "ak-test"
    access_key_secret: "sk-oss-secret"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.AutoSaveIntervalSec != 5 {
		t.Fatalf("expected clamped min 5, got %d", cfg.AutoSaveIntervalSec)
	}
	if cfg.AI.DeepSeek.APIKey != "sk-test-secret" {
		t.Fatalf("expected api key loaded from local file")
	}

	out := filepath.Join(dir, "prefs.yaml")
	if err := cfg.SaveNonSecrets(out); err != nil {
		t.Fatalf("SaveNonSecrets failed: %v", err)
	}
	saved, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AI.DeepSeek.APIKey != "" || saved.Sync.OSS.AccessKeyID != "" || saved.Sync.OSS.AccessKeySecret != "" {
		t.Fatalf("secrets must never be written by SaveNonSecrets")
	}
}

func TestLoadOrInitCreatesAndMigratesUserConfig(t *testing.T) {
	dir := t.TempDir()
	userPath := filepath.Join(dir, "GoWrite", "config.yaml")
	legacyPath := filepath.Join(dir, "config.local.yaml")

	// 1. Initializes defaults when neither exists
	cfg1, err := LoadOrInit(userPath, legacyPath)
	if err != nil {
		t.Fatalf("LoadOrInit failed: %v", err)
	}
	if _, err := os.Stat(userPath); err != nil {
		t.Fatalf("expected user config created at %s: %v", userPath, err)
	}
	if cfg1.AutoSaveIntervalSec != 30 {
		t.Fatalf("unexpected interval: %d", cfg1.AutoSaveIntervalSec)
	}

	// 2. Migrates legacy config when userPath does not exist yet
	userPath2 := filepath.Join(dir, "GoWrite2", "config.yaml")
	if err := os.WriteFile(legacyPath, []byte("auto_save_interval_sec: 45\nai:\n  deepseek:\n    api_key: sk-migrated\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadOrInit(userPath2, legacyPath)
	if err != nil {
		t.Fatalf("LoadOrInit migration failed: %v", err)
	}
	if cfg2.AutoSaveIntervalSec != 45 || cfg2.AI.DeepSeek.APIKey != "sk-migrated" {
		t.Fatalf("expected migrated settings, got interval=%d key=%q", cfg2.AutoSaveIntervalSec, cfg2.AI.DeepSeek.APIKey)
	}
	reloaded, err := Load(userPath2)
	if err != nil || reloaded.AI.DeepSeek.APIKey != "sk-migrated" {
		t.Fatalf("expected persisted migrated key, got %+v err=%v", reloaded, err)
	}
}

func TestSaveNonSecretsStripsEveryCredential(t *testing.T) {
	cfg := Default()
	cfg.AI.DeepSeek.APIKey = "sk-secret"
	cfg.Sync.OSS.AccessKeyID = "AKID-SECRET"
	cfg.Sync.OSS.AccessKeySecret = "OSS-SECRET"

	out := filepath.Join(t.TempDir(), "config.export.yaml")
	if err := cfg.SaveNonSecrets(out); err != nil {
		t.Fatalf("SaveNonSecrets: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk-secret", "AKID-SECRET", "OSS-SECRET"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("secret %q leaked into the exported template:\n%s", secret, raw)
		}
	}
	// Non-secret settings must survive so the template is still useful.
	if !strings.Contains(string(raw), "deepseek-chat") {
		t.Fatalf("non-secret model name should be preserved:\n%s", raw)
	}
}

func TestConfigCannotBeSavedInsideWorkspace(t *testing.T) {
	cfg := Default()
	cfg.WorkspaceDir = t.TempDir()
	cfg.AI.DeepSeek.APIKey = "test-key"
	name := filepath.Join(cfg.WorkspaceDir, "GoWrite", "config.yaml")
	if err := cfg.Save(name); err == nil {
		t.Fatal("expected overlapping workspace and config directories to be rejected")
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("sensitive config was written to the workspace: %v", err)
	}
}

func TestSidebarAndInspectorWidthsNormalizeAndPersist(t *testing.T) {
	cfg := Default()
	if cfg.SidebarWidth != 256 || cfg.InspectorWidth != 340 {
		t.Fatalf("unexpected default panel widths: sidebar=%v inspector=%v", cfg.SidebarWidth, cfg.InspectorWidth)
	}
	cfg.SidebarWidth = 80
	cfg.InspectorWidth = 900
	cfg.Normalize()
	if cfg.SidebarWidth != 180 || cfg.InspectorWidth != 560 {
		t.Fatalf("expected clamped widths (180, 560), got (%v, %v)", cfg.SidebarWidth, cfg.InspectorWidth)
	}

	path := filepath.Join(t.TempDir(), "GoWrite", "config.yaml")
	cfg.SidebarWidth = 300
	cfg.InspectorWidth = 410
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if reloaded.SidebarWidth != 300 || reloaded.InspectorWidth != 410 {
		t.Fatalf("expected persisted widths (300, 410), got (%v, %v)", reloaded.SidebarWidth, reloaded.InspectorWidth)
	}
}
