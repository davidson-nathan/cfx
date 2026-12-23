//! Rust benchmark and behavior-record harness.
//!
//! Usage:
//!   CFX_BENCH_INPUTS=DIR cargo bench --bench cfx_bench
//!   CFX_BENCH_INPUTS=DIR cargo bench --bench cfx_bench -- --profile OP WORKLOAD
//!   cargo bench --bench cfx_bench -- --dump FILE DIR...
//!
//! The input directory holds the workload files and `manifest.tsv` written by
//! `tools/gen-bench-inputs.py`. Every measurement goes through the public Rust
//! API. A timing sample runs at least one second of timed work and prints
//! `CFX_BENCH OP WORKLOAD SAMPLE NS/OP ALLOCS/OP BYTES/OP`. Peak RSS is one
//! child process per operation for `large-cfx` and prints
//! `CFX_PEAK OP WORKLOAD MAXRSS-KIB`.
//!
//! Behavior dump records are one tab-separated line of key=value fields in
//! this fixed order:
//!
//!   case=<id> status=<ok|error> category=<name|-> message=<escaped|->
//!   position=<offset:line:column|-> first=<offset:line:column|->
//!   canonical=<byte-length:digest|-> lossless=<byte-length:digest|->
//!   post-edit=<digest|->
//!
//! Digests are FNV-1a-64 over the bytes, printed as 16 lowercase hexadecimal
//! digits (offset basis 14695981039346656037, prime 1099511628211).
//! Identifiers are shared relative paths or manifest workload names, with no
//! implementation prefix.

use cfx::{
    encode, parse_with_options, Config, ErrorKind, Mode, Options, OwnedValue, SyntaxDocument,
};
use std::alloc::{GlobalAlloc, Layout, System};
use std::env;
use std::fs;
use std::hint::black_box;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::Instant;

// ---------------------------------------------------------------------------
// Counting allocator
// ---------------------------------------------------------------------------

static COUNTING: AtomicBool = AtomicBool::new(false);
static ALLOCATION_COUNT: AtomicU64 = AtomicU64::new(0);
static ALLOCATION_BYTES: AtomicU64 = AtomicU64::new(0);

struct CountingAllocator;

fn count_allocation(size: usize) {
    if COUNTING.load(Ordering::Relaxed) {
        ALLOCATION_COUNT.fetch_add(1, Ordering::Relaxed);
        ALLOCATION_BYTES.fetch_add(size as u64, Ordering::Relaxed);
    }
}

unsafe impl GlobalAlloc for CountingAllocator {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        let pointer = System.alloc(layout);
        if !pointer.is_null() {
            count_allocation(layout.size());
        }
        pointer
    }

    unsafe fn alloc_zeroed(&self, layout: Layout) -> *mut u8 {
        let pointer = System.alloc_zeroed(layout);
        if !pointer.is_null() {
            count_allocation(layout.size());
        }
        pointer
    }

    unsafe fn dealloc(&self, pointer: *mut u8, layout: Layout) {
        System.dealloc(pointer, layout);
    }

    unsafe fn realloc(&self, pointer: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        let grown = System.realloc(pointer, layout, new_size);
        if !grown.is_null() {
            count_allocation(new_size);
        }
        grown
    }
}

#[global_allocator]
static GLOBAL: CountingAllocator = CountingAllocator;

// ---------------------------------------------------------------------------
// Constants and workload model
// ---------------------------------------------------------------------------

const SAMPLE_COUNT: u32 = 10;
const MIN_SAMPLE_SECONDS: f64 = 1.0;
const MAX_BATCH: u64 = 1_000_000;

const OP_PARSE: u8 = 1 << 0;
const OP_LOSS: u8 = 1 << 1;
const OP_ENCODE: u8 = 1 << 2;
const OP_EDIT: u8 = 1 << 3;

const FNV_OFFSET: u64 = 14695981039346656037;
const FNV_PRIME: u64 = 1099511628211;

