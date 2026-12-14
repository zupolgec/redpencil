"""Small things that went wrong at the edges: "Check again" reaching the app just installed, requests
after the worker slept, the panel and answers that arrive after the tab moved on, a long press on a
pin while the page moves, a second right click while the dialog opens, turning a site off and on (in
every tab and in the phone view, without leftovers), and retries when the app fails at once."""
import json

from playwright.sync_api import expect

from conftest import EXT_ID, THREADS, Ext
from test_ext_phone import phone, to_phone
from test_ext_races import put
from test_ext_status import host_box

FROM_US = {"id": EXT_ID, "url": f"chrome-extension://{EXT_ID}/sidepanel.html"}
PNG = ("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGA"
       "hKmMIQAAAABJRU5ErkJggg==")


def ov(target):
    return target.locator("redpencil-overlay")


def wait_for(ext, check, what, tries=60):
    for _ in range(tries):
        if check():
            return
        ext.sw.evaluate("new Promise(r => setTimeout(r, 100))")
    raise AssertionError(what)


def test_check_again_reaches_the_updated_app(tmp_path, pw):
    ext = Ext(tmp_path, pw, host_config={"hello": {"version": "0.2.0", "t3": True, "served": []}})
    try:
        _, panel, box = host_box(ext)
        expect(box).to_contain_text("older than this extension")
        old = (ext.state / "pid").read_text()
        cfg = ext.state / "config.json"  # what `redpencil install` of a newer app does
        cfg.write_text(json.dumps({k: v for k, v in json.loads(cfg.read_text()).items() if k != "hello"}))
        box.locator("button.retry").click()
        expect(box).to_be_hidden(timeout=5000)
        expect(panel.locator("#project")).to_be_visible()
        assert (ext.state / "pid").read_text() != old
        assert not ext.errors, ext.errors
    finally:
        ext.close()


def test_requests_after_the_worker_slept_start_with_hello(ext):
    ext.sw.evaluate("hello()")
    # the handshake ends with a watch of its own: let it arrive before counting
    wait_for(ext, lambda: any(m["type"] == "watch" for m in ext.received()), "the first watch")
    n = len(ext.received())
    # what a worker that slept has: no port, nothing known about the app
    ext.sw.evaluate("port && port.disconnect(); port = null; host = { state: 'unknown' }; watching = null")
    r = ext.sw.evaluate("([f, s]) => handlers.threads({ folder: f }, s)", [str(ext.source), FROM_US])
    assert r["ok"] and r["threads"] == THREADS
    types = [m["type"] for m in ext.received()[n:]]
    assert types[0] == "hello" and "threads" in types, types


def two_sites(ext, sites):
    """The same server as two sites: 127.0.0.1 and localhost."""
    other = ext.origin.replace("127.0.0.1", "localhost")
    ext.sw.evaluate("async s => { await chrome.storage.local.set({ sites: s }); }", sites(ext.origin, other))
    return other


def test_panel_ignores_threads_of_the_site_it_left(tmp_path, pw):
    other_folder = tmp_path / "other"
    other_folder.mkdir()
    src = str((tmp_path / "site").resolve())
    ext = Ext(tmp_path, pw, host_config={"slow": {src: 1.5}, "threads_by_folder": {
        str(other_folder): [{"id": "th9", "title": "Other site thread", "status": "idle"}]}})
    try:
        other = two_sites(ext, lambda a, b: {
            a: {"on": True, "folder": src, "folderName": "site", "target": "new"},
            b: {"on": True, "folder": str(other_folder), "folderName": "other", "target": "new"}})
        page = ext.page("/")
        panel = ext.panel(page)
        wait_for(ext, lambda: ext.received("threads"), "no threads asked")
        page.goto(other + "/")  # while the first site's threads are on their way
        expect(panel.locator("#folder-name")).to_have_text("other")
        target = panel.locator("#target")
        expect(target.locator("option", has_text="Other site thread")).to_have_count(1)
        page.wait_for_timeout(2000)  # the first site's answer has come
        expect(target.locator("option", has_text="Other site thread")).to_have_count(1)
        expect(target.locator("option", has_text="Homepage review")).to_have_count(0)
        assert not ext.errors, ext.errors
    finally:
        ext.close()


