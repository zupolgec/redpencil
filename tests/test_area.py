"""Block 6: a box dragged over the page."""
from playwright.sync_api import expect


def drag(page, x1, y1, x2, y2):
    page.locator("#rv-area").click()
    page.mouse.move(x1, y1)
    page.mouse.down()
    page.mouse.move((x1 + x2) / 2, (y1 + y2) / 2)
    page.mouse.move(x2, y2)
    page.mouse.up()


def comment(page, text):
    page.locator("#rv-dlg textarea").fill(text)
    page.locator("#rv-dlg textarea").press("Enter")
    expect(page.locator("#rv-dlg")).to_have_count(0)


def test_box_on_the_page(server, page):
    page.goto(server.url)
    box = page.locator("#photo").bounding_box()
    drag(page, box["x"] + 10, box["y"] + 10, box["x"] + 110, box["y"] + 60)
    comment(page, "This corner is too dark")
    c = server.comments()[0]
    a = c["area"]
    assert c["selector"] == "#photo" and all(abs(a[k] - v) <= 1 for k, v in dict(x=10, y=10, w=100, h=50).items())
    assert f"- Area: {a['w']}×{a['h']} px at {a['x']}, {a['y']} inside the element" in (server.work / "comments.md").read_text()
    shown = page.locator("#rv-pins .rv-area")
    expect(shown).to_have_count(1)
    b = shown.bounding_box()
    assert abs(b["x"] - (box["x"] + 10)) < 3 and abs(b["width"] - 100) < 3
