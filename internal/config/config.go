package config

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	SaveModeManualAndClose   = "manual-and-close"
	SaveModeIntervalAndClose = "interval-and-close"
	SaveModeManualOnly       = "manual-only"
)

// Config holds non-secret workspace preferences and optional local secrets
// loaded from an ignored config.local.yaml file.
type Config struct {
	WorkspaceDir        string        `yaml:"workspace_dir"`
	SaveMode            string        `yaml:"save_mode"`
	AutoSaveIntervalSec int           `yaml:"auto_save_interval_sec"`
	MaxSnapshots        int           `yaml:"max_snapshots"`
	ThemeMode           string        `yaml:"theme_mode"` // system | light | dark
	EditorFont          string        `yaml:"editor_font"`
	EditorFontSize      int           `yaml:"editor_font_size"`
	UIFont              string        `yaml:"ui_font"`
	UIFontSize          int           `yaml:"ui_font_size"`
	SidebarWidth        float32       `yaml:"sidebar_width,omitempty"`
	InspectorWidth      float32       `yaml:"inspector_width,omitempty"`
	AI                  AIConfig      `yaml:"ai"`
	Sync                SyncConfig    `yaml:"sync"`
	Updater             UpdaterConfig `yaml:"updater"`
}

// AIConfig configures AI streaming providers. Secrets must live only in config.local.yaml.
type AIConfig struct {
	DefaultProvider string         `yaml:"default_provider"` // deepseek | agy
	DeepSeek        DeepSeekConfig `yaml:"deepseek"`
	AgyCLI          AgyCLIConfig   `yaml:"agy_cli"`
}

type DeepSeekConfig struct {
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
}

type AgyCLIConfig struct {
	BinaryPath string   `yaml:"binary_path"`
	ExtraArgs  []string `yaml:"extra_args"`
}

type SyncConfig struct {
	OSS OSSConfig `yaml:"oss"`
}

type OSSConfig struct {
	Endpoint        string `yaml:"endpoint"`
	Bucket          string `yaml:"bucket"`
	Prefix          string `yaml:"prefix"`
	Region          string `yaml:"region"`
	AccessKeyID     string `yaml:"access_key_id"`
	AccessKeySecret string `yaml:"access_key_secret"`
}

type UpdaterConfig struct {
	GitHubRepo         string `yaml:"github_repo"`
	AutoCheckOnStartup bool   `yaml:"auto_check_on_startup"`
	AutoDownload       bool   `yaml:"auto_download"`
}

// Default returns the default configuration with empty secret placeholders.
func Default() *Config {
	home, _ := os.UserHomeDir()
	ws := filepath.Join(".", "Workspace")
	if home != "" {
		ws = filepath.Join(home, "Documents", "goWriteWorkspace")
	}
	return &Config{
		WorkspaceDir:        ws,
		SaveMode:            SaveModeManualAndClose,
		AutoSaveIntervalSec: 30,
		MaxSnapshots:        10,
		ThemeMode:           "system",
		EditorFont:          "",
		EditorFontSize:      17,
		UIFont:              "",
		UIFontSize:          14,
		SidebarWidth:        256,
		InspectorWidth:      340,
		AI: AIConfig{
			DefaultProvider: "deepseek",
			DeepSeek: DeepSeekConfig{
				BaseURL: "https://api.deepseek.com",
				Model:   "deepseek-chat",
			},
			AgyCLI: AgyCLIConfig{
				BinaryPath: detectAgyBinary(),
			},
		},
		Sync: SyncConfig{
			OSS: OSSConfig{
				Region: "auto",
			},
		},
		Updater: UpdaterConfig{
			GitHubRepo:         "gzp233/goWrite",
			AutoCheckOnStartup: true,
			AutoDownload:       false,
		},
	}
}

// Load reads a local YAML config file on top of Default().
// Missing files are not an error and return defaults cleanly.
func Load(path string) (*Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	cfg.Normalize()
	return cfg, nil
}

