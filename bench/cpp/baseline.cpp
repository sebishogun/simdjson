// Matched peers for bench/cpp_peer_test.go, one operation/file per process.
// Use eight interleaved processes per peer with --samples 1, equal fixed
// --iterations, and equal --warmup. The default --samples 8 also emits every
// sample, recreating the parser and warming it before each timed batch.
//
// parse builds a validated DOM (scalars eagerly decoded, unlike Go's index).
// walk counts nodes through each public API, excluding keys from the count.
// Go's object iteration still decodes/copies keys; C++ paid that during parse.
// consume includes parse and consumes every decoded key/scalar.
// lookup reads ONE integer: search_metadata.count; it is not full validation.
// Its shared input domain requires unique, exact, unescaped target keys and
// an int64 JSON integer. TestCPPPeerReference checks this before emitting it.
// Prepared/padded input, parser construction, preflight and warmup are untimed.
//
// Expected nodes/checksum/lookup come from TestCPPPeerReference's independent
// encoding/json token walk. C++ verifies these before any timed operation.
// No allocation numbers are fabricated. JSON lines retain every raw sample.
#include <simdjson.h>
#include <bit>
#include <charconv>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <iomanip>
#include <iostream>
#include <limits>
#include <stdexcept>
#include <string>
#include <string_view>

using namespace simdjson;
using clock_type = std::chrono::steady_clock;
constexpr uint64_t tag = 0x1000;

enum class operation { parse, walk, consume, lookup };

static void checked(error_code error) {
  if (error) throw std::runtime_error(error_message(error));
}

static uint64_t kind(dom::element value) {
  switch (value.type()) {
    case dom::element_type::NULL_VALUE: return 1;
    case dom::element_type::BOOL: return 2;
    case dom::element_type::INT64:
    case dom::element_type::UINT64:
    case dom::element_type::DOUBLE: return 3;
    case dom::element_type::STRING: return 4;
    case dom::element_type::ARRAY: return 5;
    case dom::element_type::OBJECT: return 6;
    default: throw std::runtime_error("unsupported DOM scalar (finite binary64 required)");
  }
}

// Same cheap, non-cryptographic fingerprint as cppPeerString: every decoded
// byte contributes through a little-endian word sum, plus string length.
// Object order is irrelevant. Numbers use finite binary64 (including integer
// rounding beyond 2^53); both signs of zero normalize to +0. The fingerprint
// verifies benchmark work, not arbitrary semantic equality or integer precision.
static uint64_t string_sum(std::string_view text) {
  uint64_t sum = text.size();
  while (text.size() >= 8) {
    uint64_t word;
    std::memcpy(&word, text.data(), 8);
    if constexpr (std::endian::native != std::endian::little) word = __builtin_bswap64(word);
    sum += word;
    text.remove_prefix(8);
  }
  uint64_t tail = 0;
  for (size_t i = 0; i < text.size(); i++) tail |= uint64_t(uint8_t(text[i])) << (8 * i);
  return sum + tail;
}

static __attribute__((noinline)) uint64_t walk(dom::element value) {
  uint64_t nodes = 1;
  if (value.type() == dom::element_type::ARRAY) {
    for (dom::element child : dom::array(value)) nodes += walk(child);
  } else if (value.type() == dom::element_type::OBJECT) {
    for (dom::key_value_pair child : dom::object(value)) nodes += walk(child.value);
  }
  return nodes;
}

static __attribute__((noinline)) uint64_t consume_document(dom::element value) {
  uint64_t sum = tag + kind(value);
  switch (value.type()) {
    case dom::element_type::ARRAY:
      for (dom::element child : dom::array(value)) sum += consume_document(child);
      break;
    case dom::element_type::OBJECT:
      for (dom::key_value_pair child : dom::object(value))
        sum += tag + 7 + string_sum(child.key) + consume_document(child.value);
      break;
    case dom::element_type::STRING: {
      std::string_view text;
      checked(value.get_string().get(text));
      sum += string_sum(text);
      break;
    }
    case dom::element_type::INT64:
    case dom::element_type::UINT64:
    case dom::element_type::DOUBLE: {
      double number;
      checked(value.get_double().get(number));
      if (!std::isfinite(number)) throw std::runtime_error("number outside finite binary64");
      if (number == 0) number = 0;
      sum += std::bit_cast<uint64_t>(number);
      break;
    }
    case dom::element_type::BOOL: {
      bool result;
      checked(value.get_bool().get(result));
      sum += result;
      break;
    }
    default: break;
  }
  return sum;
}

