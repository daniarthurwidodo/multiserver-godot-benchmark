//! JSON log lines on stderr, as SPEC.md section 6 says. Shared base: every module can use it.

use std::io::Write;
use std::sync::{Mutex, OnceLock, PoisonError};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

const MAX_LOGS_PER_WINDOW: u32 = 5;
const LOG_WINDOW: Duration = Duration::from_secs(1);
const SECONDS_PER_DAY: i64 = 86_400;
const SECONDS_PER_HOUR: i64 = 3_600;
const SECONDS_PER_MINUTE: i64 = 60;

#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub enum Level {
    Debug,
    Info,
    Warn,
    Error,
}

impl Level {
    pub fn parse(text: &str) -> Option<Level> {
        match text.to_ascii_lowercase().as_str() {
            "debug" => Some(Level::Debug),
            "info" => Some(Level::Info),
            "warn" => Some(Level::Warn),
            "error" => Some(Level::Error),
            _ => None,
        }
    }

    fn label(self) -> &'static str {
        match self {
            Level::Debug => "DEBUG",
            Level::Info => "INFO",
            Level::Warn => "WARN",
            Level::Error => "ERROR",
        }
    }
}

pub enum Value {
    Str(&'static str),
    Text(String),
    Num(u64),
}

impl From<&'static str> for Value {
    fn from(text: &'static str) -> Value {
        Value::Str(text)
    }
}

impl From<String> for Value {
    fn from(text: String) -> Value {
        Value::Text(text)
    }
}

impl From<u64> for Value {
    fn from(number: u64) -> Value {
        Value::Num(number)
    }
}

impl From<u32> for Value {
    fn from(number: u32) -> Value {
        Value::Num(u64::from(number))
    }
}

impl From<usize> for Value {
    fn from(number: usize) -> Value {
        Value::Num(number as u64)
    }
}

