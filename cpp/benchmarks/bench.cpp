// C++ benchmark and behavior-record harness for the CFX API.
//
// Usage:
//   CFX_BENCH_INPUTS=DIR cfx_cpp_bench
//   CFX_BENCH_INPUTS=DIR cfx_cpp_bench --profile OP WORKLOAD
//   cfx_cpp_bench --dump FILE DIR...
//
// The input directory holds manifest.tsv and the workload files written by
// tools/gen-bench-inputs.py. Every measurement goes through the public C++
// API. Timing samples run for at least one second of timed work and print
// CFX_BENCH OP WORKLOAD SAMPLE NS/OP ALLOCS/OP BYTES/OP. Peak RSS is one
// child process per operation for large-cfx and prints
// CFX_PEAK OP WORKLOAD MAXRSS-KiB.
//
// Behavior dump records are one tab-separated line of key=value fields in
// this fixed order:
//   case=<id> status=<ok|error> category=<name|-> message=<escaped|->
//   position=<offset:line:column|-> first=<offset:line:column|->
//   canonical=<byte-length:digest|-> lossless=<byte-length:digest|->
//   post-edit=<digest|->
// Digests are FNV-1a-64 over the bytes, printed as 16 lowercase hexadecimal
// digits (offset basis 14695981039346656037, prime 1099511628211). Identifiers
// are shared relative paths or manifest workload names, with no
// implementation prefix.

#include "cfx/cfx.hpp"

#include <algorithm>
#include <array>
#include <charconv>
#include <chrono>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <iomanip>
#include <iostream>
#include <new>
#include <optional>
#include <sstream>
#include <string>
#include <string_view>
#include <system_error>
#include <utility>
#include <vector>

#if defined(_MSC_VER)
#include <malloc.h>
#endif

#if defined(__unix__) || defined(__APPLE__)
#include <sys/resource.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

namespace fs = std::filesystem;
using namespace cfx;

namespace {

struct allocation_state_type {
  std::uint64_t count{0};
  std::uint64_t bytes{0};
  bool enabled{false};
};

allocation_state_type allocation_state;

void* allocate_aligned(std::size_t size, std::size_t alignment) {
#if defined(_MSC_VER)
  return _aligned_malloc(size == 0 ? alignment : size, alignment);
#else
  if (alignment < sizeof(void*)) alignment = sizeof(void*);
  const std::size_t rounded =
      size == 0 ? alignment : ((size + alignment - 1) / alignment) * alignment;
  void* memory = nullptr;
  if (::posix_memalign(&memory, alignment, rounded) != 0) return nullptr;
  return memory;
#endif
}

void free_aligned(void* memory) {
#if defined(_MSC_VER)
  _aligned_free(memory);
#else
  std::free(memory);
#endif
}

}  // namespace

void* operator new(std::size_t size) {
  if (allocation_state.enabled) {
    ++allocation_state.count;
    allocation_state.bytes += size;
  }
  void* memory = std::malloc(size == 0 ? 1 : size);
  if (memory == nullptr) throw std::bad_alloc();
  return memory;
}

void* operator new[](std::size_t size) { return ::operator new(size); }

void* operator new(std::size_t size, const std::nothrow_t&) noexcept {
  try {
    return ::operator new(size);
  } catch (...) {
    return nullptr;
  }
}

void* operator new[](std::size_t size, const std::nothrow_t&) noexcept {
  try {
    return ::operator new[](size);
  } catch (...) {
    return nullptr;
  }
}

void* operator new(std::size_t size, std::align_val_t alignment) {
  if (allocation_state.enabled) {
    ++allocation_state.count;
    allocation_state.bytes += size;
  }
  void* memory = allocate_aligned(size, static_cast<std::size_t>(alignment));
  if (memory == nullptr) throw std::bad_alloc();
  return memory;
}

void* operator new[](std::size_t size, std::align_val_t alignment) {
  return ::operator new(size, alignment);
}

