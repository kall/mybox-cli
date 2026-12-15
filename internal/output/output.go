// Package output은 결과와 오류를 출력한다.
// stdout에는 결과만, stderr에는 진행 상황·경고·오류를 쓴다.
package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"text/tabwriter"

	"github.com/itchyny/gojq"

	"github.com/kall/mybox-cli/internal/mybox"
)

// Format은 출력 형식이다.
type Format string

const (
	FormatJSON  Format = "json"
	FormatTable Format = "table"
)

// Printer는 출력 설정이다.
type Printer struct {
	Out, Err io.Writer
	Pretty   bool
	Raw      bool // --jq 결과가 문자열이면 따옴표 없이 출력
	Format   Format
	Quiet    bool
	jq       *gojq.Code
	// Suppress가 true이면 결과 출력을 하지 않는다(--dry-run).
	Suppress bool
}

// SetJQ는 --jq 식을 컴파일한다.
func (p *Printer) SetJQ(expr string) error {
	if expr == "" {
		return nil
	}
	q, err := gojq.Parse(expr)
	if err != nil {
		return mybox.UsageError("--jq 식이 올바르지 않습니다: %v", err)
	}
	code, err := gojq.Compile(q)
	if err != nil {
		return mybox.UsageError("--jq 식이 올바르지 않습니다: %v", err)
	}
	p.jq = code
	return nil
}

// Print는 결과를 출력한다. v는 json.RawMessage 또는 JSON으로 바꿀 수 있는 값이다.
func (p *Printer) Print(v any) error {
	if p.Suppress {
		return nil
	}
	raw, err := toRaw(v)
	if err != nil {
		return err
	}
	if p.jq != nil {
		return p.printJQ(raw)
	}
	if p.Format == FormatTable {
		return p.printTable(raw)
	}
	return p.writeJSON(raw)
}

// Item은 NDJSON 한 줄을 출력한다(--ndjson). --jq는 항목마다 적용한다.
func (p *Printer) Item(raw json.RawMessage) error {
	if p.Suppress {
		return nil
	}
	if p.jq != nil {
		return p.printJQ(raw)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err := p.Out.Write(buf.Bytes())
	return err
}

func toRaw(v any) (json.RawMessage, error) {
	switch t := v.(type) {
	case json.RawMessage:
		if len(t) == 0 {
			return json.RawMessage("{}"), nil
		}
		return t, nil
	case []byte:
		return t, nil
	}
	return mybox.MarshalJSON(v)
}

func (p *Printer) writeJSON(raw json.RawMessage) error {
	var buf bytes.Buffer
	var err error
	if p.Pretty {
		err = json.Indent(&buf, raw, "", "  ")
	} else {
		err = json.Compact(&buf, raw)
	}
	if err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err = p.Out.Write(buf.Bytes())
	return err
}

func (p *Printer) printJQ(raw json.RawMessage) error {
	var in any
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	iter := p.jq.Run(in)
	for {
		v, ok := iter.Next()
		if !ok {
			return nil
		}
		if err, ok := v.(error); ok {
			var halt *gojq.HaltError
			if errors.As(err, &halt) && halt.Value() == nil {
				return nil
			}
			return mybox.UsageError("--jq 실행 오류: %v", err)
		}
		if s, ok := v.(string); ok && p.Raw {
			if _, err := fmt.Fprintln(p.Out, s); err != nil {
				return err
			}
			continue
		}
		b, err := gojq.Marshal(v)
		if err != nil {
			return err
		}
		if err := p.writeJSON(b); err != nil {
			return err
		}
	}
}

// printTable은 사람용 표를 출력한다. resources 배열이 있으면 목록 표, 아니면 키-값 표.
func (p *Printer) printTable(raw json.RawMessage) error {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return p.writeJSON(raw)
	}
	tw := tabwriter.NewWriter(p.Out, 0, 4, 2, ' ', 0)
	if items, ok := obj["resources"].([]any); ok {
		fmt.Fprintln(tw, "TYPE\tNAME\tSIZE\tMODIFIED\tID")
		for _, it := range items {
			m, _ := it.(map[string]any)
			typ := str(m["type"])
			if typ == "" {
				typ = "file"
				if _, isFile := m["size"]; !isFile {
					typ = "folder"
				}
			}
			name := str(m["name"])
			if pth := str(m["path"]); pth != "" {
				name = pth
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", typ, name, str(m["size"]), firstNonEmpty(str(m["modifiedAt"]), str(m["deletedAt"])), str(m["resourceId"]))
		}
		if meta, ok := obj["responseMetaData"].(map[string]any); ok && str(meta["nextCursor"]) != "" {
			fmt.Fprintf(tw, "\n(다음 페이지: --cursor %s 또는 --all)\n", str(meta["nextCursor"]))
		}
		return tw.Flush()
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := obj[k]
		s := str(v)
		if _, isMap := v.(map[string]any); isMap {
			b, _ := json.Marshal(v)
			s = string(b)
		}
		fmt.Fprintf(tw, "%s\t%s\n", k, s)
	}
	return tw.Flush()
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		// 'f'와 정밀도 -1은 가장 짧으면서 원래 값으로 되돌릴 수 있는 표기를 만든다.
		// 1234 → "1234", 1.5 → "1.5" (예전 코드는 1.5를 "2"로 잘못 표시했다).
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return fmt.Sprint(t)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// Error는 오류를 stderr에 JSON으로 쓰고 종료 코드를 돌려준다.
func (p *Printer) Error(err error) int {
	e := mybox.AsError(err)
	b, merr := mybox.MarshalJSON(map[string]any{"error": e})
	if merr != nil {
		// Details에 JSON으로 만들 수 없는 값이 있어도 code와 message는 출력한다.
		b, _ = mybox.MarshalJSON(map[string]any{"error": map[string]any{"code": e.Code, "message": e.Message}})
	}
	var buf bytes.Buffer
	if p.Pretty {
		_ = json.Indent(&buf, b, "", "  ")
	} else {
		buf.Write(b)
	}
	buf.WriteByte('\n')
	_, _ = p.Err.Write(buf.Bytes())
	return e.ExitCode()
}

// Warn은 경고를 stderr에 쓴다. --quiet이면 쓰지 않는다.
func (p *Printer) Warn(format string, args ...any) {
	if p.Quiet {
		return
	}
	fmt.Fprintf(p.Err, "경고: "+format+"\n", args...)
}

// Info는 진행 상황을 stderr에 쓴다. --quiet이면 쓰지 않는다.
func (p *Printer) Info(format string, args ...any) {
	if p.Quiet {
		return
	}
	fmt.Fprintf(p.Err, format+"\n", args...)
}
