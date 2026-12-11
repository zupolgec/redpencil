"""On a site the extension doesn't know yet, the panel offers the T3 Code projects for the
source folder: search by name or path, pick with the mouse or the keyboard, or type a folder."""
from playwright.sync_api import expect

from conftest import Ext


def projects_ext(tmp_path, pw):
    base = tmp_path / "projects"
    folders = {name: base / name for name in ("shop", "blog", "intranet")}
    for f in folders.values():
        f.mkdir(parents=True)
    projects = [{"title": "Shop admin", "folder": str(folders["shop"])},
                {"title": "Company blog", "folder": str(folders["blog"])},
                {"title": "Intranet", "folder": str(folders["intranet"])}]
    return Ext(tmp_path, pw, host_config={"suggest": [], "projects": projects}), folders


def options(panel):
    return panel.locator("#projects [role=option]")


def test_pick_a_t3_project(tmp_path, pw):
    ext, folders = projects_ext(tmp_path, pw)
    try:
        page = ext.page("/")
        panel = ext.panel(page)
        expect(options(panel)).to_have_count(3)
        expect(options(panel).first.locator(".name")).to_have_text("Shop admin")
        expect(options(panel).first.locator(".path")).to_contain_text("projects/shop")
        assert ext.received("suggest")[-1]["origin"] == ext.origin

        box = panel.locator("#folder")
        expect(box).to_have_attribute("role", "combobox")
        box.fill("blog")  # by name
        expect(options(panel)).to_have_count(1)
        expect(options(panel).locator(".name")).to_have_text("Company blog")
        box.fill("projects/intra")  # by path
        expect(options(panel)).to_have_count(1)
        expect(options(panel).locator(".name")).to_have_text("Intranet")
        box.fill("")
        expect(options(panel)).to_have_count(3)

        # keyboard: down to the second one, Enter chooses it
        box.press("ArrowDown")
        box.press("ArrowDown")
        expect(options(panel).nth(1)).to_have_attribute("aria-selected", "true")
        expect(box).to_have_attribute("aria-activedescendant", options(panel).nth(1).get_attribute("id"))
        box.press("Enter")
        expect(panel.locator("#folder-name")).to_have_text("blog")
        expect(panel.locator("#folder-form")).to_be_hidden()
        assert ext.received("check")[-1]["folder"] == str(folders["blog"])

        # change it: a click on a project
        panel.locator("#folder-change").click()
        expect(options(panel)).to_have_count(2)  # not the one in use
        options(panel).filter(has_text="Shop admin").click()
        expect(panel.locator("#folder-name")).to_have_text("shop")
        site = ext.sw.evaluate("async o => (await chrome.storage.local.get('sites')).sites[o]", ext.origin)
        assert site["folder"] == str(folders["shop"])

        # a folder that isn't a T3 project: typed, then Enter
        panel.locator("#folder-change").click()
        box.fill(str(ext.source))
        expect(options(panel)).to_have_count(0)
        box.press("Enter")
        expect(panel.locator("#folder-name")).to_have_text("site")

        # a name and Enter: the first project that matches
        panel.locator("#folder-change").click()
        box.fill("intra")
        box.press("Enter")
        expect(panel.locator("#folder-name")).to_have_text("intranet")
    finally:
        ext.close()
    assert not ext.errors, ext.errors