void* operator new(std::size_t size, std::align_val_t alignment,
                   const std::nothrow_t&) noexcept {
  try {
    return ::operator new(size, alignment);
  } catch (...) {
    return nullptr;
  }
}

void* operator new[](std::size_t size, std::align_val_t alignment,
                     const std::nothrow_t&) noexcept {
  try {
    return ::operator new[](size, alignment);
  } catch (...) {
    return nullptr;
  }
}

// GCC inlines these delete operators into delete-expressions and pairs the
// std::free call with the new-expression, although the matching operator new
// above also allocates with std::malloc. Suppress that false positive.
#if defined(__GNUC__) && !defined(__clang__) && __GNUC__ >= 11
#pragma GCC diagnostic push
#pragma GCC diagnostic ignored "-Wmismatched-new-delete"
#endif
void operator delete(void* memory) noexcept { std::free(memory); }
void operator delete[](void* memory) noexcept { std::free(memory); }
void operator delete(void* memory, std::size_t) noexcept { std::free(memory); }
void operator delete[](void* memory, std::size_t) noexcept { std::free(memory); }
void operator delete(void* memory, const std::nothrow_t&) noexcept {
  std::free(memory);
}
void operator delete[](void* memory, const std::nothrow_t&) noexcept {
  std::free(memory);
}
void operator delete(void* memory, std::align_val_t) noexcept {
  free_aligned(memory);
}
void operator delete[](void* memory, std::align_val_t) noexcept {
  free_aligned(memory);
}
void operator delete(void* memory, std::size_t, std::align_val_t) noexcept {
  free_aligned(memory);
}
void operator delete[](void* memory, std::size_t, std::align_val_t) noexcept {
  free_aligned(memory);
}
void operator delete(void* memory, std::align_val_t,
                     const std::nothrow_t&) noexcept {
  free_aligned(memory);
}
void operator delete[](void* memory, std::align_val_t,
                       const std::nothrow_t&) noexcept {
  free_aligned(memory);
}
#if defined(__GNUC__) && !defined(__clang__) && __GNUC__ >= 11
#pragma GCC diagnostic pop
#endif

