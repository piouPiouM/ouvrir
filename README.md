# ouvrir

Open files from the terminal with the application their type is associated with, or pick
one in a list of the installed ones.

```sh
ouvrir notes.md                # the default application of the type
ouvrir pick notes.md img.png   # pick one per type, in a list
ouvrir -n notes.md             # print the command instead of running it
ouvrir check                   # list the applications, and whether each is installed
ouvrir init                    # write the configuration from the system defaults
ouvrir completion zsh          # shell completion script: see Shell completion
ouvrir --version               # the release, or a pseudo-version for a development build
```

A file named like a command (`check`, `completion`, `help`, `init`, `pick`, `schema`)
opens with its path,
`ouvrir ./check`, or after `--`: `ouvrir -- check`.

Files with the same application open together. Terminal applications run in this
terminal, or in a new one when `ouvrir` runs outside a terminal (a keybinding, a file
manager); GUI applications are detached from it. `ouvrir` runs in a terminal when it is
in the foreground of its controlling terminal, so a keybinding of a compositor started
from a VT login gets a new one too. `--terminal here` or `--terminal new` forces either.

## Install

Needs Linux, and a tool for MIME types: the first of `gio` (GLib), `xdg-mime` (xdg-utils) and
`file`. `file` reads the content only: Markdown is `text/plain` to it.

Each tool below is optional: the first one found runs, and an application that none can run is
not offered. `ouvrir check` marks it ✗ (`-v` says why, and which tools are used), and fails
without a MIME tool.

| For | Tools, first found wins |
|---|---|
| `desktop` kind | `gio launch` (GLib 2.68), `gtk-launch` (GTK 3); a `DBusActivatable` entry: `gapplication` (GLib), or `flatpak` for a flatpak |
| `flatpak` kind | `flatpak` |
| `xdg-open`, the last resort | `xdg-open` (xdg-utils), `gio open`, `kde-open`, `kde-open5` |
| a terminal application, outside a terminal | `xdg-terminal-exec`, `$TERMINAL -e`, `x-terminal-emulator`, `gnome-terminal`, `konsole`, `xfce4-terminal`, `mate-terminal`, `xterm` |

`kioclient exec` and `exo-open` are not used: they run the executable or the `.desktop`
launcher they are asked to open. `$TERMINAL` and `x-terminal-emulator` are used only when
they are, through their symlinks, a terminal whose `-e` keeps the arguments as they are:
`alacritty`, `foot`, `ghostty`, `kitty`, `konsole`, `st`, `urxvt`, `xterm`, or the Debian
wrappers of GNOME, MATE and Xfce. Others, such as terminator, may join the arguments into a
shell command line, where a file name would run as code.

