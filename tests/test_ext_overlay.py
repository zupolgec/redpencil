"""The extension on any site: turned on from its icon, an overlay in a closed shadow root that
leaves the page as it is, comments on selected text, on an element (right click) or on a box."""
import re

from playwright.sync_api import expect

from conftest import Ext


def ov(page):
    return page.locator("redpencil-overlay")


def select(page, css, text):
    page.evaluate("""([s, t]) => { const n = document.querySelector(s).firstChild, i = n.data.indexOf(t);
      const r = document.createRange(); r.setStart(n, i); r.setEnd(n, i + t.length);
      const x = getSelection(); x.removeAllRanges(); x.addRange(r); }""", [css, text])


def layout(page):
    return page.evaluate("""() => { const b = document.body.getBoundingClientRect();
      return [innerWidth, innerHeight, document.documentElement.scrollWidth, document.documentElement.scrollHeight,
              b.x + scrollX, b.y + scrollY, b.width, b.height, getComputedStyle(document.body).marginRight, document.styleSheets.length]; }""")


def test_turned_on_for_the_whole_site(ext):
    page = ext.page("/", on=False)
    page.wait_for_timeout(500)
    expect(ov(page)).to_have_count(0)
    ext.turn_on(page)
    page.goto(ext.origin + "/other.html")  # every page of the site from now on
    expect(ov(page)).to_have_count(1)
    other = ext.ctx.new_page()  # another tab of the same site too
    other.goto(ext.origin + "/")
    expect(ov(other)).to_have_count(1)


def test_page_layout_untouched(ext):
    page = ext.page("/", on=False)
    before = layout(page)
    ext.turn_on(page)
    select(page, "#p1", "first section")
    expect(ov(page).locator("#comment-btn")).to_be_visible()
    assert layout(page) == before
    page.locator("#p2").click(button="right")
    ov(page).locator(".dialog textarea").fill("Bigger")
    ov(page).locator(".dialog textarea").press("Enter")
    expect(ov(page).locator(".pin")).to_have_count(1)
    assert layout(page) == before


def test_shadow_root_is_closed(tmp_path, pw):
    e = Ext(tmp_path, pw, host=False, open_shadow=False)
    try:
        page = e.page("/")
        assert page.evaluate("document.querySelector('redpencil-overlay').shadowRoot") is None
        assert page.evaluate("document.querySelectorAll('style, link[rel=stylesheet]').length") == 1  # the page's own
    finally:
        e.close()