namespace {

#if defined(CFX_CPP_BENCH_ALLOC_UNAVAILABLE)
constexpr bool allocation_available = false;
#else
constexpr bool allocation_available = true;
#endif

struct workload_row {
  std::string name;
  mode language;
  std::string file;
  std::string limits;
  std::string expect;
  std::string operations;
};

[[noreturn]] void fatal(const std::string& message) {
  std::cerr << "cfx_cpp_bench: " << message << '\n';
  std::exit(1);
}

std::optional<std::string> read_file(const fs::path& path) {
  std::ifstream input(path, std::ios::binary);
  if (!input) return std::nullopt;
  std::ostringstream contents;
  contents << input.rdbuf();
  return contents.str();
}

std::int64_t parse_integer(std::string_view text) {
  std::int64_t value = 0;
  const char* begin = text.data();
  const char* end = begin + text.size();
  const auto parsed = std::from_chars(begin, end, value);
  if (parsed.ec != std::errc{} || parsed.ptr != end) {
    fatal("invalid integer: " + std::string(text));
  }
  return value;
}

mode mode_from_name(std::string_view name) {
  if (name == "cfx") return mode::cfx;
  if (name == "conf") return mode::conf;
  if (name == "ini") return mode::ini;
  fatal("unknown language mode: " + std::string(name));
}

options make_options(const workload_row& row) {
  options opts;
  opts.language = row.language;
  if (row.limits == "-" || row.limits.empty()) return opts;
  std::size_t start = 0;
  while (start <= row.limits.size()) {
    const std::size_t comma = row.limits.find(',', start);
    const std::size_t end =
        comma == std::string::npos ? row.limits.size() : comma;
    const std::string_view pair(row.limits.data() + start, end - start);
    const std::size_t equal = pair.find('=');
    if (equal == std::string_view::npos) {
      fatal("invalid limit: " + std::string(pair));
    }
    const std::string_view key = pair.substr(0, equal);
    const std::int64_t number = parse_integer(pair.substr(equal + 1));
    if (key == "max-input-bytes") {
      opts.max_input_bytes = number;
    } else if (key == "max-nesting-depth") {
      opts.max_nesting_depth = number;
    } else if (key == "max-total-values") {
      opts.max_total_values = number;
    } else if (key == "max-table-entries") {
      opts.max_table_entries = number;
    } else if (key == "max-array-elements") {
      opts.max_array_elements = number;
    } else if (key == "max-string-bytes") {
      opts.max_string_bytes = number;
    } else if (key == "max-key-bytes") {
      opts.max_key_bytes = number;
    } else if (key == "max-retained-comment-bytes") {
      opts.max_retained_comment_bytes = number;
    } else if (key == "max-output-bytes") {
      opts.max_output_bytes = number;
    } else {
      fatal("unknown limit: " + std::string(key));
    }
    if (comma == std::string::npos) break;
    start = comma + 1;
  }
  return opts;
}

std::optional<error_category> expected_category(std::string_view text) {
  if (text == "ok") return std::nullopt;
  if (text == "invalid-utf8") return error_category::invalid_utf8;
  if (text == "duplicate-key") return error_category::duplicate_key;
  if (text == "resource-limit") return error_category::resource_limit;
  fatal("unknown expected outcome: " + std::string(text));
}

const char* operation_name(char operation) {
  switch (operation) {
    case 'P': return "parse";
    case 'L': return "parse-syntax";
    case 'E': return "encode";
    case 'D': return "edit";
    default: return "unknown";
  }
}

char operation_from_name(std::string_view name) {
  if (name == "parse" || name == "P") return 'P';
  if (name == "parse-syntax" || name == "L") return 'L';
  if (name == "encode" || name == "E") return 'E';
  if (name == "edit" || name == "D") return 'D';
  fatal("unknown operation: " + std::string(name));
}

std::vector<char> operation_chars(std::string_view operations) {
  std::vector<char> result;
  for (const char character : operations) {
    if (character == 'P' || character == 'L' || character == 'E' ||
        character == 'D') {
      result.push_back(character);
    }
  }
  return result;
}

std::vector<workload_row> read_manifest(const fs::path& input_directory) {
  const auto text = read_file(input_directory / "manifest.tsv");
  if (!text) fatal("cannot read " + (input_directory / "manifest.tsv").string());
  std::istringstream lines(*text);
  std::string line;
  std::vector<workload_row> rows;
  bool header = true;
  while (std::getline(lines, line)) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    if (line.empty()) continue;
    if (header) {
      header = false;
      continue;
    }
    std::array<std::string, 6> fields;
    std::size_t start = 0;
    for (std::size_t index = 0; index < fields.size() - 1; ++index) {
      const std::size_t tab = line.find('\t', start);
      if (tab == std::string::npos) fatal("invalid manifest row: " + line);
      fields[index] = line.substr(start, tab - start);
      start = tab + 1;
    }
    fields.back() = line.substr(start);
    rows.push_back(workload_row{fields[0], mode_from_name(fields[1]), fields[2],
                                fields[3], fields[4], fields[5]});
  }
  if (rows.empty()) fatal("manifest has no workloads");
  return rows;
}

bool execute_edit(std::string_view data, const options& opts,
                  const value& eight, const value& inserted,
                  const value& seven, bool require_change) {
  auto parsed = parse_syntax_text(data, opts);
  if (!parsed) return false;
  syntax_document& document = parsed.value();
  if (!document.replace_scalar("edit_scalar", eight)) return false;
  auto after_first = document.render();
  if (!after_first) return false;
  if (require_change && std::string_view(after_first.value()) == data) {
    return false;
  }
  if (!document.insert_assignment("edit_inserted", inserted)) return false;
  if (!document.remove_assignment("edit_inserted")) return false;
  if (!document.replace_scalar("edit_scalar", seven)) return false;
  return static_cast<bool>(document.render());
}