struct Workload {
    name: String,
    file: String,
    options: Options,
    expect: String,
    ops: u8,
}

fn op_bit(op: char) -> u8 {
    match op {
        'P' => OP_PARSE,
        'L' => OP_LOSS,
        'E' => OP_ENCODE,
        'D' => OP_EDIT,
        _ => 0,
    }
}

fn op_name(op: char) -> &'static str {
    match op {
        'P' => "parse",
        'L' => "parse-syntax",
        'E' => "encode",
        'D' => "edit",
        _ => "unknown",
    }
}

fn parse_op_name(text: &str) -> Result<char, String> {
    match text {
        "parse" | "P" => Ok('P'),
        "parse-syntax" | "L" => Ok('L'),
        "encode" | "E" => Ok('E'),
        "edit" | "D" => Ok('D'),
        other => Err(format!("unknown operation {other:?}")),
    }
}

// ---------------------------------------------------------------------------
// Manifest
// ---------------------------------------------------------------------------

fn load_manifest(directory: &Path) -> Result<Vec<Workload>, String> {
    let manifest = directory.join("manifest.tsv");
    let text = read_text(&manifest)?;
    let mut lines = text.lines();
    if lines.next() != Some("name\tmode\tfile\tlimits\texpect\tops") {
        return Err("manifest.tsv has an unexpected header".to_owned());
    }
    let mut workloads = Vec::new();
    let mut seen = std::collections::BTreeSet::new();
    for (index, line) in lines.enumerate() {
        let fields = line.split('\t').collect::<Vec<_>>();
        if fields.len() != 6 {
            return Err(format!(
                "manifest line {} has {} fields, want 6",
                index + 2,
                fields.len()
            ));
        }
        let (name, mode_name) = (fields[0], fields[1]);
        let (file, limits) = (fields[2], fields[3]);
        let (expect, ops_text) = (fields[4], fields[5]);
        if name.is_empty() || file.is_empty() {
            return Err(format!(
                "manifest line {} has an empty name or file",
                index + 2
            ));
        }
        if !seen.insert(name.to_owned()) {
            return Err(format!("manifest repeats workload {name:?}"));
        }
        let mode = parse_mode(mode_name)?;
        let mut options = Options {
            mode,
            ..Options::default()
        };
        parse_limits(limits, &mut options)?;
        match expect {
            "ok" | "invalid-utf8" | "duplicate-key" | "resource-limit" => {}
            other => return Err(format!("{name}: unknown expected outcome {other:?}")),
        }
        let ops = parse_ops(ops_text)?;
        workloads.push(Workload {
            name: name.to_owned(),
            file: file.to_owned(),
            options,
            expect: expect.to_owned(),
            ops,
        });
    }
    if workloads.is_empty() {
        return Err("manifest has no workloads".to_owned());
    }
    Ok(workloads)
}

fn parse_mode(name: &str) -> Result<Mode, String> {
    match name {
        "cfx" => Ok(Mode::ModeCfx),
        "conf" => Ok(Mode::ModeConf),
        "ini" => Ok(Mode::ModeIni),
        other => Err(format!("unknown mode {other:?}")),
    }
}

fn parse_limits(text: &str, options: &mut Options) -> Result<(), String> {
    if text == "-" {
        return Ok(());
    }
    for pair in text.split(',') {
        let (name, value_text) = pair
            .split_once('=')
            .ok_or_else(|| format!("malformed limit {pair:?}"))?;
        let value = value_text
            .parse::<i64>()
            .map_err(|_| format!("limit {value_text:?} is not an integer"))?;
        if value < 0 {
            return Err(format!("limit {value_text:?} is negative"));
        }
        match name {
            "max-input-bytes" => options.max_input_bytes = value,
            "max-total-values" => options.max_total_values = value,
            other => return Err(format!("unknown limit {other:?}")),
        }
    }
    Ok(())
}