struct options {
  std::string file, op_name;
  operation op = operation::parse;
  uint64_t iterations = 0, samples = 8, warmup = 1;
  uint64_t expected_nodes = 0, expected_checksum = 0;
  int64_t expected_lookup = 0;
  bool have_checksum = false, have_lookup = false;
};

static uint64_t unsigned_arg(std::string_view value, int base = 10) {
  uint64_t result;
  const auto parsed = std::from_chars(value.data(), value.data() + value.size(), result, base);
  if (parsed.ec != std::errc() || parsed.ptr != value.data() + value.size())
    throw std::runtime_error("invalid unsigned argument: " + std::string(value));
  return result;
}

static options arguments(int argc, char **argv) {
  options out;
  for (int i = 1; i < argc; i++) {
    const std::string arg = argv[i];
    if (i + 1 == argc) throw std::runtime_error("missing value for " + arg);
    const std::string value = argv[++i];
    if (arg == "--file") out.file = value;
    else if (arg == "--operation") out.op_name = value;
    else if (arg == "--iterations") out.iterations = unsigned_arg(value);
    else if (arg == "--samples") out.samples = unsigned_arg(value);
    else if (arg == "--warmup") out.warmup = unsigned_arg(value);
    else if (arg == "--expect-nodes") out.expected_nodes = unsigned_arg(value);
    else if (arg == "--expect-checksum") {
      out.expected_checksum = unsigned_arg(value, 16);
      out.have_checksum = true;
    } else if (arg == "--expect-lookup") {
      const auto parsed = std::from_chars(value.data(), value.data() + value.size(), out.expected_lookup);
      if (parsed.ec != std::errc() || parsed.ptr != value.data() + value.size())
        throw std::runtime_error("invalid signed lookup argument");
      out.have_lookup = true;
    } else throw std::runtime_error("unknown option: " + arg);
  }
  if (out.file.empty() || out.iterations == 0 || out.samples == 0 || out.expected_nodes == 0 || !out.have_checksum)
    throw std::runtime_error("required: --file FILE --operation parse|walk|consume|lookup --iterations N "
                             "--expect-nodes N --expect-checksum HEX [--expect-lookup INT] [--samples 8] [--warmup 1]");
  if (out.op_name == "parse") out.op = operation::parse;
  else if (out.op_name == "walk") out.op = operation::walk;
  else if (out.op_name == "consume") out.op = operation::consume;
  else if (out.op_name == "lookup") {
    out.op = operation::lookup;
    if (!out.have_lookup) throw std::runtime_error("lookup requires --expect-lookup");
  } else throw std::runtime_error("unknown operation: " + out.op_name);
  return out;
}

struct runner {
  operation op;
  const padded_string &input;
  dom::parser parser;
  ondemand::parser on_demand;
  dom::element document;

  runner(operation selected, const padded_string &data) : op(selected), input(data) {
    if (op == operation::walk) checked(parser.parse(input).get(document));
  }

  uint64_t perform() {
    if (op == operation::walk) return walk(document);
    if (op == operation::lookup) {
      ondemand::document doc;
      checked(on_demand.iterate(input).get(doc));
      int64_t result;
      checked(doc["search_metadata"]["count"].get_int64().get(result));
      return uint64_t(result);
    }
    dom::element doc;
    checked(parser.parse(input).get(doc));
    return op == operation::consume ? consume_document(doc) : kind(doc);
  }
};

struct sample { int64_t elapsed_ns; uint64_t sink; };

