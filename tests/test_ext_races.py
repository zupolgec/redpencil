"""Outcomes and the answers to requests, in whatever order they come: an answer never overwrites a
newer outcome of the agent, an outcome goes only to the comment of its folder, a publish that fails for
one folder still watches the others, and a worker that missed outcomes gets them at the next watch."""
import json

from playwright.sync_api import expect

from conftest import Ext
from test_ext_host import choose_folder, comment, ov


def test_send_answer_keeps_a_quicker_outcome(tmp_path, pw):
    ext = Ext(tmp_path, pw, host_config={"send_outcome": "working"})
    try:
        page = ext.page("/")
        panel = ext.panel(page)
        choose_folder(ext, panel)
        comment(page, "#p1", "Shorter please", key="ControlOrMeta+Enter")
        pin = ov(page).locator(".pin")
        expect(pin).to_have_attribute("data-status", "working", timeout=5000)
        page.wait_for_timeout(800)  # the answer to send came after the outcome
        expect(pin).to_have_attribute("data-status", "working")
        [c] = ext.comments()
        assert c["status"] == "working" and c["thread"] and c["folder"] == str(ext.source.resolve())
        assert not ext.errors, ext.errors
    finally:
        ext.close()


def test_publish_answer_keeps_a_quicker_outcome(tmp_path, pw):
    ext = Ext(tmp_path, pw, host_config={"publish_outcome": True})
    try:
        page = ext.page("/")
        panel = ext.panel(page)
        choose_folder(ext, panel)
        comment(page, "#title", "Shorter", key="ControlOrMeta+Enter")
        [c] = ext.comments()
        ext.outcome(c["id"], "done", "Cut", live=False)
        card = panel.locator(f'.card[data-id="{c["id"]}"]')
        expect(card).to_have_attribute("data-live", "false", timeout=5000)
        panel.locator("#publish").click()
        expect(card).not_to_have_attribute("data-live", "false", timeout=5000)
        page.wait_for_timeout(800)
        expect(card).to_have_attribute("data-status", "done")
        [c] = ext.comments()
        assert c["status"] == "done" and c["live"] is True and "publishing" not in c
        assert not ext.errors, ext.errors
    finally:
        ext.close()


def put(ext, items):
    """Comments as the worker keeps them, per origin."""
    ext.sw.evaluate("async items => { await chrome.storage.local.set(items); }",
                    {"comments:" + o: list_ for o, list_ in items.items()})


def stored_of(ext, origin):
    return ext.sw.evaluate("async o => (await chrome.storage.local.get('comments:' + o))['comments:' + o] || []", origin)


def base(id, folder, **extra):
    return {"id": id, "folder": folder, "page": "/nowhere", "text": "x", "reply": None, "thread": "th1",
            "viewport": {"w": 1280, "h": 800}, **extra}


def test_outcomes_go_to_the_comment_of_their_folder(ext, tmp_path):
    other = tmp_path / "other"
    other.mkdir()
    here, there = str(ext.source.resolve()), str(other.resolve())
    put(ext, {ext.origin: [base("same0001", here, status="sent")],
              "http://127.0.0.1:9": [base("same0001", there, status="sent")]})
    ext.sw.evaluate("watch()")
    ext.outcome("same0001", "answered", "For this folder")
    for _ in range(50):
        if stored_of(ext, ext.origin)[0]["status"] == "answered":
            break
        ext.sw.evaluate("new Promise(r => setTimeout(r, 100))")
    assert stored_of(ext, ext.origin)[0]["reply"] == "For this folder"
    ext.sw.evaluate("new Promise(r => setTimeout(r, 500))")
    [theirs] = stored_of(ext, "http://127.0.0.1:9")
    assert theirs["status"] == "sent" and theirs["reply"] is None


def test_publish_failing_for_one_folder_still_watches_the_others(tmp_path, pw):
    other = tmp_path / "other"
    other.mkdir()
    ext = Ext(tmp_path, pw, host_config={"publish_fail": [str(other.resolve())]})
    try:
        here, there = str(ext.source.resolve()), str(other.resolve())
        put(ext, {ext.origin: [base("pub00001", here, status="done", live=False),
                               base("pub00002", there, status="done", live=False)]})
        r = ext.sw.evaluate("o => publish(o, ['pub00001', 'pub00002'])", ext.origin)
        assert r["ok"] is False and r["error"].startswith("other: ") and "publish" in r["error"]
        one, two = stored_of(ext, ext.origin)
        assert one["status"] == "working" and one["publishing"] is True
        assert two["status"] == "done" and two["live"] is False
        assert ext.received("watch")[-1]["folders"] == [here]  # the one that went out is watched
        assert not ext.errors, ext.errors
    finally:
        ext.close()
