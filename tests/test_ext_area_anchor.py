"""A box drawn on a centered layout stays on its content when the layout moves: a wider or
narrower window, the side panel opening or closing, the phone view."""
from playwright.sync_api import expect

from test_ext_overlay import ov

CENTERED = """<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Centered</title>
<style>body{margin:0;font:16px/1.5 sans-serif} section{background:#eee;padding:40px 0}
.wrap{max-width:600px;margin:0 auto;background:#fff} .card{margin:20px;padding:20px;background:#ddd}</style></head>
<body><section><div class="wrap"><h1>Centered page</h1>
<div class="card" id="card">A card in the middle of the page, with some words in it.</div>
<p id="p">A paragraph under the card, long enough to wrap when the column gets narrow.</p></div></section></body></html>"""


def draw(page, panel, x1, y1, x2, y2, text):
    panel.locator("#box").click()
    expect(ov(page).locator(".draw")).to_be_visible()
    page.mouse.move(x1, y1)
    page.mouse.down()
    page.mouse.move((x1 + x2) / 2, (y1 + y2) / 2)
    page.mouse.move(x2, y2)
    page.mouse.up()
    dlg = ov(page).locator(".dialog")
    dlg.locator("textarea").fill(text)
    dlg.locator("textarea").press("Enter")
    expect(dlg).to_have_count(0)


def near(a, b, tol=3):
    return abs(a - b) <= tol


def test_box_follows_centered_content_on_resize(ext):
    (ext.source / "centered.html").write_text(CENTERED)
    page = ext.page("/centered.html")
    panel = ext.panel(page)
    wrap = page.locator(".wrap").bounding_box()
    card = page.locator("#card").bounding_box()
    # slightly wider than the centered column, like a hand-drawn box usually is
    draw(page, panel, wrap["x"] - 8, card["y"] - 6, wrap["x"] + wrap["width"] + 8, card["y"] + card["height"] + 6, "Wider")
    # a box inside the card, around its first words
    draw(page, panel, card["x"] + 10, card["y"] + 10, card["x"] + 160, card["y"] + 40, "Inner")
    [wide, inner] = sorted(ext.comments(), key=lambda c: c["text"] != "Wider")
    assert wide["area"]["w"] > wrap["width"]
    # kept to the element that fits each box best, not to the full-width section around the column
    assert wide["anchor"]["selector"] == "#card" and inner["anchor"]["selector"] == "#card"
    areas = ov(page).locator(".area")
    expect(areas).to_have_count(2)
    before = [areas.nth(i).bounding_box() for i in range(2)]
    pins = ov(page).locator(".pin")
    pins_before = [pins.nth(i).bounding_box() for i in range(2)]

    page.set_viewport_size({"width": 1000, "height": 800})  # the side panel opened: the column moves left
    shift = page.locator(".wrap").bounding_box()["x"] - wrap["x"]
    assert near(shift, -140)
    page.wait_for_timeout(300)
    after = [areas.nth(i).bounding_box() for i in range(2)]
    pins_after = [pins.nth(i).bounding_box() for i in range(2)]
    for b, a in zip(before, after):
        assert near(a["x"], b["x"] + shift) and near(a["y"], b["y"]) and near(a["width"], b["width"]), (b, a)
    for b, a in zip(pins_before, pins_after):
        assert near(a["x"], b["x"] + shift) and near(a["y"], b["y"]), (b, a)

    # after a reload too, at this width
    page.reload()
    expect(ov(page).locator(".area")).to_have_count(2)
    page.wait_for_timeout(300)
    reloaded = [ov(page).locator(".area").nth(i).bounding_box() for i in range(2)]
    for b, a in zip(before, reloaded):
        assert near(a["x"], b["x"] + shift) and near(a["y"], b["y"]), (b, a)


def test_old_box_without_anchor_stays_where_it_was_drawn(ext):
    (ext.source / "centered.html").write_text(CENTERED)
    page = ext.page("/centered.html")
    ext.sw.evaluate("""o => chrome.storage.local.set({['comments:' + o]: [{id: 'old1', origin: o, page: '/centered.html',
      title: 'Centered', quote: null, element: null, selector: null, area: {x: 300, y: 120, w: 200, h: 60},
      viewport: {w: 1280, h: 800}, text: 'Old', created: '2026-12-01T10:00:00Z', status: 'saved', reply: null,
      thread: null, shot: null}]})""", ext.origin)
    area = ov(page).locator(".area")
    expect(area).to_have_count(1)
    page.set_viewport_size({"width": 1000, "height": 800})
    page.wait_for_timeout(300)
    b = area.bounding_box()
    assert near(b["x"], 300) and near(b["y"], 120) and near(b["width"], 200)
