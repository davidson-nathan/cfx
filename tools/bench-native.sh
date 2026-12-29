#!/usr/bin/env bash
# Native benchmark session driver for the CFX API.
#
# Usage:
#   tools/bench-native.sh [--rerun] [--only go|c|cpp|rust] BUILD_DIR RUN_DIR
#
# The driver builds optimized benchmark and specification binaries without
# sanitizers or the race detector into BUILD_DIR/bin, runs every selected
# harness, and writes one session into RUN_DIR:
#
#   environment.txt  toolchain versions, GOOS, GOARCH, CGO_ENABLED, GOGC,
#                    GOMAXPROCS, kernel, and CPU model; no paths or timestamps
#   go.txt c.txt cpp.txt rust.txt
#                    raw harness output per implementation
#   peak-rss.txt     "CFX_PEAK <impl> <op> large-cfx <KiB|unavailable>" lines
#   behavior/        sorted behavior records and API snapshots
#
# Workloads are read from CFX_BENCH_INPUTS, defaulting to build/bench/inputs,
# which tools/gen-bench-inputs.py writes. Fuzz seed records come from
# tests/fixtures/fuzz.
#
# --rerun reuses the binaries already in BUILD_DIR/bin and does not build.
# BUILD_DIR/bin/environment.txt records the environment of the last build, and
# --rerun refuses to run the binaries when the current environment differs.
# --only restricts the session to the named implementations (repeatable or
# comma separated). A RUN_DIR holds exactly one session: every invocation
# clears all implementation outputs before writing, so a sparse run never
# leaves stale files beside new ones.

set -euo pipefail

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH='' cd -- "$SCRIPT_DIR/.." && pwd)

IMPLS=(go c cpp rust)
OPS=(parse parse-syntax encode edit)

usage() {
	cat <<'EOF'
Usage: tools/bench-native.sh [--rerun] [--only go|c|cpp|rust] BUILD_DIR RUN_DIR

Options:
  --rerun         Reuse BUILD_DIR/bin without building.
  --only <impl>   Run only this implementation. Repeatable, or comma separated.
  -h, --help      Show this help.

Environment:
  CFX_BENCH_INPUTS  Workload directory (default: build/bench/inputs).

Exit status is non-zero when a tool is missing, a build or harness fails, or a
required binary is absent.
EOF
}

die() {
	printf 'bench-native.sh: error: %s\n' "$*" >&2
	exit 1
}

note() {
	printf 'bench-native.sh: %s\n' "$*" >&2
}

have_cmd() {
	command -v "$1" >/dev/null 2>&1
}

RERUN=0
ONLY_VALUES=()
POSITIONAL=()

while [[ $# -gt 0 ]]; do
	case "$1" in
	--rerun)
		RERUN=1
		shift
		;;
	--only)
		[[ $# -ge 2 ]] || die "--only requires a value"
		ONLY_VALUES+=("$2")
		shift 2
		;;
	--only=*)
		ONLY_VALUES+=("${1#--only=}")
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	--)
		shift
		while [[ $# -gt 0 ]]; do
			POSITIONAL+=("$1")
			shift
		done
		;;
	-*)
		die "unknown option: $1"
		;;
	*)
		POSITIONAL+=("$1")
		shift
		;;
	esac
done

[[ ${#POSITIONAL[@]} -eq 2 ]] || {
	usage >&2
	die "expected BUILD_DIR and RUN_DIR"
}
BUILD_DIR=${POSITIONAL[0]}
RUN_DIR=${POSITIONAL[1]}

SELECTED=()
add_impl() {
	local value=$1
	local impl existing
	local IFS=,
	for impl in $value; do
		case "$impl" in
		go | c | cpp | rust) ;;
		*) die "invalid implementation '$impl' (expected go, c, cpp, or rust)" ;;
		esac
		for existing in ${SELECTED[@]+"${SELECTED[@]}"}; do
			[[ $existing == "$impl" ]] && return 0
		done
		SELECTED+=("$impl")
	done
}

