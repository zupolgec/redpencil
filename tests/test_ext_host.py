"""The extension and the local host: Save keeps a comment, Save & send hands it to a T3 thread
(new or chosen), outcomes come back on the pins and in the panel, the page reloads when done.
Without the host comments still save and copy as Markdown."""
from playwright.sync_api import expect

def ov(page):
    return page.locator("redpencil-overlay")


def comment(page, css, text, key="Enter"):
    page.locator(css).click(button="right")
    ta = ov(page).locator(".dialog textarea")
    ta.fill(text)
    ta.press(key)
    expect(ov(page).locator(".dialog")).to_have_count(0)


def choose_folder(ext, panel):
    sug = panel.locator("#projects [role=option]")
    expect(sug).to_have_count(1)
    sug.click()
    expect(panel.locator("#folder-name")).to_have_text("site")


def test_save_keeps_it_saved(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#p1", "Just a note")
    [c] = ext.comments()
    assert c["status"] == "saved"
    page.wait_for_timeout(300)
    assert ext.received("send") == []
    expect(panel.locator(".card")).to_have_attribute("data-status", "saved")
    expect(panel.locator(".card button.send")).to_be_visible()


def test_save_and_send_starts_a_new_thread(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    expect(panel.locator("#target")).to_have_value("new")
    comment(page, "#p1", "Shorter please", key="ControlOrMeta+Enter")
    expect(ov(page).locator(".pin")).to_have_attribute("data-status", "sent")
    [sent] = ext.received("send")
    [c] = sent["comments"]
    assert sent["folder"] == str(ext.source.resolve()) and sent["origin"] == ext.origin
    assert sent["thread"] is None and sent["lang"] == "en"
    assert c["text"] == "Shorter please" and c["selector"] == "#p1" and c["page"] == "/" and c["origin"] == ext.origin
    [stored] = ext.comments()
    assert stored["status"] == "sent" and stored["thread"].startswith("new")
    card = panel.locator(".card")
    expect(card).to_have_attribute("data-status", "sent")
    expect(card.locator("a.thread")).to_have_attribute("href", "https://t3.example/thread/" + stored["thread"])
    assert {"type": "watch", "folders": [str(ext.source.resolve())]}.items() <= ext.received("watch")[-1].items()


def test_send_to_an_existing_thread(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    expect(panel.locator("#target option")).to_have_count(3)  # new thread and the project's two
    panel.locator("#target").select_option("th1")
    comment(page, "#p1", "First")
    comment(page, "#p2", "Second")
    comment(page, "#p3", "Third")
    panel.locator('.card[data-status="saved"] button.send').first.click()
    expect(panel.locator('.card[data-status="sent"]')).to_have_count(1)
    assert ext.received("send")[0]["thread"] == "th1"
    assert len(ext.received("send")[0]["comments"]) == 1
    panel.locator("#send-all").click()  # the two left
    expect(panel.locator('.card[data-status="sent"]')).to_have_count(3)
    last = ext.received("send")[-1]
    assert last["thread"] == "th1" and sorted(c["text"] for c in last["comments"]) == ["Second", "Third"]
    expect(panel.locator("#send-all")).to_be_hidden()


def test_outcomes_come_back_and_the_page_reloads(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#title", "Make the title shorter", key="ControlOrMeta+Enter")
    comment(page, "#p1", "Why this colour?", key="ControlOrMeta+Enter")
    title, question = ext.comments()
    page.evaluate("window.__mark = 1")
    ext.outcome(question["id"], "answered", "It is the brand colour")
    q = panel.locator(f'.card[data-id="{question["id"]}"]')
    expect(q).to_have_attribute("data-status", "answered", timeout=5000)
    expect(q.locator(".reply")).to_have_text("It is the brand colour")
    expect(ov(page).locator(f'.pin[data-id="{question["id"]}"]')).to_have_attribute("data-status", "answered")
    ext.outcome(title["id"], "working")
    pin = ov(page).locator(f'.pin[data-id="{title["id"]}"]')
    expect(pin).to_have_attribute("data-status", "working", timeout=5000)
    card = panel.locator(f'.card[data-id="{title["id"]}"]')
    expect(card).to_have_attribute("data-status", "working")
    assert page.evaluate("window.__mark") == 1  # an answer or work in progress: no reload
    ext.outcome(title["id"], "done", "Cut the title to two words")
    expect(card).to_have_attribute("data-status", "done", timeout=5000)
    expect(card.locator(".reply")).to_have_text("Cut the title to two words")
    expect(card.locator(".asked")).to_have_text("You asked: «Make the title shorter»")
    page.wait_for_function("window.__mark === undefined", timeout=5000)  # reloaded
    expect(ov(page).locator(f'.pin[data-id="{title["id"]}"]')).to_have_attribute("data-status", "done")
    assert ext.received("watch")[-1]["folders"] == []  # nothing left with the agent


def test_no_reload_while_writing_or_when_turned_off(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#p1", "One", key="ControlOrMeta+Enter")
    comment(page, "#p2", "Two", key="ControlOrMeta+Enter")
    one, two = ext.comments()
    page.evaluate("window.__mark = 1")
    page.locator("#p3").click(button="right")  # a dialog open: the reload waits
    ov(page).locator(".dialog textarea").fill("Writing")
    ext.outcome(one["id"], "done", "Done")
    expect(panel.locator(f'.card[data-id="{one["id"]}"]')).to_have_attribute("data-status", "done", timeout=5000)
    page.wait_for_timeout(800)
    assert page.evaluate("window.__mark") == 1
    ov(page).locator(".dialog textarea").press("Escape")
    page.wait_for_function("window.__mark === undefined", timeout=5000)
    panel.locator("#reload").uncheck()
    page.evaluate("window.__mark = 2")
    ext.outcome(two["id"], "done", "Done too")
    expect(panel.locator(f'.card[data-id="{two["id"]}"]')).to_have_attribute("data-status", "done", timeout=5000)
    page.wait_for_timeout(800)
    assert page.evaluate("window.__mark") == 2


def test_edit_and_delete_from_the_panel(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    comment(page, "#p1", "Typo")
    card = panel.locator(".card")
    card.locator("button.edit").click()
    card.locator("textarea").fill("Fix the typo")
    card.locator("textarea").press("Enter")
    expect(card.locator(".text")).to_have_text("Fix the typo")
    assert ext.comments()[0]["text"] == "Fix the typo"
    card.locator("button.delete").click()
    expect(panel.locator(".card")).to_have_count(0)
    expect(ov(page).locator(".pin")).to_have_count(0)
    assert ext.comments() == []


def test_other_pages_of_the_site(ext):
    page = ext.page("/other.html")
    comment(page, "#q1", "On the other page")
    page.goto(ext.origin + "/")
    panel = ext.panel(page)
    expect(panel.locator(".card")).to_have_count(0)
    other = panel.locator(".other a")
    expect(other).to_contain_text("On the other page")
    other.click()
    expect(page).to_have_url(ext.origin + "/other.html")
    expect(panel.locator(".card")).to_have_count(1)


def test_without_the_host(ext_no_host):
    ext = ext_no_host
    page = ext.page("/")
    panel = ext.panel(page)
    expect(panel.locator("#host")).to_contain_text("redpencil install", timeout=5000)
    comment(page, "#p1", "Still saved", key="ControlOrMeta+Enter")
    expect(ov(page).locator(".toast")).to_contain_text("isn't set up")
    [c] = ext.comments()
    assert c["status"] == "saved"
    panel.locator("#copy-md").click()
    expect(panel.locator("#copy-md")).to_have_text("Copied")
    ext.ctx.grant_permissions(["clipboard-read"], origin=ext.origin)
    md = page.evaluate("navigator.clipboard.readText()")
    assert "Still saved" in md and ext.origin + "/" in md and "#p1" in md


def test_hold_to_see_original(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    choose_folder(ext, panel)
    comment(page, "#title", "Make the title shorter", key="ControlOrMeta+Enter")
    [c] = ext.comments()
    assert c["shot"].startswith("data:image/png")
    card = panel.locator(f'.card[data-id="{c["id"]}"]')
    expect(card.locator("button.hold")).to_have_count(0)  # nothing to compare yet
    ext.outcome(c["id"], "done", "Cut it")
    expect(card).to_have_attribute("data-status", "done", timeout=5000)
    page.wait_for_load_state()
    page.locator("redpencil-overlay").wait_for(state="attached")
    original = ov(page).locator(".original")
    hold = card.locator("button.hold")
    expect(hold).to_have_text("Hold to see original")

    hold.hover()
    panel.mouse.down()
    expect(original).to_be_visible()
    expect(original.locator("img")).to_have_attribute("src", c["shot"])
    expect(original.locator(".label")).to_have_text("Original")
    title, box = page.locator("#title").bounding_box(), original.bounding_box()
    # over the commented element (the screenshot has a small margin around it)
    assert abs(box["x"] - title["x"]) <= 20 and abs(box["y"] - title["y"]) <= 20
    assert abs(box["width"] - title["width"]) <= 40 and abs(box["height"] - title["height"]) <= 40
    panel.mouse.up()
    expect(original).to_have_count(0)

    hold.focus()
    panel.keyboard.down("Space")
    expect(original).to_be_visible()
    panel.keyboard.up("Space")
    expect(original).to_have_count(0)
    expect(card).not_to_have_class("focus")  # holding is not a click on the card

    pin = ov(page).locator(f'.pin[data-id="{c["id"]}"]').bounding_box()
    page.mouse.move(pin["x"] + pin["width"] / 2, pin["y"] + pin["height"] / 2)
    page.mouse.down()
    expect(original).to_be_visible()
    page.mouse.up()
    expect(original).to_have_count(0)


def test_outdated_when_the_spot_is_gone(ext):
    page = ext.page("/")
    panel = ext.panel(page)
    from test_ext_overlay import select
    select(page, "#p1", "first section")
    ov(page).locator("#comment-btn").click()
    ov(page).locator(".dialog textarea").fill("Name it")
    ov(page).locator(".dialog textarea").press("Enter")
    comment(page, "#p2", "Bigger")
    quoted, element = ext.comments()
    q, e = (panel.locator(f'.card[data-id="{x["id"]}"]') for x in (quoted, element))
    expect(panel.locator(".card")).to_have_count(2)
    expect(panel.locator(".card .outdated")).to_have_count(0)
    page.evaluate("scrollTo(0, 0); document.querySelector('#p1').textContent = 'Text of the renamed part.'")
    expect(q.locator(".outdated")).to_have_text("Outdated")
    expect(ov(page).locator(f'.pin[data-id="{quoted["id"]}"]')).to_have_attribute("data-outdated", "true")
    expect(e.locator(".outdated")).to_have_count(0)
    page.evaluate("document.querySelector('#p2').remove()")
    expect(e.locator(".outdated")).to_have_text("Outdated")
    assert len(ext.comments()) == 2  # kept
    other = ext.panel(page)  # a panel opened later knows too
    expect(other.locator(".card .outdated")).to_have_count(2)


def test_panel_never_scrolls_sideways(tmp_path, pw):
    from conftest import Ext, THREADS
    long_title = "Rivedi annotazioni Chrome e orchestrazione dei commenti verso T3 Code " * 2
    ext = Ext(tmp_path, pw, host_config={"threads": [dict(THREADS[0], title=long_title)]})
    try:
        page = ext.page("/")
        panel = ext.panel(page)
        panel.set_viewport_size({"width": 360, "height": 700})
        choose_folder(ext, panel)
        panel.locator("#target").select_option("th1")
        comment(page, "#p1", "Le animazioni sui bottoni che ci sono sul sito marketing " * 4, key="ControlOrMeta+Enter")
        comment(page, "#title", "Un po' vuoto in alto a destra", key="ControlOrMeta+Enter")
        from test_ext_area_anchor import draw
        page.set_viewport_size({"width": 1400, "height": 800})
        draw(page, panel, 10, 10, 1350, 600, "Un riquadro grande quanto la pagina " * 3)
        a, b, _ = ext.comments()
        # a wide preview, like a screenshot of a desktop page
        import base64
        png = base64.b64decode(  # 1600×40 white PNG
            "iVBORw0KGgoAAAANSUhEUgAABkAAAAAoCAIAAAApGaH9AAABNklEQVR4nO3YMQEAIAzAMMC/5+GAlx6Jgt7dM7MAAAAAoOr8DgAAAACAFwMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIA0AwsAAACANAMLAAAAgDQDCwAAAIBVdgFWXANNhwg3iwAAAABJRU5ErkJggg==")
        (ext.source / ".review" / "previews").mkdir(parents=True, exist_ok=True)
        (ext.source / ".review" / "previews" / "wide.png").write_bytes(png)
        ext.outcome(a["id"], "done", "Ho aggiunto le animazioni dei bottoni del sito marketing " * 3,
                    live=False, preview=".review/previews/wide.png")
        ext.outcome(b["id"], "answered", "Lo sistemerei posizionando meglio il menu in alto a destra " * 3)
        expect(panel.locator('.card[data-status="answered"]')).to_have_count(1, timeout=5000)
        expect(panel.locator('.card[data-status="done"]')).to_have_count(1, timeout=5000)
        widths = panel.evaluate("""() => [...document.querySelectorAll('body, main, main > *')]
            .map(e => [e.tagName + '.' + e.className, e.scrollWidth, e.clientWidth])""")
        wide = [w for w in widths if w[1] > w[2] + 1 or w[2] > 360]
        assert not wide, wide
    finally:
        ext.close()


def test_other_pages_comments_fit_the_panel(ext):
    page = ext.page("/other.html")
    comment(page, "h1", "Mi sembra un po' vuoto in alto a destra, lo sistemerei posizionando meglio i bottoni " * 2)
    page.goto(ext.origin + "/")
    page.locator("redpencil-overlay").wait_for(state="attached")
    panel = ext.panel(page)
    panel.set_viewport_size({"width": 360, "height": 700})
    row = panel.locator("#other-list a")
    expect(row).to_have_count(1)
    right = panel.evaluate("innerWidth")
    assert row.bounding_box()["x"] + row.bounding_box()["width"] <= right - 12
