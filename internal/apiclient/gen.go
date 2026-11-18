// Package apiclient는 api/openapi.yaml에서 생성한 MYBOX Open API 클라이언트다.
// client.gen.go는 직접 수정하지 않는다. `go generate ./...`로 다시 만든다.
package apiclient

//go:generate oapi-codegen -generate types,client -package apiclient -o client.gen.go ../../api/openapi.yaml
