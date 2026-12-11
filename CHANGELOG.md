# Changelog

## 0.3.11 (unreleased)

- Sites served from elsewhere (a published site reviewed with its source
  folder on your computer): your agent is told the change shows on the site
  only after a deploy, and not to deploy on its own. If it can run the site
  locally it attaches a preview of the change. The page doesn't reload: the
  pin turns amber with a cloud, and the side panel says the change is done
  in the code and waiting to be published, with the preview (click to
  enlarge; hold the pin to see it on the page). **Publish 2 changes** asks
  your agent to publish them the way the project does it; when the site has
  them the page reloads and the pins turn green. Pages on your computer
  (`redpencil open`, `localhost`, `.test`) work as before.

## 0.3.8 (unreleased)

- The side panel belongs to the tab: it shows in the tabs where the
  extension is on (or where you opened it with the icon) and hides when you
  switch to another tab, coming back when you return. It stays with the tab
  while you browse and in the phone view, and goes away when you turn the
  site off.
- A box drawn on the page stays on what it was drawn around when the layout
  moves: opening or closing the side panel, resizing the window, the phone
  view. Before, on centered pages it stayed where it was drawn and ended up
  framing something else.
- On a site the extension doesn't know yet, the project folder can be picked
  from your T3 Code projects: type to search by name or path, choose with
  the mouse or the arrow keys and Enter. The folders guessed for the site
  come first. A folder that isn't a T3 Code project can still be typed.
- Phone view: the button with the phone in the side panel (or Alt+Shift+P)
  shows the page in the tab as a phone shows it, 390 pixels wide, and you
  comment on it as usual. Your agent is told those comments were made on the
  phone. The same button goes back to the computer view. Sites that refuse
  to be shown inside another page work too, in that tab only (the extension
  needs the "declarativeNetRequestWithHostAccess" permission, with no new
  warning).
- The extension says what's wrong with the helper on your computer, in one
  sentence and with the command to run: not installed, not allowing this
  copy of the extension, stopped, older or newer than the extension, T3 Code
  missing. **Check again** after fixing it, **Copy diagnostics** for a bug
  report.
- A welcome page opens when the extension is installed, and checks the
  helper.
- The toolbar icon shows how many comments are open on the site of the tab:
  red while your agent has some, grey if only saved, a check mark when all
  are done.
- Outcomes keep coming after the helper stops or the browser puts the
  extension to sleep: it reconnects by itself.
- The extension and the helper check that they can work together; the
  extension needs the "alarms" permission.

## 0.2.0 (unreleased)

- The Chrome extension works on any site by itself, without the review
  server: click its icon, pick the project folder once, comment, then
  **Save** or **Save & send**. Comments go to a new T3 Code thread, or to one
  you pick, and the outcomes come back on the page and in the side panel; the
  page reloads when a change is done.
- A small helper (`host/`, `cd host && make install` for now) connects the
  extension to your computer: it saves the comments and screenshots in
  `.review/` of the project folder and talks to T3 Code.
- Without the helper the extension still keeps comments, and copies them as
  Markdown.
- The site mode of the review server (`--site`) now works with the snippet
  only.
- Phone view: review a page from the computer as a phone shows it (390×844),
  with `--phone` or the phone button in the panel. Comments made there are
  marked `view: phone`, in `comments.md` and in what `--wait` prints.

## 0.1.0

First release.

- Comment on a page in the browser: selected text, a spot (right-click) or a
  box dragged over the page, with a screenshot of it through the extension.
- ▷ sends the comments to your agent session waiting with `--wait`, or to a
  background agent (`--agent claude|codex|opencode`).
- The page updates live while the agent works, without losing what you are
  typing; left alone when a dev server with live reload already does it.
- Whole sites (`--site`, `--source`) through the Chrome extension or a
  snippet, with comments kept per page.
- `--wait` starts the review server when it isn't running; a server started
  this way stops after 15 minutes nobody uses it.
- `--prompt`, `--work`, `--skill` to fit the background agent to a project.
- Panel in English, or Italian with `--lang it`.
