/*
 * CFX C benchmark harness.
 *
 * Usage:
 *   CFX_BENCH_INPUTS=<dir> cfx_bench
 *   CFX_BENCH_INPUTS=<dir> cfx_bench --profile <op> <workload>
 *   cfx_bench --dump <file> <dir>...
 *
 * <dir> holds the workloads and manifest.tsv written by
 * tools/gen-bench-inputs.py. Each cell prints one
 * "CFX_BENCH <op> <workload> <sample> <ns/op> <allocs/op> <bytes/op>" line per
 * sample and the large workload prints one
 * "CFX_PEAK <op> <workload> <maxrss KiB>" line per operation.
 *
 * --dump writes one behavior record per input. The record is a tab-separated
 * list of key=value fields:
 *
 *   case=<id> status=<status> category=<error code> message=<escaped text>
 *   position=<offset:line:column|-> first=<offset:line:column|->
 *   canonical=<byte length:digest|-> lossless=<byte length:digest|->
 *   post-edit=<digest|->
 *
 * Digests are FNV-1a-64 (offset basis 14695981039346656037, prime
 * 1099511628211) of the canonical encoding, the lossless render, and the
 * post-edit render.
 */

#define _POSIX_C_SOURCE 200809L
#define _DEFAULT_SOURCE 1

#include <inttypes.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "cfx.h"

#if !defined(_WIN32)
#include <dirent.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

#define OP_PARSE (1u << 0)
#define OP_LOSS (1u << 1)
#define OP_ENCODE (1u << 2)
#define OP_EDIT (1u << 3)

#define SAMPLE_COUNT 10u
#define MIN_SAMPLE_SECONDS 1.0
#define FNV_OFFSET UINT64_C(14695981039346656037)
#define FNV_PRIME UINT64_C(1099511628211)

typedef struct {
    char name[64];
    char file[256];
    cfx_mode_t mode;
    int has_input_limit;
    uint64_t input_limit;
    int has_total_limit;
    uint64_t total_limit;
    char expect[32];
    unsigned ops;
} workload;

typedef struct {
    uint64_t allocations;
    uint64_t bytes;
    uint64_t live;
} counting_allocator;

typedef struct {
    cfx_instance_t *instance;
    const workload *workload;
    const uint8_t *data;
    uint64_t size;
    cfx_parse_options_t *options;
    cfx_config_t *config;
    cfx_syntax_document_t *document;
    uint64_t revision;
} op_context;

/* ------------------------------------------------------------------ */
/* Small shared helpers                                               */
/* ------------------------------------------------------------------ */

static uint8_t *read_file(const char *path, uint64_t *out_size) {
    FILE *file = fopen(path, "rb");
    if (!file) return NULL;
    if (fseek(file, 0, SEEK_END) != 0) { fclose(file); return NULL; }
    long length = ftell(file);
    if (length < 0 || fseek(file, 0, SEEK_SET) != 0) { fclose(file); return NULL; }
    uint8_t *data = (uint8_t *)malloc((size_t)length + 1);
    if (!data) { fclose(file); return NULL; }
    if (length > 0 && fread(data, 1, (size_t)length, file) != (size_t)length) {
        free(data);
        fclose(file);
        return NULL;
    }
    fclose(file);
    data[length] = 0;
    *out_size = (uint64_t)length;
    return data;
}

static uint64_t fnv1a64(const uint8_t *data, uint64_t size) {
    uint64_t hash = FNV_OFFSET;
    for (uint64_t index = 0; index < size; ++index) {
        hash ^= data[index];
        hash *= FNV_PRIME;
    }
    return hash;
}

static double monotonic_seconds(void) {
#if defined(_WIN32)
    return (double)clock() / (double)CLOCKS_PER_SEC;
#else
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now) != 0) return 0.0;
    return (double)now.tv_sec + (double)now.tv_nsec / 1e9;
#endif
}

static const char *op_name(char op) {
    switch (op) {
    case 'P': return "parse";
    case 'L': return "parse-syntax";
    case 'E': return "encode";
    case 'D': return "edit";
    default: return "unknown";
    }
}

static int op_enabled(const workload *workload, char op) {
    unsigned bit = op == 'P' ? OP_PARSE : op == 'L' ? OP_LOSS
                 : op == 'E' ? OP_ENCODE : OP_EDIT;
    return (workload->ops & bit) != 0;
}

static cfx_mode_t mode_for(const char *name) {
    if (!strcmp(name, "conf")) return CFX_MODE_CONF;
    if (!strcmp(name, "ini")) return CFX_MODE_INI;
    return CFX_MODE_CFX;
}

static cfx_error_code_t expected_code(const char *name) {
    if (!strcmp(name, "invalid-utf8")) return CFX_ERROR_INVALID_UTF8;
    if (!strcmp(name, "duplicate-key")) return CFX_ERROR_DUPLICATE_KEY;
    if (!strcmp(name, "resource-limit")) return CFX_ERROR_RESOURCE_LIMIT;
    return CFX_ERROR_NONE;
}

