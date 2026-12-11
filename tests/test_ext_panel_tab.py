"""The side panel belongs to tabs: it shows only in tabs where redpencil is on (or where the user
opened it), and switching to another tab hides it. Headless Chromium has no side panel to look at:
these tests read Chrome's per-tab panel options and record the openings."""
from playwright.sync_api import expect


def ov(page):
    return page.locator("redpencil-overlay")


def options(ext, tab=None):
    return ext.sw.evaluate("t => chrome.sidePanel.getOptions(t == null ? {} : { tabId: t })", tab)


def wait_options(ext, tab, enabled):
    for _ in range(50):
        o = options(ext, tab)
        if o.get("enabled") == enabled:
            return o
        ext.sw.evaluate("new Promise(r => setTimeout(r, 50))")
    raise AssertionError(f"tab {tab}: {options(ext, tab)}")


def blank_tab(ext):
    """A tab no site can be on in (its address isn't readable: no tabs.query by url)."""
    return ext.sw.evaluate("async () => (await chrome.tabs.create({ url: 'about:blank' })).id")


def record_open(ext):
    """Count Chrome's panel openings instead of letting it open one the test can't see."""
    ext.sw.evaluate("""() => { self.openedWith = [];
      Object.defineProperty(chrome.sidePanel, "open", { value: o => { self.openedWith.push(o); return Promise.resolve(); } }); }""")


def test_no_panel_for_the_whole_window(ext):
    assert options(ext).get("enabled") is False


def test_panel_only_in_the_tabs_of_a_site_that_is_on(ext):
    page = ext.page("/")
    a = ext.tab(page)
    o = wait_options(ext, a, True)
    assert o["path"].endswith(f"sidepanel.html?tab={a}")
    assert options(ext, blank_tab(ext)).get("enabled") is False
    # another tab of the same site: it has its own panel
    second = ext.page("/other.html", on=False)
    b = ext.tab(second)
    assert wait_options(ext, b, True)["path"].endswith(f"sidepanel.html?tab={b}")


def test_icon_opens_the_panel_in_its_tab(ext):
    page = ext.page("/", on=False)
    a = ext.tab(page)
    record_open(ext)
    ext.sw.evaluate("async t => onIcon(await chrome.tabs.get(t))", a)
    assert ext.sw.evaluate("self.openedWith") == [{"tabId": a}]
    assert wait_options(ext, a, True)["path"].endswith(f"sidepanel.html?tab={a}")
    ov(page).wait_for(state="attached")


def test_icon_on_a_page_that_cannot_be_on_still_opens_the_panel_there(ext):
    a = blank_tab(ext)
    record_open(ext)
    ext.sw.evaluate("async t => onIcon(await chrome.tabs.get(t))", a)
    assert ext.sw.evaluate("self.openedWith") == [{"tabId": a}]
    wait_options(ext, a, True)


def test_pin_click_opens_the_panel_in_its_tab(ext):
    page = ext.page("/")
    a = ext.tab(page)
    page.locator("#title").click(button="right")
    ov(page).locator(".dialog textarea").fill("One")
    ov(page).locator(".dialog textarea").press("Enter")
    expect(ov(page).locator(".pin")).to_have_count(1)
    record_open(ext)
    ov(page).locator(".pin").click()
    page.wait_for_timeout(300)
    assert ext.sw.evaluate("self.openedWith") == [{"tabId": a}]


def test_turning_the_site_off_takes_the_panel_away(ext):
    page = ext.page("/")
    a = ext.tab(page)
    wait_options(ext, a, True)
    ext.sw.evaluate("o => disable(o)", ext.origin)
    wait_options(ext, a, False)


def test_the_panel_stays_with_the_tab_when_it_navigates_and_in_the_phone_view(ext):
    page = ext.page("/")
    a = ext.tab(page)
    wait_options(ext, a, True)
    page.goto(ext.origin + "/other.html")
    page.goto("about:blank")
    assert wait_options(ext, a, True)["path"].endswith(f"sidepanel.html?tab={a}")
    page.goto(ext.origin + "/")
    ext.sw.evaluate("t => togglePhone(t)", a)
    page.wait_for_url("chrome-extension://**")
    assert wait_options(ext, a, True)["path"].endswith(f"sidepanel.html?tab={a}")
