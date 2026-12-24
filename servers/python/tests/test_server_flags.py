import io
import json
import unittest

import server
from mpbench.protocol import applog


class MainFlagTest(unittest.TestCase):
    def run_main(self, arguments):
        output = io.StringIO()
        original_setup = applog.setup
        applog.setup = lambda service, level, stream=None: original_setup(service, level, output)
        try:
            return server.main(arguments), [json.loads(line) for line in output.getvalue().splitlines()]
        finally:
            applog.setup = original_setup

    def test_bad_processes_value_exits_one_with_one_error_line(self):
        for value in ("0", "65", "x", "2.5"):
            with self.subTest(value=value):
                code, lines = self.run_main(["-processes", value])
                self.assertEqual((code, [line["level"] for line in lines]), (1, ["ERROR"]))

    def test_unknown_flag_exits_one_with_one_error_line(self):
        code, lines = self.run_main(["-nope", "1"])
        self.assertEqual((code, [line["level"] for line in lines]), (1, ["ERROR"]))

    def test_bad_log_level_exits_one_with_one_error_line(self):
        code, lines = self.run_main(["-log-level", "loud"])
        self.assertEqual((code, [line["level"] for line in lines]), (1, ["ERROR"]))


if __name__ == "__main__":
    unittest.main()