static const char *error_code_name(cfx_error_code_t code) {
    switch (code) {
    case CFX_ERROR_NONE: return "none";
    case CFX_ERROR_INVALID_ARGUMENT: return "invalid-argument";
    case CFX_ERROR_INVALID_MODE: return "invalid-mode";
    case CFX_ERROR_INVALID_UTF8: return "invalid-utf8";
    case CFX_ERROR_UNEXPECTED_TOKEN: return "unexpected-token";
    case CFX_ERROR_INVALID_KEY: return "invalid-key";
    case CFX_ERROR_INVALID_STRING: return "invalid-string";
    case CFX_ERROR_INVALID_NUMBER: return "invalid-number";
    case CFX_ERROR_INTEGER_OVERFLOW: return "integer-overflow";
    case CFX_ERROR_NONFINITE_FLOAT: return "non-finite-float";
    case CFX_ERROR_DUPLICATE_KEY: return "duplicate-key";
    case CFX_ERROR_DUPLICATE_SECTION: return "duplicate-or-conflicting-section";
    case CFX_ERROR_ASSERTION_MISMATCH: return "type-assertion-mismatch";
    case CFX_ERROR_UNKNOWN_ASSERTION: return "unknown-type-assertion";
    case CFX_ERROR_INVALID_EDIT_OPERATION: return "invalid-edit-operation";
    case CFX_ERROR_RESOURCE_LIMIT: return "resource-limit";
    case CFX_ERROR_UNSUPPORTED_REPRESENTATION: return "unsupported-representation";
    case CFX_ERROR_IO_FAILURE: return "io-failure";
    case CFX_ERROR_ABI_MISUSE: return "abi-misuse";
    case CFX_ERROR_UNSUPPORTED_VERSION: return "unsupported-version";
    case CFX_ERROR_INVALID_ESCAPE: return "invalid-escape";
    case CFX_ERROR_FLOAT_UNDERFLOW: return "float-underflow";
    case CFX_ERROR_SCALAR_TABLE_CONFLICT: return "scalar-table-conflict";
    default: return "unknown";
    }
}

static const char *status_name(cfx_status_t status) {
    switch (status) {
    case CFX_STATUS_OK: return "ok";
    case CFX_STATUS_INVALID_ARGUMENT: return "invalid-argument";
    case CFX_STATUS_OUT_OF_MEMORY: return "out-of-memory";
    case CFX_STATUS_INVALID_MODE: return "invalid-mode";
    case CFX_STATUS_PARSE_ERROR: return "parse-error";
    case CFX_STATUS_ABI_MISUSE: return "abi-misuse";
    case CFX_STATUS_UNSUPPORTED_ABI_VERSION: return "unsupported-abi-version";
    case CFX_STATUS_UNSUPPORTED_REPRESENTATION: return "unsupported-representation";
    case CFX_STATUS_RESOURCE_LIMIT: return "resource-limit";
    case CFX_STATUS_IO_FAILURE: return "io-failure";
    case CFX_STATUS_BUFFER_TOO_SMALL: return "buffer-too-small";
    case CFX_STATUS_STALE_REVISION: return "stale-revision";
    case CFX_STATUS_ITERATOR_INVALIDATED: return "iterator-invalidated";
    case CFX_STATUS_END: return "end";
    default: return "unknown";
    }
}

static void format_position(char *out, size_t capacity, uint8_t present,
                            uint64_t offset, uint64_t line, uint64_t column) {
    if (!present) {
        (void)snprintf(out, capacity, "-");
    } else {
        (void)snprintf(out, capacity, "%" PRIu64 ":%" PRIu64 ":%" PRIu64,
                       offset, line, column);
    }
}

static void format_digest(char *out, size_t capacity, int present,
                          uint64_t size, uint64_t digest) {
    if (!present) {
        (void)snprintf(out, capacity, "-");
    } else {
        (void)snprintf(out, capacity, "%" PRIu64 ":%016" PRIx64, size, digest);
    }
}

static void escape_text(char *out, size_t capacity, const uint8_t *data,
                        uint64_t size) {
    size_t written = 0;
    if (!data || size == 0) {
        if (capacity > 0) out[0] = 0;
        return;
    }
    for (uint64_t index = 0; index < size; ++index) {
        uint8_t byte = data[index];
        if (byte == '\\' || byte == '\t' || byte == '\n' || byte == '\r') {
            if (written + 2 >= capacity) break;
            out[written++] = '\\';
            out[written++] = byte == '\\' ? '\\' : byte == '\t' ? 't'
                           : byte == '\n' ? 'n' : 'r';
        } else if (byte < 0x20) {
            if (written + 4 >= capacity) break;
            int printed = snprintf(out + written, capacity - written,
                                   "\\x%02x", (unsigned)byte);
            if (printed > 0) written += (size_t)printed;
        } else {
            if (written + 1 >= capacity) break;
            out[written++] = (char)byte;
        }
    }
    out[written] = 0;
}

/* ------------------------------------------------------------------ */
/* Counting allocator                                                 */
/* ------------------------------------------------------------------ */

static void *counting_allocate(void *opaque, uint64_t size) {
    counting_allocator *counter = (counting_allocator *)opaque;
    void *pointer = malloc((size_t)size);
    if (pointer) {
        counter->allocations += 1;
        counter->bytes += size;
        counter->live += 1;
    }
    return pointer;
}

static void counting_deallocate(void *opaque, void *pointer) {
    counting_allocator *counter = (counting_allocator *)opaque;
    if (pointer) counter->live -= 1;
    free(pointer);
}

/* ------------------------------------------------------------------ */
/* Manifest                                                           */
/* ------------------------------------------------------------------ */

static int parse_limits(const char *text, workload *out) {
    if (!strcmp(text, "-")) return 1;
    char copy[256];
    if (strlen(text) >= sizeof(copy)) return 0;
    (void)snprintf(copy, sizeof(copy), "%s", text);
    for (char *token = strtok(copy, ","); token; token = strtok(NULL, ",")) {
        char *equal = strchr(token, '=');
        if (!equal) return 0;
        *equal = 0;
        char *end = NULL;
        uint64_t value = strtoull(equal + 1, &end, 10);
        if (!end || *end) return 0;
        if (!strcmp(token, "max-input-bytes")) {
            out->has_input_limit = 1;
            out->input_limit = value;
        } else if (!strcmp(token, "max-total-values")) {
            out->has_total_limit = 1;
            out->total_limit = value;
        } else {
            return 0;
        }
    }
    return 1;
}

static unsigned parse_ops(const char *text) {
    unsigned ops = 0;
    for (const char *cursor = text; *cursor; ++cursor) {
        if (*cursor == 'P') ops |= OP_PARSE;
        else if (*cursor == 'L') ops |= OP_LOSS;
        else if (*cursor == 'E') ops |= OP_ENCODE;
        else if (*cursor == 'D') ops |= OP_EDIT;
    }
    return ops;
}

