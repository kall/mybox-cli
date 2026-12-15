package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestStr(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"x", "x"},
		{true, "true"},
		{float64(0), "0"},
		{float64(1234), "1234"},
		{float64(1.5), "1.5"},
		{float64(-0.25), "-0.25"},
		{float64(1024), "1024"},
	}
	for _, tc := range cases {
		if got := str(tc.in); got != tc.want {
			t.Errorf("str(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPrintTableKeepsFraction(t *testing.T) {
	var buf bytes.Buffer
	p := &Printer{Out: &buf, Err: &buf, Format: FormatTable}
	raw := json.RawMessage(`{"resources":[{"name":"a","size":1.5,"resourceId":"id"}]}`)
	if err := p.Print(raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "1.5") {
		t.Fatalf("소수 크기가 잘렸습니다:\n%s", buf.String())
	}
}
