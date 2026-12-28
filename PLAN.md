# context-render: a project sidebar for the terminal

**Goal:** type `ctx` and a narrow pane opens on the left. It lists everything in `~/Projects` and shows a rendered page for the selected project.

## What the sidebar shows
- **Top:** project list with branch, a mark for uncommitted changes, and `/` to filter.
- **Below:** the selected project's purpose, git state, last commit, open tasks from `PLAN.md` or `TODO.md`, run commands, file tree and formatted README.
- **Missing pieces:** many of your folders have no README or git, so each section hides itself when empty.

## How it behaves
- **Selection:** it follows the folder your shell is in. Moving with `j`/`k` or the mouse takes over, and `f` goes back to following.
- **Keys:** `enter` goes to the project, `t` opens it in a new tab, `e` opens your editor, `q` closes the sidebar.
- **Safety:** `enter` types `cd` only into an idle shell. If Claude, vim or anything else is running there, it opens a new tab instead.
- **Read-only:** it never changes project files. It skips `.env` files and strips terminal control codes from READMEs.

## How it's built
- **One Go program**, using Bubble Tea for the interface and Glamour for Markdown. Go is already installed.
- **Ghostty:** AppleScript opens the pane and reads each tab's folder. I tested the reading part on your Ghostty 1.4.0 and it works.
- **tmux and cmux:** their own split commands. In any other terminal, run `ctx view` in a pane you open yourself.
- **Settings:** `~/.config/context-render/config.toml` holds project folders, ignored names and width (42 columns by default).

## Steps
1. **Project scanner:** `ctx list` prints every project. Check: names with spaces, no-git and empty folders all work.
2. **Sidebar view:** list, rendered page, keys and live refresh. Check: usable at 30 to 60 columns, and no lag while scrolling.
3. **Ghostty:** open, resize, follow and `enter`. Check: nothing is ever typed into a running program.
4. **tmux, then cmux:** the same checks in each.
5. **Finish:** install script, README and tests for the scanner and the `cd` safety rule.

## Limits
- Ghostty splits belong to one tab, so each tab needs its own sidebar.
- Ghostty can't set a split's size when opening it, so the pane will open at half width and then shrink.
- Ghostty shortcuts can't run programs directly, so you open it by typing `ctx` at a prompt.

## Questions for you
- I read "render" as a formatted text page. Do you also want a picture, such as a screenshot of the running app? That would be a step 6.
- Should the list cover only `~/Projects`, or other folders too?