// Normalize clamps intervals, snapshot counts, and fills missing defaults.
func (c *Config) Normalize() {
	def := Default()
	if c.WorkspaceDir == "" {
		c.WorkspaceDir = def.WorkspaceDir
	}
	switch c.SaveMode {
	case SaveModeManualAndClose, SaveModeIntervalAndClose, SaveModeManualOnly:
	default:
		c.SaveMode = SaveModeManualAndClose
	}
	if c.AutoSaveIntervalSec <= 0 {
		c.AutoSaveIntervalSec = 30
	} else if c.AutoSaveIntervalSec < 5 {
		c.AutoSaveIntervalSec = 5
	} else if c.AutoSaveIntervalSec > 3600 {
		c.AutoSaveIntervalSec = 3600
	}
	if c.MaxSnapshots <= 0 {
		c.MaxSnapshots = 10
	} else if c.MaxSnapshots > 100 {
		c.MaxSnapshots = 100
	}
	switch c.ThemeMode {
	case "system", "light", "dark":
	default:
		c.ThemeMode = "system"
	}
	if c.EditorFontSize <= 0 {
		c.EditorFontSize = 17
	} else if c.EditorFontSize < 14 {
		c.EditorFontSize = 14
	} else if c.EditorFontSize > 26 {
		c.EditorFontSize = 26
	}
	if c.UIFontSize <= 0 {
		c.UIFontSize = 14
	} else if c.UIFontSize < 12 {
		c.UIFontSize = 12
	} else if c.UIFontSize > 20 {
		c.UIFontSize = 20
	}
	if c.SidebarWidth <= 0 {
		c.SidebarWidth = def.SidebarWidth
	} else if c.SidebarWidth < 180 {
		c.SidebarWidth = 180
	} else if c.SidebarWidth > 420 {
		c.SidebarWidth = 420
	}
	if c.InspectorWidth <= 0 {
		c.InspectorWidth = def.InspectorWidth
	} else if c.InspectorWidth < 260 {
		c.InspectorWidth = 260
	} else if c.InspectorWidth > 560 {
		c.InspectorWidth = 560
	}
	if c.AI.DefaultProvider == "" {
		c.AI.DefaultProvider = "deepseek"
	}
	if c.AI.DeepSeek.BaseURL == "" {
		c.AI.DeepSeek.BaseURL = def.AI.DeepSeek.BaseURL
	}
	if c.AI.DeepSeek.Model == "" {
		c.AI.DeepSeek.Model = def.AI.DeepSeek.Model
	}
	if c.AI.AgyCLI.BinaryPath == "" {
		c.AI.AgyCLI.BinaryPath = "agy"
	}
	if c.Updater.GitHubRepo == "" {
		c.Updater.GitHubRepo = def.Updater.GitHubRepo
	}
}

func detectAgyBinary() string {
	if p, err := exec.LookPath("agy"); err == nil && p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidate := filepath.Join(home, ".local", "bin", "agy")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "agy"
}

// UserConfigPath returns the per-user configuration file path under the OS user config directory.
func UserConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "GoWrite", "config.yaml"), nil
}

// ValidateWorkspace separates the synchronized tree from the settings directory
// even when a user selects it through a symlink or a differently cased path.
func ValidateWorkspace(workspace, settings string) error {
	if settings == "" {
		return nil
	}
	ws, err := canonicalPath(workspace)
	if err != nil {
		return err
	}
	cfg, err := canonicalPath(settings)
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		ws, cfg = strings.ToLower(ws), strings.ToLower(cfg)
	}
	dir := filepath.Dir(cfg)
	// The legacy file may live directly in the project's current directory.
	protected := dir
	if filepath.Base(cfg) == "config.local.yaml" {
		protected = cfg
	}
	inside := func(root, target string) bool {
		rel, err := filepath.Rel(root, target)
		return err == nil && filepath.IsLocal(rel)
	}
	if inside(ws, protected) || inside(protected, ws) {
		return errors.New("工作区必须与保存密钥的配置目录分开")
	}
	return nil
}

func canonicalPath(name string) (string, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return real, err
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return "", err
	}
	real, err = canonicalPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, filepath.Base(abs)), nil
}

// LoadOrInit loads configuration from userCfgPath if it exists.
// Otherwise it migrates legacyLocalPath if present, or initializes defaults,
// and writes the resulting config to userCfgPath automatically.
func LoadOrInit(userCfgPath, legacyLocalPath string) (*Config, error) {
	if userCfgPath != "" {
		if _, err := os.Stat(userCfgPath); err == nil {
			return Load(userCfgPath)
		}
	}
	var cfg *Config
	var err error
	if legacyLocalPath != "" {
		if _, statErr := os.Stat(legacyLocalPath); statErr == nil {
			cfg, err = Load(legacyLocalPath)
			if err != nil {
				return nil, err
			}
		}
	}
	if cfg == nil {
		cfg = Default()
		cfg.Normalize()
	}
	if userCfgPath != "" {
		if err := cfg.Save(userCfgPath); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

// Save writes the full configuration atomically to the user-local config directory (mode 0600).
// It must only be called with the user config path, never inside the OSS-synced WorkspaceDir.
func (c *Config) Save(path string) error {
	c.Normalize()
	if err := ValidateWorkspace(c.WorkspaceDir, path); err != nil {
		return err
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gowrite-config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return fmt.Errorf("无法保存用户配置: %w", err)
	}
	return os.Rename(tmp.Name(), path)
}

// SaveNonSecrets writes only non-secret workspace preferences so API keys and OSS
// credentials are never persisted by the app into synced or tracked files.
func (c *Config) SaveNonSecrets(path string) error {
	clean := *c
	clean.AI.DeepSeek.APIKey = ""
	clean.Sync.OSS.AccessKeyID = ""
	clean.Sync.OSS.AccessKeySecret = ""
	data, err := yaml.Marshal(&clean)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
