package auth

import (
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/kall/mybox-cli/internal/mybox"
)

func newTestStore(env map[string]string) *Store {
	keyring.MockInit()
	return &Store{Keyring: osKeyring{}, Getenv: func(k string) string { return env[k] }}
}

func TestLoadOrder(t *testing.T) {
	s := newTestStore(map[string]string{})
	if _, err := s.Load(); mybox.AsError(err).Code != mybox.CodeNoToken || mybox.AsError(err).ExitCode() != mybox.ExitAuth {
		t.Fatalf("no token: %v", err)
	}

	exp := time.Date(2027, 2, 16, 23, 59, 59, 0, KST)
	if err := s.Save(&Credential{Token: "mbx_pat_keyring", ExpiresAt: &exp}); err != nil {
		t.Fatal(err)
	}
	c, err := s.Load()
	if err != nil || c.Token != "mbx_pat_keyring" || c.Source != SourceKeyring || !c.ExpiresAt.Equal(exp) {
		t.Fatalf("keyring: %+v %v", c, err)
	}

	// 환경 변수가 우선
	s.Getenv = func(k string) string {
		return map[string]string{EnvToken: " mbx_pat_env ", EnvTokenExpiresAt: "2027-01-01"}[k]
	}
	c, err = s.Load()
	if err != nil || c.Token != "mbx_pat_env" || c.Source != SourceEnv || c.ExpiresAt == nil {
		t.Fatalf("env: %+v %v", c, err)
	}

	removed, err := s.Delete()
	if err != nil || !removed {
		t.Fatalf("delete: %v %v", removed, err)
	}
	removed, _ = s.Delete()
	if removed {
		t.Fatal("second delete should report false")
	}
}

func TestDaysLeft(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, KST)
	exp, _ := ParseDate("2026-11-25")
	c := &Credential{ExpiresAt: &exp}
	if d := *c.DaysLeft(now); d != 8 {
		t.Fatalf("days left: %d", d)
	}
	past := now.Add(-time.Hour)
	c.ExpiresAt = &past
	if d := *c.DaysLeft(now); d > 0 {
		t.Fatalf("expired: %d", d)
	}
	if (&Credential{}).DaysLeft(now) != nil {
		t.Fatal("nil expected")
	}
}

func TestParseDateStart(t *testing.T) {
	got, err := ParseDateStart("2026-11-25")
	want := time.Date(2026, 11, 25, 0, 0, 0, 0, KST)
	if err != nil || !got.Equal(want) {
		t.Fatalf("날짜만: %v %v", got, err)
	}
	rfc := "2026-11-25T10:30:00+09:00"
	got, err = ParseDateStart(rfc)
	if err != nil || got.Format(time.RFC3339) != rfc {
		t.Fatalf("RFC 3339: %v %v", got, err)
	}
	if _, err := ParseDateStart("2026/11/25"); err == nil {
		t.Fatal("잘못된 형식은 오류여야 합니다")
	}
}