def test_comment_on_selected_text(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    select(page, "#p1", "first section")
    btn = ov(page).locator("#comment-btn")
    expect(btn).to_be_visible()
    btn.click()
    dlg = ov(page).locator(".dialog")
    expect(dlg.locator("blockquote")).to_have_text("first section")
    dlg.locator("textarea").fill("Say which section")
    dlg.locator("textarea").press("Enter")
    expect(dlg).to_have_count(0)
    [c] = ext.comments()
    assert re.fullmatch(r"[a-z0-9]{8}", c["id"]) and re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z", c["created"])
    assert c["origin"] == ext.origin and c["page"] == "/" and c["title"] == "Test page"
    assert c["quote"] == "first section" and c["selector"] == "#p1"
    assert c["element"] == 'p "Text of the first section to comment on."'
    assert c["area"] is None and c["viewport"] == {"w": 1280, "h": 800}
    assert c["text"] == "Say which section" and c["status"] == "saved" and c["thread"] is None and c["reply"] is None
    pin = ov(page).locator(".pin")
    expect(pin).to_have_text("1")
    expect(pin).to_have_attribute("data-status", "saved")
    assert page.evaluate("CSS.highlights.size") == 1  # the quote is highlighted
    card = panel.locator(f'.card[data-id="{c["id"]}"]')
    expect(card).to_contain_text("Say which section")
    expect(card).to_contain_text("first section")
    expect(card).to_have_attribute("data-status", "saved")


def test_comment_on_an_element(ext):
    page = ext.page("/")
    page.locator("#p2").click(button="right")
    dlg = ov(page).locator(".dialog")
    expect(dlg).to_contain_text('p "Text of the second section."')
    dlg.locator("textarea").fill("Too grey")
    dlg.locator("button.save").click()
    expect(dlg).to_have_count(0)
    [c] = ext.comments()
    assert c["selector"] == "#p2" and c["quote"] is None and c["element"] == 'p "Text of the second section."'
    assert c["text"] == "Too grey" and c["status"] == "saved"


def test_comment_on_a_box(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    panel.locator("#box").click()
    box = page.locator("#photo").bounding_box()
    expect(ov(page).locator(".draw")).to_be_visible()
    page.mouse.move(box["x"] + 10, box["y"] + 10)
    page.mouse.down()
    page.mouse.move(box["x"] + 60, box["y"] + 40)
    page.mouse.move(box["x"] + 110, box["y"] + 60)
    page.mouse.up()
    dlg = ov(page).locator(".dialog")
    expect(dlg.locator("img.shot")).to_be_visible(timeout=5000)  # a screenshot of the spot
    dlg.locator("textarea").fill("Too dark")
    dlg.locator("textarea").press("Enter")
    [c] = ext.comments()
    a = c["area"]
    assert c["selector"] == "#photo"
    assert all(abs(a[k] - v) <= 1 for k, v in dict(x=box["x"] + 10, y=box["y"] + 10, w=100, h=50).items()), a
    assert c["shot"].startswith("data:image/png;base64,")
    expect(ov(page).locator(".area")).to_have_count(1)
    expect(panel.locator(".card img.shot")).to_be_visible()


def test_draft_survives_a_reload_and_esc_closes(ext):
    page = ext.page("/")
    page.locator("#p1").click(button="right")
    ov(page).locator(".dialog textarea").fill("Half a tho")
    page.reload()
    ta = ov(page).locator(".dialog textarea")
    expect(ta).to_have_value("Half a tho")
    ta.press("Shift+Enter")
    ta.press_sequentially("ught")
    expect(ta).to_have_value("Half a tho\nught")
    ta.press("Escape")
    expect(ov(page).locator(".dialog")).to_have_count(0)
    assert ext.comments() == []
    page.reload()
    page.wait_for_timeout(500)
    expect(ov(page).locator(".dialog")).to_have_count(0)


def test_draft_is_out_of_reach_of_the_page(ext):
    """The page's own scripts can neither read a draft nor plant one the user would then send."""
    page = ext.page("/")
    page.locator("#p1").click(button="right")
    ta = ov(page).locator(".dialog textarea")
    ta.fill("Private draft")
    page.wait_for_timeout(300)
    seen = page.evaluate("JSON.stringify({ ...sessionStorage }) + JSON.stringify({ ...localStorage })")
    assert "Private draft" not in seen
    ta.press("Escape")
    page.evaluate("""() => sessionStorage.setItem('redpencil-draft', JSON.stringify({ page: '/', selector: '#p1',
      quote: null, area: null, anchor: null, text: 'Planted by the page' }))""")
    page.reload()
    page.wait_for_timeout(700)
    expect(ov(page).locator(".dialog")).to_have_count(0)
    # a draft belongs to its tab, as before
    page.locator("#p1").click(button="right")
    ov(page).locator(".dialog textarea").fill("Only here")
    other = ext.page("/")
    other.wait_for_timeout(700)
    expect(ov(other).locator(".dialog")).to_have_count(0)


def test_pin_click_focuses_the_comment_in_the_panel(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    for sel, text in (("#title", "One"), ("#p1", "Two")):  # both on screen
        page.locator(sel).click(button="right")
        ov(page).locator(".dialog textarea").fill(text)
        ov(page).locator(".dialog textarea").press("Enter")
    expect(ov(page).locator(".pin")).to_have_count(2)
    ov(page).locator(".pin", has_text="2").click()
    expect(panel.locator(".card.focus")).to_contain_text("Two")


def test_pin_click_with_the_panel_closed_focuses_the_comment_once_it_opens(ext):
    page = ext.page("/")
    for sel, text in (("#title", "One"), ("#p1", "Two")):
        page.locator(sel).click(button="right")
        ov(page).locator(".dialog textarea").fill(text)
        ov(page).locator(".dialog textarea").press("Enter")
    expect(ov(page).locator(".pin")).to_have_count(2)
    # count Chrome's panel openings instead of letting it open one the test can't see
    ext.sw.evaluate("""() => { self.opened = 0;
      Object.defineProperty(chrome.sidePanel, "open", { value: () => { self.opened++; return Promise.resolve(); } }); }""")
    ov(page).locator(".pin", has_text="2").click()
    page.wait_for_timeout(300)
    assert ext.sw.evaluate("self.opened") == 1
    panel = ext.panel(page)  # the panel Chrome opens on the click
    expect(panel.locator(".card.focus")).to_contain_text("Two")


def test_turn_off_from_the_panel(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    panel.locator("#site-off").click()
    expect(ov(page)).to_have_count(0)
    page.reload()
    page.wait_for_timeout(500)
    expect(ov(page)).to_have_count(0)
    expect(panel.locator("#site-on")).to_be_visible()


def test_pin_of_a_lost_quote_sits_where_the_text_ends(ext):
    page = ext.page("/")
    select(page, "#p1", "first section")
    ov(page).locator("#comment-btn").click()
    ov(page).locator(".dialog textarea").fill("Translate")
    ov(page).locator(".dialog textarea").press("Enter")
    pin = ov(page).locator(".pin")
    expect(pin).to_have_count(1)
    # the agent changes the text: the quote is gone, the paragraph (as wide as the page) stays
    page.evaluate("document.querySelector('#p1').textContent = 'Testo della prima sezione.'")
    expect(pin).to_have_attribute("data-outdated", "true")
    end, box = page.evaluate("""() => { const p = document.querySelector('#p1'), r = document.createRange();
      r.selectNodeContents(p); const rs = r.getClientRects(); return [rs[rs.length - 1].right, p.getBoundingClientRect().right]; }""")
    assert box - end > 300  # the text is much shorter than its box
    x = pin.bounding_box()["x"]
    assert abs(x - end) < 20, (x, end, box)


def test_pin_of_a_whole_heading_sits_where_its_text_ends(ext):
    page = ext.page("/")
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("Rename")
    ov(page).locator(".dialog textarea").press("Enter")
    pin = ov(page).locator(".pin")
    expect(pin).to_have_count(1)
    end, box = page.evaluate("""() => { const h = document.querySelector('#title'), r = document.createRange();
      r.selectNodeContents(h); const rs = r.getClientRects(); return [rs[0].right, h.getBoundingClientRect().right]; }""")
    assert box - end > 300  # the heading is as wide as the page, its text is short
    x = pin.bounding_box()["x"]
    assert abs(x - end) < 20, (x, end, box)
