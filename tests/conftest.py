import hashlib, json, os, pathlib, shutil, socket, subprocess, sys, time, urllib.request

import pytest
from playwright.sync_api import sync_playwright

HERE = pathlib.Path(__file__).parent
SRC = HERE.parent / "src"

# The tests' own browsers: Playwright deletes the browsers no installed version of it uses, so another
# project installing its version would take ours away. Installing is quick when they're already there.
os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", str(
    pathlib.Path(os.environ.get("XDG_CACHE_HOME") or pathlib.Path.home() / ".cache") / "redpencil" / "playwright"))
subprocess.run([sys.executable, "-m", "playwright", "install", "chromium", "chromium-headless-shell"],
               check=True, capture_output=True)


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def is_free(port):
    with socket.socket() as s:
        try:
            s.bind(("127.0.0.1", port))
            return True
        except OSError:
            return False


def site_port(host):
    """The review server's port for a site, as review.py derives it."""
    port = 4400 + int(hashlib.sha1(host.encode()).hexdigest(), 16) % 1500
    return port + 2 if port in (5060, 5061) else port


def up(url, p):
    for _ in range(100):
        try:
            urllib.request.urlopen(url, timeout=1)
            return
        except OSError:
            time.sleep(0.05)
    if p.poll() is None:
        p.kill()
        raise RuntimeError("server not answering")
    raise RuntimeError(p.stderr.read().decode())


