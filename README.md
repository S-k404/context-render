# ctx: a project sidebar for the terminal

Type `ctx` and a narrow pane opens on the left of the current one. It lists your
projects and shows a page for the selected one: a spinning 3D model built from
the project itself, which agents and servers run in it, what it is for, git state,
open tasks, how to run it, its files and its README. It only reads your projects.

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
| `ctx window [dir]` | Open it in a Ghostty window of its own, beside any app |
| `ctx list` | Print every project with its branch, state and type |
| `ctx render [dir]` | Show a project's 3D model large; arrows switch between its city, parts and boards |
| `ctx render --png file.png [dir]` | Write one picture of it |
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

The model is made for the project, and drawn live:

- **Its own scene:** a small text file that says what the project is about, such as
  a game server with a world growing out of it. Parts belong to folders: they glow
  when a file in there is saved, and can move or appear while something runs.
- **Parts:** with `.stl`, `.obj`, `.glb` or `.3mf` files, the one changed last.
- **Boards:** with a `.kicad_pcb` file, the real board: outline, holes, copper,
  mask and silkscreen, with plain boxes for the parts. KiCad is not needed.
- **A city** for everything else. Folders are platforms, files are blocks, height
  is size and colour is language.

**To give a project its own scene,** tell the agent that works in it: "run `ctx
model` and make a model for this project". That prints a [guide](internal/sculpt/guide.md)
and where the file goes: `~/.config/context-render/models/<project>.model`, or
`.ctx.model` in the project to share it. This project has [one](.ctx.model).

Without a scene, a project counts as hardware when it has a part or board for every
12 source files. An empty folder gets a ready-made model, picked by its name. You
can also set `city`, a built-in name or a 3D file under `[models]` in the config.
`no_3d = true` turns the models off.

It changes with what happens in the project:

| You see | It means |
|---|---|
| A part or block glows | A file in it was just saved |
| A light circles above the model | An agent works; its colour is the tool |
| A light rests, or blinks | The agent is idle, or waits for you |
| The base shines green | A server or container runs from the project |

The lines below the model say the same in words. In the project list, `◆` is a
working or running agent, `◇` an idle one and `?` one that waits for you. Only
Claude Code says whether it is busy; other tools show as running.

**Pictures.** Terminals that can show pictures (Ghostty, kitty, iTerm2, and those
with Sixel, such as the one in VS Code) get real pixels; others get coloured
blocks. If yours shows nothing or garbage, set `graphics = "blocks"`.

**Power.** The model is drawn 24 times a second when plugged in and 10 times on
battery, with fewer pixels. At 30% battery it stops spinning, and `p` starts it
again. A tab that is out of sight, or behind the lock screen, does nothing but check
whether that is still so (Ghostty and tmux). In Ghostty that includes a window on
another space or fully covered by other windows. On an M5 Max a scene costs about 40%
of one processor core plugged in (measured in Ghostty) and 13% on battery (measured in
a test terminal); a lower `fps` costs less. Ghostty and kitty get the pictures through
shared memory.

## Beside other tools

| Tool | How |
|---|---|
| Claude Code, `agy`, Codex, OpenCode, `agentctl` in a terminal | `ctx`, or [auto-open](#auto-open) |
| Antigravity IDE, VS Code | Split the terminal there and run `ctx view` |
| ...with real pixels there | Set `terminal.integrated.enableImages` to `true` in its settings; it is off by default |
| Antigravity app, or any app without a terminal | `ctx window`, then place the window beside it |

## Auto-open

Off unless you run `ctx hooks install`. The sidebar then opens by itself when you
start Claude Code, Antigravity (`agy`), Codex, OpenCode or `agentctl`, and an open
sidebar switches to that project. Run it again after an update of `ctx` that adds
a tool.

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
| `graphics` | `auto` | `kitty`, `iterm2`, `sixel` or `blocks` to choose yourself |
| `fps` | `24` | Pictures a second when plugged in, 1 to 60 |
| `[models]` | | Project name = `city`, a built-in model or a 3D file, for projects without a scene |

## Safety

- Nothing is written into a project. Git runs with `GIT_OPTIONAL_LOCKS=0`, with
  `core.fsmonitor`, hooks and the repository's own content filters turned off,
  and with a timeout.
- `.env` files are never opened, also not through a symlink. A README or plan
  that links outside its project is not read.
- Control codes are removed from everything read from files or git.
- Only the names of run scripts are shown, not their contents.
- To see what runs, `ctx` asks the system for names, folders and ports of processes,
  `docker ps`, and folder and status from `~/.claude/sessions`. It never reads
  prompts, chats, keys or a program's arguments.
- No network ports are opened.
- Outside your projects, `ctx` writes only small marker files in the temporary
  folder and cmux's pairing note, unless you run `ctx hooks install`.

## Known limits

- **cmux has not been tried live**, only against a recording fake. In Ghostty
  1.4.0, opening and resizing the sidebar work; `enter`, `t` and `q` have not
  been confirmed there yet. tmux is tested with real shells.
- **Auto-open** works live in tmux and in Ghostty 1.4.0. It is untried in cmux.
- **Pictures** were checked by eye in Antigravity IDE's terminal component and in
  Ghostty 1.4.0. Ghostty also takes them through shared memory, but how that looks
  has not been checked by eye yet. cmux is untried.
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
- `.glb` files compressed with Draco or meshopt are not read. The next part is
  shown, or the city.
- On boards, text in KiCad's own line font is left out, and parts are boxes of
  about the right size.
- A city shows the 340 largest or newest files of at most 6000.
- Ghostty's scripting cannot size a window, so `ctx window` opens at the usual
  size. Drag it narrow.
- `ctx` finds a server by the folder it was started in.
- Very large READMEs are cut off at 96 KB. Images show as their alt text.
- Ghostty shortcuts cannot run programs, so you open the sidebar by typing
  `ctx` at a prompt.

## Develop

```sh
gofmt -l . && go vet ./... && go test ./... -race
go build -o bin/ctx ./cmd/ctx
```

The tmux test uses a private tmux server and is skipped without tmux.
