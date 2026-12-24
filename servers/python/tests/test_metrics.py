import io
import json
import tempfile
import unittest
from pathlib import Path

from mpbench.protocol import applog
from mpbench.protocol.metrics import (
    BUCKET_COUNT,
    Collector,
    Histogram,
    LineWriter,
    Sampler,
    bucket_index,
    bucket_lower_bound,
)
from mpbench.protocol.metrics.sampler import GcMonitor, MEM_SOURCE_CGROUP, MEM_SOURCE_PROCESS

# Computed by hand from SPEC section 4: index = 32 + (msb - 5) * 32 + ((v >> (msb - 5)) & 31).
KNOWN_BUCKETS = (
    (0, 0),
    (1, 1),
    (31, 31),
    (32, 32),
    (33, 33),
    (63, 63),
    (64, 64),
    (65, 64),
    (66, 65),
    (100, 82),
    (1000, 190),
    (1 << 20, 512),
    (99_999, 400),
    ((1 << 32) - 1, 895),
)
ROUND_TRIP_VALUES = (0, 1, 31, 32, 33, 63, 64, 100, 1000, 99_999, 1 << 20, (1 << 32) - 1)
SUB_BUCKETS = 32
CGROUP_CPU_USEC = 5_000
CGROUP_MEMORY_BYTES = 123_456


class HistogramTest(unittest.TestCase):
    def test_known_values_have_the_index_of_the_formula(self):
        for value, index in KNOWN_BUCKETS:
            with self.subTest(value=value):
                self.assertEqual(bucket_index(value), index)

    def test_bucket_count_covers_the_largest_value(self):
        self.assertEqual(BUCKET_COUNT, 896)
        self.assertEqual(bucket_index((1 << 32) - 1), BUCKET_COUNT - 1)

    def test_lower_bound_is_within_three_percent(self):
        for value in ROUND_TRIP_VALUES:
            with self.subTest(value=value):
                lower = bucket_lower_bound(bucket_index(value))
                self.assertLessEqual(lower, value)
                self.assertLessEqual(value - lower, value / SUB_BUCKETS)

    def test_drain_returns_only_used_buckets_and_resets(self):
        histogram = Histogram()
        for value in (5, 5, 100, 1000):
            histogram.record(value)
        self.assertEqual(histogram.drain(), {"max": 1000, "b": [[5, 2], [82, 1], [190, 1]]})
        self.assertIsNone(histogram.drain())

    def test_record_clamps_out_of_range_values(self):
        histogram = Histogram()
        histogram.record(-5)
        histogram.record(1 << 40)
        self.assertEqual(histogram.drain(), {"max": (1 << 32) - 1, "b": [[0, 1], [895, 1]]})


