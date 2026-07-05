MODULE  := github.com/example/sentinel
BIN_DIR := bin

.PHONY: build build-server build-ctl run-server test test-race vet fmt clean \
	demo demo-build demo-up demo-apply demo-status demo-logs demo-down demo-ui demo-ui-token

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

# demo: a full local environment to kick the tires with sentinelctl --
# builds sentinel-server/sentinelctl plus two throwaway fake LLM/MCP
# servers, starts all three in the background, and applies an
# LLMProvider/DataSource/Policy/Secret/PIIPolicy pointed at them. See hack/demo/.
demo: demo-up
	@sleep 1
	@$(MAKE) --no-print-directory demo-apply
	@echo ""
	@echo "Demo environment is up. Try:"
	@echo "  $(BIN_DIR)/sentinelctl get providers"
	@echo "  $(BIN_DIR)/sentinelctl get datasources"
	@echo "  $(BIN_DIR)/sentinelctl get piipolicies"
	@echo "  $(BIN_DIR)/sentinelctl use-provider demo-llm"
	@echo "  $(BIN_DIR)/sentinelctl ask \"why did my payment fail for account 1234567890?\""
	@echo "  $(BIN_DIR)/sentinelctl config get-contexts"
	@echo "  $(BIN_DIR)/sentinelctl audit --tail 10"
	@echo "Watch it happen live:  make demo-logs"
	@echo "Tear it down:          make demo-down"

demo-build:
	@./hack/demo/demo.sh build

demo-up: demo-build
	@./hack/demo/demo.sh up

demo-apply:
	@./hack/demo/demo.sh apply

demo-status:
	@./hack/demo/demo.sh status

demo-logs:
	@./hack/demo/demo.sh logs

demo-down:
	@./hack/demo/demo.sh down

# demo-ui: same environment as `make demo`, plus the bearer token the web UI's
# login screen needs (sentinel-server has no password auth -- see
# internal/apiserver/ui.go -- so signing in means pasting a JWT). Opens the
# browser automatically on macOS/Linux; on other platforms just prints the URL.
demo-ui: demo-ui-token
	@echo ""
	@echo "UI:    http://127.0.0.1:8080/ui/"
	@echo "Token: (already copied to your clipboard on macOS, otherwise see above)"
	@echo "Paste that token into the Sentinel sign-in screen."
	@if command -v open >/dev/null 2>&1; then open http://127.0.0.1:8080/ui/; \
	elif command -v xdg-open >/dev/null 2>&1; then xdg-open http://127.0.0.1:8080/ui/; \
	else echo "(open http://127.0.0.1:8080/ui/ in your browser)"; fi

demo-ui-token:
	@if [ ! -f $(BIN_DIR)/demo/pids ]; then $(MAKE) --no-print-directory demo; fi
	@echo ""
	@echo "Bearer token for the UI login screen:"
	@TOKEN=$$($(BIN_DIR)/sentinelctl config view | awk '/token:/{print $$2; exit}'); \
	echo "$$TOKEN"; \
	if command -v pbcopy >/dev/null 2>&1; then echo -n "$$TOKEN" | pbcopy; fi