static int parse_manifest_line(char *line, workload *out) {
    char *fields[6];
    int count = 0;
    char *cursor = line;
    while (count < 6) {
        fields[count++] = cursor;
        char *tab = strchr(cursor, '\t');
        if (!tab) break;
        *tab = 0;
        cursor = tab + 1;
    }
    if (count != 6) return 0;
    memset(out, 0, sizeof(*out));
    (void)snprintf(out->name, sizeof(out->name), "%s", fields[0]);
    (void)snprintf(out->file, sizeof(out->file), "%s", fields[2]);
    out->mode = mode_for(fields[1]);
    if (!parse_limits(fields[3], out)) return 0;
    (void)snprintf(out->expect, sizeof(out->expect), "%s", fields[4]);
    out->ops = parse_ops(fields[5]);
    return out->name[0] && out->file[0] && out->ops;
}

static int load_manifest(const char *directory, workload **out_list,
                         size_t *out_count) {
    char path[1024];
    int written = snprintf(path, sizeof(path), "%s/manifest.tsv", directory);
    if (written <= 0 || (size_t)written >= sizeof(path)) return 0;
    FILE *file = fopen(path, "rb");
    if (!file) {
        fprintf(stderr, "CFX_BENCH failed: cannot open %s\n", path);
        return 0;
    }
    workload *list = NULL;
    size_t count = 0, capacity = 0;
    char line[1024];
    int header = 1;
    int okay = 1;
    while (fgets(line, sizeof(line), file)) {
        size_t length = strlen(line);
        while (length > 0 && (line[length - 1] == '\n' || line[length - 1] == '\r')) {
            line[--length] = 0;
        }
        if (length == 0) continue;
        if (header) { header = 0; continue; }
        if (count == capacity) {
            size_t next = capacity ? capacity * 2 : 16;
            workload *grown = (workload *)realloc(list, next * sizeof(*list));
            if (!grown) { okay = 0; break; }
            list = grown;
            capacity = next;
        }
        if (!parse_manifest_line(line, &list[count])) {
            fprintf(stderr, "CFX_BENCH failed: malformed manifest row: %s\n", line);
            okay = 0;
            break;
        }
        ++count;
    }
    fclose(file);
    if (!okay) { free(list); return 0; }
    if (count == 0) {
        fprintf(stderr, "CFX_BENCH failed: empty manifest in %s\n", directory);
        free(list);
        return 0;
    }
    *out_list = list;
    *out_count = count;
    return 1;
}

static int input_path(char *out, size_t capacity, const char *directory,
                      const char *file) {
    int written = snprintf(out, capacity, "%s/%s", directory, file);
    return written > 0 && (size_t)written < capacity;
}

/* ------------------------------------------------------------------ */
/* Options and builders                                               */
/* ------------------------------------------------------------------ */

static int make_options(cfx_instance_t *instance, const workload *workload,
                        cfx_parse_options_t **out) {
    *out = NULL;
    if (!workload->has_input_limit && !workload->has_total_limit) return 1;
    if (cfx_parse_options_create(instance, out, NULL) != CFX_STATUS_OK) return 0;
    if (workload->has_input_limit &&
        cfx_parse_options_set_limit(*out, CFX_LIMIT_INPUT_BYTES,
                                    workload->input_limit, NULL) != CFX_STATUS_OK) {
        cfx_parse_options_release(*out);
        *out = NULL;
        return 0;
    }
    if (workload->has_total_limit &&
        cfx_parse_options_set_limit(*out, CFX_LIMIT_TOTAL_VALUES,
                                    workload->total_limit, NULL) != CFX_STATUS_OK) {
        cfx_parse_options_release(*out);
        *out = NULL;
        return 0;
    }
    return 1;
}

static int make_path(cfx_instance_t *instance, const char *name,
                     cfx_path_t **out) {
    const uint8_t *components[1] = {(const uint8_t *)name};
    uint64_t sizes[1] = {(uint64_t)strlen(name)};
    return cfx_path_create(instance, components, sizes, 1, out, NULL) == CFX_STATUS_OK;
}

static int make_integer_builder(cfx_instance_t *instance, int64_t value,
                                cfx_value_builder_t **out) {
    if (cfx_value_builder_create(instance, CFX_VALUE_KIND_INTEGER, out, NULL) != CFX_STATUS_OK) {
        return 0;
    }
    if (cfx_value_builder_set_integer(*out, value, NULL) != CFX_STATUS_OK) {
        cfx_value_builder_release(*out);
        *out = NULL;
        return 0;
    }
    return 1;
}

static int make_string_builder(cfx_instance_t *instance, const char *text,
                               cfx_value_builder_t **out) {
    if (cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, out, NULL) != CFX_STATUS_OK) {
        return 0;
    }
    if (cfx_value_builder_set_string(*out, (const uint8_t *)text,
                                     (uint64_t)strlen(text), NULL) != CFX_STATUS_OK) {
        cfx_value_builder_release(*out);
        *out = NULL;
        return 0;
    }
    return 1;
}

/* ------------------------------------------------------------------ */
/* Operations                                                         */
/* ------------------------------------------------------------------ */

static int prepare(op_context *context, char op) {
    if (op == 'E') {
        return cfx_parse_bytes(context->instance, context->workload->mode,
                               context->data, context->size, context->options,
                               &context->config, NULL) == CFX_STATUS_OK;
    }
    if (op == 'D') {
        if (cfx_parse_syntax_bytes(context->instance, context->workload->mode,
                                   context->data, context->size, context->options,
                                   &context->document, NULL) != CFX_STATUS_OK) {
            return 0;
        }
        return cfx_syntax_document_revision(context->document,
                                            &context->revision) == CFX_STATUS_OK;
    }
    return 1;
}

