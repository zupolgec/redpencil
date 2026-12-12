"""A stand-in for the redpencil native messaging host (docs/protocollo-host.md), launched by
Chromium in the extension tests. It answers the requests from a config file, records every
message it gets, and pushes outcomes the test drops in <folder>/.review/outcomes/ like the real one.
Config: "hello" replaces the answer to hello (an older or newer app), "crash" exits at once,
"send_outcome" pushes that status for the comments before answering send (a quick agent), "publish_outcome"
pushes done and live before answering publish, "publish_fail" lists folders whose publish fails,
"threads_by_folder" gives the threads of a folder, "slow" delays the answer to check and threads for a
folder by that many seconds (the other requests go on meanwhile).
Usage (from a wrapper Chromium runs): fake_host.py <state dir> <origin of the extension>"""
import base64, json, os, pathlib, struct, sys, threading, time

STATE = pathlib.Path(sys.argv[1])
CONFIG = json.loads((STATE / "config.json").read_text())
(STATE / "pid").write_text(str(os.getpid()))
if CONFIG.get("crash"):
    sys.exit(1)
lock = threading.Lock()
watched = []


def write(msg):
    data = json.dumps(msg).encode()
    with lock:
        sys.stdout.buffer.write(struct.pack("<I", len(data)) + data)
        sys.stdout.buffer.flush()


def record(msg):
    with (STATE / "received.jsonl").open("a") as f:
        f.write(json.dumps(msg) + "\n")


def answer(msg):
    t = msg.get("type")
    if t == "hello":
        return CONFIG.get("hello") or {"version": "0.3.0", "protocol": 1, "min": 1, "t3": True, "served": []}
    if t == "site":
        return {"folder": None, "thread": None, "page": None}
    if t == "suggest":
        r = {"folders": CONFIG.get("suggest", [])}
        if "projects" in CONFIG:  # the real host's T3 projects (older hosts send only folders)
            r["projects"] = CONFIG["projects"]
        return r
    if t == "check":
        p = pathlib.Path(msg["folder"]).expanduser()
        if not p.is_dir():
            raise ValueError("This folder doesn't exist")
        return {"folder": str(p.resolve()), "name": p.name}
    if t == "threads":
        return {"threads": CONFIG.get("threads_by_folder", {}).get(msg["folder"], CONFIG.get("threads", []))}
    if t == "send":
        if CONFIG.get("send_outcome"):  # the agent picks it up before t3 returns
            for c in msg["comments"]:
                write({"type": "outcome", "folder": msg["folder"], "id": c["id"], "status": CONFIG["send_outcome"], "reply": None})
            time.sleep(0.5)
        tid = msg["thread"] or "new%d" % (sum(1 for _ in open(STATE / "received.jsonl")))
        return {"thread": {"id": tid, "link": "https://t3.example/thread/" + tid}}
    if t == "publish":
        if msg["folder"] in CONFIG.get("publish_fail", []):
            raise ValueError("Could not ask your agent to publish. Is T3 Code running?")
        if CONFIG.get("publish_outcome"):
            for id in msg["ids"]:
                write({"type": "outcome", "folder": msg["folder"], "id": id, "status": "done", "reply": "Published", "live": True})
            time.sleep(0.5)
        return {"thread": {"id": msg["thread"]}}
    if t == "watch":
        watched[:] = msg["folders"]
        return {}
    raise ValueError("unknown request")


def watch():
    while True:
        for folder in list(watched):
            for f in sorted((pathlib.Path(folder) / ".review" / "outcomes").glob("*.json")):
                try:
                    o = json.loads(f.read_text())
                except ValueError:
                    continue
                f.unlink()
                push = {"type": "outcome", "folder": folder, "id": f.stem, "status": o["status"], "reply": o.get("reply")}
                if o["status"] == "done":
                    push["live"] = o.get("live", True) is not False
                if o.get("preview"):  # like the real host: the image as a data URL
                    data = (pathlib.Path(folder) / o["preview"]).read_bytes()
                    push["preview"] = "data:image/png;base64," + base64.b64encode(data).decode()
                write(push)
        time.sleep(0.2)


def reply(msg, delay=0):
    time.sleep(delay)
    try:
        write({"re": msg["id"], "ok": True, **answer(msg)})
    except Exception as e:  # noqa: BLE001
        write({"re": msg["id"], "ok": False, "error": str(e)})


threading.Thread(target=watch, daemon=True).start()
while True:
    head = sys.stdin.buffer.read(4)
    if len(head) < 4:
        break
    msg = json.loads(sys.stdin.buffer.read(struct.unpack("<I", head)[0]))
    record(msg)
    delay = CONFIG.get("slow", {}).get(msg.get("folder")) if msg.get("type") in ("check", "threads") else None
    if delay:
        threading.Thread(target=reply, args=(msg, delay), daemon=True).start()
    else:
        reply(msg)
