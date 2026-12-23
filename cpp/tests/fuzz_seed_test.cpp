#ifdef NDEBUG
#undef NDEBUG
#endif

#include "cfx/encoder.hpp"
#include "cfx/parser.hpp"

#include <algorithm>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

#ifndef CFX_SOURCE_DIR
#define CFX_SOURCE_DIR "."
#endif

namespace fs = std::filesystem;
using namespace cfx;

namespace {

// The corpus stores raw inputs; the extension selects the grammar and an
// unknown extension is replayed as CFX, matching the C implementation.
mode mode_for_path(const fs::path& path) {
  const std::string extension = path.extension().string();
  if (extension == ".conf") return mode::conf;
  if (extension == ".ini") return mode::ini;
  return mode::cfx;
}

bool read_bytes(const fs::path& path, std::string& output) {
  std::ifstream input(path, std::ios::binary);
  if (!input) return false;
  std::ostringstream contents;
  contents << input.rdbuf();
  if (input.bad()) return false;
  output = contents.str();
  return true;
}

// Replays one seed through the semantic and lossless pipelines. A seed is a
// raw input, so a rejected parse is not a failure. A failure is a broken
// invariant after a stage accepted the input: the canonical encoding must
// reparse, and a successful lossless parse must render the input byte for
// byte.
bool replay_seed(const fs::path& path) {
  std::string input;
  if (!read_bytes(path, input)) return false;

  options opts;
  opts.language = mode_for_path(path);

  auto parsed = parse_text(input, opts);
  if (parsed) {
    auto encoded = encode(parsed.value(), opts);
    if (!encoded) return false;
    auto reparsed = parse_text(encoded.value(), opts);
    if (!reparsed) return false;
  }

  auto syntax = parse_syntax_text(input, opts);
  if (syntax) {
    auto rendered = syntax.value().render();
    if (!rendered || rendered.value() != input) {
      std::cerr << "lossless render changed the input of " << path << '\n';
      return false;
    }
  }
  return true;
}

}  // namespace

int main() {
  const fs::path root = fs::path(CFX_SOURCE_DIR) / "tests" / "fixtures" / "fuzz";
  std::error_code ec;
  if (!fs::is_directory(root, ec)) {
    std::cerr << "missing fuzz seed directory: " << root << '\n';
    return 1;
  }

  std::vector<fs::path> seeds;
  for (fs::recursive_directory_iterator iterator(root, ec), end;
       !ec && iterator != end; iterator.increment(ec)) {
    std::error_code type_error;
    if (iterator->is_regular_file(type_error)) seeds.push_back(iterator->path());
    if (type_error) {
      ec = type_error;
      break;
    }
  }
  if (ec) {
    std::cerr << "unable to enumerate fuzz seeds: " << ec.message() << '\n';
    return 1;
  }
  std::sort(seeds.begin(), seeds.end());

  int failures = 0;
  for (const auto& seed : seeds) {
    if (!replay_seed(seed)) {
      std::cerr << "fuzz seed failed: " << seed << '\n';
      ++failures;
    }
  }
  std::cout << seeds.size() << " files, " << failures << " failures\n";
  return failures == 0 ? 0 : 1;
}