static void teardown(op_context *context, char op) {
    if (op == 'E' && context->config) {
        cfx_config_release(context->config);
        context->config = NULL;
    }
    if (op == 'D' && context->document) {
        cfx_syntax_document_release(context->document);
        context->document = NULL;
    }
}

/*
 * Runs the four edits of the D operation and renders the document. When
 * check_first is set, the render after the first edit is compared with the
 * source so a no-op edit sequence is rejected. out_edit_digest, when not NULL,
 * receives the digest of the final render.
 */
static int edit_sequence(op_context *context, int check_first,
                         const uint8_t *source, uint64_t source_size,
                         uint64_t *out_edit_digest) {
    cfx_path_t *path = NULL;
    cfx_value_builder_t *builder = NULL;
    cfx_buffer_t *buffer = NULL;
    uint64_t revision = context->revision;
    int okay = 0;

    if (!make_path(context->instance, "edit_scalar", &path)) goto done;
    if (!make_integer_builder(context->instance, 8, &builder)) goto done;
    if (cfx_syntax_document_replace_scalar(context->document, path, builder,
                                           revision, NULL) != CFX_STATUS_OK) goto done;
    cfx_value_builder_release(builder); builder = NULL;
    cfx_path_release(path); path = NULL;
    ++revision;

    if (check_first) {
        if (cfx_syntax_document_render_to_buffer(context->document, &buffer, NULL) != CFX_STATUS_OK) goto done;
        const uint8_t *rendered = NULL;
        uint64_t rendered_size = 0;
        if (cfx_buffer_data(buffer, &rendered, &rendered_size) != CFX_STATUS_OK) goto done;
        if (source && rendered_size == source_size &&
            memcmp(rendered, source, (size_t)source_size) == 0) goto done;
        cfx_buffer_release(buffer); buffer = NULL;
    }

    if (!make_path(context->instance, "edit_inserted", &path)) goto done;
    if (!make_string_builder(context->instance, "x", &builder)) goto done;
    if (cfx_syntax_document_insert_assignment(context->document, path, builder,
                                              revision, NULL) != CFX_STATUS_OK) goto done;
    cfx_value_builder_release(builder); builder = NULL;
    cfx_path_release(path); path = NULL;
    ++revision;

    if (!make_path(context->instance, "edit_inserted", &path)) goto done;
    if (cfx_syntax_document_remove_assignment(context->document, path,
                                              revision, NULL) != CFX_STATUS_OK) goto done;
    cfx_path_release(path); path = NULL;
    ++revision;

    if (!make_path(context->instance, "edit_scalar", &path)) goto done;
    if (!make_integer_builder(context->instance, 7, &builder)) goto done;
    if (cfx_syntax_document_replace_scalar(context->document, path, builder,
                                           revision, NULL) != CFX_STATUS_OK) goto done;
    cfx_value_builder_release(builder); builder = NULL;
    cfx_path_release(path); path = NULL;
    ++revision;

    if (cfx_syntax_document_render_to_buffer(context->document, &buffer, NULL) != CFX_STATUS_OK) goto done;
    if (out_edit_digest) {
        const uint8_t *rendered = NULL;
        uint64_t rendered_size = 0;
        if (cfx_buffer_data(buffer, &rendered, &rendered_size) != CFX_STATUS_OK) goto done;
        *out_edit_digest = fnv1a64(rendered, rendered_size);
    }
    context->revision = revision;
    okay = 1;

done:
    if (builder) cfx_value_builder_release(builder);
    if (path) cfx_path_release(path);
    if (buffer) cfx_buffer_release(buffer);
    return okay;
}

static int op_once(op_context *context, char op) {
    switch (op) {
    case 'P': {
        cfx_config_t *config = NULL;
        cfx_error_t *error = NULL;
        (void)cfx_parse_bytes(context->instance, context->workload->mode,
                              context->data, context->size, context->options,
                              &config, &error);
        if (config) cfx_config_release(config);
        if (error) cfx_error_release(error);
        return 1;
    }
    case 'L': {
        cfx_syntax_document_t *document = NULL;
        cfx_status_t status = cfx_parse_syntax_bytes(
            context->instance, context->workload->mode, context->data,
            context->size, context->options, &document, NULL);
        if (document) cfx_syntax_document_release(document);
        return status == CFX_STATUS_OK;
    }
    case 'E': {
        cfx_buffer_t *buffer = NULL;
        cfx_status_t status = cfx_config_encode_to_buffer(context->config, &buffer, NULL);
        if (buffer) cfx_buffer_release(buffer);
        return status == CFX_STATUS_OK;
    }
    case 'D':
        return edit_sequence(context, 0, NULL, 0, NULL);
    default:
        return 0;
    }
}

/* ------------------------------------------------------------------ */
/* Behavior records                                                   */
/* ------------------------------------------------------------------ */

/*
 * Records are collected in memory and sorted before they are written, so the
 * dump is ordered by record text rather than by manifest or directory order.
 */
typedef struct {
    char **items;
    size_t count;
    size_t capacity;
} record_list;

static int record_list_add(record_list *records, const char *format, ...) {
    char inline_text[1024];
    va_list args;
    va_start(args, format);
    int needed = vsnprintf(inline_text, sizeof(inline_text), format, args);
    va_end(args);
    if (needed < 0) return 0;
    char *text = (char *)malloc((size_t)needed + 1);
    if (!text) return 0;
    if ((size_t)needed < sizeof(inline_text)) {
        memcpy(text, inline_text, (size_t)needed + 1);
    } else {
        va_start(args, format);
        (void)vsnprintf(text, (size_t)needed + 1, format, args);
        va_end(args);
    }
    if (records->count == records->capacity) {
        size_t next = records->capacity ? records->capacity * 2 : 64;
        char **grown = (char **)realloc(records->items, next * sizeof(*records->items));
        if (!grown) { free(text); return 0; }
        records->items = grown;
        records->capacity = next;
    }
    records->items[records->count++] = text;
    return 1;
}

