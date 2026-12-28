# ctx: a project sidebar for the terminal

Type `ctx` and a narrow pane opens on the left of the current one. It lists your
projects and shows a page for the selected one: a small spinning 3D model of the
kind of project it is, what it is for, git state, open tasks, how to run it, its
files and its README. It only reads your projects.

## Install

Needs Go 1.26 or newer and macOS.

```sh
./install.sh        # builds and copies ctx to ~/.local/bin
```

The script prints a `PATH` hint if `~/.local/bin` is not on your `PATH`. It
changes nothing else.

## Use

| Command | What it does |
|---|---|
| `ctx` | Open the sidebar, or focus the one this tab already has |
| `ctx view` | Run the sidebar in the current pane |
| `ctx list` | Print every project with its branch, state and type |
| `ctx render [dir]` | Show a project's 3D model large; arrows switch between models |
| `ctx hooks status` | Say whether auto-open is installed ([below](#auto-open)) |
| `ctx hooks install`, `ctx hooks uninstall` | Turn auto-open on or off |
| `ctx --help`, `ctx --version` | Help and version |

`ctx` works in tmux, cmux and Ghostty. In any other terminal, open a pane
yourself and run `ctx view`. The keyboard stays in your shell when the sidebar
opens. The first time, macOS may ask to let Ghostty control Ghostty; the
sidebar needs that.

The sidebar is **paired** with the terminal you opened it from. Following,
`enter` and resizing act on that pair only.

## Keys

| Key | Action |
|---|---|
| `j` `k`, arrows, click, wheel over the list | Select a project (switches to manual) |
| `f` | Follow the paired shell's folder again |
| `/` | Filter; `enter` keeps the filter, `esc` clears it |
| `enter` | Go to the project |
| `t` | Open the project in a new tab |
| `e` | Open the project in your editor |
| `p` | Pause or spin the 3D model |
| `space` `b`, `ctrl-d` `ctrl-u`, page keys, wheel | Scroll the page |
| `J` `K`, `g` `G` | Scroll one line; top and bottom |
| `q`, `ctrl-c` | Quit and close the pane |

The top line says `FOLLOW`, `MANUAL` or `UNPAIRED` (the paired terminal is gone).

### When `enter` types

`enter` types `cd -- '<folder>'` into the paired shell only when zsh, bash or
fish is waiting at its prompt: the shell is the only process in the foreground,
it runs no script, and its line editor has the terminal. Ctrl-C is sent first,
so a half-typed line is thrown away. In every other case (Claude, vim, ssh, a
REPL, a script, tmux copy mode, anything unclear) it opens a new tab in that
folder and types nothing. A path with control characters is never typed.

## 3D models

The model is picked from the project's name, README and file types. If it guesses
wrong, choose one under `[models]` in the config, by built-in name or as a path to
your own `.obj` or `.stl` file. `no_3d = true` turns the models off.

## Auto-open

Off unless you run `ctx hooks install`. The sidebar then opens by itself when you
start Claude Code, Antigravity (`agy`) or `agentctl`, and an open sidebar switches
to that project.

- **It never moves you.** In Ghostty it opens only in the tab you are using, and
  does nothing for a session in another tab, window or app. In tmux and cmux it
  opens without taking the keyboard, but it does narrow the pane beside it.
- **It stays closed.** `/clear` and compacting do not bring back a sidebar you
  closed.
- **What it changes:** `~/.claude/settings.json`, Antigravity's `hooks.json` files
  and a marked block in `~/.zshrc`. The rest of each file is kept, but the JSON
  files are rewritten with their keys sorted, and no backup is made.
- **To stop it:** `CTX_NO_AUTO=1` pauses it for a shell; `ctx hooks uninstall`
  removes it.

## Config

Optional, in `~/.config/context-render/config.toml`. `ctx` never creates it.
See [config.example.toml](config.example.toml).

| Key | Default | |
|---|---|---|
| `roots` | `["~/Projects"]` | Folders whose sub-folders are projects |
| `ignore` | `[]` | Folder names or glob patterns to leave out |
| `width` | `42` | Sidebar width in columns, 24 to 120 |
| `editor` | `$VISUAL`, `$EDITOR` | Editor for `e`; terminal editors open in a new tab |
| `no_3d` | `false` | Turn the 3D models off |
| `[models]` | | Project name = built-in model name, or a `.obj`/`.stl` path |

## Safety

- Nothing is written into a project. Git runs with `GIT_OPTIONAL_LOCKS=0`, with
  `core.fsmonitor`, hooks and the repository's own content filters turned off,
  and with a timeout.
- `.env` files are never opened, also not through a symlink. A README or plan
  that links outside its project is not read.
- Control codes are removed from everything read from files or git.
- Only the names of run scripts are shown, not their contents.
- No network ports are opened.
- Outside your projects, `ctx` writes only small marker files in the temporary
  folder and cmux's pairing note, unless you run `ctx hooks install`.

## Known limits

- **cmux has not been tried live**, only against a recording fake. In Ghostty
  1.4.0, opening and resizing the sidebar work; `enter`, `t` and `q` have not
  been confirmed there yet. tmux is tested with real shells.
- **Auto-open has not been tried live** in Ghostty or cmux. Its check for the tab
  in use was run against real Ghostty tabs without opening anything.
- cmux reports no tty or folder for a surface, so both come from the device
  noted at pairing. Its resize units are learned by trial.
- A shell builtin that reads single keys (`read -k`, `vared`, a `[y/n]` prompt
  in a sourced script) looks like a prompt from outside. `enter` would cancel it
  with Ctrl-C and run the `cd`.
- Between the check and the keystrokes there is a fraction of a second in which
  you could start a program yourself.
- Ghostty splits belong to one tab, so each tab needs its own sidebar. A split
  cannot be given a size, so the pane opens at half width and then shrinks.
- Following in Ghostty uses the folder Ghostty reports, which relies on its
  shell integration. It is checked every two seconds.
- Very large READMEs are cut off at 96 KB. Images show as their alt text.
- Ghostty shortcuts cannot run programs, so you open the sidebar by typing
  `ctx` at a prompt.

## Develop

```sh
gofmt -l . && go vet ./... && go test ./... -race
go build -o bin/ctx ./cmd/ctx
```

The tmux test uses a private tmux server and is skipped without tmux.
