package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kall/mybox-cli/internal/mybox"
	"github.com/kall/mybox-cli/skills"
)

// skill print, skill install. 토큰과 네트워크를 쓰지 않는다.

const (
	skillFileName  = "SKILL.md"
	skillDelimiter = "---\n"
	skillHashKey   = "installed_sha256"
	skillVerKey    = "version"
)

// DefaultSkillDir는 Claude Code 사용자 skill 디렉터리다.
func DefaultSkillDir(home string) string {
	return filepath.Join(home, ".claude", "skills", "mybox-cli")
}

// splitFrontmatter는 "---\n앞머리---\n본문"을 나눈다. 앞머리 끝 줄바꿈은 front에 남긴다.
// CRLF는 LF로 바꾼 뒤 나눈다.
func splitFrontmatter(doc []byte) (front, body []byte, ok bool) {
	doc = bytes.ReplaceAll(doc, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(doc, []byte(skillDelimiter)) {
		return nil, nil, false
	}
	rest := doc[len(skillDelimiter):]
	i := bytes.Index(rest, []byte("\n"+skillDelimiter))
	if i < 0 {
		return nil, nil, false
	}
	return rest[:i+1], rest[i+1+len(skillDelimiter):], true
}

func frontValue(front []byte, key string) string {
	for _, line := range strings.Split(string(front), "\n") {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

func setFrontValue(front []byte, key, value string) []byte {
	lines := strings.Split(string(front), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, key+":") {
			lines[i] = key + ": " + value
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func bodyHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// renderSkill은 내장 SKILL.md의 version을 실제 CLI 버전으로 바꾼다.
// installHash가 있으면 installed_sha256에 기록한다.
func renderSkill(installHash string) ([]byte, error) {
	front, body, ok := splitFrontmatter(skills.MyboxCLI)
	if !ok {
		return nil, mybox.NewError(mybox.CodeInternal, mybox.ExitUnknown, "내장 SKILL.md에 앞머리가 없습니다", "")
	}
	front = setFrontValue(front, skillVerKey, strconv.Quote(Build.Version))
	if installHash != "" {
		front = setFrontValue(front, skillHashKey, installHash)
	}
	var buf bytes.Buffer
	buf.WriteString(skillDelimiter)
	buf.Write(front)
	buf.WriteString(skillDelimiter)
	buf.Write(body)
	return buf.Bytes(), nil
}

// skillBodyHash는 설치본에 기록할 본문 해시를 돌려준다.
func skillBodyHash() (string, error) {
	_, body, ok := splitFrontmatter(skills.MyboxCLI)
	if !ok {
		return "", mybox.NewError(mybox.CodeInternal, mybox.ExitUnknown, "내장 SKILL.md에 앞머리가 없습니다", "")
	}
	return bodyHash(body), nil
}

// modifiedReason은 기존 설치본을 덮어쓰면 안 되는 이유다. 빈 값이면 고치지 않은 설치본이다.
func modifiedReason(doc []byte) string {
	front, body, ok := splitFrontmatter(doc)
	if !ok {
		return "no_record"
	}
	record := frontValue(front, skillHashKey)
	if record == "" {
		return "no_record"
	}
	if record != bodyHash(body) {
		return "modified"
	}
	return ""
}

func (a *App) skillCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "에이전트 skill(SKILL.md) 출력과 설치",
		Long: `실행 파일에 들어 있는 에이전트 skill 문서(SKILL.md)를 출력하거나 설치한다.
skill과 CLI의 버전은 항상 같다. CLI를 새 버전으로 바꾸면 'skill install'을 다시 실행한다.
토큰과 네트워크를 쓰지 않는다.`,
	}

	printCmd := &cobra.Command{
		Use:   "print",
		Short: "SKILL.md 내용을 출력 (JSON이 아닌 Markdown)",
		Long:  "SKILL.md를 stdout에 Markdown 그대로 출력한다. 앞머리 version은 현재 CLI 버전이다.",
		Example: examples(
			"mybox-cli skill print",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			doc, err := renderSkill("")
			if err != nil {
				return err
			}
			_, err = a.out.Write(doc)
			return err
		},
	}

	var dir string
	var force bool
	install := &cobra.Command{
		Use:   "install",
		Short: "SKILL.md를 Claude Code skill 디렉터리에 설치",
		Long: `SKILL.md를 설치한다. 기본 위치는 ~/.claude/skills/mybox-cli/SKILL.md다.
다른 에이전트의 skill 디렉터리에 두려면 --dir을 준다.

설치한 파일에는 본문 해시(installed_sha256)를 기록한다. 사용자가 고친 파일과
해시 기록이 없는 파일은 --force 없이 덮어쓰지 않는다(종료 코드 6).
결과 status: created(새로 씀), updated(고치지 않은 설치본을 바꿈), forced(--force로 덮어씀).`,
		Example: examples(
			"mybox-cli skill install",
			"mybox-cli skill install --dir ./.claude/skills/mybox-cli",
			"mybox-cli skill install --force",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			plan, err := planSkillInstall(dir, force)
			if err != nil {
				return err
			}
			if a.planLocal("skill 설치: " + plan.Path) {
				return nil
			}
			if err := plan.write(); err != nil {
				return err
			}
			return a.p.Print(okResult("skill-install", "path", plan.Path, "version", Build.Version, "status", plan.Status, "installedSha256", plan.Hash))
		},
	}
	install.Flags().StringVar(&dir, "dir", "", "설치할 디렉터리 (기본: ~/.claude/skills/mybox-cli)")
	install.Flags().BoolVar(&force, "force", false, "사용자가 고친 파일도 덮어씀")

	cmd.AddCommand(printCmd, install)
	return cmd
}

// skillInstall은 쓰기 전에 계산한 설치 계획이다.
type skillInstall struct {
	Path   string
	Status string
	Hash   string
	Doc    []byte
}

// planSkillInstall은 기존 파일을 확인하고 설치 계획을 만든다. 파일을 쓰지 않는다.
func planSkillInstall(dir string, force bool) (*skillInstall, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil, mybox.NewError(mybox.CodeLocalFile, mybox.ExitUsage, "홈 디렉터리를 찾을 수 없습니다", "--dir로 설치 위치를 주세요.")
		}
		dir = DefaultSkillDir(home)
	}
	path := filepath.Join(dir, skillFileName)
	status := "created"
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, mybox.NewError(mybox.CodeLocalFile, mybox.ExitUnknown, "기존 SKILL.md를 읽을 수 없습니다: "+err.Error(), "")
	default:
		status = "updated"
		if reason := modifiedReason(old); reason != "" {
			if !force {
				e := mybox.NewError(mybox.CodeLocalExists, mybox.ExitConflict,
					path+"는 설치한 뒤 고쳤거나 설치 기록이 없어서 덮어쓰지 않습니다", "덮어쓰려면 --force를 붙이세요.")
				e.Details = map[string]string{"path": path, "reason": reason}
				return nil, e
			}
			status = "forced"
		}
	}
	hash, err := skillBodyHash()
	if err != nil {
		return nil, err
	}
	doc, err := renderSkill(hash)
	if err != nil {
		return nil, err
	}
	return &skillInstall{Path: path, Status: status, Hash: hash, Doc: doc}, nil
}

// write는 설치 계획을 디스크에 쓴다. 같은 디렉터리의 임시 파일에 쓴 뒤 이름을 바꾼다.
func (s *skillInstall) write() error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return mybox.NewError(mybox.CodeLocalFile, mybox.ExitUnknown, "설치 디렉터리를 만들 수 없습니다: "+err.Error(), "")
	}
	tmp, err := os.CreateTemp(dir, ".SKILL.md.*")
	if err != nil {
		return mybox.NewError(mybox.CodeLocalFile, mybox.ExitUnknown, "SKILL.md를 쓸 수 없습니다: "+err.Error(), "")
	}
	_, werr := tmp.Write(s.Doc)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), s.Path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return mybox.NewError(mybox.CodeLocalFile, mybox.ExitUnknown, "SKILL.md를 쓸 수 없습니다: "+werr.Error(), "")
	}
	return nil
}
