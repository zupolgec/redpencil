"""`redpencil open` with the extension: the page it serves gets the overlay without a click on the
icon, and the panel already knows the project folder and the thread of the session that opened it
(the host's registry, `site` request). Real host built from host/, fake t3, HOME of the test."""
import json, re, shutil, subprocess

import pytest
from playwright.sync_api import expect

from conftest import Ext, HERE
from test_ext_overlay import select
from test_ext_real_host import host_bin  # noqa: F401  (fixture)

pytestmark = pytest.mark.skipif(not shutil.which("go"), reason="needs Go to build the host")


@pytest.fixture
def opened(tmp_path, pw, host_bin):  # noqa: F811
    ext = Ext(tmp_path, pw, host=host_bin)
    review = tmp_path / "review"
    shutil.copytree(HERE / "page", review)
    run = lambda *args: subprocess.run([str(host_bin), *args], env=ext.env, check=True, capture_output=True, text=True)
    out = run("open", str(review / "index.html"), "--no-browser", "--thread", "t-old").stdout
    url = re.search(r"Review open at (\S+)", out).group(1)
    yield ext, review, url, run
    try:
        run("close", str(review))
    finally:
        ext.close()
    assert not ext.errors, ext.errors


def comments_of(ext, origin):
    return ext.sw.evaluate("async o => (await chrome.storage.local.get('comments:' + o))['comments:' + o] || []", origin)


def test_open_page_comes_with_overlay_folder_and_thread(opened):
    ext, review, url, run = opened
    origin = re.match(r"https?://[^/]+", url).group(0)
    page = ext.ctx.new_page()
    page.on("pageerror", lambda e: ext.errors.append(str(e)))
    page.goto(url)
    ov = page.locator("redpencil-overlay")
    ov.wait_for(state="attached", timeout=10000)  # on without the icon

    panel = ext.panel(page)
    expect(panel.locator("#folder-set")).to_be_visible(timeout=10000)
    expect(panel.locator("#folder-name")).to_have_text("review")
    expect(panel.locator("#folder-form")).to_be_hidden()
    expect(panel.locator("#target")).to_have_value("t-old", timeout=10000)
    expect(panel.locator("#target option:checked")).to_have_text("This session: Homepage review")
    expect(panel.locator('#target option[value="t-old"]')).to_have_count(1)

    select(page, "#p1", "first section")
    ov.locator("#comment-btn").click()
    dlg = ov.locator(".dialog")
    dlg.locator("textarea").fill("Shorter")
    dlg.locator("button.send").click()
    expect(ov.locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    calls = [x for x in ext.t3_calls() if x["argv"][:2] != ["thread", "list"]]
    assert [x["argv"] for x in calls] == [["thread", "send", "t-old", "-"]]
    assert "Shorter" in calls[0]["stdin"]
    [c] = comments_of(ext, origin)
    stored = json.loads((review / ".review" / "comments.json").read_text())
    assert [s["id"] for s in stored] == [c["id"]] and stored[0]["thread"] == "t-old"

    # the user's choice stays, until the registry says something new
    panel.locator("#target").select_option("new")
    panel.close()
    panel = ext.panel(page)
    expect(panel.locator("#target option")).to_have_count(2, timeout=10000)
    expect(panel.locator("#target")).to_have_value("new")
    panel.close()
    run("open", str(review / "index.html"), "--no-browser", "--thread", "t-other")
    panel = ext.panel(page)
    expect(panel.locator("#target")).to_have_value("t-other", timeout=10000)
    expect(panel.locator("#target option:checked")).to_have_text("This session")


def test_first_load_of_a_newly_opened_page_gets_the_overlay(opened, tmp_path):
    # another page opened while the browser is already running: its very first load shows the
    # overlay, without reloading
    ext, review, url, run = opened
    other = tmp_path / "other"
    shutil.copytree(HERE / "page", other)
    out = run("open", str(other / "index.html"), "--no-browser").stdout
    other_url = re.search(r"Review open at (\S+)", out).group(1)
    try:
        page = ext.ctx.new_page()
        # the service worker asleep, as when Chrome has been idle: the page load wakes it
        cdp = page.context.new_cdp_session(page)
        cdp.send("ServiceWorker.enable")
        cdp.send("ServiceWorker.stopAllWorkers")
        page.goto(other_url)
        page.locator("redpencil-overlay").wait_for(state="attached", timeout=10000)
    finally:
        run("close", str(other))



def comment_on(ext, url, text="Shorter"):
    """An auto-enabled page, a comment on a quote: the dialog, open."""
    page = ext.ctx.new_page()
    page.on("pageerror", lambda e: ext.errors.append(str(e)))
    page.goto(url)
    ov = page.locator("redpencil-overlay")
    ov.wait_for(state="attached", timeout=10000)
    select(page, "#p1", "first section")
    ov.locator("#comment-btn").click()
    dlg = ov.locator(".dialog")
    dlg.locator("textarea").fill(text)
    return page, ov, dlg


def test_open_page_comments_have_a_screenshot(opened):
    # the page turned on by itself (no click on the icon, so no activeTab): the screenshot still comes,
    # thanks to the permission on all sites accepted at install, and reaches the folder
    ext, review, url, run = opened
    origin = re.match(r"https?://[^/]+", url).group(0)
    page, ov, dlg = comment_on(ext, url)
    expect(dlg.locator("img.shot")).to_be_visible()
    dlg.locator("button.send").click()
    expect(ov.locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [c] = comments_of(ext, origin)
    assert c["shot"].startswith("data:image/png;base64,")
    assert (review / ".review" / "shots" / f"{c['id']}.png").stat().st_size > 100


def test_open_with_prompt_adds_the_owner_instructions(opened, tmp_path):
    ext, review, url, run = opened
    prompt = tmp_path / "review-prompt.md"
    prompt.write_text("Rigenera il file unico alla fine.\n")
    run("open", str(review / "index.html"), "--no-browser", "--thread", "t-old", "--prompt", str(prompt))
    page = ext.ctx.new_page()
    page.on("pageerror", lambda e: ext.errors.append(str(e)))
    page.goto(url)
    ov = page.locator("redpencil-overlay")
    ov.wait_for(state="attached", timeout=10000)
    panel = ext.panel(page)
    expect(panel.locator("#target")).to_have_value("t-old", timeout=10000)

    select(page, "#p1", "first section")
    ov.locator("#comment-btn").click()
    dlg = ov.locator(".dialog")
    dlg.locator("textarea").fill("Shorter")
    dlg.locator("button.send").click()
    expect(ov.locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
    [call] = [x for x in ext.t3_calls() if x["argv"][:2] == ["thread", "send"]]
    message = call["stdin"]
    assert "Shorter" in message
    assert message.index("Extra instructions from the owner of this folder") > message.index("Limits:")
    assert "> Rigenera il file unico alla fine." in message
