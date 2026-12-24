import subprocess
import sys
import threading
import unittest
from pathlib import Path
from unittest import mock

from mpbench.app import launcher
from mpbench.app.config import Config

PYTHON_DIR = Path(__file__).resolve().parents[1]
PROGRAM = "/app/server.py"
KILLED_EXIT_CODE = -9


def make_config(**changes):
    values = dict(lang="python", scenario="room", udp_address=":9000", ws_address=":9100",
                  metrics_path="/metrics/server.jsonl", log_level="warn", processes=4)
    values.update(changes)
    return Config(**values)


class FakeWorker:
    def __init__(self, command, events):
        self.command = command
        self.exit_code = None
        self.pid = len(events) + 100
        self._events = events

    def poll(self):
        return self.exit_code

    def terminate(self):
        self._events.append(("terminate", self.pid))
        self.exit_code = 0

    def kill(self):
        self._events.append(("kill", self.pid))
        self.exit_code = KILLED_EXIT_CODE

    def wait(self, timeout=None):
        return self.exit_code


class FakeSystem:
    """Replaces `subprocess.Popen` and the /healthz check. `events` shows the order of the calls."""

    def __init__(self, unhealthy=()):
        self.events = []
        self.workers = []
        self.unhealthy = set(unhealthy)

    def spawn(self, command):
        self.events.append(("start", command[command.index("-udp") + 1]))
        worker = FakeWorker(command, self.events)
        self.workers.append(worker)
        return worker

    def is_healthy(self, address):
        self.events.append(("health", address))
        return address not in self.unhealthy


def option(command, name):
    return command[command.index(name) + 1]


class ArgumentTest(unittest.TestCase):
    def test_processes_accepts_one_to_sixty_four(self):
        self.assertEqual([launcher.parse_processes(text) for text in ("1", "4", "64")], [1, 4, 64])

    def test_processes_rejects_everything_else(self):
        for text in ("", "0", "65", "-1", "2.5", "abc", " 4", "4 ", "٤"):
            with self.subTest(text=text), self.assertRaises(ValueError):
                launcher.parse_processes(text)

    def test_port_shift_keeps_the_host_part(self):
        self.assertEqual(launcher.shift_port(":9000", 3), ":9003")
        self.assertEqual(launcher.shift_port("127.0.0.1:9000", 2), "127.0.0.1:9002")
        self.assertEqual(launcher.shift_port("[::1]:9000", 1), "[::1]:9001")

    def test_port_shift_rejects_a_bad_address_or_a_port_above_the_limit(self):
        for address, offset in (("9000", 1), (":port", 1), (":65535", 1)):
            with self.subTest(address=address), self.assertRaises(ValueError):
                launcher.shift_port(address, offset)

    def test_worker_command_has_own_ports_metrics_file_and_one_process(self):
        config = launcher.worker_config(make_config(udp_address="10.0.0.1:9000"), 2)
        command = launcher.worker_command(config, PROGRAM)
        self.assertEqual(command[:2], [sys.executable, PROGRAM])
        self.assertEqual(option(command, "-udp"), "10.0.0.1:9002")
        self.assertEqual(option(command, "-ws"), ":9102")
        self.assertEqual(option(command, "-metrics"), "/metrics/server.jsonl.2")
        self.assertEqual(option(command, "-processes"), "1")
        self.assertEqual(
            [option(command, "-lang"), option(command, "-scenario"), option(command, "-log-level")],
            ["python", "room", "warn"],
        )


class LauncherTest(unittest.TestCase):
    def make_launcher(self, system, config=None):
        return launcher.Launcher(config or make_config(), PROGRAM, system.spawn, system.is_healthy)

    def test_workers_start_from_last_to_first_and_worker_zero_waits_for_the_others(self):
        system = FakeSystem()
        self.assertTrue(self.make_launcher(system).start_workers(threading.Event()))
        self.assertEqual(system.events, [
            ("start", ":9003"), ("start", ":9002"), ("start", ":9001"),
            ("health", ":9103"), ("health", ":9102"), ("health", ":9101"),
            ("start", ":9000"),
        ])

    def test_unhealthy_worker_after_the_timeout_stops_the_start_before_worker_zero(self):
        system = FakeSystem(unhealthy={":9102"})
        with mock.patch.object(launcher, "HEALTH_TIMEOUT_S", 0.0):
            started = self.make_launcher(system).start_workers(threading.Event())
        self.assertFalse(started)
        self.assertNotIn(("start", ":9000"), system.events)

    def test_worker_that_exits_while_the_launcher_waits_stops_the_start(self):
        system = FakeSystem(unhealthy={":9103"})
        instance = self.make_launcher(system)
        system.spawn_original = system.spawn

        def spawn_and_crash(command):
            worker = system.spawn_original(command)
            worker.exit_code = 1
            return worker

        instance._spawn = spawn_and_crash
        self.assertFalse(instance.start_workers(threading.Event()))
        self.assertNotIn(("start", ":9000"), system.events)
        self.assertEqual(instance.find_exited_worker(), 3)

    def test_stop_request_while_waiting_returns_without_worker_zero(self):
        system = FakeSystem(unhealthy={":9103"})
        stop = threading.Event()
        stop.set()
        self.assertFalse(self.make_launcher(system).start_workers(stop))
        self.assertNotIn(("start", ":9000"), system.events)

    def test_stop_request_ends_supervision_with_exit_zero(self):
        system = FakeSystem()
        instance = self.make_launcher(system)
        stop = threading.Event()
        instance.start_workers(stop)
        stop.set()
        self.assertEqual(instance.supervise(stop), launcher.EXIT_OK)

    def test_worker_that_exits_by_itself_gives_exit_one_and_stops_the_others(self):
        system = FakeSystem()
        instance = self.make_launcher(system)
        instance.start_workers(threading.Event())
        system.workers[1].exit_code = KILLED_EXIT_CODE  # spawn order is 3, 2, 1, 0: this is worker 2
        with self.assertLogs("mpbench", level="ERROR") as logged:
            self.assertEqual(instance.supervise(threading.Event()), launcher.EXIT_FAILURE)
        instance.stop_workers()
        self.assertEqual(len(logged.records), 1)
        self.assertEqual(logged.records[0].fields, {"worker": 2, "exit_code": KILLED_EXIT_CODE})
        terminated = [event for event in system.events if event[0] == "terminate"]
        self.assertEqual(len(terminated), 3)

    def test_worker_that_ignores_sigterm_gets_sigkill(self):
        system = FakeSystem()
        instance = self.make_launcher(system, make_config(processes=2))
        instance.start_workers(threading.Event())
        stubborn = system.workers[0]
        stubborn.terminate = lambda: None
        calls = []

        def wait(timeout=None):
            if stubborn.exit_code is None and not calls:
                calls.append(timeout)
                raise subprocess.TimeoutExpired("worker", timeout)

        stubborn.wait = wait
        with mock.patch.object(launcher, "STOP_TIMEOUT_S", 0.0):
            instance.stop_workers()
        self.assertEqual(stubborn.exit_code, KILLED_EXIT_CODE)


class ImportTest(unittest.TestCase):
    def test_launcher_does_not_load_transport_or_the_websocket_library(self):
        code = (
            "import sys, server; from mpbench.app import launcher; "
            "loaded = [name for name in sys.modules if name.startswith(('mpbench.transport', 'websockets'))]; "
            "print(loaded); sys.exit(1 if loaded else 0)"
        )
        result = subprocess.run([sys.executable, "-c", code], cwd=PYTHON_DIR, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
