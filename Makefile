GO ?= go
BIN := bin/relay
ifeq ($(OS),Windows_NT)
BIN := bin/relay.exe
endif

.PHONY: build build-linux build-linux-arm64 build-all run test test-race clean

build:
	$(GO) build -o $(BIN) ./cmd/server

# 交叉编译用 target 级 export 注入环境变量：cmd.exe 不认 `VAR=x cmd` 的内联写法。
build-linux: export CGO_ENABLED := 0
build-linux: export GOOS := linux
build-linux: export GOARCH := amd64
build-linux:
	$(GO) build -trimpath -o bin/relay-linux-amd64 ./cmd/server

build-linux-arm64: export CGO_ENABLED := 0
build-linux-arm64: export GOOS := linux
build-linux-arm64: export GOARCH := arm64
build-linux-arm64:
	$(GO) build -trimpath -o bin/relay-linux-arm64 ./cmd/server

build-all: build build-linux build-linux-arm64

run:
	$(GO) run ./cmd/server

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

clean:
	$(GO) run ./cmd/devtool clean
