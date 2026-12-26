# reclaim

Disk cleanup for developers on macOS. Your own agent CLI looks at what takes space and proposes rules; you approve them; plain code runs them daily.

## Install

```sh
curl -fL -o /tmp/reclaim.dmg https://github.com/anq-no-one/reclaim/releases/latest/download/reclaim.dmg \
  && hdiutil attach -nobrowse -quiet /tmp/reclaim.dmg \
  && mkdir -p ~/.local/bin && cp /Volumes/reclaim/reclaim ~/.local/bin/ \
  && hdiutil detach -quiet /Volumes/reclaim
```

`~/.local/bin` must be in your `PATH`. The binary is signed and notarized by Apple.

## Use

Run `reclaim` for the menu, or use the commands:

```sh
reclaim scan
reclaim suggest --agent claude
reclaim run --dry-run
reclaim schedule on
reclaim history
reclaim update
```

`scan`, `run` and `history` never call an agent. Ask for rules again from time to time: the agent sees what each rule freed and how fast it grew back.

With the daily cleanup on, reclaim also installs new releases after the run. Turn this off in the menu, or with `reclaim schedule on --no-update`.

## What the agent can and cannot do

The agent receives folder paths, sizes, idle days, your current rules and their history. Folder names can reveal project or client names.

Its reply is treated as untrusted. A rule can only be:

- `cache`: idle entries of a known cache directory
- `artifact`: `node_modules`, `target` or `.build` next to its project file, idle for at least 7 days and not tracked by git
- `command`: one of a fixed list (`brew cleanup`, `go clean -cache`, ...)

Anything else is printed for you to check by hand. Deletion is permanent, not moved to the Trash.

| Agent | How file access is blocked | Status |
|---|---|---|
| `claude` | no tools | tested |
| `cursor` | deny-all permissions in an empty directory | tested |
| `codex` | read-only sandbox, shell disabled | **not tested** |
| `copilot` | no tools available | **not tested** |

Only tested agents are picked automatically.

## Limits

- `~/Library/Containers`, Group Containers, iCloud and cloud storage folders and the Trash are not scanned.
- The daily cleanup points at the current binary; turn it off and on again after moving it.
- State lives in `~/Library/Application Support/reclaim/`. Delete `rules.json` to start over.

## Build

```sh
go test ./...
go build .
```

`git config core.hooksPath .githooks` runs the checks before each push. There is no hosted CI.

Releases: [docs/release.md](docs/release.md).

## License

[MIT](LICENSE).
