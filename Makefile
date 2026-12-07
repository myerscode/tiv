# Entry points for every task, from the repository root. Each target is one
# or two commands and belongs to one toolchain; nothing here is logic a
# contributor could not run by hand. `make help` lists the targets.
#
# Override the sample inputs on the command line:
#   make serve SAMPLE=Venti KIND=state PORT=4800

SHELL := /bin/sh
.DEFAULT_GOAL := help

BINARY := tiv
SAMPLE ?= Trenta
KIND   ?= plan
PORT   ?= 4747

# Every tape under vhs/ except the two that other tapes Source.
TAPES := $(filter-out vhs/settings.tape vhs/project.tape,$(wildcard vhs/*.tape))

# Every sample's iac/ directory, each a standalone Terraform root module.
IAC_DIRS := $(wildcard samples/*/iac)
.PHONY: help build install test vet fmt fmt-check tidy tidy-check lint check vuln serve console summary gifs clean iac-fmt iac-fmt-check iac-validate iac-check vendor-graph vendor-graph-check release-check

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "; printf "Usage: make <target> [SAMPLE=Trenta KIND=plan|state PORT=4747]\n\n"} /^[a-zA-Z_-]+:.*## / {printf "  %-11s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the tiv binary into ./tiv
	go build -o $(BINARY) .

install: ## Install tiv into $(go env GOBIN)
	go install .
vendor-graph: ## Rebuild the embedded graph bundle and notices from scripts/vendor-graph (needs node)
	cd scripts/vendor-graph && npm ci && node build.mjs
vendor-graph-check: vendor-graph ## Fail if the committed graph bundle or notices differ from a fresh build
	git diff --exit-code -- internal/server/web/static THIRD_PARTY_NOTICES.txt

test: ## Run the test suite with the race detector
	go test -race -count=1 ./...

vet: ## Static analysis
	go vet ./...

fmt: ## Format the code with the project's formatters (gofmt, goimports)
	golangci-lint fmt

fmt-check: ## Fail if gofmt would change any file (what CI checks)
	@unformatted=$$(gofmt -l .); if [ -n "$$unformatted" ]; then echo "gofmt would change these files:"; echo "$$unformatted"; exit 1; fi

tidy: ## Tidy go.mod and go.sum
	go mod tidy

tidy-check: ## Fail if go.mod or go.sum is not tidy, without changing them
	go mod tidy -diff

lint: fmt-check vet tidy-check ## Formatting, vet, tidy and golangci-lint, as lint.yml runs them
	golangci-lint run

check: lint test ## Everything the pull request workflow runs, apart from the vulnerability scan

release-check: ## Validate .goreleaser.yaml and build a local snapshot release into dist/
	go run github.com/goreleaser/goreleaser/v2@latest check
	go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean

vuln: ## Scan dependencies for known vulnerabilities (needs network; CI runs this too)
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

serve: ## Serve a sample report without opening a browser: the API for UI development
	go run . $(KIND) --$(KIND) samples/$(SAMPLE)/$(KIND).json --open=false --port $(PORT)

console: ## Open a sample report in the terminal console
	go run . $(KIND) --$(KIND) samples/$(SAMPLE)/$(KIND).json --console

summary: ## Print the text summary of a sample's state and plan
	go run . summary --state samples/$(SAMPLE)/state.json --plan-file samples/$(SAMPLE)/plan.json

gifs: build ## Re-record the docs GIFs from vhs/*.tape (needs vhs: brew install vhs)
	@for tape in $(TAPES); do vhs $$tape || exit 1; done
	@rm -rf /tmp/brew-and-bean

iac-fmt: ## Format the sample Terraform under samples/*/iac in place
	@for dir in $(IAC_DIRS); do echo "fmt $$dir"; terraform -chdir=$$dir fmt -recursive || exit 1; done

iac-fmt-check: ## Fail if terraform fmt would change any sample Terraform (what CI checks)
	@for dir in $(IAC_DIRS); do terraform -chdir=$$dir fmt -recursive -check -diff || exit 1; done

iac-validate: ## Validate every sample's Terraform (offline init, then validate)
	@for dir in $(IAC_DIRS); do echo "validate $$dir"; terraform -chdir=$$dir init -backend=false -input=false >/dev/null && terraform -chdir=$$dir validate || exit 1; done

iac-check: iac-fmt-check iac-validate ## Formatting and validity of all sample Terraform

clean: ## Remove the binary, the Go test cache and the recording scratch directory
	rm -f $(BINARY)
	rm -rf /tmp/brew-and-bean
	go clean -testcache
	@find samples -type d -name .terraform -prune -exec rm -rf {} + 2>/dev/null; find samples -name .terraform.lock.hcl -delete 2>/dev/null; true