pub type Fields = Vec<(&'static str, Value)>;

struct Logger {
    service: String,
    level: Level,
}

static LOGGER: OnceLock<Logger> = OnceLock::new();

/// Sets the service name and the level. Call it once at the start of the program.
pub fn setup(service: &str, level: &str) -> Result<(), String> {
    let parsed = Level::parse(level).ok_or_else(|| format!("log level {level:?}: use debug, info, warn or error"))?;
    LOGGER
        .set(Logger { service: service.to_string(), level: parsed })
        .map_err(|_| "log setup called twice".to_string())
}

pub fn debug(message: &str, fields: Fields) {
    log(Level::Debug, message, fields);
}

pub fn info(message: &str, fields: Fields) {
    log(Level::Info, message, fields);
}

pub fn warn(message: &str, fields: Fields) {
    log(Level::Warn, message, fields);
}

pub fn error(message: &str, fields: Fields) {
    log(Level::Error, message, fields);
}

/// Tells whether a line of this level would be written. A caller can skip the work to build the fields.
pub fn is_enabled(level: Level) -> bool {
    level >= LOGGER.get().map_or(Level::Info, |logger| logger.level)
}

fn log(level: Level, message: &str, fields: Fields) {
    if !is_enabled(level) {
        return;
    }
    let service = LOGGER.get().map_or("rust-server", |logger| logger.service.as_str());
    let line = format_line(&format_time(SystemTime::now()), level, message, service, &fields);
    // A failed write to stderr has no better place to go.
    let _ = std::io::stderr().lock().write_all(line.as_bytes());
}

fn format_line(time: &str, level: Level, message: &str, service: &str, fields: &Fields) -> String {
    let mut line = String::with_capacity(160);
    line.push_str("{\"time\":");
    push_json_string(&mut line, time);
    line.push_str(",\"level\":\"");
    line.push_str(level.label());
    line.push_str("\",\"msg\":");
    push_json_string(&mut line, message);
    line.push_str(",\"service\":");
    push_json_string(&mut line, service);
    for (key, value) in fields {
        line.push(',');
        push_json_string(&mut line, key);
        line.push(':');
        match value {
            Value::Str(text) => push_json_string(&mut line, text),
            Value::Text(text) => push_json_string(&mut line, text),
            Value::Num(number) => line.push_str(&number.to_string()),
        }
    }
    line.push_str("}\n");
    line
}

/// Appends `text` as a JSON string with quotes.
pub fn push_json_string(out: &mut String, text: &str) {
    out.push('"');
    for character in text.chars() {
        match character {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            control if control < ' ' => out.push_str(&format!("\\u{:04x}", control as u32)),
            other => out.push(other),
        }
    }
    out.push('"');
}

fn format_time(moment: SystemTime) -> String {
    let since_epoch = moment.duration_since(UNIX_EPOCH).unwrap_or_default();
    let seconds = since_epoch.as_secs() as i64;
    let (year, month, day) = civil_from_days(seconds.div_euclid(SECONDS_PER_DAY));
    let second_of_day = seconds.rem_euclid(SECONDS_PER_DAY);
    format!(
        "{year:04}-{month:02}-{day:02}T{:02}:{:02}:{:02}.{:06}Z",
        second_of_day / SECONDS_PER_HOUR,
        second_of_day % SECONDS_PER_HOUR / SECONDS_PER_MINUTE,
        second_of_day % SECONDS_PER_MINUTE,
        since_epoch.subsec_micros()
    )
}

/// Converts days since 1970-01-01 to a calendar date (the algorithm of Howard Hinnant).
fn civil_from_days(days: i64) -> (i64, i64, i64) {
    let shifted = days + 719_468;
    let era = shifted.div_euclid(146_097);
    let day_of_era = shifted.rem_euclid(146_097);
    let year_of_era = (day_of_era - day_of_era / 1_460 + day_of_era / 36_524 - day_of_era / 146_096) / 365;
    let day_of_year = day_of_era - (365 * year_of_era + year_of_era / 4 - year_of_era / 100);
    let month_part = (5 * day_of_year + 2) / 153;
    let day = day_of_year - (153 * month_part + 2) / 5 + 1;
    let month = if month_part < 10 { month_part + 3 } else { month_part - 9 };
    let year = year_of_era + era * 400 + i64::from(month <= 2);
    (year, month, day)
}

struct Window {
    start: Instant,
    used: u32,
    suppressed: u64,
}

/// Lets a hot path log a repeated problem without slowing down or filling the disk.
/// It passes at most 5 lines each second. The next line that passes tells how many it dropped.
pub struct Limiter {
    window: Mutex<Window>,
}

impl Default for Limiter {
    fn default() -> Limiter {
        Limiter::new()
    }
}

impl Limiter {
    pub fn new() -> Limiter {
        Limiter { window: Mutex::new(Window { start: Instant::now() - LOG_WINDOW, used: 0, suppressed: 0 }) }
    }

    /// Logs at WARN level when the limit allows it. `build_fields` runs only then.
    pub fn warn(&self, message: &str, build_fields: impl FnOnce() -> Fields) {
        let Some(suppressed) = self.take() else {
            return;
        };
        let mut fields = build_fields();
        if suppressed > 0 {
            fields.push(("suppressed_since_last_log", Value::Num(suppressed)));
        }
        warn(message, fields);
    }

    /// Returns the number of dropped lines when this line may pass, or None when it must drop.
    fn take(&self) -> Option<u64> {
        let mut window = self.window.lock().unwrap_or_else(PoisonError::into_inner);
        let now = Instant::now();
        if now.duration_since(window.start) >= LOG_WINDOW {
            window.start = now;
            window.used = 0;
        }
        if window.used >= MAX_LOGS_PER_WINDOW {
            window.suppressed += 1;
            return None;
        }
        window.used += 1;
        Some(std::mem::take(&mut window.suppressed))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn limiter_passes_five_lines_then_reports_the_dropped_count() {
        let limiter = Limiter::new();
        for _ in 0..MAX_LOGS_PER_WINDOW {
            assert_eq!(limiter.take(), Some(0));
        }
        for _ in 0..3 {
            assert_eq!(limiter.take(), None);
        }
        limiter.window.lock().unwrap().start -= 2 * LOG_WINDOW;
        assert_eq!(limiter.take(), Some(3));
        assert_eq!(limiter.take(), Some(0));
    }

    #[test]
    fn line_has_the_fields_of_the_spec() {
        let fields: Fields = vec![
            ("reason", Value::Str("bad \"version\"")),
            ("session", Value::Num(7)),
            ("remote", Value::Text("127.0.0.1:9".to_string())),
        ];
        let line = format_line("2026-12-24T01:02:03.000004Z", Level::Warn, "packet rejected", "rust-server", &fields);
        assert_eq!(
            line,
            "{\"time\":\"2026-12-24T01:02:03.000004Z\",\"level\":\"WARN\",\"msg\":\"packet rejected\",\
             \"service\":\"rust-server\",\"reason\":\"bad \\\"version\\\"\",\"session\":7,\"remote\":\"127.0.0.1:9\"}\n"
        );
    }

    #[test]
    fn escapes_control_characters() {
        let mut out = String::new();
        push_json_string(&mut out, "a\u{1}\n\\");
        assert_eq!(out, "\"a\\u0001\\n\\\\\"");
    }

    #[test]
    fn time_is_rfc3339_utc() {
        let moment = UNIX_EPOCH + Duration::new(1_782_262_923, 123_456_000);
        assert_eq!(format_time(moment), "2026-06-24T01:02:03.123456Z");
        assert_eq!(format_time(UNIX_EPOCH), "1970-01-01T00:00:00.000000Z");
        let leap_day = UNIX_EPOCH + Duration::from_secs(1_709_164_800);
        assert_eq!(format_time(leap_day), "2024-02-29T00:00:00.000000Z");
    }

    #[test]
    fn level_parse_knows_the_four_levels() {
        assert_eq!(Level::parse("DEBUG"), Some(Level::Debug));
        assert_eq!(Level::parse("error"), Some(Level::Error));
        assert_eq!(Level::parse("loud"), None);
    }
}
