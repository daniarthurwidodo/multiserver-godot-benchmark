"""Counters, gauges and histograms of one source. The server runs on one event loop, so no locks."""

import asyncio
import json
import time

from mpbench.protocol import applog
from mpbench.protocol.metrics.histogram import Histogram
from mpbench.protocol.metrics.sampler import Sampler

SOURCE_SERVER = "server"
FLUSH_INTERVAL_S = 1.0
MILLIS_PER_SECOND = 1000
NANOS_PER_MILLI = 1_000_000


class Collector:
    """Collects the values of one metrics line. See SPEC section 4."""

    def __init__(self, lang, scenario, sampler=None):
        self._lang = lang
        self._scenario = scenario
        self._sampler = sampler or Sampler()
        self._proc = Histogram()
        self._clients = 0
        self._reset_counters()
        self._last_flush_ns = time.time_ns()

    def start(self):
        self._sampler.start()

    def stop(self):
        self._sampler.stop()

    def _reset_counters(self):
        self._packets_in = 0
        self._packets_out = 0
        self._bytes_in = 0
        self._bytes_out = 0
        self._errors = 0
        self._disconnects = 0
        self._desyncs = 0

    @property
    def clients(self):
        return self._clients

    def add_clients(self, delta):
        self._clients += delta

    def add_error(self):
        self._errors += 1

    def add_disconnect(self):
        self._disconnects += 1

    def add_desync(self):
        """Count a checksum or result mismatch between two players of a fighting match."""
        self._desyncs += 1

    def record_proc(self, microseconds):
        self._proc.record(microseconds)

    def add_packet_in(self, byte_count):
        self._packets_in += 1
        self._bytes_in += byte_count

    def add_packet_out(self, byte_count):
        self._packets_out += 1
        self._bytes_out += byte_count

    def flush(self):
        """Return the values since the previous flush as one metrics line, then reset them."""
        now_ns = time.time_ns()
        sample = self._sampler.sample()
        line = {
            "ts_ms": now_ns // NANOS_PER_MILLI,
            "interval_ms": (now_ns - self._last_flush_ns) // NANOS_PER_MILLI,
            "source": SOURCE_SERVER,
            "lang": self._lang,
            "scenario": self._scenario,
            "clients": self._clients,
            "packets_in": self._packets_in,
            "packets_out": self._packets_out,
            "bytes_in": self._bytes_in,
            "bytes_out": self._bytes_out,
            "fanout_in": 0,
            "desyncs": self._desyncs,
            "errors": self._errors,
            "disconnects": self._disconnects,
            "cpu_usec": sample.cpu_usec,
            "mem_bytes": sample.mem_bytes,
            "mem_source": sample.mem_source,
            "heap_bytes": sample.heap_bytes,
            "gc_count": sample.gc_count,
            "gc_pause_max_us": sample.gc_pause_max_us,
            "gc_pause_total_us": sample.gc_pause_total_us,
        }
        proc = self._proc.drain()
        if proc is not None:
            line["proc_us"] = proc
        self._reset_counters()
        self._last_flush_ns = now_ns
        return line

    async def run(self, writer):
        """Write one line each second. A cancel stops the loop. The caller writes the last line."""
        loop = asyncio.get_running_loop()
        next_flush = loop.time() + FLUSH_INTERVAL_S
        while True:
            await asyncio.sleep(max(next_flush - loop.time(), 0))
            next_flush += FLUSH_INTERVAL_S
            writer.write_safely(self.flush())


class LineWriter:
    """Appends JSON lines to a file."""

    def __init__(self, path):
        self._file = open(path, "a", encoding="utf-8")

    def write(self, line):
        self._file.write(json.dumps(line, separators=(",", ":")) + "\n")
        self._file.flush()

    def write_safely(self, line):
        try:
            self.write(line)
        except (OSError, ValueError) as exc:
            applog.error("write metrics line failed", error=str(exc))

    def close(self):
        self._file.close()
