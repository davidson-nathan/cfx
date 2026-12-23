#ifdef NDEBUG
#undef NDEBUG
#endif

#include <assert.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "cfx.h"

#ifndef CFX_SOURCE_DIR
#define CFX_SOURCE_DIR "."
#endif

#ifndef CFX_FUZZ_SEED_MANIFEST
#define CFX_FUZZ_SEED_MANIFEST "fuzz-seeds.txt"
#endif

static char *read_file(const char *path, uint64_t *size) {
    FILE *file = fopen(path, "rb");
    if (!file) return NULL;
    if (fseek(file, 0, SEEK_END) != 0) { fclose(file); return NULL; }
    long length = ftell(file);
    if (length < 0 || fseek(file, 0, SEEK_SET) != 0) { fclose(file); return NULL; }
    char *data = (char *)malloc((size_t)length + 1);
    if (!data) { fclose(file); return NULL; }
    if (length && fread(data, 1, (size_t)length, file) != (size_t)length) {
        free(data);
        fclose(file);
        return NULL;
    }
    fclose(file);
    data[length] = 0;
    *size = (uint64_t)length;
    return data;
}

/* The corpus stores raw inputs; the extension selects the grammar and an
 * unknown extension is replayed as CFX, matching the benchmark harness. */
static cfx_mode_t mode_for_path(const char *path) {
    const char *extension = strrchr(path, '.');
    if (extension && !strcmp(extension, ".conf")) return CFX_MODE_CONF;
    if (extension && !strcmp(extension, ".ini")) return CFX_MODE_INI;
    return CFX_MODE_CFX;
}

/*
 * Replays one seed through the semantic and lossless pipelines. A seed is a
 * raw input, so a rejected parse is not a failure. A failure is a broken
 * invariant after a stage accepted the input: the canonical encoding must
 * reparse, and a successful lossless parse must render the input byte for
 * byte.
 */
static int replay_seed(cfx_instance_t *instance, const char *path) {
    uint64_t input_size = 0;
    char *input = read_file(path, &input_size);
    if (!input) return 0;
    const cfx_mode_t mode = mode_for_path(path);
    int okay = 1;

    cfx_config_t *config = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status = cfx_parse_bytes(instance, mode, (const uint8_t *)input,
                                         input_size, NULL, &config, &error);
    if (error) { cfx_error_release(error); error = NULL; }
    if (status == CFX_STATUS_OK && config) {
        cfx_buffer_t *encoded = NULL;
        status = cfx_config_encode_to_buffer(config, &encoded, &error);
        if (error) { cfx_error_release(error); error = NULL; }
        if (status != CFX_STATUS_OK || !encoded) {
            okay = 0;
        } else {
            const uint8_t *encoded_data = NULL;
            uint64_t encoded_size = 0;
            if (cfx_buffer_data(encoded, &encoded_data, &encoded_size) != CFX_STATUS_OK) {
                okay = 0;
            } else {
                cfx_config_t *reparsed = NULL;
                cfx_error_t *reparse_error = NULL;
                cfx_status_t reparse_status =
                    cfx_parse_bytes(instance, mode, encoded_data, encoded_size,
                                    NULL, &reparsed, &reparse_error);
                if (reparse_error) cfx_error_release(reparse_error);
                if (reparse_status != CFX_STATUS_OK || !reparsed) okay = 0;
                if (reparsed) cfx_config_release(reparsed);
            }
        }
        if (encoded) cfx_buffer_release(encoded);
    }
    if (config) cfx_config_release(config);

    cfx_syntax_document_t *syntax = NULL;
    error = NULL;
    status = cfx_parse_syntax_bytes(instance, mode, (const uint8_t *)input,
                                    input_size, NULL, &syntax, &error);
    if (error) cfx_error_release(error);
    if (status == CFX_STATUS_OK && syntax) {
        cfx_buffer_t *rendered = NULL;
        cfx_status_t render_status =
            cfx_syntax_document_render_to_buffer(syntax, &rendered, NULL);
        if (render_status != CFX_STATUS_OK || !rendered) {
            okay = 0;
        } else {
            const uint8_t *rendered_data = NULL;
            uint64_t rendered_size = 0;
            if (cfx_buffer_data(rendered, &rendered_data, &rendered_size) != CFX_STATUS_OK ||
                rendered_size != input_size ||
                (input_size && memcmp(rendered_data, input, (size_t)input_size) != 0)) {
                fprintf(stderr, "lossless render changed the input of %s\n", path);
                okay = 0;
            }
        }
        if (rendered) cfx_buffer_release(rendered);
    }
    if (syntax) cfx_syntax_document_release(syntax);

    free(input);
    return okay;
}

int main(void) {
    cfx_instance_t *instance = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) == CFX_STATUS_OK);

    FILE *manifest = fopen(CFX_FUZZ_SEED_MANIFEST, "rb");
    if (!manifest) {
        fprintf(stderr, "cannot open fuzz seed manifest %s\n", CFX_FUZZ_SEED_MANIFEST);
        cfx_instance_release(instance);
        return 1;
    }

    size_t files = 0;
    int failures = 0;
    char line[1024];
    while (fgets(line, sizeof(line), manifest)) {
        size_t length = strlen(line);
        while (length > 0 && (line[length - 1] == '\n' || line[length - 1] == '\r')) {
            line[--length] = 0;
        }
        if (length == 0) continue;
        char path[2048];
        int written = snprintf(path, sizeof(path), "%s/tests/fixtures/fuzz/%s",
                               CFX_SOURCE_DIR, line);
        ++files;
        if (written <= 0 || (size_t)written >= sizeof(path)) {
            fprintf(stderr, "fuzz seed path is too long: %s\n", line);
            ++failures;
            continue;
        }
        if (!replay_seed(instance, path)) {
            fprintf(stderr, "fuzz seed failed: %s\n", line);
            ++failures;
        }
    }
    if (ferror(manifest)) {
        fprintf(stderr, "unable to read fuzz seed manifest\n");
        ++failures;
    }
    fclose(manifest);

    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    printf("%zu files, %d failures\n", files, failures);
    return failures ? 1 : 0;
}
