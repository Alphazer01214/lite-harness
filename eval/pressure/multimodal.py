"""Bounded multimodal workload for the local dist server. Requires Pillow, requests and psutil."""
import base64
import collections
import csv
import io
import json
import math
import random
import statistics
import sys
import threading
import time
import uuid
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import psutil
import requests
from PIL import Image, ImageDraw, ImageFont

BASE = "http://127.0.0.1:2333/bridge/"
WORKSPACE = r"E:\tmp"
OUT = None
SEED = 12142217
MODEL = "deepseek-v4.1-flash"
MIB = 1024**2
stop = threading.Event()
phase = "idle"


def save(path, data):
    (OUT / path).write_text(json.dumps(data, indent=2, ensure_ascii=False), encoding="utf-8")


def frame(cap, method, payload):
    return dict(version=1, type="req", id="mm-" + uuid.uuid4().hex,
                capability=cap, method=method, payload=payload)


def call(method, **payload):
    r = requests.post(BASE + "call", json=frame("session", method, payload), timeout=30)
    r.raise_for_status()
    response = json.loads(r.content.splitlines()[-1])
    if response.get("error_code"):
        raise ValueError(response["error_code"])
    return response.get("payload")


def sample(host):
    known = {}
    with (OUT / "monitor.csv").open("a", newline="") as f:
        writer = csv.writer(f)
        if f.tell() == 0:
            writer.writerow("epoch,phase,pid,name,rss_mib,cpu_cores,handles,threads,read_bytes,write_bytes".split(","))
        while not stop.is_set():
            start = time.time()
            rss = 0
            if not host.is_running():
                (OUT / "halt").write_text("host exited")
                break
            for proc in [host, *host.children(recursive=True)]:
                try:
                    p = known.setdefault(proc.pid, proc)
                    with p.oneshot():
                        mem = p.memory_info().rss / MIB
                        handles = p.num_handles()
                        counters = p.io_counters()
                        writer.writerow([round(start, 3), phase, p.pid, p.name(), round(mem, 2),
                                         p.cpu_percent() / 100, handles, p.num_threads(),
                                         counters.read_bytes, counters.write_bytes])
                        rss += mem
                        if handles > 5000:
                            (OUT / "halt").write_text("handles")
                except (psutil.NoSuchProcess, psutil.AccessDenied):
                    pass
            f.flush()
            if rss > 1536:
                (OUT / "halt").write_text("tree RSS > 1536 MiB")
            if psutil.disk_usage(WORKSPACE).free < 10 * 1024**3:
                (OUT / "halt").write_text("disk space < 10 GiB")
            stop.wait(max(0, start + 1 - time.time()))


