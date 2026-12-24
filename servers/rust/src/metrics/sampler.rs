//! CPU and memory values for the metrics line. A container reads its cgroup. Other runs read the process.

use std::fs;

const CGROUP_CPU_STAT_PATH: &str = "/sys/fs/cgroup/cpu.stat";
const CGROUP_MEMORY_PATH: &str = "/sys/fs/cgroup/memory.current";
const CGROUP_CPU_KEY: &str = "usage_usec";
const PROCESS_STAT_PATH: &str = "/proc/self/stat";
const PROCESS_STATUS_PATH: &str = "/proc/self/status";
const PROCESS_RSS_KEY: &str = "VmRSS:";
pub const MEM_SOURCE_CGROUP: &str = "cgroup";
pub const MEM_SOURCE_PROCESS: &str = "process";
const BYTES_PER_KIB: u64 = 1024;
const MICROS_PER_CLOCK_TICK: u64 = 10_000; // Linux counts process CPU time in 1/100 s ticks.
// Fields of /proc/self/stat after the command name: state is field 0, utime is field 11, stime is field 12.
const STAT_UTIME_FIELD: usize = 11;
const STAT_STIME_FIELD: usize = 12;

/// The values of one interval (CPU) and the gauges (memory).
pub struct Sample {
    pub cpu_usec: u64,
    pub mem_bytes: u64,
    pub mem_source: &'static str,
}

/// Remembers the previous total CPU time so that it can return the time of one interval.
#[derive(Default)]
pub struct Sampler {
    last_cpu_usec: u64,
}

impl Sampler {
    pub fn sample(&mut self) -> Sample {
        let cpu_usec = read_cpu_usec().map_or(0, |total| self.interval_since_last(total));
        let (mem_bytes, mem_source) = read_memory();
        Sample { cpu_usec, mem_bytes, mem_source }
    }

    /// A total that goes backwards gives 0.
    fn interval_since_last(&mut self, total: u64) -> u64 {
        let interval = total.saturating_sub(self.last_cpu_usec);
        self.last_cpu_usec = total;
        interval
    }
}

fn read_cpu_usec() -> Option<u64> {
    read_cgroup_cpu_usec().or_else(read_process_cpu_usec)
}

fn read_cgroup_cpu_usec() -> Option<u64> {
    let text = fs::read_to_string(CGROUP_CPU_STAT_PATH).ok()?;
    parse_cgroup_cpu_usec(&text)
}

fn parse_cgroup_cpu_usec(text: &str) -> Option<u64> {
    text.lines().find_map(|line| {
        let (key, value) = line.split_once(' ')?;
        if key != CGROUP_CPU_KEY {
            return None;
        }
        value.trim().parse().ok()
    })
}

fn read_process_cpu_usec() -> Option<u64> {
    parse_process_cpu_usec(&fs::read_to_string(PROCESS_STAT_PATH).ok()?)
}

fn parse_process_cpu_usec(text: &str) -> Option<u64> {
    // The command name can hold spaces, so the fields start after the last ')'.
    let fields: Vec<&str> = text[text.rfind(')')? + 1..].split_whitespace().collect();
    let user: u64 = fields.get(STAT_UTIME_FIELD)?.parse().ok()?;
    let system: u64 = fields.get(STAT_STIME_FIELD)?.parse().ok()?;
    Some((user + system) * MICROS_PER_CLOCK_TICK)
}

fn read_memory() -> (u64, &'static str) {
    if let Some(bytes) = read_cgroup_memory() {
        return (bytes, MEM_SOURCE_CGROUP);
    }
    (read_process_memory().unwrap_or(0), MEM_SOURCE_PROCESS)
}

fn read_cgroup_memory() -> Option<u64> {
    fs::read_to_string(CGROUP_MEMORY_PATH).ok()?.trim().parse().ok()
}

fn read_process_memory() -> Option<u64> {
    let text = fs::read_to_string(PROCESS_STATUS_PATH).ok()?;
    let line = text.lines().find(|line| line.starts_with(PROCESS_RSS_KEY))?;
    let kib: u64 = line[PROCESS_RSS_KEY.len()..].trim().trim_end_matches("kB").trim().parse().ok()?;
    Some(kib * BYTES_PER_KIB)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_usage_usec_from_cpu_stat() {
        let text = "usage_usec 123456\nuser_usec 100000\nsystem_usec 23456\n";
        assert_eq!(parse_cgroup_cpu_usec(text), Some(123_456));
        assert_eq!(parse_cgroup_cpu_usec("user_usec 5\n"), None);
    }

    #[test]
    fn parses_process_cpu_time_after_a_command_name_with_spaces() {
        let text = "42 (my (odd) name) S 1 1 1 0 -1 4194560 100 0 0 0 7 3 0 0 20 0 4 0 100 1000 100 18446744073709551615";
        assert_eq!(parse_process_cpu_usec(text), Some(10 * MICROS_PER_CLOCK_TICK));
    }

    #[test]
    fn sampler_returns_the_difference_between_two_totals() {
        let mut sampler = Sampler::default();
        assert_eq!(sampler.interval_since_last(1_000), 1_000);
        assert_eq!(sampler.interval_since_last(1_500), 500);
        assert_eq!(sampler.interval_since_last(1_200), 0);
    }
}
