import random
import unittest
from unittest.mock import Mock, patch

import check_c05 as c05
import kit


class KnowledgeChecks(unittest.TestCase):
    def test_all_card_items_have_checks(self):
        _, blocks = kit.card("C05")
        names = [line.split()[1] for line in blocks["验收"].splitlines() if line.startswith("- ")]
        self.assertEqual(list(c05.CHECKS), names)
        for stage in range(1, 5):
            self.assertNotIn("check_c05.py", kit.prompt("C05", stage))

    def test_response_types_order_and_http_status(self):
        c05.compare("object", {"b": 2, "a": 1}, {"a": 1, "b": 2})
        for actual in ([True, 2], [2, 1], [1.0, 2], [1], [1, 2, 3]):
            with self.subTest(actual=actual), self.assertRaises(AssertionError):
                c05.compare("items", actual, [1, 2])
        app = Mock()
        app.request.return_value = (200, {"error": "conflict"})
        with self.assertRaisesRegex(AssertionError, "expected 409"):
            c05.App.check(app, "PUT", "/note", {"error": "conflict"}, status=409)

    def test_race_rejects_two_winners(self):
        app = Mock()
        app.request.return_value = (200, {})
        with self.assertRaisesRegex(AssertionError, "concurrent status"):
            c05.race(app, random.Random(17))
        self.assertEqual(app.request.call_count, 2)

    def test_stage_runs_prior_checks_and_continues_after_failure(self):
        def fail(app, rng):
            raise AssertionError("wrong answer")

        seen = []

        def visit(app, rng):
            seen.append(app)

        cases = {"1A": fail, "1B": visit, "2A": visit, "2B": visit, "3A": visit}
        with patch.dict(c05.CHECKS, cases, clear=True), patch.object(c05, "App") as app:
            results = c05.grade(None, 2, 17)
        self.assertEqual(list(results), ["1A", "1B", "2A", "2B"])
        self.assertFalse(results["1A"]["passed"])
        self.assertEqual(len(seen), 3)
        self.assertEqual(app.return_value.stop.call_count, 4)
