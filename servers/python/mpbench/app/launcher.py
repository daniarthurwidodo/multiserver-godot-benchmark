"""Several processes: the launcher starts one worker program for each process and watches them.

The launcher does no network work except the /healthz check. It must not import the transport modules.
"""

import http.client
import signal
import subprocess
import sys
import threading
import time
from dataclasses import replace

from mpbench.app.config import Config
from mpbench.protocol import applog

MIN_PROCESSES = 1
MAX_PROCESSES = 64
MAX_PORT = 65535
HEALTH_PATH = "/healthz"
HEALTH_POLL_S = 0.1
HEALTH_TIMEOUT_S = 30.0
HEALTH_REQUEST_TIMEOUT_S = 1.0
SUPERVISE_POLL_S = 0.1
STOP_TIMEOUT_S = 5.0
LOCAL_HOST = "127.0.0.1"
ANY_HOSTS = ("", "0.0.0.0")
EXIT_OK = 0
EXIT_FAILURE = 1


def parse_processes(text):
    """Return the number of processes. Raise ValueError unless it is an integer from 1 to 64."""
    if not (text.isascii() and text.isdigit()) or not MIN_PROCESSES <= int(text) <= MAX_PROCESSES:
        raise ValueError(f"processes {text!r} must be an integer from {MIN_PROCESSES} to {MAX_PROCESSES}")
    return int(text)


def shift_port(address, offset):
    """Add `offset` to the port of `host:port`. Keep the host part, also when it is empty."""
    host, separator, port_text = address.rpartition(":")
    if not separator or not port_text.isdigit() or int(port_text) + offset > MAX_PORT:
        raise ValueError(f"address {address!r} plus {offset} must look like host:port with a port up to {MAX_PORT}")
    return f"{host}:{int(port_text) + offset}"


def worker_config(config, index):
    """The config of worker `index`: own ports, own metrics file, one process."""
    return replace(
        config,
        udp_address=shift_port(config.udp_address, index),
        ws_address=shift_port(config.ws_address, index),
        metrics_path=f"{config.metrics_path}.{index}",
        processes=1,
    )


def worker_command(config, program):
    """The command line of one worker. `config` comes from `worker_config`."""
    return [
        sys.executable, program,
        "-lang", config.lang,
        "-scenario", config.scenario,
        "-udp", config.udp_address,
        "-ws", config.ws_address,
        "-metrics", config.metrics_path,
        "-log-level", config.log_level,
        "-processes", str(config.processes),
    ]


def probe_health(address):
    """Return True when GET /healthz on the WebSocket address answers 200."""
    host, _, port = address.rpartition(":")
    probe_host = LOCAL_HOST if host in ANY_HOSTS else host
    connection = http.client.HTTPConnection(probe_host, int(port), timeout=HEALTH_REQUEST_TIMEOUT_S)
    try:
        connection.request("GET", HEALTH_PATH)
        return connection.getresponse().status == http.client.OK
    except (OSError, http.client.HTTPException):
        return False
    finally:
        connection.close()


class Launcher:
    """Starts the workers in order and watches them. `spawn` and `is_healthy` are replaced in tests."""

    def __init__(self, config, program, spawn=subprocess.Popen, is_healthy=probe_health):
        self._configs = [worker_config(config, index) for index in range(config.processes)]
        self._program = program
        self._spawn = spawn
        self._is_healthy = is_healthy
        self._workers = {}

    def start_workers(self, stop):
        """Start workers n-1 down to 1, wait for their /healthz, then start worker 0.

        Return True when all workers run. Return False after a failure or a stop request.
        """
        for index in reversed(range(1, len(self._configs))):
            self._start(index)
        for index in reversed(range(1, len(self._configs))):
            if not self._wait_healthy(index, stop):
                return False
        self._start(0)
        return True

    def _start(self, index):
        command = worker_command(self._configs[index], self._program)
        self._workers[index] = self._spawn(command)
        applog.info("worker started", worker=index, pid=self._workers[index].pid)

    def _wait_healthy(self, index, stop):
        deadline = time.monotonic() + HEALTH_TIMEOUT_S
        address = self._configs[index].ws_address
        while not stop.is_set():
            if self._workers[index].poll() is not None:
                return False
            if self._is_healthy(address):
                return True
            if time.monotonic() >= deadline:
                applog.error("worker not ready", worker=index, timeout_s=HEALTH_TIMEOUT_S)
                return False
            stop.wait(HEALTH_POLL_S)
        return False

    def supervise(self, stop):
        """Return when a stop is requested (EXIT_OK) or a worker exits by itself (EXIT_FAILURE)."""
        while not stop.wait(SUPERVISE_POLL_S):
            if self.report_exit():
                return EXIT_FAILURE
        return EXIT_OK

    def find_exited_worker(self):
        for index, worker in self._workers.items():
            if worker.poll() is not None:
                return index
        return None

    def report_exit(self):
        """Log the first worker that exited by itself. Return True if there is one."""
        index = self.find_exited_worker()
        if index is None:
            return False
        applog.error("worker exited", worker=index, exit_code=self._workers[index].poll())
        return True

    def stop_workers(self):
        for worker in self._workers.values():
            if worker.poll() is None:
                worker.terminate()
        deadline = time.monotonic() + STOP_TIMEOUT_S
        for index, worker in self._workers.items():
            self._wait_or_kill(index, worker, deadline)

    @staticmethod
    def _wait_or_kill(index, worker, deadline):
        try:
            worker.wait(timeout=max(deadline - time.monotonic(), 0))
        except subprocess.TimeoutExpired:
            applog.warn("worker did not stop, sending SIGKILL", worker=index)
            worker.kill()
            worker.wait()


def run(config: Config, program):
    """Run the launcher until SIGTERM, SIGINT or a worker failure. Return the exit code."""
    stop = threading.Event()
    for stop_signal in (signal.SIGINT, signal.SIGTERM):
        signal.signal(stop_signal, lambda *_: stop.set())
    launcher = Launcher(config, program)
    try:
        started = launcher.start_workers(stop)
        if started:
            return launcher.supervise(stop)
        return EXIT_OK if stop.is_set() else _startup_failure(launcher)
    finally:
        launcher.stop_workers()


def _startup_failure(launcher):
    launcher.report_exit()
    return EXIT_FAILURE