static void record_list_free(record_list *records) {
    for (size_t index = 0; index < records->count; ++index) free(records->items[index]);
    free(records->items);
    records->items = NULL;
    records->count = 0;
    records->capacity = 0;
}

static int compare_records(const void *left, const void *right) {
    const char *const *a = (const char *const *)left;
    const char *const *b = (const char *const *)right;
    return strcmp(*a, *b);
}

static int record_input(cfx_instance_t *instance, const char *id,
                        cfx_mode_t mode, const uint8_t *data, uint64_t size,
                        const workload *workload, record_list *records) {
    cfx_parse_options_t *options = NULL;
    if (workload && !make_options(instance, workload, &options)) return 1;

    cfx_config_t *config = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status = cfx_parse_bytes(instance, mode, data, size, options,
                                         &config, &error);
    char message[1024] = "-";
    char position[64] = "-";
    char first[64] = "-";
    char category[64] = "-";
    if (error) {
        const uint8_t *text = NULL;
        uint64_t text_size = 0;
        cfx_error_code_t code = CFX_ERROR_NONE;
        uint8_t present = 0;
        uint64_t offset = 0, line = 0, column = 0;
        (void)cfx_error_code(error, &code);
        (void)snprintf(category, sizeof(category), "%s", error_code_name(code));
        if (cfx_error_message(error, &text, &text_size) == CFX_STATUS_OK) {
            escape_text(message, sizeof(message), text, text_size);
        }
        if (cfx_error_position(error, &present, &offset, &line, &column) == CFX_STATUS_OK) {
            format_position(position, sizeof(position), present, offset, line, column);
        }
        if (cfx_error_first_declaration_position(error, &present, &offset, &line, &column) == CFX_STATUS_OK) {
            format_position(first, sizeof(first), present, offset, line, column);
        }
    }

    char canonical[64] = "-";
    if (status == CFX_STATUS_OK && config) {
        cfx_buffer_t *buffer = NULL;
        if (cfx_config_encode_to_buffer(config, &buffer, NULL) == CFX_STATUS_OK) {
            const uint8_t *encoded = NULL;
            uint64_t encoded_size = 0;
            if (cfx_buffer_data(buffer, &encoded, &encoded_size) == CFX_STATUS_OK) {
                format_digest(canonical, sizeof(canonical), 1, encoded_size,
                              fnv1a64(encoded, encoded_size));
            }
        }
        if (buffer) cfx_buffer_release(buffer);
    }

    char lossless[64] = "-";
    char post_edit[32] = "-";
    cfx_syntax_document_t *document = NULL;
    cfx_status_t syntax_status = cfx_parse_syntax_bytes(instance, mode, data, size,
                                                        options, &document, NULL);
    if (syntax_status == CFX_STATUS_OK && document) {
        cfx_buffer_t *buffer = NULL;
        if (cfx_syntax_document_render_to_buffer(document, &buffer, NULL) == CFX_STATUS_OK) {
            const uint8_t *rendered = NULL;
            uint64_t rendered_size = 0;
            if (cfx_buffer_data(buffer, &rendered, &rendered_size) == CFX_STATUS_OK) {
                format_digest(lossless, sizeof(lossless), 1, rendered_size,
                              fnv1a64(rendered, rendered_size));
            }
        }
        if (buffer) cfx_buffer_release(buffer);

        if (workload && op_enabled(workload, 'D')) {
            op_context context;
            memset(&context, 0, sizeof(context));
            context.instance = instance;
            context.workload = workload;
            context.data = data;
            context.size = size;
            context.options = options;
            context.document = document;
            if (cfx_syntax_document_revision(document, &context.revision) == CFX_STATUS_OK) {
                uint64_t digest = FNV_OFFSET;
                if (edit_sequence(&context, 0, NULL, 0, &digest)) {
                    (void)snprintf(post_edit, sizeof(post_edit), "%016" PRIx64, digest);
                }
            }
            context.document = NULL;
        }
    }
    if (document) cfx_syntax_document_release(document);

    int added = record_list_add(records,
            "case=%s\tstatus=%s\tcategory=%s\tmessage=%s\tposition=%s\tfirst=%s"
            "\tcanonical=%s\tlossless=%s\tpost-edit=%s",
            id, status == CFX_STATUS_OK ? "ok" : "error", category, message,
            position, first, canonical, lossless, post_edit);

    if (config) cfx_config_release(config);
    if (error) cfx_error_release(error);
    if (options) cfx_parse_options_release(options);
    return added;
}

#ifndef _WIN32
static int compare_names(const void *left, const void *right) {
    const char *const *a = (const char *const *)left;
    const char *const *b = (const char *const *)right;
    return strcmp(*a, *b);
}

/*
 * Recursively records every regular file under directory. The record id is the
 * path relative to the directory given on the command line. The mode follows
 * the file extension, with CFX as the default.
 */
static int dump_tree(cfx_instance_t *instance, const char *directory,
                     const char *prefix, record_list *records) {
    DIR *dir = opendir(directory);
    if (!dir) return 0;
    char **names = NULL;
    size_t count = 0, capacity = 0;
    int okay = 1;
    struct dirent *entry;
    while ((entry = readdir(dir)) != NULL) {
        if (entry->d_name[0] == '.') continue;
        if (count == capacity) {
            size_t next = capacity ? capacity * 2 : 32;
            char **grown = (char **)realloc(names, next * sizeof(*names));
            if (!grown) { okay = 0; break; }
            names = grown;
            capacity = next;
        }
        names[count] = strdup(entry->d_name);
        if (!names[count]) { okay = 0; break; }
        ++count;
    }
    closedir(dir);
    if (okay && count) qsort(names, count, sizeof(*names), compare_names);
    for (size_t index = 0; index < count && okay; ++index) {
        char path[1024];
        char id[1024];
        if (!input_path(path, sizeof(path), directory, names[index])) { okay = 0; break; }
        int written = prefix && *prefix
            ? snprintf(id, sizeof(id), "%s/%s", prefix, names[index])
            : snprintf(id, sizeof(id), "%s", names[index]);
        if (written <= 0 || (size_t)written >= sizeof(id)) { okay = 0; break; }
        struct stat info;
        if (stat(path, &info) != 0) { okay = 0; break; }
        if (S_ISDIR(info.st_mode)) {
            if (!dump_tree(instance, path, id, records)) okay = 0;
        } else if (S_ISREG(info.st_mode)) {
            uint64_t size = 0;
            uint8_t *data = read_file(path, &size);
            if (!data) { okay = 0; break; }
            const char *extension = strrchr(names[index], '.');
            cfx_mode_t mode = CFX_MODE_CFX;
            if (extension && !strcmp(extension, ".conf")) mode = CFX_MODE_CONF;
            else if (extension && !strcmp(extension, ".ini")) mode = CFX_MODE_INI;
            if (!record_input(instance, id, mode, data, size, NULL, records)) okay = 0;
            free(data);
        }
    }
    for (size_t index = 0; index < count; ++index) free(names[index]);
    free(names);
    return okay;
}
#endif

