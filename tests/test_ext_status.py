"""What the extension says about the redpencil app on this computer: one plain sentence per state,
with the command to run when there is one; the first-run page; the toolbar badge; getting the
app back when it stops."""
import json, os, signal

import pytest
from playwright.sync_api import expect

from conftest import EXT, EXT_ID, Ext
from test_ext_host import choose_folder, comment

VERSION = json.loads((EXT / "manifest.json").read_text())["version"]


@pytest.fixture
def ext_with(tmp_path, pw):
    made = []

    def start(**kw):
        made.append(Ext(tmp_path, pw, **kw))
        return made[-1]
    yield start
    for e in made:
        e.close()
        assert not e.errors, e.errors


def host_box(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    box = panel.locator("#host")
    expect(box).to_be_visible(timeout=5000)
    return page, panel, box


def test_connected_says_nothing_and_shakes_hands(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    expect(panel.locator("#project")).to_be_visible(timeout=5000)
    expect(panel.locator("#host")).to_be_hidden()
    hello = ext.received("hello")[0]
    assert hello["protocol"] == 1 and hello["version"] == VERSION
    assert {"send", "watch", "undo"} <= set(hello["capabilities"])


def test_missing_app(ext_no_host):
    ext = ext_no_host
    page, panel, box = host_box(ext)
    expect(box).to_contain_text("isn't set up")
    expect(box.locator("code")).to_have_text("redpencil install")
    expect(panel.locator("#project")).to_be_hidden()
    panel.locator("#copy-diag").click()
    expect(panel.locator("#copy-diag")).to_have_text("Copied")
    ext.ctx.grant_permissions(["clipboard-read"], origin=ext.origin)
    diag = page.evaluate("navigator.clipboard.readText()")
    assert f"extension {VERSION}" in diag and "state: missing" in diag and "not found" in diag


def test_app_not_allowed(ext_with):
    ext = ext_with(allowed_id="a" * 32)
    _, _, box = host_box(ext)
    expect(box).to_contain_text("doesn't recognise")
    expect(box.locator("code")).to_have_text(f"redpencil install --extension-id {EXT_ID}")


def test_app_stopped(ext_with):
    ext = ext_with(host_config={"crash": True})
    _, _, box = host_box(ext)
    expect(box).to_contain_text("stopped")
    expect(box.locator("code")).to_have_text("redpencil install")


def test_app_older_than_the_extension(ext_with):
    ext = ext_with(host_config={"hello": {"version": "0.2.0", "t3": True, "served": []}})
    _, panel, box = host_box(ext)
    expect(box).to_contain_text("older than this extension")
    expect(box.locator("code")).to_have_text("redpencil install")
    expect(panel.locator("#project")).to_be_hidden()


def test_extension_older_than_the_app(ext_with):
    ext = ext_with(host_config={"hello": {"version": "9.0.0", "protocol": 2, "min": 2, "t3": True, "served": []}})
    _, panel, box = host_box(ext)
    expect(box).to_contain_text("This extension is older")
    expect(box.locator("code")).to_have_count(0)
    expect(panel.locator("#project")).to_be_hidden()


def test_no_t3(ext_with):
    ext = ext_with(host_config={"hello": {"version": VERSION, "protocol": 1, "min": 1, "t3": False, "served": []}})
    _, _, box = host_box(ext)
    expect(box).to_contain_text("T3 Code wasn't found")


def test_check_again_after_installing(ext_with, tmp_path):
    ext = ext_with(allowed_id="a" * 32)
    _, panel, box = host_box(ext)
    expect(box).to_contain_text("doesn't recognise")
    m = tmp_path / "profile" / "NativeMessagingHosts" / "dev.redpencil.host.json"
    m.write_text(m.read_text().replace("a" * 32, EXT_ID))  # what the command does
    box.locator("button.retry").click()
    expect(box).to_be_hidden()
    expect(panel.locator("#project")).to_be_visible()


def test_welcome_page_on_first_install(ext_with):
    ext = ext_with(host=False, keep_welcome=True)
    w = ext.welcome
    expect(w.locator("h1")).to_contain_text("redpencil")
    expect(w.locator("#host code")).to_have_text("redpencil install", timeout=5000)
    # the icon with the app missing leads back there
    w.close()
    page = ext.page("/", on=False)
    ext.sw.evaluate("async id => onIcon(await chrome.tabs.get(id))", ext.tab(page))
    again = ext.wait_page("welcome.html")
    expect(again.locator("#host code")).to_have_text("redpencil install", timeout=5000)


def test_welcome_page_with_the_app(ext_with):
    ext = ext_with(keep_welcome=True)
    expect(ext.welcome.locator("#host")).to_contain_text("is set up", timeout=5000)
    expect(ext.welcome.locator("#host code")).to_have_count(0)


def badge(ext, page):
    return ext.sw.evaluate("""async id => [await chrome.action.getBadgeText({tabId: id}),
        (await chrome.action.getBadgeBackgroundColor({tabId: id})).slice(0, 3)]""", ext.tab(page))


def wait_badge(ext, page, want):
    for _ in range(50):
        if badge(ext, page) == want:
            return
        page.wait_for_timeout(100)
    assert badge(ext, page) == want


def test_badge_counts_open_comments(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    assert badge(ext, page)[0] == ""
    comment(page, "#p1", "One")
    comment(page, "#p2", "Two")
    wait_badge(ext, page, ["2", [107, 107, 107]])  # saved: grey
    panel.locator("#send-all").click()
    expect(panel.locator('.card[data-status="sent"]')).to_have_count(2)
    wait_badge(ext, page, ["2", [217, 48, 37]])  # with the agent: red
    for c in ext.comments():
        ext.outcome(c["id"], "done", "Ok")
    expect(panel.locator('.card[data-status="done"]')).to_have_count(2, timeout=5000)
    page.wait_for_load_state()
    wait_badge(ext, page, ["✓", [30, 142, 62]])  # all done: green
    other = ext.ctx.new_page()  # another site: nothing
    other.goto(ext.origin.replace("127.0.0.1", "localhost") + "/")
    wait_badge(ext, other, ["", [107, 107, 107]])
    other.close()


def test_reconnects_when_the_app_stops(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#p1", "Shorter", key="ControlOrMeta+Enter")
    expect(panel.locator(".card")).to_have_attribute("data-status", "sent")
    assert ext.sw.evaluate("async () => !!(await chrome.alarms.get('reconnect'))")
    os.kill(int((ext.state / "pid").read_text()), signal.SIGKILL)
    page.wait_for_timeout(300)
    [c] = ext.comments()
    ext.outcome(c["id"], "done", "Cut it")
    expect(panel.locator(".card")).to_have_attribute("data-status", "done", timeout=15000)
    assert len(ext.received("hello")) >= 2
