"""A site served from elsewhere (a deployed site reviewed with its local source): the agent's change
is done in the code but not on the site. The page doesn't reload, the pin and the card say it waits
to be published, with the agent's preview; Publish asks the agent to deploy, and when the site has
it the page reloads and the pins turn green."""
import re

from playwright.sync_api import expect

from test_ext_host import choose_folder, comment, ov


def preview_of(page, ext, id):
    """The agent's preview: a screenshot of the spot, in .review/previews/<id>.png."""
    d = ext.source / ".review" / "previews"
    d.mkdir(parents=True, exist_ok=True)
    page.locator("#title").screenshot(path=str(d / f"{id}.png"))
    return f".review/previews/{id}.png"


def test_done_but_not_live_waits_for_publish(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    panel.locator("#target").select_option("th1")  # both comments in one thread: one publish request
    comment(page, "#title", "Make the title shorter", key="ControlOrMeta+Enter")
    comment(page, "#p1", "Bolder", key="ControlOrMeta+Enter")
    title, bold = ext.comments()
    page.evaluate("window.__mark = 1")
    ext.outcome(title["id"], "working")
    ext.outcome(title["id"], "done", "Cut the title to two words", live=False, preview=preview_of(page, ext, title["id"]))
    card = panel.locator(f'.card[data-id="{title["id"]}"]')
    expect(card).to_have_attribute("data-live", "false", timeout=5000)
    expect(card).to_have_attribute("data-status", "done")
    expect(card.locator(".status")).to_have_text("To publish")
    expect(card.locator(".pending")).to_have_text("Done in the code, waiting to be published.")
    expect(card.locator(".reply")).to_have_text("Cut the title to two words")
    expect(card.locator("img.preview")).to_have_attribute("src", re.compile("^data:image/png;base64,"))
    pin = ov(page).locator(f'.pin[data-id="{title["id"]}"]')
    expect(pin).to_have_attribute("data-live", "false")
    expect(pin.locator("svg")).to_have_count(1)
    publish = panel.locator("#publish")
    expect(publish).to_have_text("Publish 1 change")
    page.wait_for_timeout(800)
    assert page.evaluate("window.__mark") == 1  # not on the site yet: no reload

    # the preview, enlarged in the panel and over the spot when holding the pin
    card.locator("img.preview").click()
    expect(card.locator("img.preview")).to_have_class(re.compile("big"))
    b = pin.bounding_box()
    page.mouse.move(b["x"] + b["width"] / 2, b["y"] + b["height"] / 2)
    page.mouse.down()
    shown = ov(page).locator(".original")
    expect(shown).to_be_visible()
    expect(shown.locator(".label")).to_have_text("Preview")
    expect(shown.locator("img")).to_have_attribute("src", re.compile("^data:image/png"))
    page.mouse.up()
    expect(shown).to_have_count(0)

    # a second change without a preview
    ext.outcome(bold["id"], "done", "Made it bold (no preview: no local server)", live=False)
    expect(panel.locator(f'.card[data-id="{bold["id"]}"]')).to_have_attribute("data-live", "false", timeout=5000)
    expect(publish).to_have_text("Publish 2 changes")

    publish.click()
    expect(card).to_have_attribute("data-status", "working", timeout=5000)
    expect(card.locator(".status")).to_have_text("Publishing")
    expect(pin).to_have_attribute("data-status", "working")
    expect(publish).to_be_hidden()
    [req] = ext.received("publish")
    assert req["folder"] == str(ext.source.resolve()) and req["origin"] == ext.origin
    assert sorted(req["ids"]) == sorted([title["id"], bold["id"]]) and req["thread"] == "th1"

    for c in (title, bold):
        ext.outcome(c["id"], "done", "Published", live=True)
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # on the site now: reloaded
    expect(card).to_have_attribute("data-status", "done")
    expect(card).not_to_have_attribute("data-live", "false")
    pin = ov(page).locator(f'.pin[data-id="{title["id"]}"]')
    expect(pin).to_have_attribute("data-status", "done")
    expect(pin).not_to_have_attribute("data-live", "false")
    expect(publish).to_be_hidden()
    stored = {c["id"]: c for c in ext.comments()}
    assert stored[title["id"]]["live"] is True and "preview" not in stored[title["id"]]


def test_copy_as_markdown_says_waiting(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#title", "Shorter", key="ControlOrMeta+Enter")
    [c] = ext.comments()
    ext.outcome(c["id"], "done", "Cut", live=False)
    expect(panel.locator("#publish")).to_be_visible(timeout=5000)
    panel.locator("#copy-md").click()
    expect(panel.locator("#copy-md")).to_have_text("Copied")
    ext.ctx.grant_permissions(["clipboard-read"], origin=ext.origin)
    md = page.evaluate("navigator.clipboard.readText()")
    assert "Status: done, waiting to be published" in md
