"""The extension with the real host (host/, built with Go) and a fake t3: the comment reaches a
T3 thread with its instructions, lands in the project folder, and the agent's outcomes come back."""
import json, os, re, shutil, subprocess

import pytest
from playwright.sync_api import expect

from conftest import Ext, HERE
from test_ext_overlay import select

pytestmark = pytest.mark.skipif(not shutil.which("go"), reason="needs Go to build the host")


@pytest.fixture(scope="session")
def host_bin(tmp_path_factory):
    out = tmp_path_factory.mktemp("host") / "redpencil"
    subprocess.run(["go", "build", "-o", str(out), "."], cwd=HERE.parent / "host", check=True)
    return out


@pytest.fixture
def real(tmp_path, pw, host_bin):
    e = Ext(tmp_path, pw, host=host_bin)
    yield e
    e.close()
    assert not e.errors, e.errors


def ov(page):
    return page.locator("redpencil-overlay")


def pick_folder(ext, panel):
    expect(panel.locator("#folder-form")).to_be_visible(timeout=5000)
    panel.locator("#folder").fill(str(ext.source))
    panel.locator("#folder").press("Enter")
    expect(panel.locator("#folder-name")).to_have_text("site")
    expect(panel.locator("#target option")).to_have_count(2)  # new thread and the project's one


def comment_on_selection(page, text):
    select(page, "#p1", "first section")
    ov(page).locator("#comment-btn").click()
    dlg = ov(page).locator(".dialog")
    expect(dlg.locator("img.shot")).to_be_visible(timeout=5000)
    dlg.locator("textarea").fill(text)
    dlg.locator("button.send").click()
    expect(dlg).to_have_count(0)


def stored(ext):
    return json.loads((ext.source / ".review" / "comments.json").read_text())


def test_comment_goes_to_a_new_thread_and_comes_back(real):
    ext = real
    page = ext.page("/")
    panel = ext.panel(page)
    pick_folder(ext, panel)
    comment_on_selection(page, "Say which section")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    folder = str(ext.source.resolve())

    [start] = [x for x in ext.t3_calls() if x["argv"][:2] == ["thread", "start"]]
    assert folder in start["argv"] and start["argv"][-1] == "-"
    assert "--title" in start["argv"] and start["argv"][start["argv"].index("--title") + 1].startswith("redpencil: 127.0.0.1:")
    msg = start["stdin"]
    assert c["id"] in msg and "Say which section" in msg and "first section" in msg
    assert f"{folder}/.review/outcomes/<id>.json" in msg and '"status": "working"' in msg and '"status": "done"' in msg

    [s] = stored(ext)
    assert s["id"] == c["id"] and s["status"] == "sent" and s["thread"] == "t-new1"
    assert s["quote"] == "first section" and s["text"] == "Say which section"
    assert s["shot"] == f".review/shots/{c['id']}.png"
    assert (ext.source / s["shot"]).read_bytes()[:8] == b"\x89PNG\r\n\x1a\n"
    card = panel.locator(f'.card[data-id="{c["id"]}"]')
    expect(card.locator("a.thread")).to_have_attribute("href", "https://app.t3.example/threads/env/t-new1")

    page.evaluate("window.__mark = 1")
    outcome = ext.source / ".review" / "outcomes" / f"{c['id']}.json"
    ext.outcome(c["id"], "working")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "working", timeout=5000)
    expect(card).to_have_attribute("data-status", "working")
    assert stored(ext)[0]["status"] == "working"
    ext.outcome(c["id"], "done", "Named the section")
    expect(card).to_have_attribute("data-status", "done", timeout=5000)
    expect(card.locator(".reply")).to_have_text("Named the section")
    expect(card.locator(".asked")).to_have_text("You asked: «Say which section»")
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
    assert not outcome.exists()
    s = stored(ext)[0]
    assert s["status"] == "done" and s["reply"] == "Named the section"