fn parse_ops(text: &str) -> Result<u8, String> {
    let mut ops = 0;
    for part in text.split(',') {
        let mut characters = part.chars();
        let bit = characters.next().map(op_bit).unwrap_or(0);
        if bit == 0 || characters.next().is_some() {
            return Err(format!("unknown operation {part:?}"));
        }
        ops |= bit;
    }
    if ops == 0 {
        return Err("workload has no operations".to_owned());
    }
    Ok(ops)
}

fn expected_kind(name: &str) -> Result<ErrorKind, String> {
    match name {
        "invalid-utf8" => Ok(ErrorKind::InvalidUtf8),
        "duplicate-key" => Ok(ErrorKind::DuplicateKey),
        "resource-limit" => Ok(ErrorKind::ResourceLimit),
        other => Err(format!("unknown expected outcome {other:?}")),
    }
}

fn read_input(path: &Path) -> Result<Vec<u8>, String> {
    fs::read(path).map_err(|error| format!("read {}: {error}", path.display()))
}

fn read_text(path: &Path) -> Result<String, String> {
    fs::read_to_string(path).map_err(|error| format!("read {}: {error}", path.display()))
}

// ---------------------------------------------------------------------------
// Operations
// ---------------------------------------------------------------------------

// One prepared document exists per running cell, so the size spread between
// variants costs nothing; boxing would only add indirection to the hot loop.
#[allow(clippy::large_enum_variant)]
enum Prepared {
    Idle,
    Encode(Config),
    Edit(SyntaxDocument),
}

struct Context<'a> {
    data: &'a [u8],
    options: &'a Options,
    prepared: Prepared,
}

impl<'a> Context<'a> {
    fn prepare(op: char, data: &'a [u8], options: &'a Options) -> Result<Self, String> {
        let prepared = match op {
            'E' => Prepared::Encode(
                parse_with_options(data, options)
                    .map_err(|error| format!("prepare encode: {error}"))?,
            ),
            'D' => Prepared::Edit(
                SyntaxDocument::with_options(data, None, options)
                    .map_err(|error| format!("prepare edit: {error}"))?,
            ),
            _ => Prepared::Idle,
        };
        Ok(Self {
            data,
            options,
            prepared,
        })
    }

    fn run_once(&mut self, op: char) -> Result<(), String> {
        match op {
            'P' => {
                let _ = black_box(parse_with_options(self.data, self.options));
            }
            'L' => {
                let document = SyntaxDocument::with_options(self.data, None, self.options)
                    .map_err(|error| format!("parse-syntax: {error}"))?;
                black_box(document);
            }
            'E' => {
                let Prepared::Encode(config) = &self.prepared else {
                    return Err("encode context was not prepared".to_owned());
                };
                let encoded = encode(config).map_err(|error| format!("encode: {error}"))?;
                black_box(encoded);
            }
            'D' => {
                let Prepared::Edit(document) = &mut self.prepared else {
                    return Err("edit context was not prepared".to_owned());
                };
                edit_sequence(&mut *document, false, &[])?;
                let rendered = document
                    .render()
                    .map_err(|error| format!("render: {error}"))?;
                black_box(rendered);
            }
            _ => return Err(format!("unknown operation {op:?}")),
        }
        Ok(())
    }
}

