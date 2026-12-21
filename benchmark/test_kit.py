import json
from pathlib import Path
import tempfile
import unittest

import kit


class KitTests(unittest.TestCase):
    def test_each_prompt_contains_only_its_own_stage(self):
        for task in kit.TASKS:
            _, sections = kit.card(task)
            for i, stage in enumerate(kit.STAGES, 1):
                text = kit.prompt(task, i)
                for name, body in sections.items():
                    self.assertEqual(body in text, name in ("范围", stage), (task, stage, name))
                self.assertNotIn("- 1A ", text)

    def test_fact_size_and_identity(self):
        with tempfile.TemporaryDirectory() as tmp:
            kit.facts(Path(tmp), 100, 2**32 - 1, 64)
            lines = (Path(tmp) / "facts.jsonl").read_bytes().splitlines()
            rows = [json.loads(line) for line in lines]
            self.assertEqual(len(rows), 100)
            texts = {row["text_content"] for row in rows}
            self.assertEqual(len(texts), 100)
            self.assertTrue(all(len(s.encode("utf-8")) == 64 for s in texts))
            self.assertEqual({row["role"] for row in rows}, {"user", "assistant"})

    def test_ledger_against_replayed_input(self):
        for count in [*range(1, 11), 10009]:
            with self.subTest(count=count), tempfile.TemporaryDirectory() as tmp:
                folder = Path(tmp)
                kit.ledger(folder, count, 17)
                lines = (folder / "events.jsonl").read_bytes().splitlines()
                self.assertEqual(len(lines), count)
                unique = {}
                early_reverse = False
                for line in lines:
                    event = json.loads(line)
                    if event["op"] == "reverse" and event["ref"] not in unique:
                        early_reverse = True
                    self.assertEqual(unique.setdefault(event["id"], event), event)
                posts = {k: e for k, e in unique.items() if e["op"] == "post"}
                refs = [e["ref"] for e in unique.values() if e["op"] == "reverse"]
                self.assertEqual(len(refs), len(set(refs)))
                self.assertTrue(set(refs) <= posts.keys())
                self.assertEqual(len(lines) - len(unique), count // 10)
                if count > 10000:
                    self.assertTrue(early_reverse)
                totals = {}
                for e in posts.values():
                    key = (e["account"], e["currency"])
                    totals.setdefault(key, [0, 0])
                    totals[key][0] += e["amount"]
                    totals[key][1] += 1
                for ref in refs:
                    e = posts[ref]
                    row = totals[e["account"], e["currency"]]
                    row[0] -= e["amount"]
                    row[1] -= 1
                actual = [dict(account=a, currency=c, balance=b, count=n)
                          for (a, c), (b, n) in sorted(totals.items())]
                self.assertEqual(actual, json.loads((folder / "expected.json").read_bytes()))

    def test_same_seed_reproduces_files(self):
        with tempfile.TemporaryDirectory() as first, tempfile.TemporaryDirectory() as second:
            for folder in (Path(first), Path(second)):
                kit.ledger(folder, 101, 23)
                kit.facts(folder, 50, 23, 1024)
            for name in ("expected.json", "events.jsonl", "facts.jsonl"):
                self.assertEqual((Path(first) / name).read_bytes(), (Path(second) / name).read_bytes())


if __name__ == "__main__":
    unittest.main()
