"""Phone view in the extension: the tab shows the page in a 390×844 frame, laid out as a phone
shows it (the phone's media queries), with the overlay working inside; comments made there say so,
and the agent's message too. The side panel switches between the computer and the phone view."""
import json, re, shutil

import pytest
from playwright.sync_api import expect

from conftest import EXT, EXT_ID, Ext
from test_ext_real_host import host_bin, pick_folder  # noqa: F401 (a fixture)

PHONE = f"chrome-extension://{EXT_ID}/phone.html"


def ov(target):
    return target.locator("redpencil-overlay")


def phone(ext, page, path="/"):
    """The frame with the site inside the phone view."""
    want = ext.origin + path
    for _ in range(100):
        for f in page.frames:
            if f.url == want:
                f.wait_for_load_state()
                ov(f).wait_for(state="attached")
                return f
        page.wait_for_timeout(50)
    raise AssertionError(f"no phone frame on {want}: {[f.url for f in page.frames]}")


def to_phone(ext, page, panel):
    b = panel.locator("#view")
    expect(b).to_have_attribute("aria-label", "Phone view")
    b.click()
    expect(page).to_have_url(re.compile("^" + re.escape(PHONE) + r"\?"))
    return phone(ext, page)


def test_phone_view_comment_and_back(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    # a comment made on the computer is there in the phone too
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("From the computer")
    ov(page).locator(".dialog textarea").press("Enter")
    expect(ov(page).locator(".pin")).to_have_count(1)

    f = to_phone(ext, page, panel)
    assert f.evaluate("innerWidth") == 390
    assert f.evaluate("innerHeight") <= 844
    assert f.evaluate("matchMedia('(max-width: 400px)').matches")
    expect(panel.locator("#view")).to_have_attribute("aria-label", "Computer view")
    expect(panel.locator("#page-name")).to_have_text("/")
    expect(panel.locator(".card")).to_have_count(1)
    expect(ov(f).locator(".pin")).to_have_count(1)

    # a red block: the screenshot of the spot must show it (the frame is somewhere in the tab)
    f.evaluate("""() => { const d = document.createElement('div'); d.id = 'red';
      d.style.cssText = 'height:120px;background:#ff0000'; document.querySelector('#one').prepend(d); }""")
    f.locator("#red").click(button="right")
    dlg = ov(f).locator(".dialog")
    expect(dlg.locator("img.shot")).to_be_visible(timeout=5000)
    dlg.locator("textarea").fill("Too small on the phone")
    dlg.locator("textarea").press("Enter")
    expect(dlg).to_have_count(0)
    expect(ov(f).locator(".pin")).to_have_count(2)
    expect(panel.locator(".card")).to_have_count(2)
    c = next(x for x in ext.comments() if x["text"] == "Too small on the phone")
    assert c["view"] == "phone" and c["page"] == "/" and c["selector"] == "#red" and c["origin"] == ext.origin
    assert c["viewport"]["w"] == 390
    assert "view" not in next(x for x in ext.comments() if x["text"] == "From the computer")
    centre = page.evaluate("""async src => { const im = new Image(); im.src = src; await im.decode();
      const cv = document.createElement('canvas'); cv.width = im.width; cv.height = im.height;
      const g = cv.getContext('2d'); g.drawImage(im, 0, 0);
      return [...g.getImageData(im.width >> 1, im.height >> 1, 1, 1).data].slice(0, 3); }""", c["shot"])
    assert centre[0] > 200 and centre[1] < 60 and centre[2] < 60, centre

    # the panel moves the page inside the phone
    panel.locator(f'.card[data-id="{c["id"]}"]').click()
    expect(ov(f).locator(".mark")).to_have_count(1)

    panel.locator("#view").click()
    expect(page).to_have_url(ext.origin + "/")
    expect(ov(page).locator(".pin")).to_have_count(1)  # the red block was only in the phone
    expect(panel.locator(".card")).to_have_count(2)
    assert page.evaluate("innerWidth") == 1280
    expect(panel.locator("#view")).to_have_attribute("aria-label", "Phone view")


def test_navigation_stays_in_the_phone(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    f = to_phone(ext, page, panel)
    f.evaluate("location.href = '/other.html'")
    f = phone(ext, page, "/other.html")
    assert f.evaluate("innerWidth") == 390
    expect(panel.locator("#page-name")).to_have_text("/other.html")
    expect(page).to_have_url(re.compile(re.escape("other.html") + "$"))
    expect(page).to_have_title("Other page")
    f.locator("#q1").click(button="right")
    ov(f).locator(".dialog textarea").fill("Phone, other page")
    ov(f).locator(".dialog textarea").press("Enter")
    [c] = ext.comments()
    assert c["page"] == "/other.html" and c["view"] == "phone"
    page.reload()  # the phone view stays on the same page
    phone(ext, page, "/other.html")
    panel.locator("#view").click()
    expect(page).to_have_url(ext.origin + "/other.html")


def test_a_comment_on_another_page_opens_in_the_phone(ext):
    page = ext.page("/other.html")
    page.locator("#q1").click(button="right")
    ov(page).locator(".dialog textarea").fill("Elsewhere")
    ov(page).locator(".dialog textarea").press("Enter")
    page.goto(ext.origin + "/")
    panel = ext.panel(page)
    to_phone(ext, page, panel)
    panel.locator("#other-list a").click()
    f = phone(ext, page, "/other.html")
    assert f.evaluate("innerWidth") == 390
    expect(ov(f).locator(".pin")).to_have_count(1)


def test_a_site_that_refuses_frames(tmp_path, pw):
    e = Ext(tmp_path, pw, deny_frames=True)
    try:
        page = e.page("/")
        panel = e.panel(page)
        f = to_phone(e, page, panel)
        assert f.evaluate("innerWidth") == 390
        f.locator("#p1").click(button="right")
        ov(f).locator(".dialog textarea").fill("Fine")
        ov(f).locator(".dialog textarea").press("Enter")
        assert e.comments()[0]["view"] == "phone"
        # only that tab lets the site into a frame
        rules = e.sw.evaluate("chrome.declarativeNetRequest.getSessionRules()")
        assert len(rules) == 1 and rules[0]["condition"]["tabIds"] == [e.tab(page)]
        panel.locator("#view").click()
        expect(page).to_have_url(e.origin + "/")
        for _ in range(50):
            if not e.sw.evaluate("chrome.declarativeNetRequest.getSessionRules()"):
                break
            page.wait_for_timeout(50)
        assert e.sw.evaluate("chrome.declarativeNetRequest.getSessionRules()") == []
        assert not e.errors, e.errors
    finally:
        e.close()


def test_frame_rule_is_only_for_the_site_itself(tmp_path, pw):
    """The headers that keep a site out of frames go only for the site's own origin: a subdomain
    framed in the same tab keeps them (the rule used to match every subdomain)."""
    e = Ext(tmp_path, pw, deny_frames=True)
    try:
        port = e.origin.rsplit(":", 1)[1]
        site = f"http://localhost:{port}"
        page = e.ctx.new_page()
        page.goto(site + "/")
        e.sw.evaluate("t => togglePhone(t)", e.tab(page))
        expect(page).to_have_url(re.compile("^" + re.escape(PHONE) + r"\?"))

        def framed(url):
            """Loads url in a new frame of phone.html; True if the page got in."""
            page.evaluate("""u => new Promise(r => { const f = document.createElement('iframe');
              f.onload = r; f.src = u; document.body.append(f); })""", url)
            page.wait_for_timeout(200)
            for f in page.frames:
                if f.url == url:
                    try:
                        return f.evaluate("document.title") != ""
                    except Exception:
                        return False
            return False

        assert framed(site + "/other.html")  # the site itself: allowed in the phone view
        assert not framed(f"http://sub.localhost:{port}/other.html")  # a subdomain: still refused
        [rule] = e.sw.evaluate("chrome.declarativeNetRequest.getSessionRules()")
        assert rule["condition"]["resourceTypes"] == ["sub_frame"]
    finally:
        e.close()


def test_italian_labels():
    it = json.loads((EXT / "_locales" / "it" / "messages.json").read_text())
    assert it["phoneView"]["message"] == "Vista telefono" and it["computerView"]["message"] == "Vista computer"


@pytest.mark.skipif(not shutil.which("go"), reason="needs Go to build the host")
def test_agent_message_says_phone(tmp_path, pw, host_bin):  # noqa: F811
    e = Ext(tmp_path, pw, host=host_bin)
    try:
        page = e.page("/")
        panel = e.panel(page)
        pick_folder(e, panel)
        f = to_phone(e, page, panel)
        f.locator("#p1").click(button="right")
        dlg = ov(f).locator(".dialog")
        dlg.locator("textarea").fill("Bigger on the phone")
        dlg.locator("button.send").click()
        expect(ov(f).locator(".pin")).to_have_attribute("data-status", "sent", timeout=10000)
        [start] = [x for x in e.t3_calls() if x["argv"][:2] == ["thread", "start"]]
        assert "- View: phone (made on the page as a phone shows it, 390 px wide)" in start["stdin"]
        assert '"view": "phone"' in (e.source / ".review" / "comments.json").read_text()
        assert not e.errors, e.errors
    finally:
        e.close()