/// Applies the four restoring edits in order and renders. When `verify` is
/// set, the render after the first edit must differ from the source and the
/// sequence must restore the source byte-for-byte.
fn edit_sequence(document: &mut SyntaxDocument, verify: bool, source: &[u8]) -> Result<(), String> {
    if let Err(error) = document.replace_scalar("edit_scalar", OwnedValue::integer(8)) {
        return Err(format!("replace edit_scalar with 8: {error}"));
    }
    if verify {
        let first = match document.render() {
            Ok(first) => first,
            Err(error) => return Err(format!("render after first edit: {error}")),
        };
        if first == source {
            return Err("first edit did not change the render".to_owned());
        }
    }
    if let Err(error) = document.insert_assignment("edit_inserted", OwnedValue::string("x")) {
        return Err(format!("insert edit_inserted: {error}"));
    }
    if let Err(error) = document.remove_assignment("edit_inserted") {
        return Err(format!("remove edit_inserted: {error}"));
    }
    if let Err(error) = document.replace_scalar("edit_scalar", OwnedValue::integer(7)) {
        return Err(format!("replace edit_scalar with 7: {error}"));
    }
    if verify {
        let restored = match document.render() {
            Ok(restored) => restored,
            Err(error) => return Err(format!("render after restoring edits: {error}")),
        };
        if restored != source {
            return Err("edit sequence did not restore the source".to_owned());
        }
    }
    Ok(())
}

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

fn validate_workload(workload: &Workload, data: &[u8]) -> Result<(), String> {
    let name = &workload.name;
    let parsed = parse_with_options(data, &workload.options);
    if workload.expect != "ok" {
        let expected = expected_kind(&workload.expect)?;
        return match parsed {
            Ok(_) => Err(format!("{name}: parse succeeded, want {}", workload.expect)),
            Err(error) if error.kind() == expected => Ok(()),
            Err(error) => Err(format!(
                "{name}: error kind = {:?}, want {expected:?}",
                error.kind()
            )),
        };
    }
    let config = parsed.map_err(|error| format!("{name}: parse failed: {error}"))?;
    if workload.ops & OP_LOSS != 0 {
        let document = SyntaxDocument::with_options(data, None, &workload.options)
            .map_err(|error| format!("{name}: parse-syntax failed: {error}"))?;
        let rendered = document
            .render()
            .map_err(|error| format!("{name}: render failed: {error}"))?;
        if rendered != data {
            return Err(format!("{name}: lossless render changed the input"));
        }
    }
    if workload.ops & OP_ENCODE != 0 {
        encode(&config).map_err(|error| format!("{name}: encode failed: {error}"))?;
    }
    if workload.ops & OP_EDIT != 0 {
        let mut document = SyntaxDocument::with_options(data, None, &workload.options)
            .map_err(|error| format!("{name}: parse-syntax failed: {error}"))?;
        edit_sequence(&mut document, true, data)?;
    }
    Ok(())
}

// ---------------------------------------------------------------------------
// Sampling
// ---------------------------------------------------------------------------

fn count_once(workload: &Workload, op: char, data: &[u8]) -> Result<(u64, u64), String> {
    let mut context = Context::prepare(op, data, &workload.options)?;
    ALLOCATION_COUNT.store(0, Ordering::Relaxed);
    ALLOCATION_BYTES.store(0, Ordering::Relaxed);
    COUNTING.store(true, Ordering::Relaxed);
    let outcome = context.run_once(op);
    COUNTING.store(false, Ordering::Relaxed);
    outcome?;
    Ok((
        ALLOCATION_COUNT.load(Ordering::Relaxed),
        ALLOCATION_BYTES.load(Ordering::Relaxed),
    ))
}

fn time_cell(workload: &Workload, op: char, data: &[u8]) -> Result<(), String> {
    let (allocations, bytes) = count_once(workload, op, data)?;
    for sample in 0..SAMPLE_COUNT {
        let mut context = Context::prepare(op, data, &workload.options)?;
        let start = Instant::now();
        let mut iterations: u64 = 0;
        let mut batch: u64 = 1;
        let elapsed = loop {
            for _ in 0..batch {
                context.run_once(op)?;
            }
            iterations += batch;
            let elapsed = start.elapsed();
            if elapsed.as_secs_f64() >= MIN_SAMPLE_SECONDS {
                break elapsed;
            }
            let seconds = elapsed.as_secs_f64();
            let per_iteration = seconds / iterations as f64;
            batch = if per_iteration > 0.0 {
                (((MIN_SAMPLE_SECONDS - seconds) / per_iteration).ceil() as u64).clamp(1, MAX_BATCH)
            } else {
                (batch * 2).min(MAX_BATCH)
            };
        };
        let ns_per_op = elapsed.as_secs_f64() * 1e9 / iterations as f64;
        println!(
            "CFX_BENCH {} {} {} {:.2} {} {}",
            op_name(op),
            workload.name,
            sample,
            ns_per_op,
            allocations,
            bytes
        );
    }
    Ok(())
}

