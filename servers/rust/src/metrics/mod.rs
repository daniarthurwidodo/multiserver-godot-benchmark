//! The metrics of SPEC.md section 4: counters, one histogram and one JSON line each second.
//! Shared base: every module can use it.

mod histogram;
mod sampler;

use std::fs::{File, OpenOptions};
use std::io::Write;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::sync::{Mutex, PoisonError};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use tokio::sync::watch;

use crate::applog::{self, push_json_string};
use histogram::Histogram;
use sampler::Sampler;

pub const SOURCE_SERVER: &str = "server";
pub const FLUSH_INTERVAL: Duration = Duration::from_secs(1);

/// The values of one metrics line. The GC fields and `heap_bytes` are 0: Rust has no GC and no cheap heap counter.
pub struct Line {
    pub ts_ms: u128,
    pub interval_ms: u128,
    pub lang: String,
    pub scenario: String,
    pub clients: i64,
    pub packets_in: u64,
    pub packets_out: u64,
    pub bytes_in: u64,
    pub bytes_out: u64,
    pub desyncs: u64,
    pub errors: u64,
    pub disconnects: u64,
    pub cpu_usec: u64,
    pub mem_bytes: u64,
    pub mem_source: &'static str,
    pub proc_us_json: Option<String>,
}

impl Line {
    pub fn to_json(&self) -> String {
        let mut out = String::with_capacity(512);
        out.push_str(&format!("{{\"ts_ms\":{},\"interval_ms\":{},\"source\":\"{SOURCE_SERVER}\",\"lang\":", self.ts_ms, self.interval_ms));
        push_json_string(&mut out, &self.lang);
        out.push_str(",\"scenario\":");
        push_json_string(&mut out, &self.scenario);
        out.push_str(&format!(
            ",\"clients\":{},\"packets_in\":{},\"packets_out\":{},\"bytes_in\":{},\"bytes_out\":{},\
             \"fanout_in\":0,\"desyncs\":{},\"errors\":{},\"disconnects\":{},\"cpu_usec\":{},\"mem_bytes\":{},\"mem_source\":\"{}\",\
             \"heap_bytes\":0,\"gc_count\":0,\"gc_pause_max_us\":0,\"gc_pause_total_us\":0",
            self.clients,
            self.packets_in,
            self.packets_out,
            self.bytes_in,
            self.bytes_out,
            self.desyncs,
            self.errors,
            self.disconnects,
            self.cpu_usec,
            self.mem_bytes,
            self.mem_source,
        ));
        if let Some(proc_us) = &self.proc_us_json {
            out.push_str(",\"proc_us\":");
            out.push_str(proc_us);
        }
        out.push('}');
        out
    }
}

/// Gathers counters and the `proc_us` histogram. Every method is safe for concurrent use.
pub struct Collector {
    lang: String,
    scenario: String,
    clients: AtomicI64,
    packets_in: AtomicU64,
    packets_out: AtomicU64,
    bytes_in: AtomicU64,
    bytes_out: AtomicU64,
    desyncs: AtomicU64,
    errors: AtomicU64,
    disconnects: AtomicU64,
    proc: Histogram,
    flush_state: Mutex<FlushState>,
}

struct FlushState {
    sampler: Sampler,
    last_flush: Instant,
}

impl Collector {
    pub fn new(lang: &str, scenario: &str) -> Collector {
        let mut sampler = Sampler::default();
        sampler.sample();
        Collector {
            lang: lang.to_string(),
            scenario: scenario.to_string(),
            clients: AtomicI64::new(0),
            packets_in: AtomicU64::new(0),
            packets_out: AtomicU64::new(0),
            bytes_in: AtomicU64::new(0),
            bytes_out: AtomicU64::new(0),
            desyncs: AtomicU64::new(0),
            errors: AtomicU64::new(0),
            disconnects: AtomicU64::new(0),
            proc: Histogram::default(),
            flush_state: Mutex::new(FlushState { sampler, last_flush: Instant::now() }),
        }
    }

    pub fn add_clients(&self, delta: i64) {
        self.clients.fetch_add(delta, Ordering::Relaxed);
    }

    pub fn add_error(&self) {
        self.errors.fetch_add(1, Ordering::Relaxed);
    }

    /// Counts a checksum or result mismatch between two players of a fighting match.
    pub fn add_desync(&self) {
        self.desyncs.fetch_add(1, Ordering::Relaxed);
    }

    pub fn add_disconnect(&self) {
        self.disconnects.fetch_add(1, Ordering::Relaxed);
    }

    pub fn record_proc(&self, micros: i64) {
        self.proc.record(micros);
    }

    pub fn add_packet_in(&self, byte_count: usize) {
        self.packets_in.fetch_add(1, Ordering::Relaxed);
        self.bytes_in.fetch_add(byte_count as u64, Ordering::Relaxed);
    }

    pub fn add_packet_out(&self, byte_count: usize) {
        self.packets_out.fetch_add(1, Ordering::Relaxed);
        self.bytes_out.fetch_add(byte_count as u64, Ordering::Relaxed);
    }

