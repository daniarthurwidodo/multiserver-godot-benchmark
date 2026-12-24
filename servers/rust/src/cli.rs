//! Reads the command line flags in the single-dash style of the Go server.

use crate::app::Config;

const DEFAULT_LANG: &str = "rust";
const DEFAULT_SCENARIO: &str = "echo";
const DEFAULT_UDP_ADDRESS: &str = ":9000";
const DEFAULT_WS_ADDRESS: &str = ":9001";
const DEFAULT_METRICS_PATH: &str = "server-metrics.jsonl";
const DEFAULT_LOG_LEVEL: &str = "info";

const FLAG_LANG: &str = "lang";
const FLAG_SCENARIO: &str = "scenario";
const FLAG_UDP: &str = "udp";
const FLAG_WS: &str = "ws";
const FLAG_METRICS: &str = "metrics";
const FLAG_LOG_LEVEL: &str = "log-level";

pub struct Cli {
    pub config: Config,
    pub log_level: String,
}

/// Reads `-name value`, `-name=value`, `--name value` and `--name=value`.
pub fn parse(arguments: impl IntoIterator<Item = String>) -> Result<Cli, String> {
    let mut cli = Cli {
        config: Config {
            lang: DEFAULT_LANG.to_string(),
            scenario: DEFAULT_SCENARIO.to_string(),
            udp_address: DEFAULT_UDP_ADDRESS.to_string(),
            ws_address: DEFAULT_WS_ADDRESS.to_string(),
            metrics_path: DEFAULT_METRICS_PATH.to_string(),
        },
        log_level: DEFAULT_LOG_LEVEL.to_string(),
    };
    let mut arguments = arguments.into_iter();
    while let Some(argument) = arguments.next() {
        let flag = argument.trim_start_matches('-');
        if flag.len() == argument.len() || argument.len() - flag.len() > 2 {
            return Err(format!("bad flag {argument:?}: a flag starts with - or --"));
        }
        let (name, inline_value) = match flag.split_once('=') {
            Some((name, value)) => (name, Some(value.to_string())),
            None => (flag, None),
        };
        let value = match inline_value {
            Some(value) => value,
            None => arguments.next().ok_or_else(|| format!("flag -{name} needs a value"))?,
        };
        cli.set(name, value)?;
    }
    Ok(cli)
}

impl Cli {
    fn set(&mut self, name: &str, value: String) -> Result<(), String> {
        let target = match name {
            FLAG_LANG => &mut self.config.lang,
            FLAG_SCENARIO => &mut self.config.scenario,
            FLAG_UDP => &mut self.config.udp_address,
            FLAG_WS => &mut self.config.ws_address,
            FLAG_METRICS => &mut self.config.metrics_path,
            FLAG_LOG_LEVEL => &mut self.log_level,
            _ => return Err(format!("flag provided but not defined: -{name}")),
        };
        *target = value;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn parse_text(text: &str) -> Result<Cli, String> {
        parse(text.split_whitespace().map(str::to_string))
    }

    #[test]
    fn defaults_follow_the_spec() {
        let cli = parse_text("").unwrap();
        assert_eq!(
            (cli.config.lang.as_str(), cli.config.scenario.as_str(), cli.config.udp_address.as_str()),
            ("rust", "echo", ":9000")
        );
        assert_eq!((cli.config.ws_address.as_str(), cli.config.metrics_path.as_str(), cli.log_level.as_str()), (":9001", "server-metrics.jsonl", "info"));
    }

    #[test]
    fn reads_every_flag_in_both_styles() {
        let cli = parse_text("-scenario room -udp :1 --ws=:2 -metrics /m/s.jsonl -lang rust2 -log-level=debug").unwrap();
        assert_eq!((cli.config.scenario.as_str(), cli.config.udp_address.as_str(), cli.config.ws_address.as_str()), ("room", ":1", ":2"));
        assert_eq!((cli.config.metrics_path.as_str(), cli.config.lang.as_str(), cli.log_level.as_str()), ("/m/s.jsonl", "rust2", "debug"));
    }

    #[test]
    fn rejects_unknown_flags_missing_values_and_bare_words() {
        assert!(parse_text("-nope 1").is_err());
        assert!(parse_text("-udp").is_err());
        assert!(parse_text("udp :1").is_err());
        assert!(parse_text("---udp :1").is_err());
    }
}
