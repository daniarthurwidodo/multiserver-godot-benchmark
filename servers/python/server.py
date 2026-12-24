"""Command line of the Python benchmark server. Flags use the single-dash style of the Go servers."""

import argparse
import asyncio
import os
import signal
import sys

from mpbench.app import launcher
from mpbench.app.config import Config
from mpbench.protocol import applog

DEFAULT_LANG = "python"
DEFAULT_SCENARIO = "echo"
DEFAULT_UDP_ADDRESS = ":9000"
DEFAULT_WS_ADDRESS = ":9001"
DEFAULT_METRICS_PATH = "server-metrics.jsonl"
DEFAULT_LOG_LEVEL = "info"
DEFAULT_PROCESSES = "1"
EXIT_FAILURE = 1


class FlagParser(argparse.ArgumentParser):
    """Reports a bad flag as ValueError, so that the server can log it and exit with code 1."""

    def error(self, message):
        raise ValueError(message)


def parse_flags(arguments):
    parser = FlagParser(prog="server", allow_abbrev=False)
    for name, default, help_text in (
        ("lang", DEFAULT_LANG, "language label in the metrics"),
        ("scenario", DEFAULT_SCENARIO, "scenario to run: echo, room or fighting"),
        ("udp", DEFAULT_UDP_ADDRESS, "UDP listen address"),
        ("ws", DEFAULT_WS_ADDRESS, "WebSocket listen address"),
        ("metrics", DEFAULT_METRICS_PATH, "metrics file"),
        ("log-level", DEFAULT_LOG_LEVEL, "debug, info, warn or error"),
        ("processes", DEFAULT_PROCESSES, "number of worker processes, 1 to 64"),
    ):
        parser.add_argument(f"-{name}", f"--{name}", default=default, help=help_text)
    return parser.parse_args(arguments)


async def serve(config):
    from mpbench.app import app

    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for stop_signal in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(stop_signal, stop.set)
    await app.run(config, stop)


def build_config(flags):
    """Raise ValueError for a bad `-processes` value."""
    return Config(
        lang=flags.lang,
        scenario=flags.scenario,
        udp_address=flags.udp,
        ws_address=flags.ws,
        metrics_path=flags.metrics,
        log_level=flags.log_level,
        processes=launcher.parse_processes(flags.processes),
    )


def run_worker(config):
    try:
        asyncio.run(serve(config))
    except (ValueError, OSError) as exc:
        applog.error("server failed", error=str(exc))
        return EXIT_FAILURE
    return 0


def main(arguments):
    try:
        flags = parse_flags(arguments)
    except ValueError as exc:
        applog.setup(f"{DEFAULT_LANG}-server", DEFAULT_LOG_LEVEL)
        applog.error("bad flag", error=str(exc))
        return EXIT_FAILURE
    try:
        applog.setup(f"{flags.lang}-server", flags.log_level)
        config = build_config(flags)
    except ValueError as exc:
        applog.setup(f"{flags.lang}-server", DEFAULT_LOG_LEVEL)
        applog.error("bad flag", error=str(exc))
        return EXIT_FAILURE
    if config.processes > 1:
        return launcher.run(config, os.path.abspath(__file__))
    return run_worker(config)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
