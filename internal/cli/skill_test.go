package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/kall/mybox-cli/skills"
)

var placeholderRe = regexp.MustCompile(`<[^<>\s]+>`)

// splitShellWords는 예시 줄을 sh처럼 낱말로 나눈다. 작은따옴표와 큰따옴표만 안다.
// 파이프와 리다이렉트는 따옴표 밖에 쓰지 않는다.
func splitShellWords(line string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case strings.ContainsRune("|<>;&`$\\", r):
			return nil, fmt.Errorf("따옴표 밖에 셸 문자 %q를 쓰지 않는다", r)
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, errors.New("따옴표가 닫히지 않음")
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// checkExampleLine은 예시 한 줄을 명령 트리로 실행 직전까지 검사한다.
func checkExampleLine(line string) error {
	line = placeholderRe.ReplaceAllString(line, "id:x")
	words, err := splitShellWords(line)
	if err != nil {
		return err
	}
	if len(words) == 0 || words[0] != "mybox-cli" {
		return errors.New("mybox-cli로 시작하지 않음")
	}
	root := (&App{}).newRoot()
	cmd, rest, err := root.Find(words[1:])
	if err != nil {
		return fmt.Errorf("명령을 찾을 수 없음: %w", err)
	}
	if !cmd.Runnable() {
		return fmt.Errorf("%s는 실행할 수 있는 명령이 아님", cmd.CommandPath())
	}
	if err := cmd.ParseFlags(rest); err != nil {
		return fmt.Errorf("옵션 오류: %w", err)
	}
	if err := cmd.ValidateArgs(cmd.Flags().Args()); err != nil {
		return fmt.Errorf("인자 오류: %w", err)
	}
	return nil
}

// TestSkillExamples는 SKILL.md 코드 블록의 mybox-cli 명령이 실제 명령 트리에 맞는지 검사한다.
func TestSkillExamples(t *testing.T) {
	_, body, ok := splitFrontmatter(skills.MyboxCLI)
	if !ok {
		t.Fatal("SKILL.md에 앞머리가 없음")
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	inCode, n := false, 0
	for i := 1; sc.Scan(); i++ {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if !inCode || !strings.HasPrefix(line, "mybox-cli ") {
			continue
		}
		n++
		if err := checkExampleLine(line); err != nil {
			t.Errorf("SKILL.md 본문 %d행 %q: %v", i, line, err)
		}
	}
	if n < 10 {
		t.Errorf("검사한 예시가 너무 적음: %d", n)
	}
}

func TestSkillFrontmatter(t *testing.T) {
	front, _, ok := splitFrontmatter(skills.MyboxCLI)
	if !ok {
		t.Fatal("SKILL.md에 앞머리가 없음")
	}
	for _, key := range []string{"name", "description", skillVerKey} {
		if frontValue(front, key) == "" {
			t.Errorf("앞머리에 %s가 없음", key)
		}
	}
	if got := frontValue(front, "name"); got != "mybox-cli" {
		t.Errorf("name = %q", got)
	}
	if !bytes.Contains(front, []byte(skillHashKey+":")) {
		t.Errorf("앞머리에 %s 줄이 없음", skillHashKey)
	}
}
