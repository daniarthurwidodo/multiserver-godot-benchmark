"""Finds the shared protocol files. They sit in `protocol/` at the repository root."""

import json
from pathlib import Path

PROTOCOL_DIR = Path(__file__).resolve().parents[3] / "protocol"


def load_constants():
    return json.loads((PROTOCOL_DIR / "constants.json").read_text())


def load_vectors():
    return json.loads((PROTOCOL_DIR / "vectors" / "packets.json").read_text())