fn run_all(directory: &Path) -> Result<(), String> {
    let workloads = load_manifest(directory)?;
    for workload in &workloads {
        if workload.name != "large-cfx" {
            continue;
        }
        for op in "PLED".chars() {
            if workload.ops & op_bit(op) != 0 {
                measure_peak(op, &workload.name)?;
            }
        }
    }
    for workload in &workloads {
        let data = read_input(&directory.join(&workload.file))?;
        validate_workload(workload, &data)?;
        for op in "PLED".chars() {
            if workload.ops & op_bit(op) == 0 {
                continue;
            }
            time_cell(workload, op, &data)?;
        }
    }
    Ok(())
}

// ---------------------------------------------------------------------------
// Peak RSS
// ---------------------------------------------------------------------------

fn measure_peak(op: char, workload: &str) -> Result<(), String> {
    let executable = match env::current_exe() {
        Ok(executable) => executable,
        Err(error) => return Err(format!("resolve current executable: {error}")),
    };
    let status = Command::new(executable)
        .arg("--peak")
        .arg(op_name(op))
        .arg(workload)
        .status()
        .map_err(|error| format!("spawn peak measurement: {error}"))?;
    if !status.success() {
        return Err(format!(
            "peak measurement for {}/{workload} failed",
            op_name(op)
        ));
    }
    Ok(())
}

fn run_peak(directory: &Path, op_text: &str, workload_name: &str) -> Result<(), String> {
    let op = parse_op_name(op_text)?;
    let workloads = load_manifest(directory)?;
    let workload = workloads
        .iter()
        .find(|workload| workload.name == workload_name)
        .ok_or_else(|| format!("unknown workload {workload_name:?}"))?;
    if workload.ops & op_bit(op) == 0 {
        return Err(format!("unknown profile cell {op_text}/{workload_name}"));
    }
    let data = read_input(&directory.join(&workload.file))?;
    let mut context = Context::prepare(op, &data, &workload.options)?;
    context.run_once(op)?;
    match read_peak_rss() {
        Some(kibibytes) => println!("CFX_PEAK {} {} {kibibytes}", op_name(op), workload.name),
        None => println!("CFX_PEAK {} {} unavailable", op_name(op), workload.name),
    }
    Ok(())
}

fn read_peak_rss() -> Option<u64> {
    let status = fs::read_to_string("/proc/self/status").ok()?;
    for line in status.lines() {
        if let Some(rest) = line.strip_prefix("VmHWM:") {
            return rest.split_whitespace().next()?.parse().ok();
        }
    }
    None
}

// ---------------------------------------------------------------------------
// Profiling
// ---------------------------------------------------------------------------

fn run_profile(directory: &Path, op_text: &str, workload_name: &str) -> Result<(), String> {
    let op = parse_op_name(op_text)?;
    let workloads = load_manifest(directory)?;
    let workload = workloads
        .iter()
        .find(|workload| workload.name == workload_name)
        .ok_or_else(|| format!("unknown workload {workload_name:?}"))?;
    if workload.ops & op_bit(op) == 0 {
        return Err(format!("unknown profile cell {op_text}/{workload_name}"));
    }
    let data = read_input(&directory.join(&workload.file))?;
    for run in 0..5 {
        let mut context = Context::prepare(op, &data, &workload.options)?;
        let start = Instant::now();
        context.run_once(op)?;
        let elapsed = start.elapsed();
        println!(
            "CFX_BENCH {} {} {} {:.2} 0 0",
            op_name(op),
            workload.name,
            run,
            elapsed.as_secs_f64() * 1e9
        );
    }
    Ok(())
}

