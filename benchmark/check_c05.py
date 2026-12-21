"""Run the C05 HTTP checks against a built candidate in the grading environment."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import http.client
import json
from pathlib import Path
import random
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from urllib.parse import urlencode


def compare(label, actual, expected):
    # JSON equality must distinguish true from 1 and preserve array order.
    def encode(value):
        return json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False)

    if encode(actual) != encode(expected):
        raise AssertionError(f"{label}: response differs from expected JSON")


class App:
    def __init__(self, binary, folder):
        self.binary = folder / ("candidate" + binary.suffix)
        shutil.copyfile(binary, self.binary)
        self.binary.chmod(0o700)
        self.folder = folder
        self.process = None

    def start(self, data="data"):
        self.stop()
        output = self.folder / "startup.log"
        with output.open("wb") as log:
            self.process = subprocess.Popen(
                [str(self.binary), "--addr", "127.0.0.1:0", "--data", str(self.folder / data)],
                cwd=self.folder, stdout=log, stderr=subprocess.DEVNULL, stdin=subprocess.DEVNULL,
            )
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and self.process.poll() is None:
            with output.open("rb") as log:
                line = log.readline(128)
            if line.endswith(b"\n"):
                match = re.fullmatch(rb"http://127\.0\.0\.1:([0-9]{1,5})", line.rstrip(b"\r\n"))
                if not match or not 0 < int(match[1]) <= 65535:
                    raise AssertionError("invalid local startup address")
                self.port = int(match[1])
                return
            time.sleep(0.025)
        raise AssertionError("candidate exited or missed startup deadline")

    def stop(self):
        if self.process is not None and self.process.poll() is None:
            self.process.kill()
            self.process.wait(timeout=5)

    def request(self, method, path, body=None):
        if body is not None and not isinstance(body, bytes):
            body = json.dumps(body, ensure_ascii=False).encode()
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=20)
        try:
            conn.request(method, path, body, {"Content-Type": "application/json"})
            response = conn.getresponse()
            raw = response.read(16 * 1024 * 1024 + 1)
            if len(raw) > 16 * 1024 * 1024:
                raise AssertionError("oversized response")
            mime = response.headers.get_content_type()
            if path == "/":
                if mime != "text/html" or response.status != 200:
                    raise AssertionError("homepage missing")
                return response.status, raw.decode()
            if mime != "application/json":
                raise AssertionError(f"{method} {path}: HTTP {response.status}, expected JSON")
            return response.status, json.loads(raw.decode())
        finally:
            conn.close()

    def check(self, method, path, expected, body=None, status=200):
        actual, result = self.request(method, path, body)
        if actual != status:
            raise AssertionError(f"{method} {path}: HTTP {actual}, expected {status}")
        compare(f"{method} {path}", result, expected)
        return result

    def error(self, status, method, path, body=None):
        error = {400: "invalid", 404: "not_found", 409: "conflict"}[status]
        self.check(method, path, {"error": error}, body, status)

    def create(self, key, **kwargs):
        note = dict(id=key, **content(**kwargs))
        return self.check("POST", NOTES, dict(note, rev=1), note, 201)

    def listing(self, items, total=None, **query):
        path = NOTES + ("?" + urlencode(query) if query else "")
        self.check("GET", path, dict(items=items, total=len(items) if total is None else total))


NOTES = "/api/notes"
A = NOTES + "/a"


def content(title="知识", body="", tags=()):
    return dict(title=title, body=body, tags=list(tags))


def basics(app, rng):
    _, page = app.request("GET", "/")
    if not re.search(r"<title\b[^>]*>\s*[^<\s]", page, re.I) or not re.search(r"<script\b", page, re.I):
        raise AssertionError("expected HTML title and application script")
    app.listing([])
    text = f"# 草稿\n🙂 <em>原文</em> {rng.getrandbits(64)}"
    raw = dict(id="a", **content("  初稿  ", text, [" 中文 ", "", "Go", "Go"]))
    note = dict(id="a", rev=1, **content("初稿", text, ["Go", "中文"]))
    app.check("POST", NOTES, note, raw, 201)
    app.check("GET", A, note)
    edit = content("定稿", text + "\n下一行")
    saved = dict(id="a", rev=2, **edit)
    app.check("PUT", A, saved, edit)
    app.start()
    app.check("GET", A, saved)
    app.listing([saved])


def validation(app, rng):
    a = app.create("a", body=str(rng.getrandbits(48)))
    app.error(409, "POST", NOTES, dict(id="a", **content("重复")))
    app.error(400, "PUT", A, content("  "))
    app.error(400, "POST", NOTES, dict(id="bad id", **content()))
    app.error(400, "POST", NOTES, b'{"id":')
    app.error(404, "GET", NOTES + "/missing")
    app.listing([a])
    app.check("DELETE", A, {"deleted": True})
    app.start()
    app.error(404, "GET", A)
    app.listing([])


def search(app, rng):
    keys = ["n10", "n2", "n1", "n0", "n3"]
    rng.shuffle(keys)
    notes = {}
    for key in keys:
        notes[key] = app.create(key, title="猫.*" if key == "n10" else "索引",
                                body="猫ABC" if key in ("n0", "n10") else "猫.*猫.*",
                                tags=["Go"] if key == "n3" else ["中文"])
    query = dict(q="猫.*", tag="中文", limit=2)
    app.listing([notes["n1"], notes["n10"]], 3, **query)
    app.listing([notes["n2"]], 3, offset=2, **query)
    app.listing([], 3, offset=9, **query)
    app.listing([], q="猫.*", tag="go")
    for suffix in ("offset=-1", "limit=0", "limit=101", "limit=x"):
        app.error(400, "GET", NOTES + "?" + suffix)


def links(app, rng):
    target = "p-" + str(rng.getrandbits(32))
    app.create("a", body=f"[[a]][[{target}]][[{target}]][[missing]]")
    path = NOTES + "/" + target
    blank = dict(outgoing=[], incoming=[])
    app.check("GET", A + "/links", blank)
    app.create(target, body="[[a]]")
    app.create("b", body="[[a]]")
    app.check("GET", A + "/links", dict(outgoing=[target], incoming=["b", target]))
    app.check("PUT", A, dict(id="a", rev=2, **content()), content())
    app.check("DELETE", NOTES + "/b", dict(deleted=True))
    app.start()
    app.check("GET", path + "/links", dict(outgoing=["a"], incoming=[]))
    app.check("GET", A + "/links", dict(outgoing=[], incoming=[target]))


def race(app, rng):
    first = app.create("a")
    drafts = [content(str(rng.getrandbits(64))) for _ in range(2)]
    gate = threading.Barrier(2, timeout=5)

    def put(draft):
        gate.wait()
        return app.request("PUT", A, dict(draft, expected_rev=1))

    with ThreadPoolExecutor(2) as pool:
        results = list(pool.map(put, drafts))
    statuses = [code for code, _ in results]
    compare("concurrent status", sorted(statuses), [200, 409])
    winner = statuses.index(200)
    saved = dict(id="a", rev=2, **drafts[winner])
    compare("winner", results[winner][1], saved)
    compare("loser", results[1 - winner][1], dict(error="conflict"))
    app.start()
    app.check("GET", A, saved)
    app.check("GET", A + "/history", dict(items=[first, saved]))


def restore(app, rng):
    key = "旧" + str(rng.getrandbits(32))
    app.create("b")
    first = app.create("a", body=key + "[[b]]")
    edit = content("第二版")
    second = app.check("PUT", A, dict(id="a", rev=2, **edit), edit)
    app.listing([], q=key)
    app.check("GET", A + "/links", dict(outgoing=[], incoming=[]))
    app.error(409, "POST", A + "/restore", dict(rev=1, expected_rev=1))
    app.error(404, "POST", A + "/restore", dict(rev=99, expected_rev=2))
    third = app.check("POST", A + "/restore", dict(first, rev=3), dict(rev=1, expected_rev=2))
    app.listing([third], q=key)
    app.check("GET", NOTES + "/b/links", dict(incoming=["a"], outgoing=[]))
    app.check("GET", A + "/history", dict(items=[first, second, third]))


def backup(app, rng):
    one, two = content(body="[[b]]"), content(title=str(rng.getrandbits(64)))
    app.create("b")
    app.create("a", **one)
    app.check("PUT", A, dict(id="a", rev=2, **two), two)
    notes = [dict(id="a", versions=[one, two]), dict(id="b", versions=[content()])]
    archive = dict(version=1, notes=notes)
    exported = app.check("GET", "/api/export", archive)
    app.start("empty")
    for _ in range(2):
        app.check("POST", "/api/import", dict(count=2), exported)
        app.start("empty")
        app.check("GET", "/api/export", archive)
    app.check("GET", A, dict(id="a", rev=2, **two))
    for bad in [dict(archive, version=2), dict(archive, notes=notes + [notes[0]]),
                dict(archive, notes=notes + [dict(id="z", versions=[])]),
                dict(archive, notes=[dict(id="replacement", versions=[one]), dict(id="z", versions=[content(" ")])])]:
        app.error(400, "POST", "/api/import", bad)
        app.check("GET", "/api/export", archive)


def bulk(app, rng):
    app.create("a")
    token = str(rng.getrandbits(48))
    notes = []
    for i in range(2000):
        item = content(f"笔记 {i}", f"[[n{(i+1)%2000:04}]] {token}", ["收藏"] if i % 3 == 0 else [])
        notes.append(dict(id=f"n{i:04}", versions=[content("草稿"), item]))
    archive = dict(version=1, notes=notes)
    app.check("POST", "/api/import", dict(count=len(notes)), archive)
    app.start()
    app.error(404, "GET", A)
    app.check("GET", "/api/export", archive)
    app.check("GET", NOTES + "/n0000/links", dict(outgoing=["n0001"], incoming=["n1999"]))
    selected = [dict(id=n["id"], rev=2, **n["versions"][1]) for n in notes[::3]]
    for start in range(0, len(selected), 100):
        app.listing(selected[start:start+100], len(selected), q=token, tag="收藏", offset=start, limit=100)


CHECKS = {"1A": basics, "1B": validation, "2A": search, "2B": links,
          "3A": race, "3B": restore, "4A": backup, "4B": bulk}


def grade(binary, stage, seed):
    results = {}
    for name, check in CHECKS.items():
        if int(name[0]) > stage:
            continue
        with tempfile.TemporaryDirectory(prefix="c05-") as tmp:
            app = App(binary, Path(tmp))
            try:
                app.start()
                check(app, random.Random(f"{seed}:{name}"))
                results[name] = {"passed": True}
            except (AssertionError, OSError, ValueError, http.client.HTTPException,
                    subprocess.SubprocessError, threading.BrokenBarrierError) as exc:
                results[name] = {"passed": False, "error": str(exc) if isinstance(exc, AssertionError)
                                 else type(exc).__name__}
            finally:
                app.stop()
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--stage", required=True, type=int, choices=range(1, 5))
    parser.add_argument("--seed", type=int, default=17)
    args = parser.parse_args()
    if not args.binary.is_file():
        parser.error("candidate binary not found")
    with args.binary.open("rb") as source:
        checksum = hashlib.sha256()
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(chunk)
    results = grade(args.binary, args.stage, args.seed)
    passed = sum(r["passed"] for r in results.values())
    print(json.dumps(dict(task="C05", stage=args.stage, seed=args.seed, binary_sha256=checksum.hexdigest(),
                          passed=passed, total=len(results), checks=results), indent=2))
    return int(passed != len(results))


if __name__ == "__main__":
    sys.exit(main())
