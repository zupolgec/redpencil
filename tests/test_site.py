"""Site mode: the panel on a site served by something else (Herd, a dev server), through the
snippet; the agent edits the site's source."""
import json, urllib.error, urllib.request

from playwright.sync_api import expect

from conftest import A1, C3
from test_panel import mark_page, row, still_marked


def test_snippet_on_a_site(site, page):
    """Each page shows its own comments, the others are a click away; the agent edits the source."""
    site.comments([dict(A1, page="/"), C3])
    page.goto(site.site)
    expect(row(page, "a1")).to_be_visible()
    expect(row(page, "c3")).to_have_count(0)
    other = page.locator("#rv-items .other")
    expect(other).to_have_count(1)
    expect(other).to_contain_text("Mockup title")
    other.click()
    expect(page).to_have_url(site.site + "other.html")
    expect(row(page, "c3")).to_be_visible()
    page.locator("#q1").click(button="right")
    page.locator("#rv-dlg textarea").fill("Paragraph too short")
    page.locator("#rv-dlg textarea").press("Enter")
    expect(page.locator("#rv-items .it")).to_have_count(2)
    new = [c for c in site.comments() if c["text"] == "Paragraph too short"][0]
    assert new["page"] == "/other.html" and new["selector"] == "#q1"
    site.script_steps([{"wait": 1}, {"replace": ["other.html", "Old mockup", "New mockup"]},
                       {"outcome": ["c3", "done", "Changed"]}])
    mark_page(page)
    row(page, "c3").locator("button.run").click()
    expect(page.locator("#t2")).to_have_text("New mockup", timeout=10000)
    expect(page.locator("#rv-job")).to_contain_text("Done", timeout=10000)
    assert still_marked(page)
    prompt = (site.work / "prompt.txt").read_text()
    assert site.site.rstrip("/") in prompt and str(site.source.resolve()) in prompt
    assert "- Page: /other.html" in (site.work / "comments.md").read_text()


def test_session_waits_for_a_site(site, page):
    site.comments([dict(A1, page="/")])
    waiting = site.wait()
    try:
        page.goto(site.site)
        expect(page.locator("#rv-run")).to_have_attribute("aria-label", "Send the open comments to your agent session", timeout=5000)
        page.locator("#rv-run").click()
        out, err = waiting.communicate(timeout=10)
        assert waiting.returncode == 0, err
        assert "Write it better" in out and "Page: /" in out and site.site.rstrip("/") in out and "--site" in out
    finally:
        waiting.kill()


def post(url, origin):
    r = urllib.request.Request(url + "__comment", method="POST", headers={"Origin": origin},
                               data=json.dumps({"action": "add", "text": "From elsewhere"}).encode())
    try:
        return urllib.request.urlopen(r).status
    except urllib.error.HTTPError as e:
        return e.code


def test_other_sites_cannot_write(site):
    assert post(site.url, "https://evil.example") == 403
    assert post(site.url, site.site.rstrip("/")) == 200
    assert [c["text"] for c in site.comments()] == ["From elsewhere"]
    try:
        urllib.request.urlopen(urllib.request.Request(site.url + "__comments", headers={"Origin": "https://evil.example"}))
        assert False, "read from another site"
    except urllib.error.HTTPError as e:
        assert e.code == 403
