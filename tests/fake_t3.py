"""A stand-in for the `t3` command (T3 Code), used by the real redpencil host in the tests:
never a real thread. It records each call (argv and stdin) in <state>/t3.jsonl, answers
`thread start` with a new thread id and `thread list` with the threads of the project.
Usage (from a wrapper the host runs as REDPENCIL_T3): fake_t3.py <state dir> <t3 arguments>"""
import json, pathlib, sys

STATE = pathlib.Path(sys.argv[1])
args = sys.argv[2:]
stdin = sys.stdin.read() if "-" in args else ""
with (STATE / "t3.jsonl").open("a") as f:
    f.write(json.dumps({"argv": args, "stdin": stdin}) + "\n")

started = STATE / "started.json"
link = lambda id: "https://app.t3.example/threads/env/" + id
if args[:2] == ["thread", "start"]:
    started.write_text(json.dumps({"threadId": "t-new1", "title": "redpencil", "status": "running", "link": link("t-new1")}))
    print(json.dumps({"threadId": "t-new1"}) if "--json" in args else "t-new1")
elif args[:2] == ["thread", "list"]:
    threads = [json.loads(started.read_text())] if started.exists() else []
    threads.append({"threadId": "t-old", "title": "Homepage review", "status": "idle", "link": link("t-old")})
    print(json.dumps(threads))
elif args[:2] == ["thread", "send"]:
    print("sent")
else:
    sys.exit("fake t3: unknown command " + " ".join(args))
