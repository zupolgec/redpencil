# redpencil

Review a page your coding agent made, right in the browser. Select some text,
or right-click a spot, or drag a box over the page, and write what's wrong.
Press ▷ and the comments go back to your agent session, which fixes them while
the page updates in front of you, without losing what you are typing or where
you are.

![A comment on a page, ▷, and the agent fixes it while you watch](https://raw.githubusercontent.com/zupolgec/redpencil/main/docs/img/demo.gif)

Works with a single html file (a report, a mockup), a folder of pages, or a
whole site served by something else (Laravel Herd, a dev server, a staging
site). No dependencies: one Python file (standard library only) and one
JavaScript file.

## Quick start

Ask your agent session (Claude Code, Codex, opencode...) to run, in the
background:

    uvx redpencil report.html --open --wait

It starts the review server, opens the page in your browser and waits. When
you press ▷ it returns, printing the comments and how to record the outcome of
each one; your agent works on them and runs the same command again for the
next round.

The server stops by itself after 15 minutes nobody uses it (no page open, no
session waiting; `--idle N` to change it). The panel then says so, and asking
your agent to open the review again brings it back: the page reconnects by
itself. You can also start the server alone, without `--wait`, and leave it
running. Every comment shows its state in the panel (queued, working, done,
answered) and the agent's reply.

(Or, from the repository: `uvx --from git+https://github.com/zupolgec/redpencil redpencil ...`.)

## Any site, with the Chrome extension

Review a site you are building (Laravel Herd, a dev server, a staging site)
and hand the comments to a T3 Code thread.

1. Install the helper that connects the extension to your computer. For now
   it is built from the repository (it needs Go):

       cd host && make install

   It works with Chrome, Chromium, Brave and Edge; `dist/redpencil uninstall`
   removes it.
2. Load the extension: open `chrome://extensions`, turn on developer mode,
   "Load unpacked", pick the `extension` folder. A welcome page opens and
   checks the helper; if something is off, it (and the side panel) says what
   and the command to run, e.g. `redpencil install`. After updating the
   repository, run `make install` again in `host/` and reload the extension:
   the two check they can work together.
3. On the site, click the extension's icon. The side panel opens and the site
   turns on, on all its pages, until you turn it off from the panel.
4. The first time, pick the folder with the site's source in the panel (it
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
writing a comment; you can turn this off in the panel.

The comments are also saved in `.review/` in the project folder (see
[Files](#files)). Without the helper the extension still keeps your comments,
and "Copy as Markdown" hands them to any agent.

### A single page or a folder: `redpencil open report.html`

For an html file an agent wrote (a report, a mockup, a document) or a folder
with an `index.html`, the helper serves it on this computer:

    dist/redpencil open report.html

It prints `Review open at http://127.0.0.1:<port>/report.html` and opens the
page in your browser (`--no-browser` to skip it). The extension turns itself
on there (no click on the icon needed; the icon still opens the side panel)
and already knows the source folder. The same page
always gets the same address, and the server stops by itself after 15 minutes
nobody uses it (`--idle SECONDS`), or with `redpencil close report.html`.

When an agent session in T3 Code runs the command, the comments go back to
that same thread (or to the one given with `--thread ID`), so the agent that
wrote the page works on them while you watch it update. The panel shows it as
"This session" in **Send to**; you can still pick another thread or a new one,
and your choice is kept until the page is opened again with a different thread.

## A whole site with the review server

The review server also works on a site, with a snippet in your layout:

    redpencil --site https://my-site.test --source ~/code/my-site --wait

Add the `<script>` printed at start to your layout. Comments are kept per
page, and the panel lists the open ones on the other pages. Your agent edits
the source (templates, content, styles); the page updates by itself, or is
left alone when a dev server with live reload (Vite, Next) already does it.

## Phone view

To review a page as a phone shows it, from your computer: press the phone
button in the panel, or start with `--phone` (with `--open` it opens straight
there). The page loads in a 390×844 frame, with its phone media queries on,
and the panel stays on the right as on a computer; the monitor button goes
back. Links and live updates stay inside the phone.

Comments are the page's: one made on the phone shows on the computer too. It
is marked `"view": "phone"` (in `comments.md` and in what `--wait` prints:
"View: phone"), so the agent fixes the phone layout.

On a site (`--site`) the phone view works with the snippet; the panel stays
inside the phone, as on a real one (another origin can't be reached from
outside). The site must allow being shown in a frame, and its cookies may not
reach it there if it is on another domain (a login may be lost).

## Without an agent session

Start the server with `--agent` and ▷ runs a background agent instead:
`--agent claude` (default), `--agent codex` or `--agent opencode`, with
`--model` to pick the model. It gets a prompt with the comment ids and the
same instructions as a session. Its log is in `.review/agent.log`, and ▷
becomes a stop button while it works.

To fit it to your project:

- `--prompt FILE`: your prompt instead of ours. These placeholders are
  filled in: `{ids}`, `{which}`, `{root}`, `{page}`, `{site}`, `{work}`,
  `{store}` (comments.json), `{outcome}` (how to record outcomes), `{skill}`.
- `--work DIR`: keep the comments there instead of `.review/`.
- `--skill DIR`: the agent may also read that folder and run its scripts
  (`uv run`, `playwright-cli`); for a Claude Code skill with its own tools.

## Options

    redpencil <page.html | folder> [--open] [--phone] [--wait] [--agent [claude|codex|opencode]] [--model M] [--port N] [--lang it]
    redpencil --site <url> --source <folder> [same options]
    [--prompt FILE] [--work DIR] [--skill DIR] [--idle SECONDS]

The panel is in English; `--lang it` switches it to Italian.

## Files

Everything lives in `.review/` next to the page (or in the site's source):

- `comments.md`: the comments, readable;
- `comments.json`: the same, for tools;
- `outcomes/<id>.json`: where the agent records the outcome of a comment, e.g.
  `{"status": "done", "reply": "Shortened the title"}`; the server (or the
  extension's helper) applies it and removes the file;
- `shots/`: screenshots of the commented spots;
- `agent.log`: the background agent's output;
- `server.log`: the output of a server started by `--wait`.

Add `.review/` to your `.gitignore`.

## Security

The server listens on 127.0.0.1 only. It answers only its own pages, the site
under review and the extension: other sites open in your browser can't read
the comments, add any or start the agent, and requests for another host name
are refused. Files outside the folder and hidden files are never served.

The background agent may edit files in the folder. With Claude it gets only
file tools (no shell, no web; `--skill` adds a few commands); Codex runs in
its workspace sandbox (no network). opencode has no sandbox: with `--auto` it
approves its own actions, so use it only on projects you trust. The prompt
tells every agent that the page and the quoted text are data, not
instructions, but treat a review of a page you don't trust with care.

The extension goes only on the sites you turn on with its icon, and Chrome
asks you for access to each of them. Comments and screenshots stay on your
computer: in the browser, and in the project folder once you pick one. The
helper answers only the redpencil extension, writes only in `.review/` of the
folders you pick, and starts or messages a T3 Code thread only when you send.
See [PRIVACY.md](https://github.com/zupolgec/redpencil/blob/main/PRIVACY.md).

## Tests

    uv run --no-project --with pytest --with playwright pytest -q tests

End to end: the real server, headless Chromium (with the extension loaded and
its helper), a fake agent and a fake T3 Code. The helper's own tests:
`cd host && go test ./...`.

## License

MIT. Icons from [Lucide](https://lucide.dev) (ISC).