bool execute_operation(char operation, std::string_view data,
                       const options& opts, const value& eight,
                       const value& inserted, const value& seven,
                       const std::optional<error_category>& expected) {
  switch (operation) {
    case 'P': {
      auto parsed = parse_text(data, opts);
      if (expected) return !parsed && parsed.error_value().category == *expected;
      return static_cast<bool>(parsed);
    }
    case 'L': {
      if (expected) return false;
      auto parsed = parse_syntax_text(data, opts);
      if (!parsed) return false;
      auto rendered = parsed.value().render();
      return rendered && std::string_view(rendered.value()) == data;
    }
    case 'E': {
      if (expected) return false;
      auto parsed = parse_text(data, opts);
      if (!parsed) return false;
      return static_cast<bool>(encode(parsed.value(), opts));
    }
    case 'D': {
      if (expected) return false;
      return execute_edit(data, opts, eight, inserted, seven, true);
    }
    default:
      return false;
  }
}

void run_parse(std::string_view data, const options& opts) {
  auto parsed = parse_text(data, opts);
  (void)parsed;
}

void run_parse_syntax(std::string_view data, const options& opts) {
  auto parsed = parse_syntax_text(data, opts);
  (void)parsed;
}

void run_encode(const config& source, const options& opts) {
  auto encoded = encode(source, opts);
  (void)encoded;
}

void run_edit(syntax_document& document, const value& eight,
              const value& inserted, const value& seven) {
  if (!document.replace_scalar("edit_scalar", eight) ||
      !document.insert_assignment("edit_inserted", inserted) ||
      !document.remove_assignment("edit_inserted") ||
      !document.replace_scalar("edit_scalar", seven)) {
    fatal("edit operation failed");
  }
  auto rendered = document.render();
  if (!rendered) fatal("edit render failed");
}

template <typename Prepare, typename Timed>
std::pair<std::uint64_t, std::uint64_t> count_allocations(Prepare prepare,
                                                          Timed timed) {
  if constexpr (!allocation_available) {
    (void)prepare;
    (void)timed;
    return {0, 0};
  } else {
    prepare();
    allocation_state.count = 0;
    allocation_state.bytes = 0;
    allocation_state.enabled = true;
    timed();
    allocation_state.enabled = false;
    return {allocation_state.count, allocation_state.bytes};
  }
}

template <typename Prepare, typename Timed>
void run_samples(const char* operation, const std::string& workload,
                 Prepare prepare, Timed timed, std::uint64_t allocations,
                 std::uint64_t bytes) {
  (void)allocations;
  (void)bytes;
  for (int sample = 1; sample <= 10; ++sample) {
    std::chrono::steady_clock::duration total{};
    std::uint64_t iterations = 0;
    while (total < std::chrono::seconds(1)) {
      prepare();
      const auto start = std::chrono::steady_clock::now();
      timed();
      total += std::chrono::steady_clock::now() - start;
      ++iterations;
    }
    const double nanoseconds =
        std::chrono::duration<double, std::nano>(total).count() /
        static_cast<double>(iterations);
    std::cout << "CFX_BENCH " << operation << ' ' << workload << ' ' << sample
              << ' ' << std::fixed << std::setprecision(2) << nanoseconds << ' ';
    if constexpr (allocation_available) {
      std::cout << allocations << ' ' << bytes;
    } else {
      std::cout << "unavailable unavailable";
    }
    std::cout << '\n';
  }
}

void validate_row(const workload_row& row, std::string_view data) {
  const options opts = make_options(row);
  const value eight(std::int64_t{8});
  const value inserted(std::string("x"));
  const value seven(std::int64_t{7});
  const auto expected = expected_category(row.expect);
  for (const char operation : operation_chars(row.operations)) {
    if (!execute_operation(operation, data, opts, eight, inserted, seven,
                           expected)) {
      fatal("validation failed for " + row.name + " " +
            operation_name(operation));
    }
  }
}

