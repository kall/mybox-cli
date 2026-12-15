// Package config는 설정 파일과 환경 변수를 읽는다.
// 우선순위: 환경 변수 > 설정 파일 > 기본값.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/kall/mybox-cli/internal/mybox"
)

// Config는 CLI 설정이다.
type Config struct {
	BaseURL string        `yaml:"base_url"`
	Timeout time.Duration `yaml:"timeout"`
	Retry   struct {
		MaxAttempts int           `yaml:"max_attempts"`
		BaseDelay   time.Duration `yaml:"base_delay"`
	} `yaml:"retry"`
	Output struct {
		Pretty bool `yaml:"pretty"`
	} `yaml:"output"`

	Path string `yaml:"-"` // 읽은 설정 파일 경로(없으면 빈 값)
}

// DefaultPath는 기본 설정 파일 경로다. $MYBOX_CONFIG가 있으면 그 값을 쓴다.
func DefaultPath() string {
	if p := os.Getenv("MYBOX_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "mybox-cli", "config.yaml")
}

// Load는 설정을 읽는다. 파일이 없으면 기본값을 쓴다.
func Load() (*Config, error) {
	c := &Config{BaseURL: mybox.DefaultBaseURL, Timeout: 60 * time.Second}
	c.Retry.MaxAttempts = mybox.DefaultRetryPolicy.MaxAttempts
	c.Retry.BaseDelay = mybox.DefaultRetryPolicy.BaseDelay

	if p := DefaultPath(); p != "" {
		b, err := os.ReadFile(p)
		switch {
		case err == nil:
			if err := yaml.Unmarshal(b, c); err != nil {
				return nil, mybox.UsageError("설정 파일을 읽을 수 없습니다 (%s): %v", p, err)
			}
			c.Path = p
		case !os.IsNotExist(err):
			return nil, mybox.UsageError("설정 파일을 열 수 없습니다 (%s): %v", p, err)
		}
	}

	if v := os.Getenv("MYBOX_BASE_URL"); v != "" {
		c.BaseURL = v
	}
	if err := envDuration("MYBOX_TIMEOUT", &c.Timeout); err != nil {
		return nil, err
	}
	if err := envDuration("MYBOX_RETRY_BASE_DELAY", &c.Retry.BaseDelay); err != nil {
		return nil, err
	}
	if v := os.Getenv("MYBOX_RETRY_MAX_ATTEMPTS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return nil, mybox.UsageError("MYBOX_RETRY_MAX_ATTEMPTS는 1 이상의 정수여야 합니다: %s", v)
		}
		c.Retry.MaxAttempts = n
	}
	if v := os.Getenv("MYBOX_PRETTY"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, mybox.UsageError("MYBOX_PRETTY는 true 또는 false여야 합니다: %s", v)
		}
		c.Output.Pretty = b
	}
	return c, nil
}

func envDuration(name string, dst *time.Duration) error {
	v := os.Getenv(name)
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return mybox.UsageError("%s 형식이 올바르지 않습니다 (예: 30s): %s", name, v)
	}
	*dst = d
	return nil
}

// String은 설정 요약이다.
func (c *Config) String() string {
	return fmt.Sprintf("base_url=%s timeout=%s retry=%d", c.BaseURL, c.Timeout, c.Retry.MaxAttempts)
}
