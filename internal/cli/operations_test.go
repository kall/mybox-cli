package cli

import (
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"
)

// TestOperationsCoverAllAPIs는 api/openapi.yaml의 모든 operation에 대응 명령이 있는지 검사한다.
func TestOperationsCoverAllAPIs(t *testing.T) {
	b, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, methods := range spec.Paths {
		for m, v := range methods {
			op, ok := v.(map[string]any)
			if !ok || m == "parameters" {
				continue
			}
			ops = append(ops, op["operationId"].(string))
		}
	}
	sort.Strings(ops)
	if len(ops) != 20 {
		t.Errorf("명세의 operation 수가 20이 아닙니다: %d", len(ops))
	}

	root := (&App{}).newRoot()
	for _, op := range ops {
		cmds, ok := Operations[op]
		if !ok {
			t.Errorf("operation %s에 대응하는 명령이 없습니다 (internal/cli/schema.go Operations)", op)
			continue
		}
		for _, path := range cmds {
			if findCommand(root, path) == nil {
				t.Errorf("operation %s: 명령 %q가 없습니다", op, path)
			}
		}
	}
	for op := range Operations {
		found := false
		for _, o := range ops {
			found = found || o == op
		}
		if !found {
			t.Errorf("Operations의 %s가 명세에 없습니다", op)
		}
	}
}

func findCommand(root *cobra.Command, path string) *cobra.Command {
	cur := root
	for _, name := range strings.Fields(path) {
		var next *cobra.Command
		for _, c := range cur.Commands() {
			if c.Name() == name {
				next = c
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	return cur
}

// TestEveryCommandHasExample은 실행 가능한 명령마다 도움말 예시가 있는지 검사한다(에이전트용).
func TestEveryCommandHasExample(t *testing.T) {
	root := (&App{}).newRoot()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			if sub.Runnable() && sub.Example == "" && !slices.Contains([]string{"version", "logout"}, sub.Name()) {
				t.Errorf("%s: Example이 없습니다", sub.CommandPath())
			}
			walk(sub)
		}
	}
	walk(root)
}