static int dump_directory(const char *directory, record_list *records) {
    char manifest[1024];
    int written = snprintf(manifest, sizeof(manifest), "%s/manifest.tsv", directory);
    if (written <= 0 || (size_t)written >= sizeof(manifest)) return 0;

    cfx_instance_t *instance = NULL;
    if (cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) != CFX_STATUS_OK) {
        return 0;
    }

    int okay = 1;
    FILE *probe = fopen(manifest, "rb");
    if (probe) {
        fclose(probe);
        workload *list = NULL;
        size_t count = 0;
        if (!load_manifest(directory, &list, &count)) {
            cfx_instance_release(instance);
            return 0;
        }
        for (size_t index = 0; index < count && okay; ++index) {
            char path[1024];
            uint64_t size = 0;
            if (!input_path(path, sizeof(path), directory, list[index].file)) { okay = 0; break; }
            uint8_t *data = read_file(path, &size);
            if (!data) { okay = 0; break; }
            if (!record_input(instance, list[index].name, list[index].mode, data,
                              size, &list[index], records)) okay = 0;
            free(data);
        }
        free(list);
    } else {
#if !defined(_WIN32)
        if (!dump_tree(instance, directory, "", records)) okay = 0;
#else
        (void)directory;
        okay = 0;
#endif
    }

    cfx_instance_release(instance);
    return okay;
}

static int run_dump(int argc, char **argv) {
    if (argc < 3) {
        fprintf(stderr, "usage: cfx_bench --dump FILE DIR...\n");
        return 2;
    }
    FILE *out = fopen(argv[1], "wb");
    if (!out) {
        fprintf(stderr, "CFX_BENCH failed: cannot open %s\n", argv[1]);
        return 1;
    }
    record_list records = {0};
    int okay = 1;
    for (int index = 2; index < argc; ++index) {
        if (!dump_directory(argv[index], &records)) okay = 0;
    }
    if (records.count) {
        qsort(records.items, records.count, sizeof(*records.items), compare_records);
    }
    for (size_t index = 0; index < records.count; ++index) {
        fputs(records.items[index], out);
        fputc('\n', out);
    }
    fclose(out);
    record_list_free(&records);
    return okay ? 0 : 1;
}

/* ------------------------------------------------------------------ */
/* Validation                                                         */
/* ------------------------------------------------------------------ */

static int validate_workload(const char *directory, const workload *workload,
                             const uint8_t *data, uint64_t size) {
    cfx_instance_t *instance = NULL;
    if (cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) != CFX_STATUS_OK) {
        return 0;
    }
    cfx_parse_options_t *options = NULL;
    if (!make_options(instance, workload, &options)) {
        cfx_instance_release(instance);
        return 0;
    }
    int okay = 1;
    cfx_config_t *config = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status = cfx_parse_bytes(instance, workload->mode, data, size,
                                         options, &config, &error);
    if (!strcmp(workload->expect, "ok")) {
        if (status != CFX_STATUS_OK) {
            fprintf(stderr, "CFX_BENCH validation failed: %s did not parse: %s\n",
                    workload->name, status_name(status));
            okay = 0;
        }
    } else {
        cfx_error_code_t expected = expected_code(workload->expect);
        cfx_error_code_t actual = CFX_ERROR_NONE;
        if (status == CFX_STATUS_OK || !error ||
            cfx_error_code(error, &actual) != CFX_STATUS_OK || actual != expected) {
            fprintf(stderr, "CFX_BENCH validation failed: %s returned the wrong error\n",
                    workload->name);
            okay = 0;
        }
    }
    if (config) cfx_config_release(config);
    if (error) cfx_error_release(error);

    if (okay && op_enabled(workload, 'L')) {
        cfx_syntax_document_t *document = NULL;
        cfx_status_t lossless_status = cfx_parse_syntax_bytes(
            instance, workload->mode, data, size, options, &document, NULL);
        if (lossless_status != CFX_STATUS_OK || !document) {
            fprintf(stderr, "CFX_BENCH validation failed: %s lossless parse failed\n",
                    workload->name);
            okay = 0;
        } else {
            cfx_buffer_t *buffer = NULL;
            const uint8_t *rendered = NULL;
            uint64_t rendered_size = 0;
            if (cfx_syntax_document_render_to_buffer(document, &buffer, NULL) != CFX_STATUS_OK ||
                cfx_buffer_data(buffer, &rendered, &rendered_size) != CFX_STATUS_OK ||
                rendered_size != size ||
                (size && memcmp(rendered, data, (size_t)size) != 0)) {
                fprintf(stderr, "CFX_BENCH validation failed: %s lossless render differs\n",
                        workload->name);
                okay = 0;
            }
            if (buffer) cfx_buffer_release(buffer);
        }
        if (document) cfx_syntax_document_release(document);
    }

    if (okay && op_enabled(workload, 'E')) {
        cfx_config_t *encoded = NULL;
        cfx_status_t encode_status = cfx_parse_bytes(instance, workload->mode, data,
                                                     size, options, &encoded, NULL);
        if (encode_status != CFX_STATUS_OK || !encoded) {
            okay = 0;
        } else {
            cfx_buffer_t *buffer = NULL;
            if (cfx_config_encode_to_buffer(encoded, &buffer, NULL) != CFX_STATUS_OK) {
                fprintf(stderr, "CFX_BENCH validation failed: %s encode failed\n",
                        workload->name);
                okay = 0;
            }
            if (buffer) cfx_buffer_release(buffer);
        }
        if (encoded) cfx_config_release(encoded);
    }

    if (okay && op_enabled(workload, 'D')) {
        op_context context;
        memset(&context, 0, sizeof(context));
        context.instance = instance;
        context.workload = workload;
        context.data = data;
        context.size = size;
        context.options = options;
        if (!prepare(&context, 'D') ||
            !edit_sequence(&context, 1, data, size, NULL)) {
            fprintf(stderr, "CFX_BENCH validation failed: %s edit sequence failed\n",
                    workload->name);
            okay = 0;
        }
        teardown(&context, 'D');
    }

    if (options) cfx_parse_options_release(options);
    cfx_instance_release(instance);
    (void)directory;
    return okay;
}