void bench_row(const workload_row& row, std::string_view data) {
  const options opts = make_options(row);
  const value eight(std::int64_t{8});
  const value inserted(std::string("x"));
  const value seven(std::int64_t{7});
  for (const char operation : operation_chars(row.operations)) {
    switch (operation) {
      case 'P': {
        const auto counts =
            count_allocations([] {}, [&] { run_parse(data, opts); });
        run_samples("parse", row.name, [] {}, [&] { run_parse(data, opts); },
                    counts.first, counts.second);
        break;
      }
      case 'L': {
        const auto counts =
            count_allocations([] {}, [&] { run_parse_syntax(data, opts); });
        run_samples("parse-syntax", row.name, [] {},
                    [&] { run_parse_syntax(data, opts); }, counts.first,
                    counts.second);
        break;
      }
      case 'E': {
        auto parsed = parse_text(data, opts);
        if (!parsed) fatal("encode preparation failed for " + row.name);
        config source = std::move(parsed.value());
        const auto counts =
            count_allocations([] {}, [&] { run_encode(source, opts); });
        run_samples("encode", row.name, [] {},
                    [&] { run_encode(source, opts); }, counts.first,
                    counts.second);
        break;
      }
      case 'D': {
        std::optional<syntax_document> document;
        auto prepare = [&] {
          auto parsed = parse_syntax_text(data, opts);
          if (!parsed) fatal("edit preparation failed for " + row.name);
          document.emplace(std::move(parsed.value()));
        };
        auto timed = [&] { run_edit(*document, eight, inserted, seven); };
        const auto counts = count_allocations(prepare, timed);
        run_samples("edit", row.name, prepare, timed, counts.first,
                    counts.second);
        break;
      }
      default:
        break;
    }
  }
}

void measure_peaks(const fs::path& input_directory, const workload_row& row) {
#if defined(__unix__) || defined(__APPLE__)
  const options opts = make_options(row);
  const value eight(std::int64_t{8});
  const value inserted(std::string("x"));
  const value seven(std::int64_t{7});
  const auto expected = expected_category(row.expect);
  for (const char operation : operation_chars(row.operations)) {
    std::cout.flush();
    const pid_t child = fork();
    if (child == 0) {
      const auto data = read_file(input_directory / row.file);
      if (!data) std::_Exit(2);
      const bool okay = execute_operation(operation, *data, opts, eight,
                                          inserted, seven, expected);
      std::_Exit(okay ? 0 : 3);
    }
    if (child < 0) {
      std::cout << "CFX_PEAK " << operation_name(operation) << ' ' << row.name
                << " unavailable\n";
      continue;
    }
    int status = 0;
    struct rusage usage {};
    if (wait4(child, &status, 0, &usage) < 0 || !WIFEXITED(status) ||
        WEXITSTATUS(status) != 0) {
      std::cout << "CFX_PEAK " << operation_name(operation) << ' ' << row.name
                << " unavailable\n";
      continue;
    }
    long max_rss = usage.ru_maxrss;
#if defined(__APPLE__)
    max_rss /= 1024;
#endif
    std::cout << "CFX_PEAK " << operation_name(operation) << ' ' << row.name
              << ' ' << max_rss << '\n';
  }
#else
  (void)input_directory;
  for (const char operation : operation_chars(row.operations)) {
    std::cout << "CFX_PEAK " << operation_name(operation) << ' ' << row.name
              << " unavailable\n";
  }
#endif
}

int run_bench(const fs::path& input_directory) {
  const auto rows = read_manifest(input_directory);
  for (const auto& row : rows) {
    if (row.name == "large-cfx") measure_peaks(input_directory, row);
  }
  for (const auto& row : rows) {
    const auto data = read_file(input_directory / row.file);
    if (!data) fatal("cannot read " + (input_directory / row.file).string());
    validate_row(row, *data);
    bench_row(row, *data);
  }
  return 0;
}

