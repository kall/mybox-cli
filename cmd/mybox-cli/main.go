// mybox-cli는 네이버 MYBOX Open API를 감싼 CLI다.
package main

import (
	"os"

	"github.com/kall/mybox-cli/internal/cli"
)

// goreleaser가 -ldflags로 넣는 값
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	cli.Build = cli.BuildInfo{Version: version, Commit: commit, Date: date}
	os.Exit(cli.Main())
}