class Server:
    def __init__(self, base, script, page=None, work=None, extra=(), agent=True, env=None):
        self.env = env
        self.report = base / "report"
        self.work = work or self.report / ".review"  # outside the skill comments live next to the page
        if not self.report.exists():
            shutil.copytree(HERE / "page", self.report)
        self.target = [str(self.report / page if page else self.report)]
        port = free_port()
        self.script = script
        self.url = f"http://127.0.0.1:{port}/"
        self.start([*self.target, "--port", str(port), *extra, *(["--agent"] if agent else [])])

    def start(self, args=None):
        self.args = args = args or self.args
        env = getattr(self, "env", None) or dict(os.environ, REVIEW_AGENT=f"{sys.executable} -I {HERE / 'fake_agent.py'}")
        self.p = subprocess.Popen([sys.executable, "-I", str(self.script), *args], env=env, stdin=getattr(self, "stdin", None),
                                  stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        up(self.url + "__status", self.p)

    def comments(self, items=None):
        f = self.work / "comments.json"
        if items is not None:
            f.write_text(json.dumps(items, ensure_ascii=False))
        return json.loads(f.read_text())

    def script_steps(self, steps):
        (self.work / "script.json").write_text(json.dumps(steps, ensure_ascii=False))

    def outcome(self, id, status, reply=None):
        d = self.work / "outcomes"
        d.mkdir(exist_ok=True)
        (d / f"{id}.json").write_text(json.dumps({"status": status, "reply": reply}, ensure_ascii=False))

    def wait(self, *extra):
        """An agent session waiting for comments (review.py --wait)."""
        return subprocess.Popen([sys.executable, "-I", str(self.script), *self.target, *extra, "--wait"],
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)

    def stop(self):
        for p in [self.p, *getattr(self, "others", [])]:
            p.terminate()
            p.wait()


class Site(Server):
    """A site on its own origin (a plain static server on the source folder) and its review server,
    on the port review.py derives from it. With snippet=True the pages load the panel themselves."""
    def __init__(self, base, snippet=False, prepare=None, tokens=False):
        self.report = self.source = base / "site"
        self.work = self.source / ".review"
        shutil.copytree(HERE / "page", self.source)
        while True:
            a = free_port()
            port = site_port(f"127.0.0.1:{a}")
            if is_free(port):
                break
        self.site = f"http://127.0.0.1:{a}/"
        self.url = f"http://127.0.0.1:{port}/"
        if prepare:
            prepare(self.source)
        if snippet:
            tag = f'<script src="{self.url}__review.js"></script>'
            for f in self.source.glob("*.html"):
                f.write_text(f.read_text().replace("</body>", tag + "</body>"))
        serve = [str(HERE / "token_site.py"), str(a), str(self.source)] if tokens else \
            ["-m", "http.server", str(a), "--bind", "127.0.0.1", "--directory", str(self.source)]
        self.others = [subprocess.Popen([sys.executable, "-I", *serve],
                                        stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)]
        up(self.site, self.others[0])
        self.script = SRC / "review.py"
        self.target = ["--site", self.site, "--source", str(self.source)]
        self.start([*self.target, "--agent"])


@pytest.fixture(scope="session")
def pw():
    with sync_playwright() as p:
        yield p


@pytest.fixture(scope="session")
def browser(pw):
    b = pw.chromium.launch()
    yield b
    b.close()


@pytest.fixture
def page(browser):
    ctx = browser.new_context(viewport={"width": 1280, "height": 800})
    pg = ctx.new_page()
    pg.errors = []
    pg.on("pageerror", lambda e: pg.errors.append(str(e)))
    yield pg
    ctx.close()
    assert not pg.errors, pg.errors


@pytest.fixture
def site(tmp_path):
    s = Site(tmp_path, snippet=True)
    yield s
    s.stop()


@pytest.fixture
def server(tmp_path):
    s = Server(tmp_path, SRC / "review.py")
    yield s
    s.stop()


A1 = {"id": "a1", "section": "First section", "element": "p", "selector": "#p1",
      "quote": "first section", "text": "Write it better", "created": "2026-10-28 16:00"}
B2 = {"id": "b2", "section": "Page", "element": "h1", "selector": "#title",
      "quote": "", "text": "Title: write New title", "created": "2026-10-28 16:00"}
C3 = {"id": "c3", "section": "Page", "element": "h1", "selector": "#t2", "page": "/other.html",
      "quote": "", "text": "Mockup title: write New mockup", "created": "2026-10-28 16:00"}


# The Chrome extension (extension/): Chromium with a copy of it loaded, a plain site to review and,
# unless host=False, a fake native messaging host (fake_host.py) registered in the profile.
EXT = HERE.parent / "extension"
EXT_ID = "jjkpgmebjohjfikolakhcnopbmioamgh"
THREADS = [{"id": "th1", "title": "Homepage review", "status": "idle", "link": "https://t3.example/thread/th1"},
           {"id": "th2", "title": "Fix the footer", "status": "working", "link": "https://t3.example/thread/th2"}]


class Ext:
    """host: True for the fake host, False for none, or the path of a real redpencil binary
    (then registered with its own `install --dir`, with t3 faked by fake_t3.py)."""
    def __init__(self, tmp_path, pw, host=True, open_shadow=True, host_config=None, allowed_id=EXT_ID, keep_welcome=False, deny_frames=False):
        self.dir = tmp_path / "extension"
        shutil.copytree(EXT, self.dir, symlinks=False)
        # the manifest as it is: its permissions are the ones the user accepts at install
        if open_shadow:  # Playwright only sees inside open shadow roots
            o = self.dir / "overlay.js"
            o.write_text(o.read_text().replace('mode: "closed"', 'mode: "open"'))
        self.source = tmp_path / "site"
        shutil.copytree(HERE / "page", self.source)
        self.state = tmp_path / "host"
        self.state.mkdir()
        (self.state / "received.jsonl").write_text("")
        profile = tmp_path / "profile"
        env = None
        if isinstance(host, (str, pathlib.Path)):
            subprocess.run([str(host), "install", "--dir", str(profile / "NativeMessagingHosts")],
                           check=True, capture_output=True)
            t3 = self.state / "t3.sh"
            t3.write_text(f'#!/bin/sh\nexec "{sys.executable}" -I "{HERE / "fake_t3.py"}" "{self.state}" "$@"\n')
            t3.chmod(0o755)
            (self.state / "t3.jsonl").write_text("")
            # Chromium passes these on to the host it starts. HOME of its own: the registry of the
            # `redpencil open` servers (served.json) and the logs stay out of the user's real ones
            home = tmp_path / "home"
            home.mkdir()
            env = dict(os.environ, REDPENCIL_T3=str(t3), HOME=str(home), XDG_CONFIG_HOME=str(home / ".config"),
                       T3CODE_HOME=str(home / ".t3"))  # never the user's T3 projects
        elif host:
            (self.state / "config.json").write_text(json.dumps({"suggest": [str(self.source)], "threads": THREADS, **(host_config or {})}))
            wrapper = self.state / "host.sh"
            wrapper.write_text(f'#!/bin/sh\nexec "{sys.executable}" -I "{HERE / "fake_host.py"}" "{self.state}" "$@"\n')
            wrapper.chmod(0o755)
            (profile / "NativeMessagingHosts").mkdir(parents=True)
            (profile / "NativeMessagingHosts" / "dev.redpencil.host.json").write_text(json.dumps({
                "name": "dev.redpencil.host", "description": "fake", "path": str(wrapper), "type": "stdio",
                "allowed_origins": [f"chrome-extension://{allowed_id}/"]}))
        self.env = env
        port = free_port()
        serve = ([sys.executable, "-I", str(HERE / "deny_frames_site.py"), str(port), str(self.source)] if deny_frames else
                 [sys.executable, "-I", "-m", "http.server", str(port), "--bind", "127.0.0.1", "--directory", str(self.source)])
        self.server = subprocess.Popen(serve, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        self.origin = f"http://127.0.0.1:{port}"
        up(self.origin + "/", self.server)
        self.ctx = pw.chromium.launch_persistent_context(
            str(profile), channel="chromium", headless=True, viewport={"width": 1280, "height": 800}, env=env,
            args=[f"--disable-extensions-except={self.dir}", f"--load-extension={self.dir}"])
        self.sw = self.ctx.service_workers[0] if self.ctx.service_workers else self.ctx.wait_for_event("serviceworker")
        self.errors = []
        # a first install opens the welcome page: kept only by the tests about it
        self.welcome = self.wait_page("welcome.html")
        self.welcome.on("pageerror", lambda e: self.errors.append(str(e)))
        if not keep_welcome:
            self.welcome.close()

    def wait_page(self, name):
        for _ in range(100):
            for p in self.ctx.pages:
                if p.url.endswith(name):
                    return p
            self.sw.evaluate("new Promise(r => setTimeout(r, 50))")  # lets Playwright see new pages
        raise AssertionError(name + " didn't open")

    def page(self, path="/", on=True):
        pg = self.ctx.new_page()
        pg.on("pageerror", lambda e: self.errors.append(str(e)))
        pg.goto(self.origin + path)
        if on:
            self.turn_on(pg)
        return pg

    def tab(self, page):
        return self.sw.evaluate("async u => (await chrome.tabs.query({})).find(t => t.url === u).id", page.url)

    def turn_on(self, page):
        """What a click on the extension's icon does, past the permission prompt."""
        self.sw.evaluate("([o, t]) => enable(o, t)", [self.origin, self.tab(page)])
        page.locator("redpencil-overlay").wait_for(state="attached")

    def panel(self, page):
        """The side panel of the tab, opened as a page of its own (headless has no side panel)."""
        with self.ctx.expect_page() as p:
            self.sw.evaluate("url => chrome.windows.create({url, type: 'popup', width: 380, height: 800})",
                             f"chrome-extension://{EXT_ID}/sidepanel.html?tab={self.tab(page)}")
        pn = p.value
        pn.on("pageerror", lambda e: self.errors.append(str(e)))
        pn.wait_for_load_state()
        return pn

    def comments(self):
        return self.sw.evaluate("async o => (await chrome.storage.local.get('comments:' + o))['comments:' + o] || []", self.origin)

    def received(self, type=None):
        msgs = [json.loads(line) for line in (self.state / "received.jsonl").read_text().splitlines()]
        return [m for m in msgs if type is None or m["type"] == type]

    def t3_calls(self):
        return [json.loads(line) for line in (self.state / "t3.jsonl").read_text().splitlines()]

    def outcome(self, id, status, reply=None, **extra):
        d = self.source / ".review" / "outcomes"
        d.mkdir(parents=True, exist_ok=True)
        tmp = d / f"{id}.tmp"
        tmp.write_text(json.dumps({"status": status, "reply": reply, **extra}))
        tmp.rename(d / f"{id}.json")

    def close(self):
        self.ctx.close()
        self.server.terminate()
        self.server.wait()


@pytest.fixture
def ext(tmp_path, pw):
    e = Ext(tmp_path, pw)
    yield e
    e.close()
    assert not e.errors, e.errors


@pytest.fixture
def ext_no_host(tmp_path, pw):
    e = Ext(tmp_path, pw, host=False)
    yield e
    e.close()
    assert not e.errors, e.errors
