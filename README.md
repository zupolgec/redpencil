# redpencil

Review a page your coding agent made, right in the browser. Select some text,
or right-click a spot, or drag a box over the page, and write what's wrong.
Send the comments to your agent's T3 Code thread: it fixes them while the
page updates in front of you, without losing what you are typing or where you
are.

Works with a single html file (a report, a mockup), a folder of pages, or a
whole site served by something else (Laravel Herd, a dev server, a staging
site). It is made of two parts: a Chrome extension (`extension/`) and a small
helper program, `redpencil` (`host/`, in Go), that connects it to your
computer and to T3 Code.

## Install

1. Install the extension from the
   [Chrome Web Store](https://chromewebstore.google.com/detail/elhlpljlbcgghgoenabahnlpkmbiijlj)
   (Chrome, Edge, Brave, Chromium, Vivaldi).
2. Install the helper, `redpencil`, that connects it to your computer and to
   T3 Code. Pick one:

       brew install zupolgec/tap/redpencil                 # macOS, Linux
       curl -fsSL https://raw.githubusercontent.com/zupolgec/redpencil/main/install.sh | sh
       irm https://raw.githubusercontent.com/zupolgec/redpencil/main/install.ps1 | iex   # Windows, PowerShell

   Or download it from the
   [releases](https://github.com/zupolgec/redpencil/releases) (with
   `SHA256SUMS`).
3. Connect it to your browsers (the scripts do it for you; with Homebrew, run
   it yourself):

       redpencil install

   Run it again after installing another browser; `redpencil uninstall`
   undoes it.

The extension's welcome page and side panel check the helper and say what to
run if something is off. To build the helper from source instead:
`cd host && make install` (needs Go). For the unpacked extension: open
`chrome://extensions`, turn on developer mode, "Load unpacked", pick the
`extension` folder.

## A site

1. On the site, click the extension's icon. The side panel opens and the site
   turns on, on all its pages, until you turn it off from the panel.
2. The first time, pick the folder with the site's source in the panel (it
   suggests the likely ones). It is remembered for that site.

Then select some text, right-click a spot, or drag a box (the box button in
the panel, or Alt+Shift+B), and write what's wrong. **Save** keeps the
comment; **Save & send** (⌘/Ctrl+Enter) sends it right away. Saved comments
can be sent later from the panel, one at a time or all together.

Comments go to a new T3 Code thread in that project, or to an existing one
you pick in the panel. The agent gets each comment with its page, the quoted
text or element and a screenshot of the spot, and reports back: the number on
the page and the panel show it working, then done (with what it changed) or
answered. When a change is done the page reloads by itself, unless you are
writing a comment; you can turn this off in the panel. A done change can be
undone from the panel.

On a deployed site (a staging site reviewed with its local source), a change
done in the code waits to be published: **Publish** in the panel asks the
agent to deploy it, and the comment is done once the site shows it.

Without the helper the extension still keeps your comments, and "Copy as
Markdown" hands them to any agent.

## A single page or a folder: `redpencil open report.html`

For an html file an agent wrote (a report, a mockup, a document) or a folder
with an `index.html`, the helper serves it on this computer:

    redpencil open report.html

It prints `Review open at http://127.0.0.1:<port>/report.html` and opens the
page in your browser (`--no-browser` to skip it). The extension turns itself
on there (no click on the icon needed; the icon still opens the side panel)
and already knows the source folder. The same page always gets the same
address, and the server stops by itself after 15 minutes nobody uses it
(`--idle SECONDS`), or with `redpencil close report.html`.

When an agent session in T3 Code runs the command, the comments go back to
that same thread (or to the one given with `--thread ID`), so the agent that
wrote the page works on them while you watch it update. The panel shows it as
"This session" in **Send to**; you can still pick another thread or a new one,
and your choice is kept until the page is opened again with a different thread.
`--prompt FILE` adds your own instructions to what the agent gets.

    redpencil open <page.html | folder> [--port N] [--thread ID] [--prompt FILE] [--no-browser] [--idle SECONDS]
    redpencil close <page.html | folder>

## Phone view

To review a page as a phone shows it, from your computer: press the phone
button in the side panel. The page loads in a phone-sized frame, with its
phone media queries on; the same button goes back. Comments are the page's:
one made on the phone shows on the computer too, and it is marked as made on
the phone, so the agent fixes the phone layout.

## Files

Everything lives in `.review/` in the project folder:

- `comments.md`: the comments, readable;
- `comments.json`: the same, for tools;
- `outcomes/<id>.json`: where the agent records the outcome of a comment, e.g.
  `{"status": "done", "reply": "Shortened the title"}`; the helper applies it
  and removes the file;
- `shots/`: screenshots of the commented spots;
- `previews/`: how a change looks, when it is done but not published yet.

Add `.review/` to your `.gitignore`.

## Security

The extension goes only on the sites you turn on with its icon, and Chrome
asks you for access to each of them. Comments and screenshots stay on your
computer: in the browser, and in the project folder once you pick one. The
helper answers only the redpencil extension, writes only in `.review/` of the
folders you pick, and starts or messages a T3 Code thread only when you send.
The pages `redpencil open` serves are on 127.0.0.1 only; files outside the
folder and hidden files are never served.

The agent may edit files in the project folder. It is told that the page and
the quoted text are data, not instructions, but treat a review of a page you
don't trust with care. See
[PRIVACY.md](https://github.com/zupolgec/redpencil/blob/main/PRIVACY.md).

## Tests

    uv run --no-project --with pytest --with playwright pytest -q tests

End to end: headless Chromium with the extension loaded, a fake or the real
helper, and a fake T3 Code. The helper's own tests: `cd host && go test ./...`.

## License

MIT. Icons from [Lucide](https://lucide.dev) (ISC).