// ---------------------------------------------------------------------------
// Behavior records
// ---------------------------------------------------------------------------

fn dump_record(identifier: &str, data: &[u8], options: &Options, include_edit: bool) -> String {
    let mut status = "ok".to_owned();
    let mut category = "-".to_owned();
    let mut message = String::new();
    let mut position = "-".to_owned();
    let mut first = "-".to_owned();
    let mut canonical = "-".to_owned();
    let mut lossless = "-".to_owned();
    let mut post_edit = "-".to_owned();
    match SyntaxDocument::with_options(data, None, options) {
        Err(error) => {
            status = "error".to_owned();
            category = error.kind().as_str().to_owned();
            message = error.message.clone();
            position = format_position(error.position());
            first = format_position(error.first_position());
        }
        Ok(mut document) => {
            canonical = format_output(document.encode());
            lossless = format_output(document.render());
            if include_edit {
                post_edit = match edit_post_render(&mut document) {
                    Ok(rendered) => format!("{:016x}", fnv1a64(&rendered)),
                    Err(_) => "error:unknown".to_owned(),
                };
            }
        }
    }
    let fields = [
        format!("case={identifier}"),
        format!("status={status}"),
        format!("category={category}"),
        format!("message={}", escape_field(&message)),
        format!("position={position}"),
        format!("first={first}"),
        format!("canonical={canonical}"),
        format!("lossless={lossless}"),
        format!("post-edit={post_edit}"),
    ];
    fields.join("\t")
}

fn edit_post_render(document: &mut SyntaxDocument) -> Result<Vec<u8>, String> {
    edit_sequence(document, false, &[])?;
    document.render().map_err(|error| error.to_string())
}

fn run_dump(output: &Path, directories: &[String]) -> Result<(), String> {
    let mut records = Vec::new();
    for directory_text in directories {
        let directory = Path::new(directory_text.as_str());
        if directory.join("manifest.tsv").exists() {
            let workloads = load_manifest(directory)?;
            for workload in &workloads {
                let data = read_input(&directory.join(&workload.file))?;
                let include_edit = workload.ops & OP_EDIT != 0;
                records.push(dump_record(
                    &workload.name,
                    &data,
                    &workload.options,
                    include_edit,
                ));
            }
            continue;
        }
        let mut files = Vec::new();
        collect_files(directory, &mut files)?;
        files.sort();
        for file in files {
            let data = read_input(&file)?;
            let options = Options {
                mode: mode_from_extension(&file),
                ..Options::default()
            };
            let identifier = relative_identifier(directory, &file);
            records.push(dump_record(&identifier, &data, &options, false));
        }
    }
    records.sort();
    let mut content = records.join("\n");
    if !content.is_empty() {
        content.push('\n');
    }
    fs::write(output, content).map_err(|error| format!("write {}: {error}", output.display()))
}

fn collect_files(directory: &Path, files: &mut Vec<PathBuf>) -> Result<(), String> {
    let entries = fs::read_dir(directory)
        .map_err(|error| format!("read {}: {error}", directory.display()))?;
    let mut entries = entries
        .collect::<Result<Vec<_>, _>>()
        .map_err(|error| format!("read {}: {error}", directory.display()))?;
    entries.sort_by_key(|entry| entry.file_name());
    for entry in entries {
        let path = entry.path();
        let file_type = entry
            .file_type()
            .map_err(|error| format!("read {}: {error}", path.display()))?;
        if file_type.is_dir() {
            collect_files(&path, files)?;
        } else if file_type.is_file() && is_input_file(&path) {
            files.push(path);
        }
    }
    Ok(())
}

fn is_input_file(path: &Path) -> bool {
    matches!(
        path.extension().and_then(|extension| extension.to_str()),
        Some("cfx" | "conf" | "ini")
    )
}

