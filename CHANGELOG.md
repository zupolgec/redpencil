# Changelog

## 0.3.1 (unreleased)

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
