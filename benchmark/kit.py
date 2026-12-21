"""Offline prompt extraction and local fixtures for the Lite Harness benchmark."""

import argparse
import json
from pathlib import Path
import random
import re
import sys
import tempfile

HERE = Path(__file__).resolve().parent
TASKS = [f"C{i:02}" for i in range(1, 7)]
STAGES = [f"第 {i} 轮" for i in range(1, 5)]
RULES = (
    "直接在当前隔离工作区完成本轮可运行的交付，后续每轮保留此前要求，"
    "除非新需求明确替换。题面范围内的设计决策已授权自行确定并记录。"
    "离线工作，不添加第三方依赖，不改已有测试或验收环境，不提交 Git 变更。"
    "新增回归测试并更新使用文档。结束时报告改动、验证结果和未验证项。"
)


def card(task):
    text = (HERE / f"{task}.md").read_text(encoding="utf-8")
    title, *sections = re.split(r"^## ", text, flags=re.MULTILINE)
    parts = [s.strip().partition("\n") for s in sections]
    labels = [key for key, _, _ in parts]
    if (not title.startswith(f"# {task} ") or labels != ["范围", *STAGES, "验收"]
            or any(not body.strip() for _, _, body in parts)):
        raise ValueError(f"{task} 题卡结构不完整")
    blocks = {key: body.strip() for key, _, body in parts}
    items = re.findall(r"^- (\d+[A-Z]) ", blocks["验收"], re.MULTILINE)
    if items != [f"{i}{letter}" for i in range(1, 5) for letter in "AB"]:
        raise ValueError(f"{task} 验收项不完整或顺序错误")
    return title.strip(), blocks


def prompt(task, stage):
    title, blocks = card(task)
    heading = STAGES[stage - 1]
    return "\n\n".join((title, RULES, blocks["范围"], heading, blocks[heading]))


def facts(folder, count, seed, size):
    """Emit session.append inputs. The server assigns seq and history identity."""
    with (folder / "facts.jsonl").open("x", encoding="utf-8", newline="\n") as out:
        for i in range(count):
            marker = f"msg-{seed}-{i:08d} 中文 "
            padding = size - len(marker.encode("utf-8"))
            row = {
                "type": "message",
                "role": "user" if i % 2 == 0 else "assistant",
                "text_content": marker + "x" * padding,
                "timestamp": 1700000000000 + i // 2,
            }
            out.write(json.dumps(row, ensure_ascii=False) + "\n")


def ledger(folder, count, seed):
    """Construct expected totals before shuffling or replaying any events."""
    rng = random.Random(seed)
    totals = {}
    with (folder / "events.jsonl").open("x", encoding="utf-8", newline="\n") as out:
        for start in range(0, count, 10000):
            events = []
            for base in range(start, min(start + 10000, count), 10):
                n = min(10, count - base)
                posts = []
                for i in range(min(7, n)):
                    account = f"a{rng.randrange(1000):04d}"
                    currency = rng.choice(("CNY", "EUR", "USD"))
                    amount = rng.choice((-1, 1)) * rng.randint(1, 100000)
                    posts.append(dict(id=f"p{base+i}", op="post", account=account,
                                      currency=currency, amount=amount))
                cancelled = rng.sample(range(len(posts)), min(2, n - len(posts)))
                for i, post in enumerate(posts):
                    key = post["account"], post["currency"]
                    row = totals.setdefault(key, dict(account=key[0], currency=key[1],
                                                      balance=0, count=0))
                    if i not in cancelled:
                        row["balance"] += post["amount"]
                        row["count"] += 1
                events.extend(posts)
                events.extend(dict(id=f"r{base+i}", op="reverse", ref=posts[i]["id"])
                              for i in cancelled)
                if n == 10:
                    events.append(rng.choice(events[-9:]))
            rng.shuffle(events)
            for event in events:
                out.write(json.dumps(event, separators=(",", ":")) + "\n")
    with (folder / "expected.json").open("x", encoding="utf-8", newline="\n") as out:
        json.dump([totals[key] for key in sorted(totals)], out, indent=2)
        out.write("\n")


def main():
    sys.stdout.reconfigure(encoding="utf-8", newline="\n")
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("check")
    show = commands.add_parser("prompt")
    show.add_argument("task", choices=TASKS)
    show.add_argument("stage", type=int, choices=range(1, 5))
    for name in ("facts", "ledger"):
        generate = commands.add_parser(name, help="legacy ledger fixtures" if name == "ledger" else "S01 session facts")
        generate.add_argument("--count", type=int, required=True)
        generate.add_argument("--seed", type=int, required=True)
        if name == "facts":
            generate.add_argument("--size", type=int, required=True)
    args = parser.parse_args()
    if args.command == "check":
        for task in TASKS:
            card(task)
        print(f"{len(TASKS)} tasks, {4*len(TASKS)} prompts, {8*len(TASKS)} checks")
    elif args.command == "prompt":
        print(prompt(args.task, args.stage))
    else:
        if not 1 <= args.count <= 1000000 or not 0 <= args.seed < 2**32:
            parser.error("count must be 1..1000000 and seed must be uint32")
        if args.command == "facts" and not (
                64 <= args.size <= 3 * 1024**2 and args.count * args.size <= 1024**3):
            parser.error("size must be 64 B..3 MiB and total text at most 1 GiB")
        root = HERE.parent / ".tmp-e2e" / "benchmark"
        root.mkdir(parents=True, exist_ok=True)
        folder = Path(tempfile.mkdtemp(dir=root, prefix=f"{args.command}-{args.seed}-"))
        print(folder, flush=True)
        if args.command == "facts":
            facts(folder, args.count, args.seed, args.size)
        else:
            ledger(folder, args.count, args.seed)


if __name__ == "__main__":
    main()
