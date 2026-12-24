"""The settings of one server program. It imports no transport, so the launcher can use it."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Config:
    lang: str
    scenario: str
    udp_address: str
    ws_address: str
    metrics_path: str
    log_level: str = "info"
    processes: int = 1
