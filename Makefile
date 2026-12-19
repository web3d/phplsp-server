GO ?= go
export CGO_ENABLED := 1
export PATH := $(HOME)/.local/go/bin:$(PATH)
.PHONY: deps build test vet regress vendor golden
deps:
	$(GO) mod tidy && $(GO) mod vendor
build:
	$(GO) build ./...
test:
	$(GO) test ./...
vet:
	$(GO) vet ./...
# 重新生成解析层语料金标（改了 parser 输出或有新语料时跑，改完务必人核对 diff）
golden:
	UPDATE_GOLDEN=1 $(GO) test ./internal/parser/ -run TestGolden
regress: build vet test
	@# 基线两行是 t.Log 输出、带 xxx_test.go:NNN 前缀，故用非锚定 grep；一行都没匹配到 -> grep 退 1 -> regress 红
	$(GO) test -count=1 -v ./internal/lsp 2>&1 | grep -E 'REGRESSION|WIRE:'
	$(GO) run ./cmd/phpls-server --selftest
	@echo "REGRESS OK"
vendor: deps
