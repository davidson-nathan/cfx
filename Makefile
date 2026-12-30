# Convenience entry points for the repository's existing build and test tools.
# CMake, Go, Cargo, npm, and Python remain the underlying build systems.

BUILD_DIR ?= build
export CARGO_TARGET_DIR := $(abspath $(BUILD_DIR))/rust
CMAKE_CONFIG ?= Release
PYTHON ?= python3
NPM ?= npm
CFX_CI_VERSION ?= 0.2.1
VERBOSE ?= 0

.DEFAULT_GOAL := help
.PHONY: help build build-all \
	build-c build-cpp build-go build-rust build-cfx build-javascript build-python \
	test test-all test-c test-cpp test-go test-rust test-cfx test-python test-javascript \
	c cpp go rust cfx javascript python cross-test version-test ci \
	npm npm-install npm-build npm-test npm-package \
	test-vscode package-vscode \
	python-wheel release release-package clean

help: ## List available targets
	@awk 'BEGIN { FS = ":.*##"; print "CFX build targets:" } /^[a-zA-Z0-9_%-]+:.*##/ { printf "  %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: build-c build-cpp build-go build-rust build-cfx ## Build C, C++, Go, Rust, and cfx

build-all: build build-javascript build-python package-vscode ## Build every local library, binding, and VS Code package

build-c: ## Configure and build the C library
	cmake -S c -B $(BUILD_DIR)/c -DCMAKE_BUILD_TYPE=$(CMAKE_CONFIG) -DBUILD_TESTING=ON
	cmake --build $(BUILD_DIR)/c --config $(CMAKE_CONFIG)

build-cpp: ## Configure and build the C++ library
	cmake -S cpp -B $(BUILD_DIR)/cpp -DCMAKE_BUILD_TYPE=$(CMAKE_CONFIG) -DCFX_BUILD_TESTS=ON
	cmake --build $(BUILD_DIR)/cpp --config $(CMAKE_CONFIG)

build-go: ## Build the Go libraries and command-line tool
	go build ./...

build-rust: ## Build the Rust crate
	cargo build --manifest-path rust/Cargo.toml

build-cfx: ## Build cfx into build/bin
	mkdir -p $(BUILD_DIR)/bin
	go build -o $(BUILD_DIR)/bin/cfx ./cmd/cfx

build-javascript: npm-install ## Build the JavaScript native addon
	$(NPM) --prefix bindings/javascript run build:native -- --build-dir "$(abspath $(BUILD_DIR))/javascript/native"

build-python: python-wheel ## Build the Python wheel with its native C library

test: test-all ## Run all language suites and cfx tests

test-all: ## Run all suites with a compact summary (VERBOSE=1 streams output)
	@$(PYTHON) tools/test-report.py local --directory "$(BUILD_DIR)/tests/logs" \
		--build-dir "$(BUILD_DIR)" --config "$(CMAKE_CONFIG)" --make "$(MAKE)" $(if $(filter 1,$(VERBOSE)),--verbose,)

cross-test: ## Run the shared C, C++, Go, Rust, Python, and JavaScript fixture suite
	CFX_TEST_VERBOSE=$(VERBOSE) ./tools/test-cross-language.sh --work-dir "$(BUILD_DIR)/tests/cross-language" --report "$(BUILD_DIR)/tests/cross-language/report.json"

test-c: build-c ## Build and run C tests
	ctest --test-dir $(BUILD_DIR)/c -C $(CMAKE_CONFIG) --output-on-failure

test-cpp: build-cpp ## Build and run C++ tests
	ctest --test-dir $(BUILD_DIR)/cpp -C $(CMAKE_CONFIG) --output-on-failure

test-go: ## Run Go tests
	go test -count=1 ./...

test-rust: ## Run Rust tests
	cargo test --manifest-path rust/Cargo.toml $(if $(filter 1,$(VERBOSE)),-- --nocapture,)

test-cfx: ## Run cfx command-line tests
	go test -count=1 ./cmd/cfx/...

test-python: ## Run the shared Python fixture suite
	./tools/test-cross-language.sh --target python

test-javascript: npm-install ## Run JavaScript API, spec, and TypeScript checks
	$(NPM) --prefix bindings/javascript test
	$(NPM) --prefix bindings/javascript run test:spec
	$(NPM) --prefix bindings/javascript run typecheck

c: build-c ## Alias for the C library build

cpp: build-cpp ## Alias for the C++ library build

go: build-go ## Alias for the Go build

rust: build-rust ## Alias for the Rust build

cfx: build-cfx ## Alias for the cfx build

javascript: build-javascript ## Alias for the JavaScript native addon build

python: python-wheel ## Alias for the Python wheel build

version-test: ## Test release artifact version verification
	python3 -B scripts/test-release-artifacts.py
	bash scripts/test-resolver.sh

.PHONY: version-e2e
version-e2e: ## Verify version metadata across language builds
	bash tools/test-versioning.sh

.PHONY: check-release
check-release:
	python3 -B scripts/test-marketplace.py
	python3 -B scripts/test-release-ci.py
	python3 -B scripts/test-release-artifacts.py
	python3 -B scripts/check-vsce-oidc.py

ci: check-release ## Run the Linux release CI simulation (CFX_CI_VERSION defaults to 0.2.1)
	CFX_CI_VERSION="$(CFX_CI_VERSION)" bash tools/ci-linux.sh

npm: build-javascript ## Build the JavaScript package's native addon

npm-install: ## Install locked JavaScript package development dependencies
	$(NPM) --prefix bindings/javascript ci --ignore-scripts

npm-build: build-javascript ## Alias for the JavaScript native addon build

npm-test: test-javascript ## Run JavaScript tests and type checks

npm-package: ## Assemble the npm release package from prepared native modules
	node tools/package-release.mjs

# Provision the extension's locked dependencies with pnpm before using these targets.
# HOST=1 runs extension-host tests. VS_CODE_TARGET=all packages every platform.
test-vscode: ## Run VS Code unit tests (HOST=1 for extension-host tests)
	cd editors/vscode && ./node_modules/.bin/tsc -p tsconfig.json
ifeq ($(HOST),1)
	node editors/vscode/test/run-host.js
else
	cd editors/vscode && node --test test/*.test.js
endif

package-vscode: ## Package a VSIX (VS_CODE_TARGET selects a platform or all)
	cd editors/vscode && ./node_modules/.bin/tsc -p tsconfig.json
ifeq ($(VS_CODE_TARGET),all)
	@for target in linux-x64 linux-arm64 darwin-x64 darwin-arm64 win32-x64; do \
		node editors/vscode/package.mjs --target "$$target" || exit 1; \
	done
else
	node editors/vscode/package.mjs $(if $(VS_CODE_TARGET),--target "$(VS_CODE_TARGET)",)
endif

python-wheel: ## Build a Python wheel into build/packages/python
	mkdir -p $(BUILD_DIR)/packages/python
	$(PYTHON) -m pip wheel --no-deps ./bindings/python --wheel-dir $(BUILD_DIR)/packages/python

release: release-package ## Assemble distribution packages from prepared native modules

release-package: ## Assemble the npm package from prepared native modules
	node tools/package-release.mjs

clean: ## Remove generated build outputs
	rm -rf $(BUILD_DIR)

# Common entry points shared with TLPS and Table.
.PHONY: build-cli ci-native ci-package ci-release
build-cli: build-cfx ## Build the CFX CLI

ci-native: test-c test-cpp test-go test-rust test-cfx ## Run native and CLI tests

# Requires prepared native modules, as for npm-package.
ci-package: npm-package ## Assemble the npm release package

ci-release: ci ## Run the Linux release simulation