int run_profile(const std::string& operation_text,
                const std::string& workload_name) {
  const char* inputs = std::getenv("CFX_BENCH_INPUTS");
  if (inputs == nullptr || inputs[0] == '\0') {
    fatal("CFX_BENCH_INPUTS is not set");
  }
  const fs::path input_directory(inputs);
  const auto rows = read_manifest(input_directory);
  const auto found = std::find_if(
      rows.begin(), rows.end(),
      [&](const workload_row& row) { return row.name == workload_name; });
  if (found == rows.end()) fatal("unknown workload: " + workload_name);
  const auto data = read_file(input_directory / found->file);
  if (!data) {
    fatal("cannot read " + (input_directory / found->file).string());
  }
  const char operation = operation_from_name(operation_text);
  const options opts = make_options(*found);
  const value eight(std::int64_t{8});
  const value inserted(std::string("x"));
  const value seven(std::int64_t{7});
  const auto expected = expected_category(found->expect);
  for (int iteration = 0; iteration < 5; ++iteration) {
    if (!execute_operation(operation, *data, opts, eight, inserted, seven,
                           expected)) {
      fatal("profile operation failed");
    }
  }
  return 0;
}

std::uint64_t fnv1a(std::string_view text) {
  std::uint64_t hash = 14695981039346656037ULL;
  for (const unsigned char byte : text) {
    hash ^= byte;
    hash *= 1099511628211ULL;
  }
  return hash;
}

std::string format_digest(std::uint64_t digest) {
  char buffer[17];
  std::snprintf(buffer, sizeof(buffer), "%016llx",
                static_cast<unsigned long long>(digest));
  return buffer;
}

std::string format_position(const std::optional<position>& where) {
  if (!where) return "-";
  return std::to_string(where->offset) + ":" + std::to_string(where->line) +
         ":" + std::to_string(where->column);
}

std::string behavior_field(std::string_view value) {
  if (value.empty()) return "-";
  std::string escaped;
  for (const unsigned char byte : value) {
    switch (byte) {
      case '\\': escaped += "\\\\"; break;
      case '\t': escaped += "\\t"; break;
      case '\n': escaped += "\\n"; break;
      case '\r': escaped += "\\r"; break;
      default:
        if (byte < 0x20) {
          char buffer[5];
          std::snprintf(buffer, sizeof(buffer), "\\x%02x",
                        static_cast<unsigned>(byte));
          escaped += buffer;
        } else {
          escaped.push_back(static_cast<char>(byte));
        }
    }
  }
  return escaped;
}

std::string behavior_failure(const error& diagnostic) {
  return "error:" + std::string(diagnostic.category_name());
}

std::string behavior_digest(std::string_view data) {
  return std::to_string(data.size()) + ":" + format_digest(fnv1a(data));
}

std::string behavior_output(const result<std::string>& output) {
  if (!output) return behavior_failure(output.error_value());
  return behavior_digest(output.value());
}

