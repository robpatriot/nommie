#!/usr/bin/env python3
"""Lines up the records of one rolling update (watch/rolling) and prints
the measurements of question 3.

    python3 -I analyse.py OUTDIR

Sources: events.log (docker events: kill and die of each backend task),
backend.log (the server's request lines, each named by its task),
stream.log (WatchUser seen by Chromium) and unary.log (GetMe every 100 ms).

The browser and the loop run on this machine's clock and Docker on its
own; the offset between them is estimated from the unary calls, each of
which is in both records under its trace id.
"""
import json
import re
import statistics
import sys
from datetime import datetime
from pathlib import Path

out = Path(sys.argv[1])


def iso_ms(text):
    # Go prints up to nine fractional digits; fromisoformat takes six.
    text = re.sub(r"(\.\d{6})\d*", r"\1", text.rstrip("Z")) + "+00:00"
    return datetime.fromisoformat(text).timestamp() * 1000


# docker events
told, died = {}, {}
for line in (out / "events.log").read_text().splitlines():
    nano, action, task, signal, code = line.split(" ", 4)
    ms = int(nano) / 1e6
    if action == "kill" and signal == "signal=15":
        told.setdefault(task, ms)
    elif action == "die":
        died[task] = (ms, code.removeprefix("exit="))

# server request lines
requests = []
for line in (out / "backend.log").read_text().splitlines():
    m = re.match(r"spike_backend\.\d+\.(\w+)@\S+\s*\| (\{.*\})$", line)
    if not m:
        continue
    rec = json.loads(m.group(2))
    if rec.get("msg") != "request":
        continue
    end = iso_ms(rec["time"])
    requests.append({
        "task": m.group(1), "trace": rec.get("trace_id"), "path": rec["path"],
        "status": rec["status"], "start": end - rec["duration_ms"], "end": end,
    })
by_trace = {r["trace"]: r for r in requests}

# unary loop
unary = []
for line in (out / "unary.log").read_text().splitlines():
    ms, trace, status = line.split()
    unary.append((int(ms), trace, status))
offsets = [by_trace[t]["start"] - ms for ms, t, _ in unary if t in by_trace]
offset = statistics.median(offsets) if offsets else 0.0


def local(ms):
    """A Docker-side time on the local clock."""
    return ms - offset


# streams
streams = {}
for line in (out / "stream.log").read_text().splitlines():
    ms, _, n, what = line.split(" ", 3)
    n = n.lstrip('#')
    s = streams.setdefault(n, {"n": n})
    ms = int(ms)
    if what == "start":
        s["start"] = ms
    elif what.startswith("status"):
        parts = what.split()
        s["status"], s["trace"] = parts[1], parts[3]
    elif what.startswith("first-bytes"):
        s["bytes"] = ms
    else:
        s["end"], s["how"] = ms, what
for s in streams.values():
    r = by_trace.get(s.get("trace"))
    s["task"] = r["task"] if r else None
    s["working"] = s.get("status") == "200" and "bytes" in s

deploy = (out / "deploy.log").read_text().splitlines()
d0 = int(deploy[0].split()[0])
d1 = int(deploy[-1].split()[0])


def rel(ms):
    return f"{(ms - d0) / 1000:+7.2f}s"


short = lambda t: (t or "?")[:6]
print(f"run: {(out / 'run.txt').read_text().strip()}")
print(f"clock offset docker-local {offset:+.0f} ms (from {len(offsets)} calls, "
      f"spread {min(offsets) - offset:+.0f}..{max(offsets) - offset:+.0f} ms)" if offsets else "no offset")
print(f"deploy {rel(d0)} .. {rel(d1)}   (times relative to the deploy's start)")

print("\ntasks told to stop:")
for task, ms in sorted(told.items(), key=lambda kv: kv[1]):
    die = died.get(task)
    exit_text = f"exited {(die[0] - ms) / 1000:.2f}s later, code {die[1]}" if die else "no exit seen"
    print(f"  {short(task)} SIGTERM at {rel(local(ms))}; {exit_text}")

print("\nstreams:")
for s in streams.values():
    print(f"  #{s['n']:>3} task {short(s['task'])} start {rel(s['start'])}"
          f" status {s.get('status', '-')}"
          f" bytes {rel(s['bytes']) if 'bytes' in s else '   none '}"
          f" end {rel(s['end']) + ' ' + s['how'] if 'end' in s else 'open'}")

gaps = []
print("\neach killed task's streams:")
for task, kill in sorted(told.items(), key=lambda kv: kv[1]):
    kill = local(kill)
    for s in streams.values():
        # A stream whose request line is missing is counted against any
        # SIGTERM it was open across, and marked as unmatched.
        if s["task"] not in (task, None) or s["start"] > kill or s.get("end", 1e20) < kill - 1:
            continue
        if s["task"] is None and s.get("end", 1e20) > kill + 2000:
            continue
        end = s.get("end")
        nxt = next((t for t in sorted(streams.values(), key=lambda t: t["start"])
                    if t["start"] >= (end or 0) and t["working"]), None)
        gap = (nxt["bytes"] - end) / 1000 if nxt and end else None
        gaps.append(gap)
        print(f"  #{s['n']} on {short(task)}{'' if s['task'] else ' (unmatched)'} ended {((end or 0) - kill) / 1000:+.2f}s after SIGTERM;"
              f" working again {gap if gap is None else f'{gap:.2f}'}s later on"
              f" #{nxt['n'] if nxt else '-'} task {short(nxt['task']) if nxt else '-'}")
        between = [t for t in streams.values() if end and end <= t["start"] < (nxt or {"start": 1e20})["start"]]
        for t in between:
            print(f"     in between #{t['n']}: status {t.get('status', '-')} {t.get('how', '')} on {short(t['task'])}")

counts = {}
for _, _, status in unary:
    counts[status] = counts.get(status, 0) + 1
failed = [(ms, t, st) for ms, t, st in unary if st != "401"]
print(f"\nunary calls: {len(unary)}; by status {counts}")
for ms, t, st in failed:
    task = by_trace.get(t, {}).get("task")
    print(f"  failed {rel(ms)} status {st} task {short(task)}")

late = []
for r in requests:
    kill = told.get(r["task"])
    if kill and r["start"] > kill:
        late.append(r)
print(f"\nrequests that reached a task after its SIGTERM: {len(late)}")
for r in late:
    print(f"  {short(r['task'])} {r['path'].rsplit('/', 1)[-1]} status {r['status']}"
          f" started {(r['start'] - told[r['task']]) / 1000:+.2f}s after SIGTERM")

ok_unary = not failed
ok_streams = bool(gaps) and all(g is not None and g <= 2 for g in gaps)
print(f"\nverdict for this run: unary {'ok' if ok_unary else 'FAILED'},"
      f" streams {'ok' if ok_streams else 'NOT within 2s'}")