if [[ ${#ONLY_VALUES[@]} -eq 0 ]]; then
	SELECTED=("${IMPLS[@]}")
else
	for value in "${ONLY_VALUES[@]}"; do
		add_impl "$value"
	done
	ORDERED=()
	for impl in "${IMPLS[@]}"; do
		for selected in "${SELECTED[@]}"; do
			[[ $selected == "$impl" ]] && ORDERED+=("$impl")
		done
	done
	SELECTED=("${ORDERED[@]}")
fi

mkdir -p "$BUILD_DIR" "$RUN_DIR"
BUILD_DIR=$(CDPATH='' cd -- "$BUILD_DIR" && pwd)
RUN_DIR=$(CDPATH='' cd -- "$RUN_DIR" && pwd)
BIN_DIR=$BUILD_DIR/bin
mkdir -p "$BIN_DIR" "$RUN_DIR/behavior"

INPUTS=${CFX_BENCH_INPUTS:-$REPO_ROOT/build/bench/inputs}
[[ -d $INPUTS ]] || die "benchmark inputs directory not found: $INPUTS (run tools/gen-bench-inputs.py first)"
INPUTS=$(CDPATH='' cd -- "$INPUTS" && pwd)
[[ -f $INPUTS/manifest.tsv ]] || die "$INPUTS/manifest.tsv is missing"
FUZZ_DIR=$REPO_ROOT/tests/fixtures/fuzz
[[ -d $FUZZ_DIR ]] || die "fuzz seed directory not found: $FUZZ_DIR"

cleanup() {
	rm -f "$RUN_DIR"/.tmp.* 2>/dev/null || true
}
trap cleanup EXIT

# ---------------------------------------------------------------------------
# Builds
# ---------------------------------------------------------------------------

install_binary() {
	local directory=$1
	local name=$2
	local candidate
	while IFS= read -r candidate; do
		if [[ -f $candidate && -x $candidate ]]; then
			cp "$candidate" "$BIN_DIR/$name"
			return 0
		fi
	done < <(find "$directory" -type f \( -name "$name" -o -name "$name.exe" \) 2>/dev/null)
	return 1
}

build_go() {
	have_cmd go || die "go is required to build the Go harnesses"
	note "building Go harnesses"
	(
		cd "$REPO_ROOT"
		GOPROXY=off go test -c -o "$BIN_DIR/go-bench.test" ./go/tests/bench
	) || die "go test -c failed for ./go/tests/bench"
	(
		cd "$REPO_ROOT"
		GOPROXY=off go test -c -o "$BIN_DIR/go-spec.test" ./go/tests/spec
	) || die "go test -c failed for ./go/tests/spec"
}

build_c() {
	have_cmd cmake || die "cmake is required to build the C harnesses"
	local build=$BUILD_DIR/cmake-c
	note "building C harnesses"
	cmake -S "$REPO_ROOT/c" -B "$build" -DCMAKE_BUILD_TYPE=Release \
		-DBUILD_TESTING=ON -DCFX_BUILD_BENCHMARKS=ON >&2 ||
		die "C configure failed"
	cmake --build "$build" --target cfx_bench cfx_spec_tests >&2 ||
		die "C build failed"
	install_binary "$build" cfx_bench || die "cfx_bench was not produced"
	install_binary "$build" cfx_spec_tests || die "cfx_spec_tests was not produced"
}

build_cpp() {
	have_cmd cmake || die "cmake is required to build the C++ harnesses"
	local build=$BUILD_DIR/cmake-cpp
	note "building C++ harnesses"
	cmake -S "$REPO_ROOT/cpp" -B "$build" -DCMAKE_BUILD_TYPE=Release \
		-DCFX_BUILD_TESTS=ON -DCFX_BUILD_BENCHMARKS=ON >&2 ||
		die "C++ configure failed"
	cmake --build "$build" --target cfx_cpp_bench cfx_cpp_spec_tests >&2 ||
		die "C++ build failed"
	install_binary "$build" cfx_cpp_bench || die "cfx_cpp_bench was not produced"
	install_binary "$build" cfx_cpp_spec_tests || die "cfx_cpp_spec_tests was not produced"
}

newest_binary() {
	local directory=$1
	local pattern=$2
	local candidate newest=
	while IFS= read -r candidate; do
		if [[ -f $candidate && -x $candidate && ( -z $newest || $candidate -nt $newest ) ]]; then
			newest=$candidate
		fi
	done < <(compgen -G "$directory/$pattern" || true)
	if [[ -n $newest ]]; then
		printf '%s\n' "$newest"
		return 0
	fi
	return 1
}

build_rust() {
	have_cmd cargo || die "cargo is required to build the Rust harnesses"
	local target=$BUILD_DIR/cargo
	mkdir -p "$target"
	note "building Rust harnesses"
	CARGO_TARGET_DIR=$target CARGO_NET_OFFLINE=true \
		cargo bench --manifest-path "$REPO_ROOT/rust/Cargo.toml" --bench cfx_bench --no-run >&2 ||
		die "cargo bench --no-run failed"
	CARGO_TARGET_DIR=$target CARGO_NET_OFFLINE=true \
		cargo test --manifest-path "$REPO_ROOT/rust/Cargo.toml" --test spec --release --no-run >&2 ||
		die "cargo test --no-run failed"
	local bench spec
	bench=$(newest_binary "$target/release/deps" 'cfx_bench-*') ||
		die "the Rust bench binary was not produced"
	spec=$(newest_binary "$target/release/deps" 'spec-*') ||
		die "the Rust spec binary was not produced"
	cp "$bench" "$BIN_DIR/rust-bench"
	cp "$spec" "$BIN_DIR/rust-spec"
}

# ---------------------------------------------------------------------------
# Harness runs and behavior records
# ---------------------------------------------------------------------------

PEAK_LINES=()

collect_peak() {
	local impl=$1
	local file=$2
	local line op workload value seen=" "
	if [[ -f $file ]]; then
		while IFS= read -r line || [[ -n $line ]]; do
			[[ $line == CFX_PEAK\ * ]] || continue
			read -r _ op workload value <<<"$line"
			[[ $workload == large-cfx ]] || continue
			if [[ $seen != *" $op "* ]]; then
				PEAK_LINES+=("$impl $op $workload $value")
				seen+="$op "
			fi
		done <"$file"
	fi
	local expected
	for expected in "${OPS[@]}"; do
		[[ $seen == *" $expected "* ]] ||
			PEAK_LINES+=("$impl $expected large-cfx unavailable")
	done
}

measure_go_peak() {
	local bench=$1
	have_cmd python3 || die "python3 is required to measure the Go peak RSS"
	local op name rss
	while read -r op name; do
		rss=$(
			CFX_BENCH_INPUTS=$INPUTS python3 - "$bench" "$name" <<'PY'
import resource
import subprocess
import sys

binary, benchmark = sys.argv[1], sys.argv[2]
result = subprocess.run(
    [binary, "-test.run", "^$", "-test.bench", f"^{benchmark}$/^large-cfx$",
     "-test.benchtime", "1x", "-test.timeout", "0"],
    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
)
if result.returncode != 0:
    sys.exit(result.returncode)
rss = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
if sys.platform == "darwin":
    rss //= 1024
print(rss)
PY
		) || die "Go peak RSS measurement failed for $name/large-cfx"
		PEAK_LINES+=("go $op large-cfx $rss")
	done <<'EOF'
parse BenchmarkParseBytes
parse-syntax BenchmarkParseSyntaxBytes
encode BenchmarkEncode
edit BenchmarkEdit
EOF
}

dump_spec() {
	local impl=$1
	local binary=$2
	local out=$RUN_DIR/behavior/$impl-spec.txt
	local tmp=$RUN_DIR/.tmp.$impl-spec
	local log=$RUN_DIR/.tmp.$impl-spec.log
	local args=()
	case "$impl" in
	go) args=(-test.run '^TestSpecificationFixtures$') ;;
	esac
	note "dumping $impl specification records"
	if ! CFX_SPEC_DUMP=$tmp "$binary" ${args[@]+"${args[@]}"} >"$log" 2>&1; then
		cat "$log" >&2
		die "$impl specification harness failed"
	fi
	[[ -f $tmp ]] || die "$impl specification harness wrote no records"
	LC_ALL=C sort "$tmp" >"$out"
	rm -f "$tmp" "$log"
}

dump_records() {
	local impl=$1
	local name=$2
	local binary=$3
	shift 3
	local out=$RUN_DIR/behavior/$impl-$name.txt
	local tmp=$RUN_DIR/.tmp.$impl-$name
	local log=$RUN_DIR/.tmp.$impl-$name.log
	note "dumping $impl $name records"
	if ! "$binary" --dump "$tmp" "$@" >"$log" 2>&1; then
		cat "$log" >&2
		die "$impl $name dump failed"
	fi
	[[ -f $tmp ]] || die "$impl $name dump wrote no file"
	LC_ALL=C sort "$tmp" >"$out"
	rm -f "$tmp" "$log"
}

snapshot_go_api() {
	have_cmd go || die "go is required for the Go API snapshot"
	local tmp=$RUN_DIR/.tmp.go-api
	if ! (cd "$REPO_ROOT" && go doc ./go) >"$tmp" 2>&1; then
		cat "$tmp" >&2
		die "go doc ./go failed"
	fi
	LC_ALL=C sort "$tmp" >"$RUN_DIR/behavior/go-api.txt"
	rm -f "$tmp"
}

snapshot_rust_api() {
	have_cmd rg || die "rg is required for the Rust API snapshot"
	(cd "$REPO_ROOT" &&
		rg -No '^\s*pub (fn|struct|enum|type|const|trait|use|mod)\b' rust/src) |
		LC_ALL=C sort >"$RUN_DIR/behavior/rust-api.txt" ||
		die "Rust API snapshot failed"
}

run_go() {
	local bench=$BIN_DIR/go-bench.test
	local spec=$BIN_DIR/go-spec.test
	[[ -x $bench && -x $spec ]] ||
		die "missing Go binaries in $BIN_DIR (run without --rerun first)"
	note "running Go benchmarks"
	if ! CFX_BENCH_INPUTS=$INPUTS "$bench" -test.run '^$' \
		-test.bench '^(BenchmarkParseBytes|BenchmarkParseSyntaxBytes|BenchmarkEncode|BenchmarkEdit)$' \
		-test.benchmem -test.count 10 -test.timeout 0 >"$RUN_DIR/go.txt" 2>&1; then
		die "Go benchmark harness failed (see $RUN_DIR/go.txt)"
	fi
	measure_go_peak "$bench"
	dump_spec go "$spec"
	snapshot_go_api
}

run_c() {
	local bench=$BIN_DIR/cfx_bench
	local spec=$BIN_DIR/cfx_spec_tests
	[[ -x $bench && -x $spec ]] ||
		die "missing C binaries in $BIN_DIR (run without --rerun first)"
	note "running C benchmarks"
	if ! CFX_BENCH_INPUTS=$INPUTS "$bench" >"$RUN_DIR/c.txt" 2>&1; then
		die "C benchmark harness failed (see $RUN_DIR/c.txt)"
	fi
	collect_peak c "$RUN_DIR/c.txt"
	dump_spec c "$spec"
	dump_records c workloads "$bench" "$INPUTS"
	dump_records c fuzz "$bench" "$FUZZ_DIR"
}

run_cpp() {
	local bench=$BIN_DIR/cfx_cpp_bench
	local spec=$BIN_DIR/cfx_cpp_spec_tests
	[[ -x $bench && -x $spec ]] ||
		die "missing C++ binaries in $BIN_DIR (run without --rerun first)"
	note "running C++ benchmarks"
	if ! CFX_BENCH_INPUTS=$INPUTS "$bench" >"$RUN_DIR/cpp.txt" 2>&1; then
		die "C++ benchmark harness failed (see $RUN_DIR/cpp.txt)"
	fi
	collect_peak cpp "$RUN_DIR/cpp.txt"
	dump_spec cpp "$spec"
	dump_records cpp workloads "$bench" "$INPUTS"
	dump_records cpp fuzz "$bench" "$FUZZ_DIR"
}

run_rust() {
	local bench=$BIN_DIR/rust-bench
	local spec=$BIN_DIR/rust-spec
	[[ -x $bench && -x $spec ]] ||
		die "missing Rust binaries in $BIN_DIR (run without --rerun first)"
	note "running Rust benchmarks"
	if ! CFX_BENCH_INPUTS=$INPUTS "$bench" >"$RUN_DIR/rust.txt" 2>&1; then
		die "Rust benchmark harness failed (see $RUN_DIR/rust.txt)"
	fi
	collect_peak rust "$RUN_DIR/rust.txt"
	dump_spec rust "$spec"
	dump_records rust workloads "$bench" "$INPUTS"
	dump_records rust fuzz "$bench" "$FUZZ_DIR"
	snapshot_rust_api
}

write_peak_file() {
	local file=$RUN_DIR/peak-rss.txt
	local line
	{
		for line in ${PEAK_LINES[@]+"${PEAK_LINES[@]}"}; do
			printf 'CFX_PEAK %s\n' "$line"
		done
	} | LC_ALL=C sort >"$file"
}

# ---------------------------------------------------------------------------
# Environment
# ---------------------------------------------------------------------------

tool_line() {
	local command=$1
	shift
	if ! have_cmd "$command"; then
		printf 'unavailable\n'
		return 0
	fi
	local output
	output=$("$@" 2>/dev/null | sed -n '1p') || true
	[[ -n $output ]] || output=unavailable
	printf '%s\n' "$output"
}

cpu_model() {
	local model
	if [[ -r /proc/cpuinfo ]]; then
		model=$(awk -F ': ' '/^(model name|Hardware|Processor)/ {print $2; exit}' /proc/cpuinfo)
		if [[ -n $model ]]; then
			printf '%s\n' "$model"
			return 0
		fi
	fi
	if have_cmd sysctl; then
		model=$(sysctl -n machdep.cpu.brand_string 2>/dev/null) || model=""
		if [[ -n $model ]]; then
			printf '%s\n' "$model"
			return 0
		fi
	fi
	uname -m 2>/dev/null || printf 'unavailable\n'
}

environment_text() {
	local goos goarch cgo gogc gomaxprocs
	if have_cmd go; then
		goos=$(go env GOOS)
		goarch=$(go env GOARCH)
		cgo=$(go env CGO_ENABLED)
	else
		goos=$(uname -s 2>/dev/null | tr '[:upper:]' '[:lower:]') || goos=unavailable
		case $(uname -m 2>/dev/null) in
		x86_64 | amd64) goarch=amd64 ;;
		aarch64 | arm64) goarch=arm64 ;;
		i?86) goarch=386 ;;
		*) goarch=$(uname -m 2>/dev/null || echo unavailable) ;;
		esac
		cgo=unavailable
	fi
	gogc=${GOGC:-100}
	if [[ -n ${GOMAXPROCS:-} ]]; then
		gomaxprocs=$GOMAXPROCS
	elif have_cmd nproc; then
		gomaxprocs=$(nproc)
	else
		gomaxprocs=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo unknown)
	fi
	printf 'go=%s\n' "$(tool_line go go version)"
	printf 'cc=%s\n' "$(tool_line "${CC:-cc}" "${CC:-cc}" --version)"
	printf 'cxx=%s\n' "$(tool_line "${CXX:-c++}" "${CXX:-c++}" --version)"
	printf 'cmake=%s\n' "$(tool_line cmake cmake --version)"
	printf 'cargo=%s\n' "$(tool_line cargo cargo --version)"
	printf 'rustc=%s\n' "$(tool_line rustc rustc --version)"
	printf 'python=%s\n' "$(tool_line python3 python3 --version)"
	printf 'GOOS=%s\n' "$goos"
	printf 'GOARCH=%s\n' "$goarch"
	printf 'CGO_ENABLED=%s\n' "$cgo"
	printf 'GOGC=%s\n' "$gogc"
	printf 'GOMAXPROCS=%s\n' "$gomaxprocs"
	printf 'GOFLAGS=%s\n' "${GOFLAGS:-unset}"
	printf 'CFLAGS=%s\n' "${CFLAGS:-unset}"
	printf 'CPPFLAGS=%s\n' "${CPPFLAGS:-unset}"
	printf 'CXXFLAGS=%s\n' "${CXXFLAGS:-unset}"
	printf 'LDFLAGS=%s\n' "${LDFLAGS:-unset}"
	printf 'RUSTFLAGS=%s\n' "${RUSTFLAGS:-unset}"
	printf 'CMAKE_BUILD_TYPE=Release\n'
	printf 'kernel=%s\n' "$(uname -sr 2>/dev/null || echo unavailable)"
	printf 'cpu=%s\n' "$(cpu_model)"
}

# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

# One RUN_DIR holds exactly one session. Clearing every implementation output
# first means a sparse run cannot leave stale files beside new ones, and
# --check cannot read a mixed directory as a complete session.
for impl in "${IMPLS[@]}"; do
	rm -f "$RUN_DIR/$impl.txt" "$RUN_DIR"/behavior/"$impl"-*
done
rm -f "$RUN_DIR/peak-rss.txt" "$RUN_DIR/environment.txt"

CURRENT_ENVIRONMENT=$(environment_text)

if [[ $RERUN -eq 1 ]]; then
	[[ -f $BIN_DIR/environment.txt ]] ||
		die "--rerun needs the saved build environment $BIN_DIR/environment.txt (run without --rerun first)"
	SAVED_ENVIRONMENT=$(cat "$BIN_DIR/environment.txt")
	if [[ $CURRENT_ENVIRONMENT != "$SAVED_ENVIRONMENT" ]]; then
		diff -u <(printf '%s\n' "$SAVED_ENVIRONMENT") \
			<(printf '%s\n' "$CURRENT_ENVIRONMENT") >&2 || true
		die "the current environment differs from the one that built the binaries in $BIN_DIR/bin"
	fi
	cp "$BIN_DIR/environment.txt" "$RUN_DIR/environment.txt"
else
	if [[ -f $BIN_DIR/environment.txt && ${#SELECTED[@]} -ne ${#IMPLS[@]} ]]; then
		SAVED_ENVIRONMENT=$(cat "$BIN_DIR/environment.txt")
		[[ $CURRENT_ENVIRONMENT == "$SAVED_ENVIRONMENT" ]] ||
			die "the binaries in $BIN_DIR/bin were built in a different environment; use a new BUILD_DIR or rebuild every implementation"
	fi
	printf '%s\n' "$CURRENT_ENVIRONMENT" >"$RUN_DIR/environment.txt"
fi

for impl in "${SELECTED[@]}"; do
	if [[ $RERUN -eq 0 ]]; then
		"build_$impl"
	fi
	"run_$impl"
done

if [[ $RERUN -eq 0 ]]; then
	cp "$RUN_DIR/environment.txt" "$BIN_DIR/environment.txt"
fi

write_peak_file

note "session written to $RUN_DIR"
