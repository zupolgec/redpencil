"""The extension as it goes to the Chrome Web Store, and its two languages."""
import json, re, subprocess, sys, tomllib, zipfile

from conftest import EXT, HERE

ROOT = HERE.parent


def messages(lang):
    return json.loads((EXT / "_locales" / lang / "messages.json").read_text())


def test_store_zip(tmp_path):
    subprocess.run([sys.executable, "-I", str(ROOT / "scripts" / "build_extension.py"), str(tmp_path)],
                   check=True, capture_output=True)
    version = tomllib.loads((ROOT / "pyproject.toml").read_text())["project"]["version"]
    z = zipfile.ZipFile(tmp_path / f"redpencil-extension-{version}.zip")
    names = set(z.namelist())
    m = json.loads(z.read("manifest.json"))
    assert m["version"] == version and "key" not in m  # the store gives its own id
    assert "key" in json.loads((EXT / "manifest.json").read_text())
    refs = [*m["icons"].values(), m["background"]["service_worker"],
            "sidepanel.html", "overlay.js", "sidepanel.js", "sidepanel.css", "status.js", "welcome.html", "welcome.js", "phone.html", "phone.js",
            "_locales/en/messages.json", "_locales/it/messages.json"]
    assert all(r in names for r in refs), set(refs) - names
    assert not any(n.startswith(".") or "/." in n or n.endswith(".svg") for n in names)
    for n in names:
        assert z.read(n) == (EXT / n).read_bytes() or n == "manifest.json"


def test_every_string_in_both_languages():
    en, it = messages("en"), messages("it")
    assert en.keys() == it.keys()
    assert all(it[k]["message"].strip() for k in it)
    used = set()
    for f in [*EXT.glob("*.js"), *EXT.glob("*.html"), EXT / "manifest.json"]:
        text = f.read_text()
        used |= set(re.findall(r"__MSG_(\w+)__", text)) | set(re.findall(r"""\bt\(["'](\w+)["']""", text))
        used |= set(re.findall(r"""data-i18n(?:-[\w-]+)?=["'](\w+)["']""", text))
    assert used and used <= en.keys(), used - en.keys()
    # Italian copy: no em dashes, no Title Case
    for k, v in it.items():
        assert "—" not in v["message"], k


# What the user accepts at install. Changing it shows a new warning to everyone who has the
# extension (Chrome disables it until they accept): review the change, then update this list.
# declarativeNetRequestWithHostAccess (0.3.3, no new warning with <all_urls>): the phone view drops
# X-Frame-Options and CSP from the site's frames, in its own tab only.
REVIEWED_PERMISSIONS = ["activeTab", "alarms", "declarativeNetRequestWithHostAccess", "nativeMessaging", "scripting",
                        "sidePanel", "storage", "unlimitedStorage"]
REVIEWED_HOSTS = ["<all_urls>"]


def test_permissions_are_the_reviewed_ones():
    m = json.loads((EXT / "manifest.json").read_text())
    assert sorted(m["permissions"]) == REVIEWED_PERMISSIONS
    assert m["host_permissions"] == REVIEWED_HOSTS
    assert not m.get("optional_permissions") and not m.get("optional_host_permissions")


def test_extension_and_app_speak_the_same_requests():
    """Every request type the extension sends is one the app handles, and the other way round."""
    js = (EXT / "background.js").read_text()
    sent = set(re.findall(r"""\b(?:request|passThrough)\(\s*["'](\w+)["']""", js))
    declared = set(re.findall(r'"(\w+)"', re.search(r"const REQUESTS = \[([^\]]*)\]", js).group(1)))
    go = (ROOT / "host" / "host.go").read_text()
    dispatch = go[go.index("func (h *host) dispatch"):]
    handled = set(re.findall(r'case "(\w+)"', dispatch))
    assert sent == declared == handled, (sent, declared, handled)
    # and the same version everywhere
    gov = re.search(r'const version = "([^"]+)"', go).group(1)
    pyv = tomllib.loads((ROOT / "pyproject.toml").read_text())["project"]["version"]
    assert json.loads((EXT / "manifest.json").read_text())["version"] == gov == pyv
