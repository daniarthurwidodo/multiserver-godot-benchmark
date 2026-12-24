"""Command line of the Python benchmark server. Flags use the single-dash style of the Go servers."""

import argparse
import asyncio
import signal
import sys

from mpbench import app
from mpbench.protocol import applog

DEFAULT_LANG = "python"
DEFAULT_SCENARIO = "echo"
DEFAULT_UDP_ADDRESS = ":9000"
DEFAULT_WS_ADDRESS = ":9001"
DEFAULT_METRICS_PATH = "server-metrics.jsonl"
DEFAULT_LOG_LEVEL = "info"
EXIT_FAILURE = 1


def parse_flags(arguments):
    parser = argparse.ArgumentParser(prog="server", allow_abbrev=False)
    for name, default, help_text in (
        ("lang", DEFAULT_LANG, "language label in the metrics"),
        ("scenario", DEFAULT_SCENARIO, "scenario to run: echo or room"),
        ("udp", DEFAULT_UDP_ADDRESS, "UDP listen address"),
        ("ws", DEFAULT_WS_ADDRESS, "WebSocket listen address"),
        ("metrics", DEFAULT_METRICS_PATH, "metrics file"),
        ("log-level", DEFAULT_LOG_LEVEL, "debug, info, warn or error"),
    ):
        parser.add_argument(f"-{name}", f"--{name}", default=default, help=help_text)
    return parser.parse_args(arguments)


async def serve(config):
    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for stop_signal in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(stop_signal, stop.set)
    await app.run(config, stop)


def main(arguments):
    flags = parse_flags(arguments)
    service = f"{flags.lang}-server"
    try:
        applog.setup(service, flags.log_level)
    except ValueError as exc:
        applog.setup(service, DEFAULT_LOG_LEVEL)
        applog.error("bad flag", error=str(exc))
        return EXIT_FAILURE
    config = app.Config(
        lang=flags.lang,
        scenario=flags.scenario,
        udp_address=flags.udp,
        ws_address=flags.ws,
        metrics_path=flags.metrics,
    )
    try:
        asyncio.run(serve(config))
    except (ValueError, OSError) as exc:
        applog.error("server failed", error=str(exc))
        return EXIT_FAILURE
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