With [mise](https://mise.jdx.dev), from the prebuilt binaries of the
[releases](https://github.com/pioupioum/ouvrir/releases):

```sh
mise use -g github:pioupioum/ouvrir           # the latest release
mise use -g github:pioupioum/ouvrir@0.1.0     # a given release: its tag without the v
```

Or built from source by mise, with Go 1.26:

```sh
mise use -g go:github.com/pioupioum/ouvrir/cmd/ouvrir
```

With Go 1.26, into `$(go env GOBIN)`:

```sh
go install github.com/pioupioum/ouvrir/cmd/ouvrir@latest
```

By hand, from a release (amd64 or arm64), into a directory of your `PATH`:

```sh
gh release download --repo pioupioum/ouvrir --pattern '*_linux_amd64.tar.gz'
tar -xzf ouvrir_*_linux_amd64.tar.gz ouvrir
mv ouvrir ~/.local/bin/
```

From a clone: `make install`.

Then set up the [shell completion](#shell-completion), and write a first configuration
from your system defaults with `ouvrir init`. `ouvrir --version` shows the release.

## Shell completion

`ouvrir completion SHELL` prints the completion script of bash, zsh, fish or
powershell. It completes the commands, their flags, and file names. Install it once per
user, then open a new shell:

```sh
# bash (needs the bash-completion package)
mkdir -p ~/.local/share/bash-completion/completions
ouvrir completion bash > ~/.local/share/bash-completion/completions/ouvrir

# zsh: a directory of your fpath, declared before compinit in ~/.zshrc:
#   fpath=(~/.zsh/completions $fpath); autoload -U compinit; compinit
mkdir -p ~/.zsh/completions
ouvrir completion zsh > ~/.zsh/completions/_ouvrir

# fish
ouvrir completion fish > ~/.config/fish/completions/ouvrir.fish
```

To try it in the current shell only: `source <(ouvrir completion bash)` (or `zsh`), or
`ouvrir completion fish | source`. Regenerate the script after an upgrade that adds
commands or flags. `ouvrir completion SHELL --help` gives the system-wide paths.

## Picker

`ouvrir pick` lists the installed applications of each group of files, the default first, with
their kind and command. It draws on the terminal (`/dev/tty`), so it works with stdin
or stdout redirected.

| Key | Action |
|---|---|
| `↑` `↓` | move |
| `/` | filter, by name, kind or command |
| `enter` | open with the selection |
| `esc`, `ctrl+c` | cancel: nothing opens, exit status 130 |

## Exit status

- 0: every application started.
- The exit status of a terminal application that failed.
- 1: a configuration error, or an application that could not start.
- 2: a usage error.
- 130: the pick, or the `init` confirmation, was cancelled.
- 128+N: a terminal application killed by signal N (130 for `ctrl+c`). `ouvrir` waits
  for it: `ctrl+c` goes to the application, which decides whether to quit. If it quits,
  the remaining files do not open.

Detached applications are not waited for: their errors do not reach `ouvrir`. A
missing file only gets a warning, so an editor can create it.

## Configuration

`~/.config/ouvrir/config.yaml` (or `$XDG_CONFIG_HOME/ouvrir/config.yaml`):

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/pioupioum/ouvrir/main/config.schema.json

apps:
  nvim: nvim                                   # a string is a terminal command
  zip-list: { shell: unzip -l %f | less }      # %f: one file per run, %F: all
  ghostwriter: { desktop: org.kde.ghostwriter }
  obsidian:
    appimage: ~/AppImages/obsidian.appimage
    args: [--no-sandbox]

rules:
  - match: [.md, text/markdown]
    with: [nvim, ghostwriter, obsidian]        # the default first
  - match: [application/zip]
    with: [zip-list]
```

Without a configuration file, every file opens with `xdg-open`.
[`config.example.yaml`](config.example.yaml) shows every kind of application.

### Applications

Each application under `apps` has one kind:

| Kind | Runs | Files |
|---|---|---|
| `cmd` (or a string) | in this terminal, or a new one | appended; absolute in a new terminal |
| `gui` | detached | appended, absolute |
| `shell` | `sh -c` in this terminal, or a new one | `%F` all, `%f` one per run; appended without them |
| `flatpak` | detached: `flatpak run --file-forwarding ID @@ … @@` | through the document portal |
| `appimage` | detached, `~` expanded | appended, absolute |
| `desktop` | `gio launch` or `gtk-launch`, as a file manager does. A `DBusActivatable` entry: `flatpak run` as the `flatpak` kind for a flatpak, `gapplication launch` otherwise | as its `Exec` line says; as the `flatpak` kind; over D-Bus |

`desktop` reuses the application's `.desktop` entry, wrappers included (flatpak, snap,
AppImage). `gio mime TYPE` lists the desktop IDs for a type. Keep it for GUI
applications: a `Terminal=true` entry opens a new terminal.

Options: `args` (before the files; not for `shell` nor `desktop`), `env`, and
`each: true` for an application that opens one file per run.

An application is offered when it is installed: its program is on `PATH`, its flatpak ID
is installed, its AppImage is executable, or its desktop entry exists.

### Rules

`match` takes MIME types (`text/markdown`), MIME globs (`image/*`), file name globs
(`.md` stands for `*.md`, case ignored), or `"*"`. Quote patterns that start with `*`:
YAML reads them as aliases.

For a file, the best match ranks first: file name, then MIME type, then MIME glob, then
`*`. Within a rank, the rule order wins. `xdg-open` always comes last. The MIME type
comes from `gio info`, `xdg-mime query filetype` or `file --mime-type`.

### From the system defaults

`ouvrir init` writes the configuration from the default applications of the system:
the `mimeapps.list` files that `xdg-mime default` and file managers write, desktop
specific ones first. Each installed desktop entry becomes a `desktop` application, and
each list of applications a rule with the MIME types that use it, defaults then added
associations. URL schemes (`x-scheme-handler/*`) are left out.

It asks before writing, and keeps the current file as `config.yaml.<date>.bak`: it
replaces the configuration, hand-written applications included, and does not merge. `-y` (or
`--yes`) writes without asking; `init -n` prints the configuration instead; `init -o FILE`
(or `--output`) saves that preview to `FILE` and leaves the configuration alone; it asks
only to replace a file, kept as a dated `.bak`. Without a
terminal, `init` needs `-y`.

### Editor completion

`config.schema.json` describes the file. With the `yaml-language-server` modeline on the
first line, editors that run it (Neovim with `yamlls`, VS Code with the YAML extension)
complete and check the keys. The modeline points to the published schema:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/pioupioum/ouvrir/main/config.schema.json
```

`ouvrir init` writes it pinned to the release that runs, such as `…/ouvrir/v1.2.0/…`, so
the schema matches the binary; a development build points to `main`. Offline, write the
schema of the installed binary and point the modeline to it:

```sh
ouvrir schema > ~/.config/ouvrir/config.schema.json   # then $schema=./config.schema.json
```

The schema cannot know your application names: `with` lists are checked when `ouvrir`
loads the file.

### Shell tokens

In `shell` commands, `%F` (or `%U`) is all the files and `%f` (or `%u`) one file, in
one run per file, as in `.desktop` `Exec` lines. Quoted tokens (`"%f"`, `'%F'`) work
too. The files reach `sh` as arguments, never pasted into the command, so any file
name is safe. A command that uses `$` without tokens gets no files appended: use `"$@"`.

## Yazi

To open files from [yazi](https://yazi-rs.github.io) with `ouvrir`, make it the opener
of every file in `~/.config/yazi/yazi.toml`:

```toml
[opener]
ouvrir      = [{ run = "ouvrir %s",      block = true, desc = "ouvrir" }]
ouvrir-pick = [{ run = "ouvrir pick %s", block = true, desc = "ouvrir: pick the app" }]

[open]
prepend_rules = [
  { url = "*", use = ["ouvrir", "ouvrir-pick"] },
]
```

`o` and `enter` open with the default application, `O` offers the picker too. `%s` is
the selected files, or the hovered one; `ouvrir` opens together those that share an
application. `block = true` hands the terminal to `ouvrir`, for terminal applications
and the picker; GUI applications are detached by `ouvrir` itself, so yazi gets the
terminal back at once. Directories still open in yazi.

To pick with one key, in `~/.config/yazi/keymap.toml`:

```toml
[[mgr.prepend_keymap]]
on   = "<C-o>"
run  = "shell --block -- ouvrir pick %s"
desc = "Open with: pick the application (ouvrir)"
```

yazi passes absolute paths, so a file named `check` or `-n` stays a file. Older yazi
versions write `"$@"` instead of `%s`, and `rules` instead of `prepend_rules`.

## Development

```sh
make test    # also checks that config.schema.json matches the structs
make lint
make build   # bin/ouvrir
make hooks   # format and lint checks before each commit that changes Go code
```

## License

[MIT](LICENSE) © 2026 Mehdi Kabab
