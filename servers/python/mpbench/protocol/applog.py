"""JSON line logs on one stream, with the same fields as the Go servers."""

import json
import logging
import sys
import time
from datetime import datetime, timezone

LOGGER_NAME = "mpbench"
FIELDS_ATTRIBUTE = "fields"
MAX_LOGS_PER_WINDOW = 5
LOG_WINDOW_S = 1.0
LEVELS = {
    "debug": logging.DEBUG,
    "info": logging.INFO,
    "warn": logging.WARNING,
    "error": logging.ERROR,
}
LEVEL_NAMES = {
    logging.DEBUG: "DEBUG",
    logging.INFO: "INFO",
    logging.WARNING: "WARN",
    logging.ERROR: "ERROR",
    logging.CRITICAL: "ERROR",
}
# Libraries that write their own log records. Their normal events are too noisy.
QUIET_LIBRARY_LOGGERS = ("websockets", "asyncio")

_logger = logging.getLogger(LOGGER_NAME)


class JsonLineHandler(logging.Handler):
    def __init__(self, service, stream):
        super().__init__()
        self._service = service
        self._stream = stream

    def emit(self, record):
        line = {
            "time": datetime.fromtimestamp(record.created, timezone.utc).isoformat(timespec="microseconds"),
            "level": LEVEL_NAMES.get(record.levelno, record.levelname),
            "msg": record.getMessage(),
            "service": self._service,
        }
        line.update(getattr(record, FIELDS_ATTRIBUTE, {}))
        if record.exc_info:
            line["error"] = self.format_exception(record)
        try:
            self._stream.write(json.dumps(line, separators=(",", ":"), default=str) + "\n")
            self._stream.flush()
        except (OSError, ValueError):
            self.handleError(record)

    @staticmethod
    def format_exception(record):
        return "".join(logging.Formatter().formatException(record.exc_info).splitlines())


def setup(service, level, stream=None):
    """Make a JSON logger. Raise ValueError for an unknown level."""
    if level.lower() not in LEVELS:
        raise ValueError(f"log level {level!r} must be one of {', '.join(LEVELS)}")
    handler = JsonLineHandler(service, stream or sys.stderr)
    root = logging.getLogger()
    root.handlers[:] = [handler]
    root.setLevel(LEVELS[level.lower()])
    for name in QUIET_LIBRARY_LOGGERS:
        logging.getLogger(name).setLevel(max(root.level, logging.WARNING))


def _log(level, message, fields):
    if _logger.isEnabledFor(level):
        _logger.log(level, message, extra={FIELDS_ATTRIBUTE: fields})


def debug(message, **fields):
    _log(logging.DEBUG, message, fields)


def info(message, **fields):
    _log(logging.INFO, message, fields)


def warn(message, **fields):
    _log(logging.WARNING, message, fields)


def error(message, **fields):
    _log(logging.ERROR, message, fields)


class Limiter:
    """Lets a hot path log a repeated problem without slowing down or filling the disk.

    It passes MAX_LOGS_PER_WINDOW lines each second. The next line that passes tells how many it dropped.
    """

    def __init__(self):
        self._window_start = float("-inf")
        self._used = 0
        self._suppressed = 0

    def warn(self, message, **fields):
        suppressed = self._take()
        if suppressed is None:
            return
        if suppressed:
            fields["suppressed_since_last_log"] = suppressed
        warn(message, **fields)

    def _take(self):
        now = time.monotonic()
        if now - self._window_start >= LOG_WINDOW_S:
            self._window_start = now
            self._used = 0
        if self._used >= MAX_LOGS_PER_WINDOW:
            self._suppressed += 1
            return None
        self._used += 1
        suppressed, self._suppressed = self._suppressed, 0
        return suppressed
