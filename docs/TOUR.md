# ouvrir tour

What `ouvrir` shows on screen, command by command. The [README](../README.md) has the
installation and the full reference. The screenshots come from a simulated machine: your
own applications appear instead.

- [Open files](#open-files)
- [Pick an application](#pick-an-application)
- [Create the configuration](#create-the-configuration)
- [Check the configuration](#check-the-configuration)
- [Add or remove applications](#add-or-remove-applications)
- [Look up names and types](#look-up-names-and-types)
- [Update an older configuration](#update-an-older-configuration)
- [Complete in the shell and the editor](#complete-in-the-shell-and-the-editor)

## Open files

`ouvrir FILE...` opens each file with the default application of its type. Add `-n` to
print the commands instead of running them, as in the three screenshots of this section:

![A dry run for notes.md and demo.mp4: one command for VLC, one for Neovim](screenshots/ouvrir-dry-run.webp)

A final `&` marks a command that does not hold your terminal.

`--app` opens the files with an application of your configuration, whatever their type:

![A dry run with --app gimp: the command opens beach.jpg in GIMP](screenshots/ouvrir-open-with.webp)

`--terminal new` opens terminal applications in a new terminal, `--terminal here` in the
current one:

![A dry run with --terminal new: Neovim starts through xdg-terminal-exec](screenshots/ouvrir-terminal.webp)

See [Usage](../README.md#usage) for how `ouvrir` chooses the terminal by itself.

## Pick an application

`ouvrir pick` lists the applications that open a file, the default one first. Move with `↑`
and `↓`, then press `enter` to open, or `esc` to cancel:

![The picker: five applications that open image.png, the first one highlighted, the last one tagged "not in config"](screenshots/ouvrir-pick.webp)

- **Name**: the application.
- **Kind**: how it runs, such as `desktop`, `flatpak` or `cmd`. See
  [Applications](../README.md#applications).
- **Runs**: the command or the application ID.

The bottom lines show the main keys. The README lists [all of them](../README.md#picker).

### Suggested applications

After the applications you configured for the type come the other installed ones that open
it, with a tag:

![The picker for demo.mp4: mpv tagged "not in rules", Video Player tagged "not in config"](screenshots/ouvrir-pick-tags.webp)

- `not in config`: the application is not in your configuration.
- `not in rules`: it is there, but no rule gives it for this file.

To list only what you configured, set `pick.suggestions` to `false` in the
[settings](../README.md#settings):

![The picker without suggestions: four applications, none tagged](screenshots/ouvrir-pick-no-suggestions.webp)

### Find an application

Press `/` and type to filter the list. `enter` keeps the filter, `esc` clears it:

![The picker filtered on "fire": only Firefox is left](screenshots/ouvrir-pick-filter.webp)

Press `i` to show the application IDs:

![The picker with a fourth column, App ID](screenshots/ouvrir-pick-app-id.webp)

Press `a` to also list the applications made for other types, tagged `other type`:

![The picker with 27 applications, most of them tagged "other type"](screenshots/ouvrir-pick-all.webp)

### Remember the choice

Press `o` on a tagged application to open the file and add the application to your
configuration, for the next time. The key shows at the bottom when such an application is
highlighted:

![The message after o: inkscape was added, and the previous file was kept](screenshots/ouvrir-pick-add.webp)

Press `d` to open the file and make the application the default for the type:

![The message after d: mpv is the default, and the previous file was kept](screenshots/ouvrir-pick-default.webp)

Both keep your previous configuration as a dated `.bak` file.

### Several files

Files that offer the same applications share one pick:

![One pick for six photos: five names, then "1 more"](screenshots/ouvrir-pick-files.webp)

The others get a pick each, one after the other. Here, the notes first:

![The first pick, for notes.md, with Neovim highlighted](screenshots/ouvrir-pick-several-first.webp)

Then the image:

![The second pick, for image.png, with Image Viewer highlighted](screenshots/ouvrir-pick-several-second.webp)

Nothing opens before the last pick: cancel any of them, and no file opens.

### In a script

`--json` prints the list instead of showing it, for another menu or a script:

![The picks of report.pdf as JSON: the files, then the name, kind and value of each application](screenshots/ouvrir-pick-json.webp)

## Create the configuration

`ouvrir init` writes a configuration from the default applications of your system. It asks
first:

![The confirmation of init, when there is no configuration yet](screenshots/ouvrir-init-new.webp)

`No` is highlighted: press `y` to accept, or move with `←` and `→` then press `enter`.

When you already have a configuration, `init` replaces it, and keeps the current file next
to it:

![The confirmation of init, which says the current file is kept as a dated .bak file](screenshots/ouvrir-init.webp)

![The message after init: what was written, and the name of the previous file](screenshots/ouvrir-init-done.webp)

To read the configuration before writing it, use `ouvrir init -n`. Here are its first 40
lines:

![The start of the generated configuration: the version, the settings, then the applications](screenshots/ouvrir-init-dry-run.webp)

See [Configuration](../README.md#configuration) to edit it by hand.

## Check the configuration

`ouvrir check` lists the applications of your configuration. A green check mark means
installed, a red cross means missing:

![The output of check: one line per application, with its state, name, kind and ID](screenshots/ouvrir-check.webp)

`ouvrir check -v` adds why an application is missing, and the system tools that `ouvrir`
uses:

![The output of check -v: the reason next to krita and sublime, then a Tools section](screenshots/ouvrir-check-verbose.webp)

## Add or remove applications

`ouvrir info scan` lists the installed applications that open files. Those of your
configuration are ticked, and tagged `in config`:

![The list of installed applications, with their names and kinds, some tagged "in config"](screenshots/ouvrir-info-scan.webp)

Press `space` to tick an application to add, or untick one to remove. The line above the
list counts both:

![Audacity and Calendar ticked, Document Viewer marked with a red cross: 2 selected, 1 removed](screenshots/ouvrir-info-scan-select.webp)

Press `enter` to save. `ouvrir` asks before it removes anything:

![The confirmation to remove papers: No keeps it, and still adds the two selected](screenshots/ouvrir-info-scan-remove.webp)

![The message after saving: two applications added, one removed, the previous file kept](screenshots/ouvrir-info-scan-done.webp)

The last line matters: a new application opens nothing until you name it in a
[rule](../README.md#rules).

### Find your way in the list

Press `s` to sort by the next column. The arrow in the header shows which one:

![The list sorted by kind: the desktop applications, then the flatpaks](screenshots/ouvrir-info-scan-sort.webp)

Press `/` to filter:

![The list filtered on "office": three LibreOffice applications](screenshots/ouvrir-info-scan-filter.webp)

Press `i` to show the application IDs:

![The same list, with a column of application IDs](screenshots/ouvrir-info-scan-app-id.webp)

Press `a` to also list the applications that take no file. Here the application IDs are
still shown:

![The list of all the applications, some tagged "takes no file"](screenshots/ouvrir-info-scan-all.webp)

The README lists [all the keys](../README.md#from-the-installed-applications).

## Look up names and types

These two commands help to write the configuration by hand.

`ouvrir info app` finds an installed application by a part of its name, and prints the line
to copy under `apps`:

![The three applications whose name contains "proton", two flatpaks and one desktop entry](screenshots/ouvrir-info-app.webp)

`-e` matches the whole name only. When the application needs options, they come too:

![The entry of Blender, with the option each: true](screenshots/ouvrir-info-app-exact.webp)

`ouvrir info mime` prints the type of files, to use in the `match` of a rule:

![The MIME types of a Markdown file, an image, a PDF and an archive](screenshots/ouvrir-info-mime.webp)

## Update an older configuration

A configuration from an older version still works. `ouvrir` says when it is outdated:

![The output of check, with a message that the configuration is deprecated and that ouvrir migrate updates it](screenshots/ouvrir-check-outdated.webp)

`ouvrir migrate` lists what changes, then asks:

![The new name of five applications, the new version, then the confirmation](screenshots/ouvrir-migrate.webp)

`ouvrir migrate -n` prints the new configuration without writing it. Your comments stay:

![The migrated configuration, in version 2, with its comments](screenshots/ouvrir-migrate-dry-run.webp)

`ouvrir migrate --yes` updates it without asking, and keeps the previous file:

![The same changes, then the path of the updated file and of the previous one](screenshots/ouvrir-migrate-done.webp)

When there is nothing to update, it says so:

![The message that the configuration is in the current format already](screenshots/ouvrir-migrate-current.webp)

See [From an older version](../README.md#from-an-older-version) for what each version
changes.

## Complete in the shell and the editor

With the [shell completion](../README.md#shell-completion) installed, press `tab` after
`--app` to list your applications, here in zsh:

![The completion of --app: each application, with its kind and command](screenshots/ouvrir-completion-app.webp)

Or after `--terminal`, to list its values:

![The completion of --terminal: auto, here and new, each explained](screenshots/ouvrir-completion-terminal.webp)

`ouvrir schema` prints a JSON schema, with which your editor completes and checks the
configuration. `jq` extracts one part of it here, the application names offered in a rule:

![One line of JSON per application, with its name and its description](screenshots/ouvrir-schema.webp)

See [Editor completion](../README.md#editor-completion) to set it up.