    /// Returns the values since the previous flush and resets them.
    pub fn flush(&self) -> Line {
        let mut state = self.flush_state.lock().unwrap_or_else(PoisonError::into_inner);
        let now = Instant::now();
        let sample = state.sampler.sample();
        let interval = now.duration_since(state.last_flush);
        state.last_flush = now;
        Line {
            ts_ms: SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default().as_millis(),
            interval_ms: interval.as_millis(),
            lang: self.lang.clone(),
            scenario: self.scenario.clone(),
            clients: self.clients.load(Ordering::Relaxed),
            packets_in: self.packets_in.swap(0, Ordering::Relaxed),
            packets_out: self.packets_out.swap(0, Ordering::Relaxed),
            bytes_in: self.bytes_in.swap(0, Ordering::Relaxed),
            bytes_out: self.bytes_out.swap(0, Ordering::Relaxed),
            desyncs: self.desyncs.swap(0, Ordering::Relaxed),
            errors: self.errors.swap(0, Ordering::Relaxed),
            disconnects: self.disconnects.swap(0, Ordering::Relaxed),
            cpu_usec: sample.cpu_usec,
            mem_bytes: sample.mem_bytes,
            mem_source: sample.mem_source,
            proc_us_json: self.proc.drain().map(|summary| summary.to_json()),
        }
    }

    /// Writes a line every `FLUSH_INTERVAL` until shutdown, then one last line.
    pub async fn run(&self, mut writer: LineWriter, mut shutdown: watch::Receiver<bool>) {
        let mut ticker = tokio::time::interval_at(tokio::time::Instant::now() + FLUSH_INTERVAL, FLUSH_INTERVAL);
        ticker.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        loop {
            let stopped = tokio::select! {
                _ = shutdown.changed() => true,
                _ = ticker.tick() => false,
            };
            if let Err(error) = writer.write(&self.flush()) {
                applog::error("write metrics line failed", vec![("error", error.to_string().into())]);
            }
            if stopped {
                return;
            }
        }
    }
}

/// Appends JSON lines to a file. Each line goes to the file in one write.
pub struct LineWriter {
    file: File,
}

impl LineWriter {
    pub fn open(path: &str) -> std::io::Result<LineWriter> {
        let file = OpenOptions::new().create(true).append(true).open(path)?;
        Ok(LineWriter { file })
    }

    pub fn write(&mut self, line: &Line) -> std::io::Result<()> {
        let mut text = line.to_json();
        text.push('\n');
        self.file.write_all(text.as_bytes())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn flush_returns_the_interval_values_and_resets_them() {
        let collector = Collector::new("rust", "echo");
        collector.add_clients(2);
        collector.add_packet_in(40);
        collector.add_packet_in(60);
        collector.add_packet_out(31);
        collector.add_error();
        collector.add_desync();
        collector.add_disconnect();
        collector.record_proc(120);
        let line = collector.flush();
        assert_eq!(line.desyncs, 1);
        assert_eq!((line.clients, line.packets_in, line.bytes_in), (2, 2, 100));
        assert_eq!((line.packets_out, line.bytes_out, line.errors, line.disconnects), (1, 31, 1, 1));
        assert!(line.proc_us_json.is_some());

        let second = collector.flush();
        assert_eq!((second.clients, second.packets_in, second.errors), (2, 0, 0));
        assert!(second.proc_us_json.is_none());
    }

    #[test]
    fn line_json_has_every_field_of_the_spec() {
        let collector = Collector::new("rust", "room");
        collector.record_proc(5);
        let json = collector.flush().to_json();
        assert!(json.starts_with("{\"ts_ms\":"), "{json}");
        for key in [
            "interval_ms", "source", "lang", "scenario", "clients", "packets_in", "packets_out", "bytes_in",
            "bytes_out", "fanout_in", "desyncs", "errors", "disconnects", "cpu_usec", "mem_bytes", "mem_source", "heap_bytes",
            "gc_count", "gc_pause_max_us", "gc_pause_total_us", "proc_us",
        ] {
            assert!(json.contains(&format!("\"{key}\":")), "missing {key} in {json}");
        }
        assert!(json.contains("\"source\":\"server\",\"lang\":\"rust\",\"scenario\":\"room\""), "{json}");
        assert!(json.contains("\"proc_us\":{\"max\":5,\"b\":[[5,1]]}}"), "{json}");
    }

    #[test]
    fn writer_appends_one_line_for_each_write() {
        let path = std::env::temp_dir().join(format!("mpbench-rust-metrics-{}.jsonl", std::process::id()));
        let path_text = path.to_str().expect("temp path is text");
        let collector = Collector::new("rust", "echo");
        let mut writer = LineWriter::open(path_text).expect("open");
        writer.write(&collector.flush()).expect("first write");
        writer.write(&collector.flush()).expect("second write");
        let text = std::fs::read_to_string(&path).expect("read back");
        std::fs::remove_file(&path).expect("remove temp file");
        assert_eq!(text.lines().count(), 2);
        assert!(text.ends_with("}\n"));
    }
}
