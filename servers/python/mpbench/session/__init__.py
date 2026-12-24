"""Owns player sessions. It checks every packet before a game sees it."""

from mpbench.session.manager import IDLE_TIMEOUT_NS, MAX_SESSIONS, Manager

__all__ = ["IDLE_TIMEOUT_NS", "MAX_SESSIONS", "Manager"]