class CollectorTest(unittest.TestCase):
    def make_collector(self, sampler=None):
        return Collector("python", "echo", sampler or Sampler(use_cgroup=False))

    def test_flush_returns_interval_values_then_resets(self):
        collector = self.make_collector()
        collector.add_clients(2)
        collector.add_packet_in(10)
        collector.add_packet_in(20)
        collector.add_packet_out(31)
        collector.add_error()
        collector.add_disconnect()
        collector.add_desync()
        collector.record_proc(7)
        line = collector.flush()
        self.assertEqual(
            (line["source"], line["lang"], line["scenario"], line["clients"]), ("server", "python", "echo", 2)
        )
        self.assertEqual((line["packets_in"], line["bytes_in"]), (2, 30))
        self.assertEqual((line["packets_out"], line["bytes_out"]), (1, 31))
        self.assertEqual((line["errors"], line["disconnects"], line["fanout_in"], line["desyncs"]), (1, 1, 0, 1))
        self.assertEqual(line["proc_us"], {"max": 7, "b": [[7, 1]]})
        second = collector.flush()
        self.assertEqual((second["packets_in"], second["errors"], second["clients"]), (0, 0, 2))
        self.assertNotIn("proc_us", second)
        self.assertNotIn("rtt_us", second)

    def test_line_has_the_fields_of_the_spec(self):
        line = self.make_collector().flush()
        fields = (
            "ts_ms interval_ms source lang scenario clients packets_in packets_out bytes_in bytes_out "
            "fanout_in desyncs errors disconnects cpu_usec mem_bytes mem_source heap_bytes gc_count "
            "gc_pause_max_us gc_pause_total_us"
        ).split()
        self.assertEqual(list(line), fields)
        self.assertEqual(line["mem_source"], MEM_SOURCE_PROCESS)
        self.assertGreater(line["mem_bytes"], 0)

    def test_line_writer_writes_one_json_line_each_call(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "server.jsonl"
            writer = LineWriter(path)
            writer.write({"a": 1})
            writer.write({"b": [1, 2]})
            writer.close()
            lines = path.read_text().splitlines()
        self.assertEqual([json.loads(line) for line in lines], [{"a": 1}, {"b": [1, 2]}])


class SamplerTest(unittest.TestCase):
    def test_cgroup_files_give_memory_and_cpu_delta(self):
        with tempfile.TemporaryDirectory() as directory:
            cgroup = Path(directory)
            (cgroup / "memory.current").write_text(f"{CGROUP_MEMORY_BYTES}\n")
            (cgroup / "cpu.stat").write_text(f"usage_usec {CGROUP_CPU_USEC}\nuser_usec 1\nsystem_usec 2\n")
            sampler = Sampler(use_cgroup=True, cgroup_dir=directory)
            first = sampler.sample()
            (cgroup / "cpu.stat").write_text(f"usage_usec {CGROUP_CPU_USEC + 40}\nuser_usec 1\n")
            second = sampler.sample()
        self.assertEqual((first.mem_bytes, first.mem_source), (CGROUP_MEMORY_BYTES, MEM_SOURCE_CGROUP))
        self.assertEqual((first.cpu_usec, second.cpu_usec), (CGROUP_CPU_USEC, 40))

    def test_missing_cgroup_falls_back_to_process_values(self):
        sampler = Sampler(use_cgroup=True, cgroup_dir="/does/not/exist")
        sample = sampler.sample()
        self.assertEqual(sample.mem_source, MEM_SOURCE_PROCESS)
        self.assertGreater(sample.mem_bytes, 0)

    def test_gc_monitor_counts_collections_and_pauses(self):
        import gc

        monitor = GcMonitor()
        monitor.install()
        try:
            gc.collect()
            gc.collect()
        finally:
            monitor.uninstall()
        count, pause_max_us, pause_total_us = monitor.drain()
        self.assertGreaterEqual(count, 2)
        self.assertLessEqual(pause_max_us, pause_total_us)
        self.assertEqual(monitor.drain(), (0, 0, 0))


class LimiterTest(unittest.TestCase):
    def test_limiter_drops_after_limit_and_reports_count(self):
        output = io.StringIO()
        applog.setup("test-server", "info", output)
        limiter = applog.Limiter()
        for _ in range(applog.MAX_LOGS_PER_WINDOW + 3):
            limiter.warn("packet rejected", reason="bad version")
        self.assertEqual(len(output.getvalue().splitlines()), applog.MAX_LOGS_PER_WINDOW)
        limiter._window_start -= 2 * applog.LOG_WINDOW_S
        limiter.warn("packet rejected", reason="bad version")
        last = json.loads(output.getvalue().splitlines()[-1])
        self.assertEqual(last["suppressed_since_last_log"], 3)
        self.assertEqual((last["level"], last["service"], last["msg"]), ("WARN", "test-server", "packet rejected"))

    def test_setup_rejects_unknown_level(self):
        with self.assertRaises(ValueError):
            applog.setup("test-server", "loud", io.StringIO())


if __name__ == "__main__":
    unittest.main()