fn mode_from_extension(path: &Path) -> Mode {
    match path.extension().and_then(|extension| extension.to_str()) {
        Some("conf") => Mode::ModeConf,
        Some("ini") => Mode::ModeIni,
        _ => Mode::ModeCfx,
    }
}

fn relative_identifier(root: &Path, file: &Path) -> String {
    let relative = file.strip_prefix(root).unwrap_or(file);
    relative
        .components()
        .map(|component| component.as_os_str().to_string_lossy().into_owned())
        .collect::<Vec<_>>()
        .join("/")
}

fn format_position(position: Option<cfx::Position>) -> String {
    match position {
        Some(position) => format!("{}:{}:{}", position.offset, position.line, position.column),
        None => "-".to_owned(),
    }
}

fn format_output(output: cfx::Result<Vec<u8>>) -> String {
    match output {
        Ok(data) => format!("{}:{:016x}", data.len(), fnv1a64(&data)),
        Err(error) => format!("error:{}", error.kind().as_str()),
    }
}

fn escape_field(value: &str) -> String {
    if value.is_empty() {
        return "-".to_owned();
    }
    let mut escaped = Vec::with_capacity(value.len());
    for byte in value.bytes() {
        match byte {
            b'\\' => escaped.extend_from_slice(b"\\\\"),
            b'\t' => escaped.extend_from_slice(b"\\t"),
            b'\n' => escaped.extend_from_slice(b"\\n"),
            b'\r' => escaped.extend_from_slice(b"\\r"),
            byte if byte < 0x20 => escaped.extend_from_slice(format!("\\x{byte:02x}").as_bytes()),
            byte => escaped.push(byte),
        }
    }
    String::from_utf8(escaped).expect("escaped message is UTF-8")
}

fn fnv1a64(data: &[u8]) -> u64 {
    let mut hash = FNV_OFFSET;
    for byte in data {
        hash ^= u64::from(*byte);
        hash = hash.wrapping_mul(FNV_PRIME);
    }
    hash
}

// ---------------------------------------------------------------------------
// Entry points
// ---------------------------------------------------------------------------

fn bench_inputs() -> Result<PathBuf, String> {
    let value = match env::var("CFX_BENCH_INPUTS") {
        Ok(value) => value,
        Err(_) => return Err("CFX_BENCH_INPUTS is not set".to_owned()),
    };
    if value.is_empty() {
        return Err("CFX_BENCH_INPUTS is empty".to_owned());
    }
    let path = PathBuf::from(&value);
    if !path.is_absolute() {
        return Err(format!("CFX_BENCH_INPUTS = {value:?} is not absolute"));
    }
    Ok(path)
}

fn run() -> Result<(), String> {
    // Cargo passes its own harness flag to bench targets; it has no meaning here.
    let arguments = env::args()
        .skip(1)
        .filter(|argument| argument != "--bench")
        .collect::<Vec<_>>();
    match arguments.first().map(String::as_str) {
        Some("--dump") => {
            if arguments.len() < 3 {
                return Err("usage: cfx_bench --dump FILE DIR...".to_owned());
            }
            run_dump(Path::new(arguments[1].as_str()), &arguments[2..])
        }
        Some("--peak") => {
            if arguments.len() != 3 {
                return Err("usage: cfx_bench --peak OP WORKLOAD".to_owned());
            }
            run_peak(&bench_inputs()?, &arguments[1], &arguments[2])
        }
        Some("--profile") => {
            if arguments.len() != 3 {
                return Err("usage: cfx_bench --profile OP WORKLOAD".to_owned());
            }
            run_profile(&bench_inputs()?, &arguments[1], &arguments[2])
        }
        Some(other) => Err(format!("unknown argument {other:?}")),
        None => run_all(&bench_inputs()?),
    }
}

fn main() {
    if let Err(error) = run() {
        eprintln!("CFX_BENCH failed: {error}");
        std::process::exit(1);
    }
}
