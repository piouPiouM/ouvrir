# tools/screenshots

Takes the screenshots of `docs/screenshots/`: `make screenshots`, about one minute, and
more the first time, to build a container image from the `Containerfile`.

It builds `ouvrir` from the working tree and runs it in a container, on a fake English
machine, with [VHS](https://github.com/charmbracelet/vhs). Nothing comes from your own
applications or configuration. It needs Go, and Podman or Docker.

## Add a scene

When a feature adds or changes something on screen:

1. Copy a file of `scenes/`, such as `check.tape`: every `scenes/*.tape` runs.
2. Change the arguments of `ouvrir` after `fixtures/scene`, and the keys to press. Variables
   before it, such as `CONFIG=none`, change the machine: see the top of `fixtures/scene`.
3. Before each `Screenshot`, `Wait+Screen` for a text that only the output has, not the
   command. The scene fails when it does not come.
4. Name the image `out/ouvrir-<name>.png`: it becomes `docs/screenshots/ouvrir-<name>.webp`.
5. Run `make screenshots`, and look at the images git reports as changed.
6. Show a new image in [`docs/TOUR.md`](../../../docs/TOUR.md).

A removed scene leaves its image: delete it too, and its place in the tour.

## The fake machine

Each scene gets a new one, so it can write to the configuration.

| File                                        | Holds                                                         |
| ------------------------------------------- | ------------------------------------------------------------- |
| `fixtures/apps.tsv`                         | the installed applications, tab-separated: see its first line |
| `fixtures/home/.config/mimeapps.list`       | the system defaults, which `ouvrir init` reads                |
| `fixtures/home/.config/ouvrir/config.yaml`  | the configuration                                             |
| `fixtures/configs/`                         | other configurations: `CONFIG=v1` takes `v1.yaml`             |
| `fixtures/zshrc`                            | the shell of the completion scenes                            |
| `fixtures/scene`                            | the files of the home directory, the prompt                   |
| `fixtures/stub`                             | the MIME type of each file extension                          |
| `common.tape`                               | the font, the colors, the width                               |
