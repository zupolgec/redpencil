# Changelog

## 0.3.16 (2026-12-24)

Fixes:

- After a change the page reloads from the server, not from the browser's
  cache: a change saved in the same second as the last load, or a changed
  style sheet, showed the old version.

## 0.3.15 (2026-12-14)

Fixes:

- Comments can be sent to T3 Code threads whose id has a prefix, like the
  ones started from T3 Code's own tools (`mcp:…`): they were refused as
  "can't be found".

## 0.3.14 (2026-12-13)

Added:

- The `redpencil` helper ready to download for macOS, Linux and Windows
  (Intel/AMD and ARM), with an install script for each and a Homebrew
  formula: no Go needed. `redpencil install` now works on Windows too, and
  finds more browsers (Chrome Beta/Dev/Canary, Brave Beta/Nightly, Edge
  Beta/Dev/Canary, Vivaldi, Arc).

Changed:

- The extension loaded from the source folder now has the same id as the
  Chrome Web Store one, and no longer asks for the `activeTab` permission.

Removed:

- The old Python review server (`review.py`, the `redpencil` package on
  PyPI) and its panel: redpencil is now the Chrome extension and the
  `redpencil` helper.

Fixes:

- Undo no longer misses a change made to a file within the same second
  as the previous one, when the file kept its size.
- "Check again" after updating the app talks to the new app, not to the
  one still running.
- After the browser has been idle, requests from the side panel (projects,
  threads, folder check) first reconnect to the app properly, checking its
  version and resuming what it follows.
- The side panel no longer shows the threads of the previous site, or saves
  a folder on the wrong site, when the tab moves to another site while an
  answer is on its way.
- Holding a pin to see the original no longer gets stuck when the page
  moves or changes meanwhile.
- A second right-click while the comment box is opening no longer leaves a
  second box behind.
- Turning a site off removes everything the extension added to the page;
  turning it on again puts the comment tools back in every tab of the site,
  and in the phone view.
- When the app can't be reached while replies are expected, the extension
  keeps trying even after the browser puts it to sleep.
- Undo snapshots no longer give up on folders with large ignored build
  output (files excluded by `.gitignore` are no longer counted), and old
  snapshots nobody needs are cleaned up once a day.

## 0.3.13 (released in 0.3.14)

Fixes:

- An agent's reply is no longer lost when the browser is away or the
  message is too big: the app keeps the outcome file until it is saved, and
  when the extension connects again it sends back what changed meanwhile. A
  reply with a preview too big for the browser arrives without the preview.
  Outcomes with a status other than working, done, answered or undone are
  ignored (with a line in the log).
- A quick agent's progress is no longer overwritten by "sent" or
  "publishing" when its answer arrives before the app's.
- Outcomes reach only the comment of their folder: two folders with a
  comment of the same id no longer get each other's replies.
- Publishing several folders: one that fails no longer stops the others
  from being followed, and the message says which folder failed.
- Undo no longer says a change was undone when nothing was put back (files
  too big or left out of the record): it asks your agent. It also asks your
  agent, instead of reverting, when another comment was being worked on in
  the same folder at the same time, so it never undoes someone else's change.
  The record of the files is the one taken when the comment was sent; an
  agent asked to undo that answers it can't keeps the change as it was (still
  waiting to be published, with its preview). Snapshots of one folder no
  longer run at the same time.

## 0.3.12 (released in 0.3.14)

Security fixes:

- A folder's `index.html` that is a link to a file outside the folder, or to
  a hidden one, is no longer served by `redpencil open`.
- Snapshot ids and thread ids read from `.review/comments.json`, and thread
  ids from the extension or `--thread`, are checked before they reach git or
  `t3`: a crafted value can no longer pass itself off as an option (and, for
  example, overwrite a file).
- Review storage (`.review` and its `outcomes`, `shots`, `previews`,
  `comments.json`) that is a symbolic link is refused, with a line in the
  log: the app no longer writes, renames or deletes files outside the folder
  through it. An outcome file that is a link is ignored.
- The draft of a comment being written is kept by the extension, no longer
  in the page's own storage: the site's scripts can't read it, or plant one
  you would then send.
- The phone view lets only the page's own origin (scheme, host and port)
  into its frame: subdomains keep refusing to be framed.
- `/__redpencil` answers valid JSON for any folder name.

## 0.3.11 (released in 0.3.14)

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

## 0.3.8 (released in 0.3.14)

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

## 0.2.0 (released in 0.3.14)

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
