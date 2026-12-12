"""install.sh against a fake release served from a temp folder: latest, a pinned version, a bad
checksum and a missing release. The fake `redpencil` is a shell script that records its calls."""
import hashlib, http.server, io, os, platform, subprocess, tarfile, threading, pathlib
import pytest

ROOT = pathlib.Path(__file__).resolve().parent.parent
pytestmark = pytest.mark.skipif(platform.system() not in ("Darwin", "Linux"), reason="install.sh is for macOS and Linux")


def asset_name():
    os_ = platform.system().lower()
    arch = {"x86_64": "amd64", "amd64": "amd64", "arm64": "arm64", "aarch64": "arm64"}[platform.machine().lower()]
    if os_ == "darwin" and arch == "amd64":
        r = subprocess.run(["sysctl", "-n", "sysctl.proc_translated"], capture_output=True, text=True)
        if r.stdout.strip() == "1":
            arch = "arm64"
    return f"redpencil_{os_}_{arch}.tar.gz"


def fake_binary(version, log):
    return (f'#!/bin/sh\necho "$@" >> "{log}"\n'
            f'if [ "$1" = --version ]; then echo {version}; fi\n').encode()


def add_release(root, version, log, corrupt=False):
    d = root / "download" / f"v{version}"
    d.mkdir(parents=True)
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as t:
        for name, data, mode in [("redpencil", fake_binary(version, log), 0o755), ("README.md", b"readme", 0o644)]:
            info = tarfile.TarInfo(name)
            info.size, info.mode = len(data), mode
            t.addfile(info, io.BytesIO(data))
    archive = buf.getvalue()
    (d / asset_name()).write_bytes(archive)
    digest = hashlib.sha256(b"something else" if corrupt else archive).hexdigest()
    (d / "SHA256SUMS").write_text(f"{digest}  {asset_name()}\n{'0' * 64}  redpencil_other_arch.tar.gz\n")


@pytest.fixture
def release(tmp_path):
    root = tmp_path / "releases"
    root.mkdir()

    class Handler(http.server.SimpleHTTPRequestHandler):
        def __init__(self, *a, **k):
            super().__init__(*a, directory=str(root), **k)

        def do_GET(self):
            if self.path == "/latest":  # like GitHub: a redirect to the newest tag
                self.send_response(302)
                self.send_header("Location", "/tag/v0.4.0")
                self.end_headers()
            elif self.path.startswith("/tag/"):
                self.send_response(200)
                self.end_headers()
            else:
                super().do_GET()

        def log_message(self, *a):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield root, f"http://127.0.0.1:{server.server_address[1]}"
    server.shutdown()


def run_install(tmp_path, base, *args, **env):
    home = tmp_path / "home"
    home.mkdir(exist_ok=True)
    e = {k: v for k, v in os.environ.items() if not k.startswith("REDPENCIL_")}
    e.update(HOME=str(home), REDPENCIL_DOWNLOAD_BASE=base, **env)
    return subprocess.run(["sh", str(ROOT / "install.sh"), *args], env=e, capture_output=True, text=True, timeout=60)


def test_installs_the_latest_and_connects_the_browsers(tmp_path, release):
    root, base = release
    log = tmp_path / "calls.log"
    add_release(root, "0.4.0", log)
    r = run_install(tmp_path, base)
    assert r.returncode == 0, r.stderr
    binary = tmp_path / "home" / ".local" / "bin" / "redpencil"
    assert os.access(binary, os.X_OK)
    assert log.read_text().splitlines() == ["--version", "install"]
    assert "redpencil 0.4.0" in r.stderr and "Next:" in r.stderr
    assert r.stdout == ""  # everything for people goes to stderr
    assert not list(binary.parent.glob(".redpencil.*")), "no temp file left behind"


def test_a_pinned_version_and_a_prefix(tmp_path, release):
    root, base = release
    log = tmp_path / "calls.log"
    add_release(root, "0.4.0", log)
    add_release(root, "0.3.14", log)
    r = run_install(tmp_path, base, "--prefix", str(tmp_path / "opt"), REDPENCIL_VERSION="0.3.14")
    assert r.returncode == 0, r.stderr
    out = subprocess.run([str(tmp_path / "opt" / "bin" / "redpencil"), "--version"], capture_output=True, text=True)
    assert out.stdout.strip() == "0.3.14"
    assert "not in your PATH" in r.stderr


def test_a_bad_checksum_installs_nothing(tmp_path, release):
    root, base = release
    add_release(root, "0.4.0", tmp_path / "calls.log", corrupt=True)
    r = run_install(tmp_path, base)
    assert r.returncode != 0 and "checksum mismatch" in r.stderr
    assert not (tmp_path / "home" / ".local" / "bin" / "redpencil").exists()
    assert not (tmp_path / "calls.log").exists()


def test_a_missing_release_fails_cleanly(tmp_path, release):
    root, base = release
    r = run_install(tmp_path, base, REDPENCIL_VERSION="9.9.9")
    assert r.returncode != 0 and "can't download" in r.stderr and "v9.9.9" in r.stderr
    assert not (tmp_path / "home" / ".local" / "bin" / "redpencil").exists()


def test_an_unknown_option_is_refused(tmp_path, release):
    _, base = release
    r = run_install(tmp_path, base, "--nope")
    assert r.returncode != 0 and "unknown option --nope" in r.stderr
