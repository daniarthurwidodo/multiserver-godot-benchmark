"""AC21: a module imports only the modules that the PRD allows. The table is the one of servers/go/boundary."""

import ast
import unittest
from pathlib import Path

PACKAGE = "mpbench"
PACKAGE_DIR = Path(__file__).resolve().parents[1] / PACKAGE
SHARED_BASE = "protocol"

# Each module can import only the modules in its list, plus its own files and the shared base.
ALLOWED_MODULES = {
    "app": {"transport", "session", "matchmaking", "match", "games"},
    "transport": set(),
    "session": {"transport"},
    "matchmaking": {"session", "match"},
    "match": set(),
    "games": {"match"},
    SHARED_BASE: set(),
}


def imported_modules(source_path, module):
    """Return the modules of the package that the file imports. Resolve relative imports first."""
    tree = ast.parse(source_path.read_text(), filename=str(source_path))
    targets = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            targets.update(second_part(alias.name) for alias in node.names)
        elif isinstance(node, ast.ImportFrom):
            targets.update(modules_of_from_import(node, module))
    targets.discard(None)
    return targets


def second_part(dotted_name):
    """`mpbench.session.manager` gives `session`. A name outside the package gives None."""
    parts = dotted_name.split(".")
    if parts[0] != PACKAGE or len(parts) < 2:
        return None
    return parts[1]


def modules_of_from_import(node, module):
    if node.level:
        base = [PACKAGE, module] if node.level == 1 else [PACKAGE]
        dotted_name = ".".join(base + ([node.module] if node.module else []))
    else:
        dotted_name = node.module or ""
    if dotted_name == PACKAGE:
        return {alias.name for alias in node.names}
    return {second_part(dotted_name)}


class BoundaryTest(unittest.TestCase):
    def test_every_module_is_in_the_table(self):
        found = {path.name for path in PACKAGE_DIR.iterdir() if path.is_dir() and path.name != "__pycache__"}
        self.assertEqual(found, set(ALLOWED_MODULES))

    def test_modules_import_only_allowed_modules(self):
        for module, allowed in ALLOWED_MODULES.items():
            for source_path in (PACKAGE_DIR / module).rglob("*.py"):
                with self.subTest(file=str(source_path.relative_to(PACKAGE_DIR))):
                    forbidden = imported_modules(source_path, module) - allowed - {module}
                    forbidden -= {SHARED_BASE}
                    self.assertEqual(forbidden, set(), f"module {module!r} must not import {sorted(forbidden)}")

    def test_checker_finds_a_forbidden_import(self):
        samples = {
            "import mpbench.session.manager": {"session"},
            "from mpbench.games import Echo": {"games"},
            "from mpbench import games, match": {"games", "match"},
            "from ..games import Echo": {"games"},
            "from .helper import value": {"transport"},
            "import json": set(),
        }
        for line, expected in samples.items():
            with self.subTest(line=line):
                node = ast.parse(line).body[0]
                if isinstance(node, ast.Import):
                    found = {second_part(alias.name) for alias in node.names}
                else:
                    found = modules_of_from_import(node, "transport")
                self.assertEqual(found - {None}, expected)


if __name__ == "__main__":
    unittest.main()