def test_send_to_an_existing_thread(real):
    ext = real
    page = ext.page("/")
    panel = ext.panel(page)
    pick_folder(ext, panel)
    panel.locator("#target").select_option("t-old")
    comment_on_selection(page, "Shorter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    calls = [x for x in ext.t3_calls() if x["argv"][:2] != ["thread", "list"]]
    assert [x["argv"] for x in calls] == [["thread", "send", "t-old", "-"]]
    assert c["id"] in calls[0]["stdin"] and "Shorter" in calls[0]["stdin"]
    assert stored(ext)[0]["thread"] == "t-old" and c["thread"] == "t-old"
    expect(panel.locator(".card a.thread")).to_have_attribute("href", "https://app.t3.example/threads/env/t-old")


def git(cwd, *args):
    subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", *args], cwd=cwd, check=True, capture_output=True)


def done_by_agent(ext, page, panel, c, edit=None):
    """The agent takes the comment, edits the folder, says done; the page reloads."""
    card = panel.locator(f'.card[data-id="{c["id"]}"]')
    ext.outcome(c["id"], "working")
    expect(card).to_have_attribute("data-status", "working", timeout=5000)
    if edit:
        edit()
    page.evaluate("window.__mark = 1")
    ext.outcome(c["id"], "done", "Renamed the title")
    expect(card).to_have_attribute("data-status", "done", timeout=5000)
    page.wait_for_function("window.__mark === undefined", timeout=5000)
    return card


def test_the_page_after_a_change_is_not_the_cached_one(real):
    """A server that only sends Last-Modified (to the second): a change in that same second, of the
    same size, must still show after the reload."""
    ext = real
    index = ext.source / "index.html"
    original = index.read_text()
    page = ext.page("/")
    page.reload()  # the second load is a conditional one: the browser has the page in its cache
    panel = ext.panel(page)
    pick_folder(ext, panel)
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("Better title")
    ov(page).locator(".dialog textarea").press("ControlOrMeta+Enter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    stamp = index.stat().st_mtime

    def edit():
        index.write_text(original.replace("Old title", "New title"))
        os.utime(index, (stamp, stamp))  # same second, same size: the server answers 304

    done_by_agent(ext, page, panel, c, edit)
    expect(page.locator("#title")).to_have_text("New title")


def test_undo_puts_the_files_back(real):
    ext = real
    git(ext.source, "init", "-q", "-b", "main")
    git(ext.source, "add", "-A")
    git(ext.source, "commit", "-q", "-m", "site")
    index = ext.source / "index.html"
    original = index.read_text()
    page = ext.page("/")
    panel = ext.panel(page)
    pick_folder(ext, panel)
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("Better title")
    ov(page).locator(".dialog textarea").press("ControlOrMeta+Enter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    card = done_by_agent(ext, page, panel, c, lambda: index.write_text(original.replace("Old title", "New title")))
    expect(page.locator("#title")).to_have_text("New title")
    s = stored(ext)[0]
    assert len(s["before"]) == 40 and len(s["after"]) == 40

    page.evaluate("window.__mark = 2")
    card.locator("button.undo").click()
    expect(card).to_have_attribute("data-status", "undone", timeout=5000)
    expect(card.locator(".status")).to_have_text("Undone")
    expect(card.locator(".reply")).to_have_css("text-decoration-line", "line-through")
    expect(card.locator("button.undo")).to_have_count(0)
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
    assert index.read_text() == original
    expect(page.locator("#title")).to_have_text("Old title")
    expect(ov(page).locator(".pin")).to_have_count(0)  # put away, like a resolved comment
    assert stored(ext)[0]["status"] == "undone" and stored(ext)[0]["reply"] == "Renamed the title"
    assert subprocess.run(["git", "status", "--porcelain"], cwd=ext.source, capture_output=True, text=True).stdout \
        == "?? .review/\n"
    assert not [x for x in ext.t3_calls() if "Undo your change" in x["stdin"]]


def comment_done_by_agent(ext, page, panel, edit):
    pick_folder(ext, panel)
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("Better title")
    ov(page).locator(".dialog textarea").press("ControlOrMeta+Enter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    return c, done_by_agent(ext, page, panel, c, edit)


def test_undo_outside_git_puts_the_files_back(real):
    ext = real
    index = ext.source / "index.html"
    original = index.read_text()
    page = ext.page("/")
    panel = ext.panel(page)
    c, card = comment_done_by_agent(ext, page, panel, lambda: index.write_text(original.replace("Old title", "New title")))
    page.evaluate("window.__mark = 2")
    card.locator("button.undo").click()
    expect(card).to_have_attribute("data-status", "undone", timeout=5000)
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
    assert index.read_text() == original
    expect(page.locator("#title")).to_have_text("Old title")
    assert not (ext.source / ".git").exists()
    assert not [x for x in ext.t3_calls() if "Undo your change" in x["stdin"]]


def test_undo_after_a_later_edit_asks_the_agent(real):
    ext = real
    index = ext.source / "index.html"
    page = ext.page("/")
    panel = ext.panel(page)
    c, card = comment_done_by_agent(ext, page, panel,
                                    lambda: index.write_text(index.read_text().replace("Old title", "New title")))
    index.write_text(index.read_text().replace("New title", "Newer title"))  # the same line, edited again
    card.locator("button.undo").click()
    expect(panel.locator(".toast")).to_contain_text("asked your agent", timeout=5000)
    [ask] = [x for x in ext.t3_calls() if "Undo your change" in x["stdin"]]
    assert ask["argv"] == ["thread", "send", "t-new1", "-"] and c["id"] in ask["stdin"]
    assert "Newer title" in index.read_text()
    expect(card).to_have_attribute("data-status", "done")
    page.evaluate("window.__mark = 3")
    ext.outcome(c["id"], "undone", "Put the old title back")  # the agent did it
    expect(card).to_have_attribute("data-status", "undone", timeout=5000)
    page.wait_for_function("window.__mark === undefined", timeout=5000)


def test_publish_a_change_made_for_a_site_served_elsewhere(real):
    """done with live false: no reload, the card waits with the preview; Publish asks the thread to
    deploy; done with live true reloads the page."""
    ext = real
    page = ext.page("/")
    panel = ext.panel(page)
    pick_folder(ext, panel)
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("Better title")
    ov(page).locator(".dialog textarea").press("ControlOrMeta+Enter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = ext.comments()
    card = panel.locator(f'.card[data-id="{c["id"]}"]')
    ext.outcome(c["id"], "working")
    expect(card).to_have_attribute("data-status", "working", timeout=5000)
    previews = ext.source / ".review" / "previews"
    previews.mkdir()
    page.locator("#title").screenshot(path=str(previews / f"{c['id']}.png"))
    page.evaluate("window.__mark = 1")
    ext.outcome(c["id"], "done", "Renamed the title", live=False, preview=f".review/previews/{c['id']}.png")
    expect(card).to_have_attribute("data-live", "false", timeout=5000)
    expect(card.locator("img.preview")).to_have_attribute("src", re.compile("^data:image/png;base64,"))
    expect(ov(page).locator(".pin")).to_have_attribute("data-live", "false")
    s = stored(ext)[0]
    assert s["live"] is False and s["preview"] == f".review/previews/{c['id']}.png"
    assert "waiting to be published" in (ext.source / ".review" / "comments.md").read_text()
    page.wait_for_timeout(800)
    assert page.evaluate("window.__mark") == 1

    panel.locator("#publish").click()
    expect(card).to_have_attribute("data-status", "working", timeout=5000)
    [ask] = [x for x in ext.t3_calls() if "Publish the changes" in x["stdin"]]
    assert ask["argv"] == ["thread", "send", "t-new1", "-"] and c["id"] in ask["stdin"]
    assert stored(ext)[0]["status"] == "working" and stored(ext)[0]["publishing"] is True

    ext.outcome(c["id"], "done", "Published", live=True)
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
    expect(card).to_have_attribute("data-status", "done")
    expect(card).not_to_have_attribute("data-live", "false")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "done")
    s = stored(ext)[0]
    assert s["live"] is True and "publishing" not in s and "preview" not in s


def test_outcomes_missed_while_away_come_back(real):
    """The agent's outcome was saved in the folder but never reached the browser (the app was stopped
    or the message lost): when the extension connects again, the app sends it."""
    ext = real
    page = ext.page("/")
    panel = ext.panel(page)
    pick_folder(ext, panel)
    comment_on_selection(page, "Say which section")
    card = panel.locator(".card")
    expect(card).to_have_attribute("data-status", "sent", timeout=10000)
    ext.sw.evaluate("() => { port.disconnect(); port = null; watching = null; }")  # the app stops
    items = stored(ext)
    items[0].update(status="done", reply="Named the section")  # saved, the push lost
    (ext.source / ".review" / "comments.json").write_text(json.dumps(items))
    page.wait_for_timeout(500)
    expect(card).to_have_attribute("data-status", "sent")
    page.evaluate("window.__mark = 1")
    ext.sw.evaluate("hello()")  # connects again, like the reconnect alarm
    expect(card).to_have_attribute("data-status", "done", timeout=5000)
    expect(card.locator(".reply")).to_have_text("Named the section")
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