/* ------------------------------------------------------------------ */
/* Sampling                                                           */
/* ------------------------------------------------------------------ */

static int run_cell(const workload *workload, char op, const uint8_t *data,
                    uint64_t size) {
    uint64_t allocations = 0;
    uint64_t bytes = 0;
    /*
     * Allocation counting is a separate, non-timing measurement: it uses an
     * instance bound to the counting allocator, while the timed samples below
     * use a default-allocator instance with no instrumentation.
     */
    {
        counting_allocator counter;
        memset(&counter, 0, sizeof(counter));
        cfx_instance_t *instance = NULL;
        if (cfx_instance_create(CFX_ABI_VERSION, counting_allocate,
                                counting_deallocate, &counter,
                                &instance, NULL) != CFX_STATUS_OK) {
            return 0;
        }
        cfx_parse_options_t *options = NULL;
        int okay = make_options(instance, workload, &options);
        op_context context;
        memset(&context, 0, sizeof(context));
        context.instance = instance;
        context.workload = workload;
        context.data = data;
        context.size = size;
        context.options = options;
        if (okay) {
            if (prepare(&context, op)) {
                uint64_t before_allocations = counter.allocations;
                uint64_t before_bytes = counter.bytes;
                okay = op_once(&context, op);
                allocations = counter.allocations - before_allocations;
                bytes = counter.bytes - before_bytes;
            } else {
                okay = 0;
            }
            teardown(&context, op);
        }
        if (options) cfx_parse_options_release(options);
        cfx_instance_release(instance);
        if (counter.live != 0) {
            fprintf(stderr, "CFX_BENCH failed: %s/%s leaked %" PRIu64 " allocations\n",
                    op_name(op), workload->name, counter.live);
            return 0;
        }
        if (!okay) return 0;
    }

    cfx_instance_t *instance = NULL;
    if (cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) != CFX_STATUS_OK) {
        return 0;
    }
    cfx_parse_options_t *options = NULL;
    if (!make_options(instance, workload, &options)) {
        cfx_instance_release(instance);
        return 0;
    }
    int okay = 1;
    for (unsigned sample = 0; sample < SAMPLE_COUNT && okay; ++sample) {
        op_context context;
        memset(&context, 0, sizeof(context));
        context.instance = instance;
        context.workload = workload;
        context.data = data;
        context.size = size;
        context.options = options;
        if (!prepare(&context, op)) { teardown(&context, op); okay = 0; break; }

        double start = monotonic_seconds();
        double elapsed = 0.0;
        uint64_t iterations = 0;
        uint64_t batch = 1;
        for (;;) {
            for (uint64_t index = 0; index < batch; ++index) {
                if (!op_once(&context, op)) { okay = 0; break; }
            }
            if (!okay) break;
            iterations += batch;
            elapsed = monotonic_seconds() - start;
            if (elapsed >= MIN_SAMPLE_SECONDS) break;
            double per = elapsed / (double)iterations;
            uint64_t next = 1;
            if (per > 0.0) {
                double estimate = (MIN_SAMPLE_SECONDS - elapsed) / per;
                if (estimate < 1.0) next = 1;
                else if (estimate > 1000000.0) next = 1000000;
                else next = (uint64_t)estimate;
            } else {
                next = batch < 1000000 ? batch * 2 : batch;
            }
            if (next > UINT64_MAX - iterations) next = UINT64_MAX - iterations;
            batch = next;
        }
        teardown(&context, op);
        if (!okay) break;
        double ns_per_op = iterations ? elapsed * 1e9 / (double)iterations : 0.0;
        printf("CFX_BENCH %s %s %u %.2f %" PRIu64 " %" PRIu64 "\n",
               op_name(op), workload->name, sample, ns_per_op, allocations, bytes);
        fflush(stdout);
    }
    if (options) cfx_parse_options_release(options);
    cfx_instance_release(instance);
    return okay;
}

/* ------------------------------------------------------------------ */
/* Peak RSS                                                           */
/* ------------------------------------------------------------------ */

#if !defined(_WIN32)
static int peak_child(const workload *workload, const char *directory, char op) {
    char path[1024];
    uint64_t size = 0;
    if (!input_path(path, sizeof(path), directory, workload->file)) return 1;
    uint8_t *data = read_file(path, &size);
    if (!data) return 1;
    cfx_instance_t *instance = NULL;
    if (cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) != CFX_STATUS_OK) {
        free(data);
        return 1;
    }
    cfx_parse_options_t *options = NULL;
    int okay = make_options(instance, workload, &options);
    op_context context;
    memset(&context, 0, sizeof(context));
    context.instance = instance;
    context.workload = workload;
    context.data = data;
    context.size = size;
    context.options = options;
    if (okay) okay = prepare(&context, op) && op_once(&context, op);
    teardown(&context, op);
    if (options) cfx_parse_options_release(options);
    cfx_instance_release(instance);
    free(data);
    return okay ? 0 : 1;
}

