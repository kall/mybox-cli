package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kall/mybox-cli/internal/mybox"
)

// clearEnv는 테스트가 실제 환경 변수에 영향받지 않게 한다.
func clearEnv(t *testing.T) {
	t.Helper()
	t.Setenv("MYBOX_CONFIG", filepath.Join(t.TempDir(), "none.yaml"))
	for _, k := range []string{"MYBOX_BASE_URL", "MYBOX_TIMEOUT", "MYBOX_RETRY_BASE_DELAY", "MYBOX_RETRY_MAX_ATTEMPTS", "MYBOX_PRETTY"} {
		t.Setenv(k, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != mybox.DefaultBaseURL || c.Timeout != 60*time.Second || c.Retry.MaxAttempts != mybox.DefaultRetryPolicy.MaxAttempts {
		t.Fatalf("기본값: %+v", c)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("MYBOX_BASE_URL", "http://example.test")
	t.Setenv("MYBOX_TIMEOUT", "5s")
	t.Setenv("MYBOX_RETRY_MAX_ATTEMPTS", "2")
	t.Setenv("MYBOX_RETRY_BASE_DELAY", "10ms")
	t.Setenv("MYBOX_PRETTY", "true")

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "http://example.test" || c.Timeout != 5*time.Second || c.Retry.MaxAttempts != 2 ||
		c.Retry.BaseDelay != 10*time.Millisecond || !c.Output.Pretty {
		t.Fatalf("환경 변수 반영: %+v", c)
	}
}

func TestLoadBadPretty(t *testing.T) {
	clearEnv(t)
	t.Setenv("MYBOX_PRETTY", "yes")
	_, err := Load()
	if e := mybox.AsError(err); e.Code != mybox.CodeUsage {
		t.Fatalf("잘못된 MYBOX_PRETTY는 사용법 오류여야 합니다: %v", err)
	}
}
