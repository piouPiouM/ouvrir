<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/ouvrir-logo-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="./assets/ouvrir-logo-light.webp">
    <img alt="ouvrir: your CLI file dispatcher" src="./assets/ouvrir-logo-light.webp">
  </picture>
</div>

# ouvrir

Open files from the terminal with the application their type is associated with, or pick
one in a list of the installed ones.

Each type gets an ordered list of applications in one YAML file: terminal commands, shell
pipelines, GUI programs, flatpaks, AppImages and `.desktop` entries. The first installed
one opens the file, the others are in the picker (`ouvrir pick`), and `xdg-open` is the
last resort.

```sh
ouvrir notes.md                # the default application of the type
ouvrir pick notes.md img.png   # pick one per type, in a list
ouvrir -n notes.md             # print the command instead of running it
ouvrir check                   # list the applications, and whether each is installed
ouvrir init                    # write the configuration from the system defaults
ouvrir info mime notes.md      # print the MIME type of files, to write rules
ouvrir info app firefox        # print the kind of an application, to write apps
ouvrir info scan               # pick installed applications to add to the configuration
ouvrir completion zsh          # shell completion script: see Shell completion
ouvrir --version               # the release, or a pseudo-version for a development build
```

## Gallery

`ouvrir pick` lists the applications of a type, the default one first:

![The picker: five applications that open image.png, the first one highlighted, the last one tagged "not in config"](./assets/screenshots/ouvrir-pick.webp)

`ouvrir init` writes the configuration from the system defaults:

![The confirmation of init, with the number of file types and applications to write](./assets/screenshots/ouvrir-init.webp)

`ouvrir check` shows whether each application of the configuration is installed:

![The output of check: one line per application, with its state, name, kind and ID](./assets/screenshots/ouvrir-check.webp)

`ouvrir info scan` adds installed applications to the configuration, or removes them:

![The list of installed applications, with their names and kinds, some tagged "in config"](./assets/screenshots/ouvrir-info-scan.webp)

Press `i` to show the application IDs:

![The same list, with a column of application IDs](./assets/screenshots/ouvrir-info-scan-app-id.webp)

Press `a` to also list the applications that take no file:

![The list of all the applications, some marked "takes no file"](./assets/screenshots/ouvrir-info-scan-all.webp)

## Installation

