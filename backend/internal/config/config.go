package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"ops-platform/backend/internal/services"
)

type Config struct {
	ServerAddr     string
	TrustedProxies []string
	PostgresDSN    string
	RedisAddr      string
	RedisPassword  string
	RedisDB        int
	JWTSecret      string
	ConfigRoot     string
}

func Load() *Config {
	_ = godotenv.Load()

	configRoot := getEnv("CONFIG_ROOT", "")
	if configRoot == "" {
		configRoot = DiscoverConfigRoot()
	}

	return &Config{
		ServerAddr:     getEnv("SERVER_ADDR", ":8080"),
		TrustedProxies: getEnvList("TRUSTED_PROXIES"),
		PostgresDSN:    getEnv("POSTGRES_DSN", ""),
		RedisAddr:      getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:  getEnv("REDIS_PASSWORD", ""),
		RedisDB:        getEnvInt("REDIS_DB", 0),
		JWTSecret:      getEnv("JWT_SECRET", ""),
		ConfigRoot:     configRoot,
	}
}

func getEnvList(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}

	items := strings.Split(raw, ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		if value := strings.TrimSpace(item); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func (config *Config) Validate() error {
	if strings.TrimSpace(config.PostgresDSN) == "" {
		return fmt.Errorf("POSTGRES_DSN is required")
	}
	if services.IsWeakSecret(config.JWTSecret) {
		return fmt.Errorf("JWT_SECRET is required and must be at least 32 characters, not a default value")
	}
	return nil
}

func getEnv(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}

	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}

	return i
}

// ResolveConfigDir returns the absolute directory for a config category under CONFIG_ROOT.
// CONFIG_ROOT should point to the repository-level configs directory, for example:
//
//	/root/ops-platform/configs
func ResolveConfigDir(category string) (string, error) {
	category = filepath.Clean(category)
	if category == "." || category == string(filepath.Separator) || category == "" {
		return "", fmt.Errorf("config category is required")
	}
	if filepath.IsAbs(category) || category == ".." || len(category) >= 3 && category[:3] == "../" {
		return "", fmt.Errorf("invalid config category: %s", category)
	}

	root := getEnv("CONFIG_ROOT", "")
	if root == "" {
		root = DiscoverConfigRoot()
	}
	if root == "" {
		return "", fmt.Errorf("CONFIG_ROOT is not set and configs directory could not be discovered")
	}
	return filepath.Join(root, category), nil
}

// DiscoverConfigRoot finds the repository-level configs directory from common runtime locations.
// It is only a local-development fallback. Production/systemd/docker should set CONFIG_ROOT explicitly.
func DiscoverConfigRoot() string {
	candidates := []string{}

	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}

	seen := map[string]struct{}{}
	for _, start := range candidates {
		for _, dir := range ancestorDirs(start, 8) {
			if _, ok := seen[dir]; ok {
				continue
			}
			seen[dir] = struct{}{}

			// When start is already the configs directory.
			if filepath.Base(dir) == "configs" {
				if info, err := os.Stat(dir); err == nil && info.IsDir() {
					return dir
				}
			}

			candidate := filepath.Join(dir, "configs")
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

func ancestorDirs(start string, maxDepth int) []string {
	start = filepath.Clean(start)
	items := []string{}
	for i := 0; i <= maxDepth; i++ {
		items = append(items, start)
		parent := filepath.Dir(start)
		if parent == start {
			break
		}
		start = parent
	}
	return items
}
