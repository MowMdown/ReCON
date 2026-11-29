# ReCON

@AGENTS.md

- Commit and push to the branch the user names. Open pull requests only between the branches the user names.
- Don't open a pull request until asked to.
- Don't report commits, pushes or pull requests unless one fails.
- Write American English (color, center, meter, gray) in UI text, docs, comments and commit messages. Leave identifiers, data keys and game class names as they are.
- The Live Map page is `internal/livemap/templates/live.html` (markup only) plus `internal/livemap/static/css/*.css` and `static/js/` (12 files: core, map/, layers, vehicles, placed, players/, app, each with `// ----` section banners; classic scripts sharing one global scope, joined into one live.js and one live.css in the order each folder's order.txt lists, so top-level code may only use what loads before it; a new file must be added to order.txt). Search them, or read only the lines you need.
- Never redraw a whole popup or dialog (modal) when its data updates. Patch only the parts whose values changed (text, colors, rows added or removed), so scroll position, focus, hover, open menus and in-progress input survive refreshes and nothing flashes. A full redraw is only for opening it or switching what it shows.
