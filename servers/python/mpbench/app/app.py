"""Reads the configuration and connects all modules. Only this module knows them all."""

import asyncio
import itertools
from dataclasses import asdict, dataclass
from typing import Callable

from mpbench.app.config import Config
from mpbench.games import DesyncCounter, Echo, Fighting, Room
from mpbench.match import Game, PlayerOutput
from mpbench.matchmaking import Matchmaker
from mpbench.protocol import applog, constants
from mpbench.protocol.metrics import Collector, LineWriter
from mpbench.session import Manager
from mpbench.transport import WsServer, listen_udp


@dataclass(frozen=True)
class GameParts:
    """What one new match needs from the server."""

    output: PlayerOutput
    desyncs: DesyncCounter
    match_id: int


@dataclass(frozen=True)
class ScenarioSetup:
    build: Callable[[GameParts], Game]
    players_per_match: int


# A new scenario needs one line here and one file in games.
SCENARIO_SETUPS = {
    constants.SCENARIO_ECHO: ScenarioSetup(build=lambda parts: Echo(parts.output), players_per_match=1),
    constants.SCENARIO_ROOM: ScenarioSetup(
        build=lambda parts: Room(parts.output), players_per_match=constants.ROOM_SIZE
    ),
    constants.SCENARIO_FIGHTING: ScenarioSetup(
        build=lambda parts: Fighting(parts.output, parts.desyncs, parts.match_id),
        players_per_match=constants.FIGHTING_PLAYERS,
    ),
}


def find_scenario(name):
    """Return (scenario ID, setup). Raise ValueError when the server cannot run the scenario."""
    scenario = constants.SCENARIO_IDS.get(name)
    if scenario not in SCENARIO_SETUPS:
        raise ValueError(f'unknown scenario "{name}": use echo, room or fighting')
    return scenario, SCENARIO_SETUPS[scenario]


async def run(config, stop):
    """Serve until the `stop` event is set. Raise ValueError or OSError when the server cannot start."""
    scenario, setup = find_scenario(config.scenario)
    applog.info("server starting", config=asdict(config))
    collector = Collector(config.lang, config.scenario)
    sessions = Manager(scenario, collector)
    match_ids = itertools.count(1)

    def make_game():
        return setup.build(GameParts(sessions, collector, next(match_ids)))

    sessions.set_listener(Matchmaker(make_game, setup.players_per_match, collector))
    writer = LineWriter(config.metrics_path)
    udp_server = ws_server = None
    try:
        udp_server = await listen_udp(config.udp_address, sessions)
        ws_server = WsServer(sessions)
        await ws_server.start(config.ws_address)
        collector.start()
        applog.info("server ready", scenario=config.scenario, udp=udp_server.address, ws=ws_server.address)
        await _serve_until_stopped(stop, sessions, collector, writer)
    finally:
        await _shut_down(udp_server, ws_server, collector, writer)


async def _serve_until_stopped(stop, sessions, collector, writer):
    background = [
        asyncio.create_task(sessions.run_sweeper()),
        asyncio.create_task(sessions.run_reliability()),
        asyncio.create_task(collector.run(writer)),
    ]
    await stop.wait()
    for task in background:
        task.cancel()
    await asyncio.gather(*background, return_exceptions=True)


async def _shut_down(udp_server, ws_server, collector, writer):
    if udp_server is not None:
        udp_server.close()
    if ws_server is not None:
        await ws_server.close()
    collector.stop()
    writer.write_safely(collector.flush())
    writer.close()
