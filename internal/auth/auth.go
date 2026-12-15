// Package auth는 토큰을 찾고 OS 자격 증명 저장소에 저장한다.
// 토큰은 환경 변수(MYBOX_TOKEN)와 OS 자격 증명 저장소에서만 읽는다. 평문 파일에는 저장하지 않는다.
package auth

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/kall/mybox-cli/internal/mybox"
)

const (
	// EnvToken은 토큰 환경 변수 이름이다.
	EnvToken = "MYBOX_TOKEN"
	// EnvTokenExpiresAt은 환경 변수 토큰의 만료일(선택)이다. 예: 2027-02-16
	EnvTokenExpiresAt = "MYBOX_TOKEN_EXPIRES_AT"

	keyringService = "mybox-cli"
	keyringUser    = "default"

	// WarnBefore 안에 만료되면 경고한다.
	WarnBefore = 7 * 24 * time.Hour
)

// Source는 토큰을 읽은 위치다.
type Source string

const (
	SourceEnv     Source = "env"
	SourceKeyring Source = "keyring"
)

// Credential은 토큰과 메타데이터다.
type Credential struct {
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	SavedAt   time.Time  `json:"savedAt"`
	Source    Source     `json:"-"`
}

// Keyring은 OS 자격 증명 저장소 인터페이스다(테스트에서 바꿈).
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

type osKeyring struct{}

func (osKeyring) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (osKeyring) Set(s, u, v string) error        { return keyring.Set(s, u, v) }
func (osKeyring) Delete(s, u string) error        { return keyring.Delete(s, u) }

// Store는 토큰 저장소다.
type Store struct {
	Keyring Keyring
	Getenv  func(string) string
}

// NewStore는 OS 자격 증명 저장소를 쓰는 Store를 만든다.
func NewStore() *Store { return &Store{Keyring: osKeyring{}, Getenv: os.Getenv} }

// ErrNotFound는 저장된 토큰이 없다는 뜻이다.
var ErrNotFound = errors.New("token not found")

// Load는 환경 변수, OS 자격 증명 저장소 순서로 토큰을 찾는다.
func (s *Store) Load() (*Credential, error) {
	if t := strings.TrimSpace(s.Getenv(EnvToken)); t != "" {
		c := &Credential{Token: t, Source: SourceEnv}
		if v := s.Getenv(EnvTokenExpiresAt); v != "" {
			if at, err := ParseDate(v); err == nil {
				c.ExpiresAt = &at
			}
		}
		return c, nil
	}
	c, err := s.loadKeyring()
	if err == nil {
		return c, nil
	}
	if errors.Is(err, ErrNotFound) {
		return nil, mybox.NewError(mybox.CodeNoToken, mybox.ExitAuth, "토큰이 없습니다",
			"MYBOX_TOKEN 환경 변수를 설정하거나 'printf %s \"$PAT\" | mybox-cli auth login --token-stdin'을 실행하세요. 토큰은 MYBOX 웹 > 설정 > 계정 및 개인 액세스 토큰 관리에서 발급합니다.")
	}
	return nil, mybox.NewError(mybox.CodeNoToken, mybox.ExitAuth, "토큰이 없고 OS 자격 증명 저장소를 읽을 수 없습니다: "+err.Error(),
		"MYBOX_TOKEN 환경 변수를 설정하세요. Linux 서버에 Secret Service가 없으면 auth login을 쓸 수 없습니다.")
}

func (s *Store) loadKeyring() (*Credential, error) {
	v, err := s.Keyring.Get(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var c Credential
	if json.Unmarshal([]byte(v), &c) != nil || c.Token == "" {
		// 예전 형식이나 손상된 값은 토큰 문자열로 간주
		c = Credential{Token: strings.TrimSpace(v)}
	}
	c.Source = SourceKeyring
	return &c, nil
}

// Save는 토큰을 OS 자격 증명 저장소에 저장한다.
func (s *Store) Save(c *Credential) error {
	c.SavedAt = time.Now().UTC().Truncate(time.Second)
	b, _ := json.Marshal(c)
	if err := s.Keyring.Set(keyringService, keyringUser, string(b)); err != nil {
		return mybox.NewError(mybox.CodeKeyring, mybox.ExitUnknown, "OS 자격 증명 저장소에 저장할 수 없습니다: "+err.Error(),
			"Secret Service가 없는 환경이면 MYBOX_TOKEN 환경 변수를 사용하세요.")
	}
	return nil
}

// Delete는 저장한 토큰을 지운다. 없으면 false.
func (s *Store) Delete() (bool, error) {
	err := s.Keyring.Delete(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, mybox.NewError(mybox.CodeKeyring, mybox.ExitUnknown, "OS 자격 증명 저장소에서 지울 수 없습니다: "+err.Error(), "")
	}
	return true, nil
}

// ParseDate는 "2027-02-16" 또는 RFC 3339 날짜를 읽는다. 날짜만 있으면 그날 끝(KST)으로 본다.
func ParseDate(s string) (time.Time, error) {
	t, dateOnly, err := parseDate(s)
	if err != nil {
		return time.Time{}, err
	}
	if dateOnly {
		return t.Add(24*time.Hour - time.Second), nil
	}
	return t, nil
}

// ParseDateStart는 "2027-02-16" 또는 RFC 3339 날짜를 읽는다. 날짜만 있으면 그날 0시(KST)로 본다.
func ParseDateStart(s string) (time.Time, error) {
	t, _, err := parseDate(s)
	return t, err
}

func parseDate(s string) (t time.Time, dateOnly bool, err error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, false, nil
	}
	t, err = time.ParseInLocation("2006-01-02", s, KST)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}

// KST는 MYBOX가 쓰는 시간대다. tzdata 없이도 동작하도록 고정 오프셋을 쓴다.
var KST = time.FixedZone("KST", 9*60*60)

// DaysLeft는 만료까지 남은 일수다(올림). 만료일이 없으면 nil.
func (c *Credential) DaysLeft(now time.Time) *int {
	if c.ExpiresAt == nil {
		return nil
	}
	d := c.ExpiresAt.Sub(now)
	n := int(d.Hours() / 24)
	if d > 0 && d%(24*time.Hour) != 0 {
		n++
	}
	return &n
}
