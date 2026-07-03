MODULE  := github.com/example/sentinel
BIN_DIR := bin

.PHONY: build build-server build-ctl run-server test test-race vet fmt clean

build: build-server build-ctl

build-server:
	CGO_ENABLED=0 go build -o $(BIN_DIR)/sentinel-server ./cmd/sentinel-server

build-ctl:
	CGO_ENABLED=0 go build -o $(BIN_DIR)/sentinelctl ./cmd/sentinelctl

run-server: build-server
	$(BIN_DIR)/sentinel-server --server.address=127.0.0.1:8080

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf $(BIN_DIR)