def test_folder_chosen_for_a_site_stays_with_it(tmp_path, pw):
    src = str((tmp_path / "site").resolve())
    ext = Ext(tmp_path, pw, host_config={"slow": {src: 1.5}})
    try:
        other = two_sites(ext, lambda a, b: {a: {"on": True}, b: {"on": True}})
        page = ext.page("/")
        panel = ext.panel(page)
        sug = panel.locator("#projects [role=option]")
        expect(sug).to_have_count(1)
        sug.click()
        wait_for(ext, lambda: ext.received("check"), "no check asked")
        page.goto(other + "/")  # while the folder is being checked
        expect(panel.locator("#folder-form")).to_be_visible()
        page.wait_for_timeout(2000)
        sites = ext.sw.evaluate("async () => (await chrome.storage.local.get('sites')).sites")
        assert not sites[other].get("folder"), sites
        assert sites[ext.origin]["folder"] == src
        expect(panel.locator("#folder-form")).to_be_visible()
        expect(panel.locator("#folder-set")).to_be_hidden()
        assert not ext.errors, ext.errors
    finally:
        ext.close()


def test_long_press_lets_go_when_the_page_moves(ext):
    page = ext.page("/")
    put(ext, {ext.origin: [{"id": "hold0001", "page": "/", "selector": "#title", "quote": None, "text": "Shorter",
                            "status": "done", "shot": PNG, "created": "2026-12-11T10:00:00Z", "reply": "Done",
                            "viewport": {"w": 1280, "h": 800}}]})
    pin = ov(page).locator(".pin")
    expect(pin).to_have_count(1)
    b = pin.bounding_box()
    page.mouse.move(b["x"] + b["width"] / 2, b["y"] + b["height"] / 2)
    page.mouse.down()
    original = ov(page).locator(".original")
    expect(original).to_be_visible()
    page.evaluate("document.body.appendChild(document.createElement('div'))")  # the page changes: pins are redrawn
    page.wait_for_timeout(500)
    page.mouse.up()
    expect(original).to_have_count(0)


def test_second_right_click_while_the_dialog_opens(ext):
    page = ext.page("/")
    page.evaluate("""() => {
      for (const id of ['p1', 'title'])
        document.getElementById(id).dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 50, clientY: 50 }));
    }""")
    expect(ov(page).locator(".dialog")).to_have_count(1)
    page.wait_for_timeout(500)
    expect(ov(page).locator(".dialog")).to_have_count(1)
    ov(page).locator(".dialog .x").click()
    expect(ov(page).locator(".dialog")).to_have_count(0)


def listeners(page):
    """The event listeners the extension's scripts have on window and document, by type (they live
    in the extension's own world)."""
    s = page.context.new_cdp_session(page)
    worlds = []
    s.on("Runtime.executionContextCreated", lambda e: worlds.append(e["context"]))
    s.send("Runtime.enable")
    out = {}
    for w in worlds:
        if w["auxData"].get("type") != "isolated" or not w.get("origin", "").startswith("chrome-extension:"):
            continue
        for what in ("window", "document"):
            obj = s.send("Runtime.evaluate", {"expression": what, "contextId": w["id"]})["result"]["objectId"]
            for li in s.send("DOMDebugger.getEventListeners", {"objectId": obj})["listeners"]:
                out[li["type"]] = out.get(li["type"], 0) + 1
    s.detach()
    return out


def test_off_and_on_leaves_nothing_behind(ext):
    page = ext.page("/", on=False)
    before = listeners(page)
    ext.turn_on(page)
    on = listeners(page)
    assert on.get("scroll", 0) > before.get("scroll", 0)
    ext.sw.evaluate("o => disable(o)", ext.origin)
    expect(ov(page)).to_have_count(0)
    assert listeners(page) == before
    ext.turn_on(page)
    assert listeners(page) == on


def test_on_again_reaches_every_tab_and_the_phone_view(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    f = to_phone(ext, page, panel)
    other = ext.page("/other.html", on=False)
    expect(ov(other)).to_have_count(1)  # the site is on
    ext.sw.evaluate("o => disable(o)", ext.origin)
    expect(ov(f)).to_have_count(0)
    expect(ov(other)).to_have_count(0)
    ext.sw.evaluate("([o, t]) => enable(o, t)", [ext.origin, ext.tab(page)])
    expect(ov(phone(ext, page))).to_have_count(1)
    expect(ov(other)).to_have_count(1)
    expect(ov(page)).to_have_count(0)  # phone.html itself never gets one


def test_app_failing_at_once_is_tried_again(tmp_path, pw):
    ext = Ext(tmp_path, pw, host_config={"crash": True})
    try:
        put(ext, {ext.origin: [{"id": "wait0001", "folder": str(ext.source.resolve()), "page": "/", "text": "x",
                                "status": "sent", "reply": None, "thread": "th1"}]})
        ext.sw.evaluate("hello()")
        wait_for(ext, lambda: ext.sw.evaluate("async () => !!(await chrome.alarms.get('reconnect'))"),
                 "no alarm to try again once the worker sleeps")
        assert not ext.errors, ext.errors
    finally:
        ext.close()