static int measure_peak(const workload *workload, const char *directory, char op) {
    fflush(stdout);
    pid_t child = fork();
    if (child < 0) return 0;
    if (child == 0) {
        _exit(peak_child(workload, directory, op));
    }
    int status = 0;
    struct rusage usage;
    memset(&usage, 0, sizeof(usage));
    if (wait4(child, &status, 0, &usage) < 0) return 0;
    if (!WIFEXITED(status) || WEXITSTATUS(status) != 0) return 0;
    long maxrss = usage.ru_maxrss;
#if defined(__APPLE__)
    maxrss /= 1024;
#endif
    printf("CFX_PEAK %s %s %ld\n", op_name(op), workload->name, maxrss);
    fflush(stdout);
    return 1;
}
#endif

/* ------------------------------------------------------------------ */
/* Entry points                                                       */
/* ------------------------------------------------------------------ */

static int run_profile(const char *directory, const char *op_text,
                       const char *workload_name) {
    workload *list = NULL;
    size_t count = 0;
    if (!load_manifest(directory, &list, &count)) return 1;
    char op = 0;
    if (!strcmp(op_text, "parse") || !strcmp(op_text, "P")) op = 'P';
    else if (!strcmp(op_text, "parse-syntax") || !strcmp(op_text, "L")) op = 'L';
    else if (!strcmp(op_text, "encode") || !strcmp(op_text, "E")) op = 'E';
    else if (!strcmp(op_text, "edit") || !strcmp(op_text, "D")) op = 'D';
    const workload *selected = NULL;
    for (size_t index = 0; index < count; ++index) {
        if (!strcmp(list[index].name, workload_name)) selected = &list[index];
    }
    if (!op || !selected || !op_enabled(selected, op)) {
        fprintf(stderr, "CFX_BENCH failed: unknown profile cell %s/%s\n",
                op_text, workload_name);
        free(list);
        return 2;
    }
    char path[1024];
    uint64_t size = 0;
    uint8_t *data = NULL;
    if (!input_path(path, sizeof(path), directory, selected->file) ||
        !(data = read_file(path, &size))) {
        free(list);
        return 1;
    }
    int okay = 1;
    for (unsigned run = 0; run < 5 && okay; ++run) {
        cfx_instance_t *instance = NULL;
        if (cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) != CFX_STATUS_OK) {
            okay = 0;
            break;
        }
        cfx_parse_options_t *options = NULL;
        okay = make_options(instance, selected, &options);
        op_context context;
        memset(&context, 0, sizeof(context));
        context.instance = instance;
        context.workload = selected;
        context.data = data;
        context.size = size;
        context.options = options;
        double start = monotonic_seconds();
        if (okay) okay = prepare(&context, op) && op_once(&context, op);
        double elapsed = monotonic_seconds() - start;
        teardown(&context, op);
        if (options) cfx_parse_options_release(options);
        cfx_instance_release(instance);
        if (okay) {
            printf("CFX_BENCH %s %s %u %.2f 0 0\n", op_name(op),
                   selected->name, run, elapsed * 1e9);
        }
    }
    free(data);
    free(list);
    return okay ? 0 : 1;
}

static int run_all(const char *directory) {
    workload *list = NULL;
    size_t count = 0;
    if (!load_manifest(directory, &list, &count)) return 1;

    int okay = 1;

#if !defined(_WIN32)
    for (size_t index = 0; index < count && okay; ++index) {
        if (strcmp(list[index].name, "large-cfx")) continue;
        for (const char *op = "PLED"; *op; ++op) {
            if (!op_enabled(&list[index], *op)) continue;
            if (!measure_peak(&list[index], directory, *op)) {
                fprintf(stderr, "CFX_BENCH failed: peak measurement for %s failed\n",
                        op_name(*op));
                okay = 0;
                break;
            }
        }
    }
#endif

    for (size_t index = 0; index < count && okay; ++index) {
        char path[1024];
        uint64_t size = 0;
        if (!input_path(path, sizeof(path), directory, list[index].file)) { okay = 0; break; }
        uint8_t *data = read_file(path, &size);
        if (!data) {
            fprintf(stderr, "CFX_BENCH failed: cannot read %s\n", path);
            okay = 0;
            break;
        }
        if (!validate_workload(directory, &list[index], data, size)) okay = 0;
        for (const char *op = "PLED"; *op && okay; ++op) {
            if (!op_enabled(&list[index], *op)) continue;
            if (!run_cell(&list[index], *op, data, size)) {
                fprintf(stderr, "CFX_BENCH failed: %s/%s failed\n",
                        op_name(*op), list[index].name);
                okay = 0;
            }
        }
        free(data);
    }

    free(list);
    return okay ? 0 : 1;
}

int main(int argc, char **argv) {
    if (argc > 1 && !strcmp(argv[1], "--dump")) {
        return run_dump(argc - 1, argv + 1);
    }
    const char *directory = getenv("CFX_BENCH_INPUTS");
    if (!directory || !*directory) {
        fprintf(stderr, "CFX_BENCH failed: CFX_BENCH_INPUTS is not set\n");
        return 2;
    }
    if (argc > 1 && !strcmp(argv[1], "--profile")) {
        if (argc != 4) {
            fprintf(stderr, "usage: cfx_bench --profile <op> <workload>\n");
            return 2;
        }
        return run_profile(directory, argv[2], argv[3]);
    }
    if (argc != 1) {
        fprintf(stderr, "usage: cfx_bench [--profile <op> <workload>] [--dump <file> <dir>...]\n");
        return 2;
    }
    return run_all(directory);
}
