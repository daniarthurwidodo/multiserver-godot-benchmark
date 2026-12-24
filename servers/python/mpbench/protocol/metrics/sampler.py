"""CPU, memory and GC values of this process (SPEC section 6)."""

import gc
import os
import resource
import sys
import time
from dataclasses import dataclass

CGROUP_DIR = "/sys/fs/cgroup"
CGROUP_CPU_STAT_FILE = "cpu.stat"
CGROUP_MEMORY_FILE = "memory.current"
CGROUP_CPU_KEY = "usage_usec"
PROC_STATM_PATH = "/proc/self/statm"
STATM_RESIDENT_FIELD = 1
MEM_SOURCE_CGROUP = "cgroup"
MEM_SOURCE_PROCESS = "process"
NANOS_PER_MICRO = 1000
BYTES_PER_KIB = 1024
# The CPython runtime does not report heap bytes in a cheap way, so the metrics line has 0.
HEAP_BYTES_UNKNOWN = 0
GC_START_PHASE = "start"


@dataclass(slots=True)
class ProcessSample:
    cpu_usec: int = 0
    mem_bytes: int = 0
    mem_source: str = MEM_SOURCE_PROCESS
    heap_bytes: int = HEAP_BYTES_UNKNOWN
    gc_count: int = 0
    gc_pause_max_us: int = 0
    gc_pause_total_us: int = 0


class GcMonitor:
    """Counts collections and measures their pauses through gc.callbacks."""

    def __init__(self):
        self._started_ns = 0
        self._count = 0
        self._pause_max_ns = 0
        self._pause_total_ns = 0

    def install(self):
        if self._on_event not in gc.callbacks:
            gc.callbacks.append(self._on_event)

    def uninstall(self):
        if self._on_event in gc.callbacks:
            gc.callbacks.remove(self._on_event)

    def _on_event(self, phase, _info):
        if phase == GC_START_PHASE:
            self._started_ns = time.perf_counter_ns()
            return
        pause_ns = time.perf_counter_ns() - self._started_ns
        self._count += 1
        self._pause_total_ns += pause_ns
        self._pause_max_ns = max(self._pause_max_ns, pause_ns)

    def drain(self):
        """Return (count, max pause us, total pause us) since the previous call."""
        values = (self._count, self._pause_max_ns // NANOS_PER_MICRO, self._pause_total_ns // NANOS_PER_MICRO)
        self._count = self._pause_max_ns = self._pause_total_ns = 0
        return values


def _read_cgroup_number(path, key=None):
    """Return the number in a cgroup file, or None. With `key`, read the line `<key> <number>`."""
    try:
        with open(path, encoding="ascii") as cgroup_file:
            lines = cgroup_file.read().splitlines()
    except OSError:
        return None
    for line in lines:
        name, _, value = line.rpartition(" ")
        if key is None or name == key:
            return int(value) if value.isdigit() else None
    return None


def _read_process_memory():
    try:
        with open(PROC_STATM_PATH, encoding="ascii") as statm_file:
            return int(statm_file.read().split()[STATM_RESIDENT_FIELD]) * os.sysconf("SC_PAGE_SIZE")
    except (OSError, ValueError, IndexError):
        peak = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
        return peak if sys.platform == "darwin" else peak * BYTES_PER_KIB


class Sampler:
    """Returns interval values for CPU and GC, and gauges for memory.

    A server runs in its own container, so the cgroup shows only the server.
    """

    def __init__(self, use_cgroup=True, cgroup_dir=CGROUP_DIR):
        self._use_cgroup = use_cgroup
        self._cgroup_dir = cgroup_dir
        self._gc_monitor = GcMonitor()
        self._last_cpu_usec = 0

    def start(self):
        self._gc_monitor.install()
        self.sample()

    def stop(self):
        self._gc_monitor.uninstall()

    def sample(self):
        sample = ProcessSample()
        total_cpu = self._read_cpu_usec()
        sample.cpu_usec = max(total_cpu - self._last_cpu_usec, 0)
        self._last_cpu_usec = total_cpu
        sample.mem_bytes, sample.mem_source = self._read_memory()
        sample.gc_count, sample.gc_pause_max_us, sample.gc_pause_total_us = self._gc_monitor.drain()
        return sample

    def _read_cgroup(self, file_name, key=None):
        if not self._use_cgroup:
            return None
        return _read_cgroup_number(os.path.join(self._cgroup_dir, file_name), key)

    def _read_cpu_usec(self):
        usage = self._read_cgroup(CGROUP_CPU_STAT_FILE, CGROUP_CPU_KEY)
        return usage if usage is not None else time.process_time_ns() // NANOS_PER_MICRO

    def _read_memory(self):
        current = self._read_cgroup(CGROUP_MEMORY_FILE)
        if current is not None:
            return current, MEM_SOURCE_CGROUP
        return _read_process_memory(), MEM_SOURCE_PROCESS
