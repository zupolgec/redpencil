"""Phone view: reviewing a page from a desktop browser as a phone shows it (390 px wide, the
phone's media queries on), with the comments of the same page."""
import json, re, shutil, urllib.request

from playwright.sync_api import expect

from conftest import A1, SRC, Server, Site
from test_panel import row
from test_site import chrome  # noqa: F401 (fixture)


def phone(page):
    """The page inside the phone frame."""
    page.wait_for_selector("#rv-phone")
    f = page.frame(name="rv-phone")
    f.wait_for_load_state()
    return f


def test_phone_view_of_a_page(server, page):
    """The page is 390 px wide, the panel stays outside on the right, a comment knows it came from the phone."""
    page.goto(server.url + "__review/phone?page=%2Findex.html")
    f = phone(page)
    assert f.evaluate("innerWidth") == 390
    assert f.evaluate("matchMedia('(max-width: 400px)').matches")
    expect(page.locator("#rv-side")).to_be_visible()  # outside the phone, as wide as on a computer
    assert page.locator("#rv-side").bounding_box()["width"] >= 320
    expect(f.locator("#rv-side")).to_have_count(0)
    f.locator("#p1").click(button="right")
    f.locator("#rv-dlg textarea").fill("Too small on the phone")
    f.locator("#rv-dlg textarea").press("Enter")
    expect(page.locator("#rv-items .it")).to_have_count(1)
    c = server.comments()[0]
    assert c["view"] == "phone" and c["page"] == "index.html" and c["selector"] == "#p1"
    assert "- View: phone" in (server.work / "comments.md").read_text()
    expect(f.locator("#rv-pins .rv-n")).to_have_count(1)
    page.locator("#rv-items .it").click()  # the panel outside moves the page inside
    expect(f.locator("#p1")).to_have_class(re.compile("rv-mark"))


def test_phone_comment_is_seen_from_the_computer(server, page):
    server.comments([dict(A1, page="index.html", view="phone")])
    page.goto(server.url)
    expect(row(page, "a1")).to_be_visible()
    page.goto(server.url + "__review/phone?page=%2Findex.html")
    phone(page)
    expect(page.locator('#rv-items .it[data-id="a1"]')).to_be_visible()


def test_switch_between_computer_and_phone(server, page):
    page.goto(server.url)
    b = page.locator("#rv-view")
    expect(b).to_have_attribute("aria-label", "Phone view")
    b.click()
    expect(page).to_have_url(re.compile(r"/__review/phone\?page=%2F(index\.html)?$"))
    phone(page)
    expect(page.locator("#rv-view")).to_have_attribute("aria-label", "Computer view")
    page.locator("#rv-view").click()
    expect(page).to_have_url(re.compile(re.escape(server.url) + r"(index\.html)?$"))
    expect(page.locator("#rv-phone")).to_have_count(0)


def test_italian_labels(tmp_path, page):
    s = Server(tmp_path, SRC / "review.py", extra=["--lang", "it"])
    try:
        page.goto(s.url)
        expect(page.locator("#rv-view")).to_have_attribute("aria-label", "Vista telefono")
        page.goto(s.url + "__review/phone?page=%2Findex.html")
        phone(page)
        expect(page.locator("#rv-view")).to_have_attribute("aria-label", "Vista computer")
    finally:
        s.stop()


def test_navigation_and_live_update_stay_in_the_phone(server, page):
    server.comments([dict(A1, page="other.html")])
    page.goto(server.url + "__review/phone?page=%2Findex.html")
    f = phone(page)
    page.locator("#rv-items a.other").click()  # a comment on another page: opens it in the phone
    expect(page.locator('#rv-items .it[data-id="a1"]')).to_be_visible()
    f = page.frame(name="rv-phone")
    assert f.url == server.url + "other.html"
    expect(page).to_have_url(re.compile(r"/__review/phone\?page=%2Fother\.html$"))
    expect(page.locator("#rv-side")).to_have_count(1)
    f.evaluate("window.__mark = 1")
    (server.report / "other.html").write_text((server.report / "other.html").read_text().replace("Old mockup", "New mockup"))
    expect(f.locator("#t2")).to_have_text("New mockup", timeout=10000)
    assert f.evaluate("window.__mark") == 1  # replaced, not reloaded
    assert page.frame(name="rv-phone").evaluate("innerWidth") == 390


def test_wait_says_the_comment_is_from_the_phone(server, page):
    server.comments([dict(A1, page="index.html", view="phone")])
    waiting = server.wait()
    try:
        page.goto(server.url + "__review/phone?page=%2Findex.html")
        phone(page)
        expect(page.locator("#rv-run")).to_have_attribute("aria-label", "Send the open comments to your agent session", timeout=5000)
        page.locator("#rv-run").click()
        out, err = waiting.communicate(timeout=10)
        assert waiting.returncode == 0, err
        assert "- View: phone" in out and "390" in out
    finally:
        waiting.kill()


def test_phone_option_opens_the_phone_view(tmp_path):
    s = Server(tmp_path, SRC / "review.py", extra=["--phone"])
    try:
        url = json.loads((s.work / "server.json").read_text())["page"]
        assert url == s.url + "__review/phone?page=%2Findex.html"
        assert 'id="rv-phone"' in urllib.request.urlopen(url).read().decode()
    finally:
        s.stop()


def test_only_pages_of_the_review_in_the_phone(server):
    for bad in ("https%3A%2F%2Fevil.example%2F", "%2F%2Fevil.example%2F"):
        try:
            urllib.request.urlopen(server.url + "__review/phone?page=" + bad)
            assert False, bad
        except urllib.error.HTTPError as e:
            assert e.code == 400


def test_phone_view_of_a_site(site, page):
    """A site on another origin: the panel can't leave the frame, it stays inside as on a phone."""
    page.goto(site.url + "__review/phone?page=%2Fother.html")
    f = phone(page)
    assert f.url == site.site + "other.html"
    assert f.evaluate("innerWidth") == 390
    expect(f.locator("#rv-tab")).to_be_visible()
    f.locator("#q1").click(button="right")
    f.locator("#rv-dlg textarea").fill("Phone comment on the site")
    f.locator("#rv-dlg textarea").press("Enter")
    expect(f.locator("#rv-items .it")).to_have_count(1)
    c = site.comments()[0]
    assert c["view"] == "phone" and c["page"] == "/other.html"
    f.locator("#rv-tab").click()
    f.locator("#rv-view").click()
    expect(page).to_have_url(site.site + "other.html")


def test_switch_to_phone_from_a_site(site, page):
    page.goto(site.site + "other.html")
    page.locator("#rv-view").click()
    expect(page).to_have_url(site.url + "__review/phone?page=%2Fother.html")
    expect(phone(page).locator("#rv-side")).to_have_count(1)


def test_phone_view_with_the_extension(tmp_path, chrome):  # noqa: F811
    s = Site(tmp_path)
    try:
        sw = chrome.service_workers[0] if chrome.service_workers else chrome.wait_for_event("serviceworker")
        sw.evaluate("o => enable(o)", s.site.rstrip("/"))
        page = chrome.new_page()
        page.goto(s.url + "__review/phone?page=%2F")
        f = phone(page)
        expect(f.locator("#rv-side")).to_have_count(1, timeout=5000)
        f.locator("#p2").click(button="right")
        f.locator("#rv-dlg textarea").fill("From the phone")
        f.locator("#rv-dlg textarea").press("Enter")
        expect(f.locator("#rv-items .it")).to_have_count(1)
        assert s.comments()[0]["view"] == "phone"
    finally:
        s.stop()
