package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// Config ============================================
// DATAMODELLER FÖR CONFIG
// ============================================
var configMutex sync.Mutex

type Config struct {
	Foreningar map[string]Association `yaml:"foreningar"`
	Settings   Settings               `yaml:"settings"`
}

type Association struct {
	Id        string   `yaml:"-"`
	Name      string   `yaml:"namn"`
	OrgNummer string   `yaml:"org_nummer"`
	Body      []string `yaml:"organ"`
}

type Settings struct {
	CreateZIP         bool `yaml:"create_zip"`
	UseOpenTimeStamps bool `yaml:"use_open_time_stamps"`
}

// DefaultConfig returnerar standardkonfigurationen som används när
// .tooling/config.yaml saknas.
func DefaultConfig() Config {
	return Config{
		Foreningar: map[string]Association{},
		Settings:   Settings{CreateZIP: true, UseOpenTimeStamps: false},
	}
}

// LoadConfig läser .tooling/config.yaml under projRoot. Saknas filen returneras
// DefaultConfig. Funktionen skriver aldrig till disk; konfigurationen skapas av
// FirstTimeRun eller SaveConfig.
func LoadConfig(projRoot string) (Config, error) {
	configMutex.Lock()
	defer configMutex.Unlock()

	configPath := filepath.Join(projRoot, ".tooling", "config.yaml")

	data, err := os.ReadFile(configPath)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("kunde inte läsa konfigurationen %s: %w", configPath, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("ogiltig konfiguration: %w", err)
	}
	if cfg.Foreningar == nil {
		cfg.Foreningar = map[string]Association{}
	}

	for key, org := range cfg.Foreningar {
		org.Id = key
		cfg.Foreningar[key] = org
	}
	return cfg, nil
}

func SaveConfig(projRoot string, cfg Config) error {
	configMutex.Lock()
	defer configMutex.Unlock()
	return saveConfigLocked(projRoot, cfg)
}

func saveConfigLocked(projRoot string, cfg Config) error {
	configPath := filepath.Join(projRoot, ".tooling", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return fmt.Errorf("could not make configpath: %w", err)
	}
	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return fmt.Errorf("could not serialize config: %w", err)
	}
	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		return fmt.Errorf("could not write config: %w", err)
	}
	return nil
}
