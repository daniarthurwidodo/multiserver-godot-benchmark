//! Reads the configuration and connects all modules. Only this module knows all of them.

use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::Arc;
use std::time::Duration;

use tokio::signal::unix::{signal, SignalKind};
use tokio::sync::watch;
use tokio::task::JoinSet;

use crate::applog;
use crate::games::{Echo, Fighting, Room};
use crate::match_::{Game, PlayerOutput};
use crate::matchmaking::{GameFactory, Matchmaker};
use crate::metrics::{Collector, LineWriter};
use crate::protocol::{Packet, Scenario, FIGHTING_PLAYERS, ROOM_SIZE};
use crate::session::Manager;
use crate::transport::{UdpServer, WsServer};

const SHUTDOWN_TIMEOUT: Duration = Duration::from_secs(5);

pub struct Config {
    pub lang: String,
    pub scenario: String,
    pub udp_address: String,
    pub ws_address: String,
    pub metrics_path: String,
}

impl Config {
    fn describe(&self) -> applog::Fields {
        vec![
            ("lang", self.lang.clone().into()),
            ("scenario", self.scenario.clone().into()),
            ("udp", self.udp_address.clone().into()),
            ("ws", self.ws_address.clone().into()),
            ("metrics", self.metrics_path.clone().into()),
        ]
    }
}

/// What one new match needs from the server.
struct GameParts {
    output: Arc<dyn PlayerOutput>,
    collector: Arc<Collector>,
    match_id: u32,
}

/// The rules of one scenario: how to build its game and how many players one match holds.
struct ScenarioSetup {
    scenario: Scenario,
    build_game: fn(GameParts) -> Box<dyn Game>,
    players_per_match: usize,
}

// A new scenario needs one line here and one file in games.
const SCENARIO_SETUPS: [ScenarioSetup; 3] = [
    ScenarioSetup { scenario: Scenario::Echo, build_game: |parts| Box::new(Echo::new(parts.output)), players_per_match: 1 },
    ScenarioSetup { scenario: Scenario::Room, build_game: |parts| Box::new(Room::new(parts.output)), players_per_match: ROOM_SIZE },
    ScenarioSetup {
        scenario: Scenario::Fighting,
        build_game: |parts| Box::new(Fighting::new(parts.output, parts.collector, parts.match_id)),
        players_per_match: FIGHTING_PLAYERS,
    },
];

/// Lets the games send packets through the session manager. The match module does not know the session module.
struct SessionOutput {
    sessions: Arc<Manager>,
}

impl PlayerOutput for SessionOutput {
    fn send(&self, player: u32, packet: &Packet, recv_at: i64) {
        self.sessions.send(player, packet, recv_at);
    }

    fn reject(&self, player: u32, reason: &'static str) {
        self.sessions.reject_game_packet(player, reason);
    }
}

fn find_setup(scenario_name: &str) -> Result<&'static ScenarioSetup, String> {
    let unavailable = || format!("unknown scenario {scenario_name:?}: use echo, room or fighting");
    let scenario = Scenario::parse(scenario_name).ok_or_else(unavailable)?;
    SCENARIO_SETUPS.iter().find(|setup| setup.scenario == scenario).ok_or_else(unavailable)
}

/// Runs the server until SIGTERM or SIGINT.
pub async fn run(config: Config) -> Result<(), String> {
    let setup = find_setup(&config.scenario)?;
    applog::info("server starting", config.describe());
    let collector = Arc::new(Collector::new(&config.lang, &config.scenario));
    let sessions = Arc::new(Manager::new(setup.scenario, collector.clone()));
    let output: Arc<dyn PlayerOutput> = Arc::new(SessionOutput { sessions: sessions.clone() });
    let build_game = setup.build_game;
    let match_count = AtomicU32::new(0);
    let factory_collector = collector.clone();
    let factory: GameFactory = Box::new(move || {
        let match_id = match_count.fetch_add(1, Ordering::Relaxed) + 1;
        build_game(GameParts { output: output.clone(), collector: factory_collector.clone(), match_id })
    });
    sessions.set_listener(Arc::new(Matchmaker::new(factory, setup.players_per_match, collector.clone())));

    let udp_server = UdpServer::listen(&config.udp_address, sessions.clone()).map_err(|error| format!("listen UDP: {error}"))?;
    let ws_server = WsServer::listen(&config.ws_address, sessions.clone()).await.map_err(|error| format!("listen WebSocket: {error}"))?;
    let writer = LineWriter::open(&config.metrics_path).map_err(|error| format!("open metrics file: {error}"))?;
    applog::info("server ready", vec![
        ("scenario", config.scenario.clone().into()),
        ("udp", udp_server.local_addr().map_or_else(|error| error.to_string(), |address| address.to_string()).into()),
        ("ws", ws_server.local_addr().map_or_else(|error| error.to_string(), |address| address.to_string()).into()),
    ]);

    let (stop, stopped) = watch::channel(false);
    let mut background = JoinSet::new();
    background.spawn(udp_server.serve(stopped.clone()));
    background.spawn(ws_server.serve(stopped.clone()));
    let sweeper = sessions.clone();
    background.spawn({
        let stopped = stopped.clone();
        async move { sweeper.run_sweeper(stopped).await }
    });
    let resender = sessions.clone();
    background.spawn({
        let stopped = stopped.clone();
        async move { resender.run_reliability(stopped).await }
    });
    background.spawn(async move { collector.run(writer, stopped).await });

    wait_for_stop_signal().await?;
    applog::info("server stopping", Vec::new());
    let _ = stop.send(true);
    if tokio::time::timeout(SHUTDOWN_TIMEOUT, join_all(&mut background)).await.is_err() {
        applog::warn("background tasks did not stop in time", Vec::new());
    }
    Ok(())
}

async fn join_all(tasks: &mut JoinSet<()>) {
    while let Some(result) = tasks.join_next().await {
        if let Err(error) = result {
            applog::error("background task failed", vec![("error", error.to_string().into())]);
        }
    }
}

async fn wait_for_stop_signal() -> Result<(), String> {
    let mut terminate = signal(SignalKind::terminate()).map_err(|error| format!("watch SIGTERM: {error}"))?;
    let mut interrupt = signal(SignalKind::interrupt()).map_err(|error| format!("watch SIGINT: {error}"))?;
    tokio::select! {
        _ = terminate.recv() => {}
        _ = interrupt.recv() => {}
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn echo_room_and_fighting_are_available() {
        assert_eq!(find_setup("echo").map(|setup| setup.players_per_match), Ok(1));
        assert_eq!(find_setup("room").map(|setup| setup.players_per_match), Ok(ROOM_SIZE));
        assert_eq!(find_setup("fighting").map(|setup| setup.players_per_match), Ok(FIGHTING_PLAYERS));
    }

    #[test]
    fn unknown_and_unbuilt_scenarios_are_errors_with_the_spec_text() {
        assert_eq!(
            find_setup("nope").err().as_deref(),
            Some("unknown scenario \"nope\": use echo, room or fighting")
        );
        assert!(find_setup("racing").is_err());
    }
}