static __attribute__((noinline)) sample measure(runner &run, uint64_t iterations) {
  uint64_t sink = 0;
  const auto start = clock_type::now();
  for (uint64_t i = 0; i < iterations; i++) {
    const uint64_t result = run.perform();
    // No emitted instruction: keep each result observable and prevent a
    // pre-parsed traversal from being hoisted out of the loop under -O3.
    asm volatile("" : : "r"(result) : "memory");
    sink += result;
  }
  const auto end = clock_type::now();
  return {std::chrono::duration_cast<std::chrono::nanoseconds>(end - start).count(), sink};
}

static std::string hex64(uint64_t value) {
  char out[17];
  static constexpr char hex[] = "0123456789abcdef";
  for (int i = 15; i >= 0; i--) { out[i] = hex[value & 15]; value >>= 4; }
  out[16] = 0;
  return out;
}

static std::string json_string(std::string_view text) {
  std::string out = "\"";
  for (const unsigned char c : text) {
    if (c == '"' || c == '\\') { out += '\\'; out += char(c); }
    else if (c < 0x20) {
      static constexpr char hex[] = "0123456789abcdef";
      out += "\\u00"; out += hex[c >> 4]; out += hex[c & 15];
    } else out += char(c);
  }
  return out + '"';
}

int main(int argc, char **argv) {
  try {
    const options opts = arguments(argc, argv);
    padded_string input;
    checked(padded_string::load(opts.file).get(input));
    // This parser is separate from each timed runner: verification never
    // secretly primes that runner's reusable allocation state.
    dom::parser verifier;
    dom::element verified;
    checked(verifier.parse(input).get(verified));
    if (walk(verified) != opts.expected_nodes || consume_document(verified) != opts.expected_checksum)
      throw std::runtime_error("node/checksum preflight disagrees with independent reference");
    uint64_t expected = kind(verified);
    if (opts.op == operation::walk) expected = opts.expected_nodes;
    if (opts.op == operation::consume) expected = opts.expected_checksum;
    if (opts.op == operation::lookup) {
      int64_t actual;
      checked(verified["search_metadata"]["count"].get_int64().get(actual));
      if (actual != opts.expected_lookup) throw std::runtime_error("lookup preflight disagrees with reference");
      expected = uint64_t(actual);
    }
    const std::string implementation = get_active_implementation()->name();
    std::cout << std::setprecision(std::numeric_limits<double>::max_digits10);
    for (uint64_t n = 0; n < opts.samples; n++) {
      runner run(opts.op, input);
      for (uint64_t i = 0; i < opts.warmup; i++)
        if (run.perform() != expected) throw std::runtime_error("warmup result mismatch");
      const sample result = measure(run, opts.iterations);
      if (result.sink != expected * opts.iterations) throw std::runtime_error("measured result sink mismatch");
      if (result.elapsed_ns <= 0) throw std::runtime_error("timer resolution insufficient");
      const double ns = double(result.elapsed_ns) / double(opts.iterations);
      std::cout << "{\"operation\":" << json_string(opts.op_name)
                << ",\"file\":" << json_string(opts.file)
                << ",\"version\":" << json_string(SIMDJSON_VERSION)
                << ",\"implementation\":" << json_string(implementation)
                << ",\"sample\":" << n + 1 << ",\"iterations\":" << opts.iterations
                << ",\"elapsedNs\":" << result.elapsed_ns << ",\"ns\":" << ns
                << ",\"mbps\":" << double(input.size()) * 1000.0 / ns
                << ",\"bytes\":" << input.size() << ",\"warmup\":" << opts.warmup
                << ",\"nodes\":" << opts.expected_nodes
                << ",\"documentChecksum\":" << json_string(hex64(opts.expected_checksum))
                << ",\"checksum\":" << json_string(hex64(expected))
                << ",\"sink\":" << json_string(hex64(result.sink)) << "}\n";
      std::cout.flush();
    }
    return 0;
  } catch (const std::exception &error) {
    std::cerr << "cpp-peer: " << error.what() << '\n';
    return 1;
  }
}