Linux only. `ouvrir` needs a tool for MIME types, the first found of `gio` (GLib),
`xdg-mime` (xdg-utils) and `file`. `file` is the least accurate: it reads only the
content, so Markdown is `text/plain` to it. The tools that launch applications are
optional: see [Runtime tools](#runtime-tools).

### Using mise

With [mise](https://mise.jdx.dev), from the prebuilt binaries of the releases:

```sh
mise use -g github:pioupioum/ouvrir           # the latest release
mise use -g github:pioupioum/ouvrir@0.1.0     # a given release: its tag without the v
```

Or built from source by mise, with Go 1.26:

```sh
mise use -g go:github.com/pioupioum/ouvrir/cmd/ouvrir
```

### Binary releases

You can download the official `ouvrir` binaries, for amd64 and arm64, from the
[releases page](https://github.com/piouPiouM/ouvrir/releases).

#### Using eget

[eget](https://github.com/zyedidia/eget) picks the archive of your system in the latest
release, and extracts the binary into a directory of your `PATH`:

```sh
eget pioupioum/ouvrir --to ~/.local/bin                 # the latest release
eget pioupioum/ouvrir --to ~/.local/bin --tag v0.1.0    # a given release
```

#### Using GitHub CLI

From a release, into a directory of your `PATH` (`arm64` instead of `amd64` on ARM):

```sh
gh release download --repo pioupioum/ouvrir --pattern '*_linux_amd64.tar.gz'
tar -xzf ouvrir_*_linux_amd64.tar.gz ouvrir
mv ouvrir ~/.local/bin/
```

### Using Go

With Go 1.26, into `$(go env GOBIN)`:

```sh
go install github.com/pioupioum/ouvrir/cmd/ouvrir@latest
```

### From source

From a clone: `make install`.

## Quick start

1. Create the configuration from the default applications of the system, after a
   confirmation. See [From the system defaults](#from-the-system-defaults).

   ```sh
   ouvrir init
   ```

2. Open a file with the default application of its type:

   ```sh
   ouvrir photo.jpg
   ```

3. Print the command that would run, without running it:

   ```console
   $ ouvrir -n photo.jpg
   Image Viewer: gapplication launch org.gnome.Loupe /home/you/photo.jpg &
   ```

Then set up the [shell completion](#shell-completion).

## Usage

`ouvrir` opens each file with the first installed application of its type. Files with the
same application open together; the others open with their own application.

All the files open at once. GUI applications are detached. The terminal where you call
`ouvrir` holds one terminal application: the others open in a new terminal each. With
`--terminal here`, with stdout redirected, or when no new terminal can open (none
installed, or no display, as over SSH), they run in the current terminal one after the
other.

A new terminal closes when its application exits. For a command that prints and exits, add
a pager to read its output: `unzip -l %f | less`.

Called from outside a terminal (a keybinding, a file manager), `ouvrir` opens a new
terminal for every terminal application. `--terminal here` or `--terminal new` forces
either.

`ouvrir --app` opens the files with one application of the [configuration](#applications),
by name, case ignored, whatever their type:

```sh
ouvrir --app gimp photo.jpg
```

`ouvrir` opens files, not URLs.

> [!TIP]
> To open a file named like a command (`check`, `completion`, `help`, `info`, `init`, `migrate`,
> `pick`, `schema`), give its path, `ouvrir ./check`, or put it after `--`: `ouvrir -- check`.

### Picker

`ouvrir pick` lists the installed applications that the [rules](#rules) configure for the
type of the files, the default first, with their kind and command. Then come the other
installed applications that open the type: `not in config` tags those missing from the
configuration, `not in rules` those in `apps` that no rule gives for the files. `a` shows
those that open other types too.

With several files, those that offer the same applications, such as two PNG images, share
one pick. Files that offer a different list get a pick of their own. Nothing opens before
the last pick, so cancelling any pick opens no file. All the files then open at once:

```sh
ouvrir pick notes.md a.png b.png   # a pick for notes.md, then one for both images
```

The picker draws on the terminal (`/dev/tty`), so it works with stdin or stdout
redirected. With `xargs`, pass `-o` so that terminal applications get the terminal too:

```sh
find . -name '*.pdf' -print0 | xargs -0 -o ouvrir pick
```

To show the list in another tool, `ouvrir pick --json` prints it and opens nothing: an
array of picks, each with its `files` and its `apps`, the default first. Open the files
with the `name` of an application:

```sh
app=$(ouvrir pick --json photo.jpg | jq -r '.[0].apps[].name' | fzf) && ouvrir --app "$app" photo.jpg
```

When `ouvrir` has no terminal, the list leaves out terminal applications if no new
terminal can open. Add `--terminal here` when the tool runs `ouvrir --app` in a terminal.

| Key             | Action                                      |
| --------------- | ------------------------------------------- |
| `↑` `↓`         | move                                        |
| `/`             | filter, by name, kind, command or app ID    |
| `i`             | show or hide the app IDs                    |
| `a`             | show or hide the applications of any type   |
| `enter`         | open with the selection                     |
| `o`             | open, and add it to the config or its rules |
| `d`             | open, and make the selection the default    |
| `esc`           | leave the filter, or cancel                 |
| `ctrl+c`        | cancel: nothing more opens, exit status 130 |

## Configuration

The configuration is `~/.config/ouvrir/config.yaml` (or
`$XDG_CONFIG_HOME/ouvrir/config.yaml`). It has a version and three parts:

- `version`: the version of the format, `2`. Required: see
  [From an older version](#from-an-older-version).
- `apps`: the applications, and how each one runs. See [Applications](#applications).
- `rules`: which applications open which files, the default first. See [Rules](#rules).
- `settings`: how the commands work, by command, all optional. See [Settings](#settings).

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/pioupioum/ouvrir/main/config.schema.json

version: 2

apps:
  nvim: nvim                                   # a string is a terminal command
  zip-list: { shell: unzip -l %f | less }      # %f: one file per run, %F: all
  ghostwriter: { desktop: org.kde.ghostwriter }
  obsidian:
    appimage: ~/AppImages/obsidian.appimage
    args:
      - --no-sandbox

rules:
  - match:
      - .md
      - text/markdown
    with:                                      # the default first
      - nvim
      - ghostwriter
      - obsidian
  - match:
      - application/zip
    with:
      - zip-list
```

Without a configuration file, every file opens with `xdg-open`.
[`config.example.yaml`](config.example.yaml) shows every kind of application.

### Settings

Each command has its own block under `settings`:

| Setting                          | Default | What it does                                                                         |
| -------------------------------- | ------- | ------------------------------------------------------------------------------------ |
| `pick.suggestions`               | `true`  | `ouvrir pick` also offers the installed applications that no rule gives for the type |
| `scan.removeWithoutConfirmation` | `false` | `ouvrir info scan` removes the applications unticked without asking first            |

```yaml
settings:
  pick:
    suggestions: false
```

### Editor completion

Editors that run `yaml-language-server` (Neovim with `yamlls`, VS Code with the YAML
extension) complete and check the configuration from its JSON schema, named on its first
line. `ouvrir schema` prints the schema completed for this machine: `match` offers the MIME
types and file extensions of the shared MIME database, and `with` the names of
the applications of the configuration, each with its kind. Any other value stays valid.

A configuration that `ouvrir` writes (`init`, `info scan`) points to `config.schema.json`
next to it, and `ouvrir` writes that schema each time it writes the configuration. For a
hand-written one, or after editing the applications by hand:

```sh
ouvrir schema > ~/.config/ouvrir/config.schema.json
# then, as the first line of config.yaml:
# yaml-language-server: $schema=./config.schema.json
```

### Applications

Each application under `apps` has one kind:

| Kind                | Runs                                                                  | Files                                             |
| ------------------- | --------------------------------------------------------------------- | ------------------------------------------------- |
| `cmd` (or a string) | in the current terminal, or a new one                                 | appended; absolute in a new terminal              |
| `gui`               | detached                                                              | appended, absolute                                |
| `shell`             | `sh -c` in the current terminal, or a new one                         | `%F` all, `%f` one per run; appended without them |
| `flatpak`           | detached: `flatpak run --file-forwarding ID @@ … @@`                  | through the document portal                       |
| `appimage`          | detached, `~` expanded                                                | appended, absolute                                |
| `desktop`           | detached, as a file manager does: see [Runtime tools](#runtime-tools) | as its `Exec` line says                           |

> [!TIP]
> `desktop` reuses the application's `.desktop` entry, wrappers included (flatpak, snap,
> AppImage). `gio mime TYPE` lists the desktop IDs for a type. Keep it for GUI
> applications: a `Terminal=true` entry opens a new terminal.

The key of an application is its name, short, for the rules and `--app`:

```yaml
apps:
  loupe:
    title: Image Viewer
    desktop: org.gnome.Loupe
```

Each application also takes these options:

| Option  | What it does                                                                                                            | Example                            |
| ------- | ----------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| `title` | The full name, as the menus show it, for the list of `ouvrir pick`.                                                     | `title: Image Viewer`              |
| `args`  | Arguments placed before the files. Not for `shell` and `desktop`: their command carries its own.                        | `args: [--no-sandbox]`             |
| `env`   | Environment variables for the application.                                                                              | `env: { DESKTOPINTEGRATION: "1" }` |
| `each`  | One run per file, for an application that opens a single file at a time. `desktop` ignores it: its `Exec` line decides. | `{ cmd: jless, each: true }`       |
| `alias` | Deprecated, still read: make it the key, and the full name the `title`.                                                 | `alias: loupe`                     |

Names ignore case, in `with` lists and with `--app`: `GIMP` and `gimp` are the
same application.

### Rules

`match` takes MIME types (`text/markdown`), MIME globs (`image/*`), file name globs
(`.md` stands for `*.md`, case ignored), or `"*"`. Quote patterns that start with `*`:
YAML reads them as aliases.

For a file, the best match ranks first: file name, then MIME type, then MIME glob, then
`*`. Within a rank, the rule order wins. `xdg-open` always comes last.

> [!TIP]
> `ouvrir info mime FILE...` prints the MIME type that `ouvrir` matches for each file.

### From the installed applications

`ouvrir info app NAME` prints the kind of the applications whose name or application ID
contains `NAME`, to copy under `apps`:

```console
$ ouvrir info app nvim
nvim: nvim
$ ouvrir info app obsidian
appimage: ~/AppImages/obsidian.appimage
$ ouvrir info app proton
desktop: proton-mail         # Proton Mail
desktop: proton-pass         # Proton Pass
desktop: proton.vpn.app.gtk  # Proton VPN
$ ouvrir info app --exact "Proton Pass"
desktop: proton-pass
```

The kind depends on how the application was installed: firefox is
`desktop: org.mozilla.firefox` from a distribution package, and
`flatpak: org.mozilla.firefox` from a flatpak. `--exact` (`-e`) matches the whole name only.

`ouvrir info scan` lists the installed applications that open files, and adds those you
select to `apps`. Then name the new ones in a [rule](#rules): an application without a rule
opens nothing.

Those already there are selected, and tagged `in config`. Untick one to remove it from the
configuration, its rules included. `ouvrir` asks before removing anything, unless
`removeWithoutConfirmation` is `true` under [`settings.scan`](#settings). Applications the
scan does not list, such as terminal programs, stay.

| Key             | Action                                      |
| --------------- | ------------------------------------------- |
| `↑` `↓`         | move                                        |
| `space`, `x`    | select, or not                              |
| `ctrl+a`        | select all, or none                         |
| `/`             | filter, by name, kind or app ID             |
| `s`             | sort by the next column shown               |
| `i`             | show or hide the app IDs                    |
| `a`             | show or hide those that take no file        |
| `enter`         | add the selection, remove those unticked    |
| `esc`           | clear the filter, or cancel                 |
| `ctrl+c`        | cancel: nothing is written, exit status 130 |

> [!NOTE]
> The scan leaves out:
>
> - applications that take no file, such as a VPN client: `a` shows them.
> - entries hidden from the menus, and terminal programs without a desktop entry: add those
>   with `info app`.

### From the system defaults

`ouvrir init` writes the configuration from the default applications of the system, the
ones your file manager uses.

```sh
ouvrir init -n | less        # preview the configuration
ouvrir init                  # write it, after a confirmation
ouvrir init --yes            # write it without asking, as in a script
ouvrir init -o ouvrir.yaml   # save the preview to ouvrir.yaml; the configuration is left alone
```

`init` replaces the configuration, hand-written applications included, and does not
merge: the current file is kept as `config.yaml.<date>.bak`. `-o` asks only to replace a
file, kept as a dated `.bak` too. Without a terminal, `init` needs `--yes`.

### From an older version

`ouvrir migrate` updates the configuration to the current format, from any older version at
once: the `version` key tells which one, and a file without it is from `ouvrir` 1.1. It
changes only what is outdated: your comments stay.
`check`, `info` and `pick` say when there is something to update.

```sh
ouvrir migrate -n | less   # preview the configuration
ouvrir migrate             # update it, after a confirmation
ouvrir migrate --yes       # update it without asking, as in a script
```

The previous file is kept as `config.yaml.<date>.bak`: an older `ouvrir` may not read the
new one.

| Version | What changes                                                                                                                                                                                                                                                                                     |
| ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1 to 2  | The `alias` of each application becomes its key, and its old name its `title`. Without an alias, the key is the name in lowercase, or the last part of the app ID when the name is several words. A first line that names the schema of release 1.0 or 1.1 names `./config.schema.json` instead. |

### Shell tokens

In `shell` commands, these tokens stand for the files:

| Token | Stands for    | Runs          |
| ----- | ------------- | ------------- |
| `%F`  | all the files | once          |
| `%f`  | one file      | once per file |

Quoted tokens (`"%f"`, `'%F'`) work too. Any file name is safe. A command that uses `$`
without tokens gets no files appended: use `"$@"`.

> [!NOTE]
> `%U` and `%u` come from the `Exec` lines of `.desktop` entries, where they stand for URLs.
> `ouvrir` opens files only, so it supports them as `%F` and `%f`: a command copied from a
> desktop entry works as it is.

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

## Using ouvrir in Yazi

These examples need [yazi](https://yazi-rs.github.io) 26.8.15 or later, and are tested with
26.9.1. `%s` is the selected files, or the hovered one. `block = true` and `--block` hand
the terminal to `ouvrir`, for the picker and terminal applications; `ouvrir` detaches GUI
applications itself, so yazi comes back at once.

### Open files with ouvrir

In `~/.config/yazi/yazi.toml`:

```toml
[opener]
ouvrir      = [{ run = "ouvrir %s",      block = true, desc = "ouvrir" }]
ouvrir-pick = [{ run = "ouvrir pick %s", block = true, desc = "ouvrir: pick the app" }]

[open]
prepend_rules = [
  { mime = "vfs/{absent,stale}", use = "download" },
  { mime = "trash/**", use = ["open", "trash"] },
  { mime = "application/{zip,rar,7z*,tar,gzip,xz,zstd,bzip*,lzma,compress,archive,cpio,arj,xar,ms-cab*}", use = ["ouvrir", "ouvrir-pick", "extract", "reveal"] },
  { mime = "{audio,video}/*", use = ["ouvrir", "ouvrir-pick", "play", "reveal"] },
  { mime = "image/*", use = ["ouvrir", "ouvrir-pick", "open", "reveal"] },
  { url = "*", use = ["ouvrir", "ouvrir-pick", "edit", "reveal"] },
]
```

`o` and `enter` open with the default application of each type. `O` lists `ouvrir`, its
picker, then the openers of yazi, such as "Extract here" for an archive. yazi reads only
the first rule that matches, so each one names the openers of yazi to keep. Directories
keep the rule of yazi.

### Pick the application with one key

In `~/.config/yazi/keymap.toml`, to open the [picker](#picker) with `ctrl+o`:

```toml
[[mgr.prepend_keymap]]
on   = "<C-o>"
run  = "shell --block -- ouvrir pick %s"
desc = "Open with: pick the application (ouvrir)"
```

### Open with a given application

To give an application its own key, whatever the type of the files, name it as in `apps`:

```toml
[[mgr.prepend_keymap]]
on   = "<C-e>"
run  = "shell --block -- ouvrir --app nvim %s"
desc = "Edit in Neovim (ouvrir)"
```

### Pick in a menu of yazi

<details>
<summary>Show the plugin and its key binding</summary>

A plugin can show the applications in a menu of yazi, one key each, instead of leaving it
for the picker. It reads the list from `ouvrir pick --json` and opens with `ouvrir --app`.
Save it as `~/.config/yazi/plugins/ouvrir.yazi/main.lua`:

```lua
--- @since 26.8.15

local KEYS = "1234567890abcdefghijklmnopqrstuvwxyz"

-- The selected files, or the hovered one.
local targets = ya.sync(function()
	local paths = {}
	for _, file in pairs(cx.active.selected) do
		paths[#paths + 1] = tostring(file.path)
	end
	local hovered = cx.active.current.hovered
	if #paths == 0 and hovered then
		paths[1] = tostring(hovered.path)
	end
	return paths
end)

local function fail(message)
	ya.notify { title = "ouvrir", content = message, level = "error", timeout = 5 }
end

-- One menu per pick, as in ouvrir pick. Returns the application, or nil.
local function choose(pick)
	local cands = {}
	for i, app in ipairs(pick.apps) do
		if i <= #KEYS then
			cands[i] = { on = KEYS:sub(i, i), desc = app.name }
		end
	end
	local i = ya.which { cands = cands }
	return i and pick.apps[i]
end

local function entry()
	local paths = targets()
	if #paths == 0 then
		return
	end
	local output, err = Command("ouvrir")
		:arg({ "pick", "--json", "--terminal", "here", "--" })
		:arg(paths)
		:stdout(Command.PIPED)
		:stderr(Command.PIPED)
		:output()
	if not output then
		return fail(tostring(err))
	elseif not output.status.success then
		return fail(output.stderr)
	end

	local runs, by_name = {}, {} -- one run per application, even when several picks share it
	for _, pick in ipairs(ya.json_decode(output.stdout)) do
		local app = choose(pick)
		if not app then
			return -- cancelled: nothing opens
		end
		local run = by_name[app.name]
		if not run then
			-- Only terminal applications need the terminal: the others do not wait for them.
			run = { words = { "ouvrir", "--app", ya.quote(app.name), "--" }, block = app.kind == "cmd" or app.kind == "shell" }
			by_name[app.name] = run
			runs[#runs + 1] = run
		end
		for _, file in ipairs(pick.files) do
			run.words[#run.words + 1] = ya.quote(file)
		end
	end
	for _, run in ipairs(runs) do
		-- yazi expands %s and the like in a shell command: %% is a plain %.
		local command = table.concat(run.words, " "):gsub("%%", "%%%%")
		ya.emit("shell", { command, block = run.block })
	end
end

return { entry = entry }
```

Then bind it, in place of the picker above:

```toml
[[mgr.prepend_keymap]]
on   = "<C-o>"
run  = "plugin ouvrir"
desc = "Open with (ouvrir)"
```

Files with different lists of applications get one menu each, and `esc` in any of them
opens nothing.

</details>

## Runtime tools

Each tool is optional. For each row, `ouvrir` uses the first tool it finds. When it finds
none, the applications that need one are not offered: `ouvrir check` marks them ✗, and
`ouvrir check -v` says why. Set `NO_COLOR` to turn the colors off.

| For                                        | Tools, first found wins                                                                                                             |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------- |
| `desktop` kind                             | `gio launch` (GLib 2.68), `gtk-launch` (GTK 3); a `DBusActivatable` entry: `gapplication` (GLib), or `flatpak` for a flatpak        |
| `flatpak` kind                             | `flatpak`                                                                                                                           |
| `xdg-open`, the last resort                | `xdg-open` (xdg-utils), `gio open`, `kde-open`, `kde-open5`                                                                         |
| a terminal application, outside a terminal | `xdg-terminal-exec`, `$TERMINAL -e`, `x-terminal-emulator`, `gnome-terminal`, `konsole`, `xfce4-terminal`, `mate-terminal`, `xterm` |

`$TERMINAL` and `x-terminal-emulator` are used only when they point to `alacritty`, `foot`,
`ghostty`, `kitty`, `konsole`, `st`, `urxvt`, `xterm`, or a Debian wrapper of GNOME, MATE
or Xfce: other terminals, such as terminator, can run a file name as code.

## Exit status

- 0: every application started.
- The exit status of a terminal application that failed.
- 1: a configuration error, an application that could not start, or for `info`, a file or
  an application that was not found.
- 2: a usage error.
- 130: the pick, the `info scan` list, or a confirmation (`init`, `info scan`) was cancelled.
- 128+N: a terminal application killed by signal N (130 for `ctrl+c`). `ouvrir` waits
  for it: `ctrl+c` goes to the application, which decides whether to quit. If it quits,
  those still to run in this terminal do not open.

> [!NOTE]
> Detached applications are not waited for: their errors do not reach `ouvrir`. A
> missing file only gets a warning, so an editor can create it.

## Development

```sh
make test        # also checks that config.schema.json matches the structs
make lint
make build       # bin/ouvrir
make build-upx   # bin/ouvrir as in the releases, compressed: needs upx
make hooks       # format and lint checks before each commit that changes Go code
make screenshots # takes every image of assets/screenshots/ again
```

A change to what `ouvrir` shows comes with its screenshots: see
[internal/tools/screenshots](internal/tools/screenshots/README.md) to add a scene.

## License

[MIT](LICENSE) © 2026 Mehdi Kabab