def images(seed, width, count):
    rng = random.Random(seed)
    codes, files = [], []
    for i in range(count):
        # Random pixels stress transport while the central code has a known answer.
        im = Image.frombytes("RGB", (width, width), rng.randbytes(width * width * 3))
        draw = ImageDraw.Draw(im)
        mid = width // 2
        draw.rectangle((width // 8, mid - width // 8, 7 * width // 8, mid + width // 8), fill="white")
        code = str(rng.randint(1000, 9999))
        draw.text((mid, mid), code, font=ImageFont.truetype("arialbd.ttf", width // 5),
                  fill="black", anchor="mm")
        buf = io.BytesIO()
        im.save(buf, "PNG", compress_level=1)
        assert buf.tell() <= 5 * MIB
        files.append(dict(name=f"test-{i}.png", mime="image/png",
                          data=base64.b64encode(buf.getvalue()).decode()))
        codes.append(code)
    return files, codes


def trial(item):
    row, files = item
    sid = row["session"]
    payload = dict(workspace=WORKSPACE, session_id=sid, model=MODEL,
                   user_input="按图片顺序读出白色区域内的四位数字，仅回复数字，用空格分隔。不要调用工具，不要操作文件。",
                   request_id=str(uuid.uuid4()), compact_result=True, files=files)
    job = frame("loop", "turn", payload)
    row["call"] = job["id"]
    start = time.perf_counter()
    ms = lambda: round((time.perf_counter() - start) * 1000, 1)
    row["started"] = time.time()
    try:
        r = requests.post(BASE + "calls", json=job, timeout=30)
        r.raise_for_status()
        row["accepted_ms"] = ms()
        result, seq, text = None, 0, ""
        with requests.get(BASE + "calls/" + job["id"], stream=True, timeout=120) as stream:
            stream.raise_for_status()
            for line in stream.iter_lines(chunk_size=16384):
                if not line:
                    continue
                x = json.loads(line)
                if x["type"] == "event":
                    if x["seq"] != seq + 1:
                        row["event_gap"] = True
                    seq = x["seq"]
                    e = x["event"]
                    d = e.get("payload") or {}
                    if e["method"] == "chunk" and d.get("delta"):
                        row.setdefault("first_chunk_ms", ms())
                        if d.get("channel") == "content":
                            row.setdefault("first_content_ms", ms())
                            text += d["delta"]
                if x["type"] == "result":
                    result = x.get("response") or {}
                    break
        row.update(total_ms=ms(), events=seq, output=text[:80],
                   correct=text.split() == row["codes"])
        if not result or result.get("error_code"):
            row["error"] = (result or {}).get("error_code", "no response")
            row["rate_limit"] = "429" in str(result)
        info = call("info", session_id=sid)
        row.update(facts=info.get("fact_count"), messages=info.get("message_count"),
                   tokens=(info.get("session_usage") or {}).get("total_tokens"))
        path = Path("dist/plugins/session/sessions") / (sid + ".jsonl")
        with path.open("rb") as f:
            entries = [json.loads(line) for line in f]
            row["disk_bytes"] = f.tell()
        facts = [entry for entry in entries if entry.get("seq")]
        row["intact"] = (len(facts) == row["facts"] and facts[-1]["type"] == "turn_end"
                         and [e["seq"] for e in facts] == list(range(1, len(facts)+1))
                         and [a["data"] for e in facts if e.get("role") == "user"
                              for a in e.get("files", [])] == [a["data"] for a in files])
    except Exception as exc:
        row["error"] = str(exc)[:160]
    print(json.dumps(row), flush=True)
    return row


def run():
    global phase
    host, = [p for p in psutil.process_iter(["name"]) if p.info["name"] == "lite-harness-server.exe"
             and Path(p.exe()).resolve() == Path("dist/lite-harness-server.exe").resolve()]
    monitor = threading.Thread(target=sample, args=(host,), daemon=True)
    monitor.start()
    time.sleep(6)
    manifest = OUT / "fixtures.json"
    rows = json.loads(manifest.read_text(encoding="utf-8")) if manifest.exists() else []
    for stage, size, count, n in [
            ("base1", 512, 1, 1), ("base2", 512, 1, 1), ("base3", 512, 1, 1),
            ("parallel4", 512, 1, 4), ("parallel8", 512, 1, 8),
            ("pair4", 512, 2, 4), ("large1", 1380, 1, 1), ("large4", 1380, 1, 4)]:
        prior = [r for r in rows if r["stage"] == stage]
        if prior:
            if len(prior) != n or not all(r.get("intact") for r in prior):
                raise ValueError("incomplete previous stage")
            continue
        if (OUT / "halt").exists() or not monitor.is_alive():
            break
        phase = "prepare"
        items = []
        for _ in range(n):
            seed = SEED + len(rows)
            files, codes = images(seed, size, count)
            title = f"MM-{OUT.name[-4:]}-{len(rows):02d}"
            sid = call("create", title=title, workspace=WORKSPACE, origin="agent")["session_id"]
            row = dict(stage=stage, seed=seed, session=sid, title=title, codes=codes, width=size,
                       bytes=sum(len(base64.b64decode(f["data"])) for f in files))
            items.append((row, files))
            rows.append(row)
            save("fixtures.json", rows)
        if (OUT / "halt").exists():
            break
        phase = stage
        with ThreadPoolExecutor(max_workers=n) as pool:
            wave = list(pool.map(trial, items))
        save("fixtures.json", rows)
        if any(not r.get("intact") or r.get("event_gap") for r in wave) or sum("error" in r for r in wave)/n > .1:
            (OUT / "halt").write_text("turn failure or incomplete history")
            break
        if n > 1 and max(r["total_ms"] for r in wave) > 5*max(r["total_ms"] for r in rows[:3]):
            (OUT / "halt").write_text("turn p95 > 5x baseline")
            break
        phase = "pause"
        time.sleep(3)
    phase = "cooldown"
    time.sleep(60)
    stop.set()
    monitor.join()


def summarize():
    rows = json.loads((OUT / "fixtures.json").read_text(encoding="utf-8"))
    samples = collections.defaultdict(list)
    with (OUT / "monitor.csv").open(newline="") as f:
        for r in csv.DictReader(f):
            samples[float(r["epoch"])].append(r)
    metrics = []
    for ts, group in samples.items():
        memory = collections.Counter()
        for proc in group:
            memory[proc["name"]] += float(proc["rss_mib"])
        metrics.append(dict(epoch=ts, phase=group[0]["phase"], rss=round(sum(memory.values()), 2),
                            chrome=round(memory["chrome.exe"], 2), host=memory["lite-harness-server.exe"],
                            cores=round(sum(float(p["cpu_cores"]) for p in group), 2),
                            handles=sum(int(p["handles"]) for p in group),
                            threads=sum(int(p["threads"]) for p in group)))
    def label(name):
        return "serial" if name.startswith("base") else name

    result = {}
    for group in dict.fromkeys(label(r["stage"]) for r in rows):
        trials = [r for r in rows if label(r["stage"]) == group]
        active = [m for m in metrics if label(m["phase"]) == group]
        entry = dict(n=len(trials), images=sum(len(r["codes"]) for r in trials),
                     errors=sum("error" in r for r in trials),
                     intact=sum(bool(r.get("intact")) for r in trials),
                     format_matches=sum(bool(r.get("correct")) for r in trials),
                     digit_matches=sum("".join(r.get("output", "").split()) == "".join(r["codes"]) for r in trials),
                     event_gaps=sum(bool(r.get("event_gap")) for r in trials),
                     tokens=sum(r.get("tokens") or 0 for r in trials))
        for key in ("accepted_ms", "first_chunk_ms", "first_content_ms", "total_ms"):
            values = sorted(r[key] for r in trials if key in r)
            if values:
                entry[key] = dict(mean=round(statistics.mean(values), 1),
                                  median=statistics.median(values), p95=values[math.ceil(.95 * len(values))-1])
        for key in ("rss", "host", "cores", "handles", "threads"):
            entry["peak_" + key] = max((m[key] for m in active), default=None)
        result[group] = entry
    save("summary.json", dict(model=MODEL, workspace=WORKSPACE, phases=result, samples=len(metrics),
                              halt=(OUT / "halt").read_text() if (OUT / "halt").exists() else None,
                              initial=metrics[0], peak=max(metrics, key=lambda m: m["rss"]),
                              cooldown_end=next((m for m in reversed(metrics) if m["phase"] == "cooldown"), None),
                              last=metrics[-1]))


if __name__ == "__main__":
    OUT = Path(sys.argv[1])
    OUT.mkdir(parents=True, exist_ok=True)
    if "--summary-only" not in sys.argv:
        run()
    summarize()