std::string make_dump_record(const std::string& identifier,
                             std::string_view data, const options& opts,
                             bool include_edit) {
  auto parsed = parse_syntax_text(data, opts);
  if (!parsed) {
    const error& diagnostic = parsed.error_value();
    return "case=" + identifier + "\tstatus=error\tcategory=" +
           diagnostic.category_name() + "\tmessage=" +
           behavior_field(diagnostic.message) + "\tposition=" +
           format_position(diagnostic.source_position) + "\tfirst=" +
           format_position(diagnostic.first_position) +
           "\tcanonical=-\tlossless=-\tpost-edit=-";
  }
  syntax_document document = std::move(parsed.value());
  options canonical_options;
  canonical_options.language = opts.language;
  const auto canonical = encode(document.values(), canonical_options);
  const auto lossless = document.render();
  std::string post_edit = "-";
  if (include_edit) {
    const value eight(std::int64_t{8});
    const value inserted(std::string("x"));
    const value seven(std::int64_t{7});
    result<void> outcome = document.replace_scalar("edit_scalar", eight);
    if (outcome) outcome = document.insert_assignment("edit_inserted", inserted);
    if (outcome) outcome = document.remove_assignment("edit_inserted");
    if (outcome) outcome = document.replace_scalar("edit_scalar", seven);
    if (!outcome) {
      post_edit = behavior_failure(outcome.error_value());
    } else {
      const auto rendered = document.render();
      post_edit = rendered ? format_digest(fnv1a(rendered.value()))
                           : behavior_failure(rendered.error_value());
    }
  }
  return "case=" + identifier + "\tstatus=ok\tcategory=-\tmessage=-" +
         "\tposition=-\tfirst=-\tcanonical=" + behavior_output(canonical) +
         "\tlossless=" + behavior_output(lossless) + "\tpost-edit=" +
         post_edit;
}

int run_dump(const std::string& output_path,
             const std::vector<std::string>& directories) {
  std::vector<std::string> records;
  for (const auto& directory_text : directories) {
    const fs::path directory(directory_text);
    if (fs::exists(directory / "manifest.tsv")) {
      const auto rows = read_manifest(directory);
      for (const auto& row : rows) {
        const auto data = read_file(directory / row.file);
        if (!data) fatal("cannot read " + (directory / row.file).string());
        const options opts = make_options(row);
        const bool include_edit =
            row.operations.find('D') != std::string::npos;
        records.push_back(make_dump_record(row.name, *data, opts, include_edit));
      }
      continue;
    }
    std::vector<fs::path> files;
    std::error_code code;
    for (fs::recursive_directory_iterator iterator(directory, code), end;
         !code && iterator != end; iterator.increment(code)) {
      if (!iterator->is_regular_file()) continue;
      const std::string extension = iterator->path().extension().string();
      if (extension == ".cfx" || extension == ".conf" || extension == ".ini") {
        files.push_back(iterator->path());
      }
    }
    if (code) fatal("cannot read " + directory.string() + ": " + code.message());
    std::sort(files.begin(), files.end());
    for (const auto& file : files) {
      const auto data = read_file(file);
      if (!data) fatal("cannot read " + file.string());
      options opts;
      opts.language = mode_from_extension(file.filename().string());
      if (opts.language == mode::auto_detect) opts.language = mode::cfx;
      records.push_back(make_dump_record(
          fs::relative(file, directory).generic_string(), *data, opts, false));
    }
  }
  std::sort(records.begin(), records.end());
  std::ofstream out(output_path, std::ios::binary | std::ios::trunc);
  if (!out) fatal("cannot open dump file: " + output_path);
  for (const auto& record : records) out << record << '\n';
  return 0;
}

void print_usage() {
  std::cerr << "usage: cfx_cpp_bench [--profile OP WORKLOAD | --dump FILE DIR...]\n"
            << "CFX_BENCH_INPUTS must name the input directory for measurements.\n";
}

}  // namespace

int main(int argc, char** argv) {
  std::vector<std::string> arguments(argv + 1, argv + argc);
  if (!arguments.empty() && arguments[0] == "--profile") {
    if (arguments.size() != 3) {
      print_usage();
      return 2;
    }
    return run_profile(arguments[1], arguments[2]);
  }
  if (!arguments.empty() && arguments[0] == "--dump") {
    if (arguments.size() < 3) {
      print_usage();
      return 2;
    }
    return run_dump(arguments[1],
                    std::vector<std::string>(arguments.begin() + 2,
                                             arguments.end()));
  }
  if (!arguments.empty()) {
    print_usage();
    return 2;
  }
  const char* inputs = std::getenv("CFX_BENCH_INPUTS");
  if (inputs == nullptr || inputs[0] == '\0') {
    fatal("CFX_BENCH_INPUTS is not set");
  }
  return run_bench(fs::path(inputs));
}
