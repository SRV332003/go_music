# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`go_music` (the in-app name and installed binary is **dhvani**) is an interactive terminal music player. It plays local `.mp3` files and can search YouTube, then download a result as mp3 into the music library.

## Commands

```bash
go mod download            # install modules
make run                   # = go run .
make build                 # linux/amd64 binary -> builds/go_music
make deploy-linux          # build + sudo copy to /usr/local/bin/dhvani
make windows-deps          # pinned, checksum-verified yt-dlp.exe + FFmpeg LGPL shared build + license texts -> deps/
make windows-deps-sources  # matching source archives -> dist/third-party-sources/ (attach to every MSI release)
make build-msi             # windows-exe (dist/go_music.exe) + windows-deps, then go-msi (needs WiX, so Windows only)
go vet ./...
```

- Tests exist only for `recom/gsp` (`go test ./recom/gsp/ -v` also logs how well it predicts on synthetic histories).
- go.mod requires Go 1.23 (the README's "1.21.5" is out of date).
- Runtime dependencies: `yt-dlp`, `ffmpeg` and `ffprobe` must be on PATH (yt-dlp needs both ffmpeg tools for `--extract-audio`). Playback of local files needs none of them.
- Packaging for these dependencies: the Homebrew formula `depends_on` both `ffmpeg` and `yt-dlp`. The Windows MSI bundles them. `wix.json` lists `deps/` under `directories`, which installs it to `INSTALLDIR\deps` and adds it to PATH, and license texts come from `packaging/windows/THIRD_PARTY_NOTICES.txt`, a template whose `@VAR@` placeholders the Makefile fills in. `deps/` is gitignored and generated. **License compliance:** yt-dlp.exe is GPLv3+ and FFmpeg is LGPLv3, so each MSI release must also publish the matching source (`make windows-deps-sources`). When bumping a version, change every pinned variable in that Makefile block together (yt-dlp tag; BtbN month-end `autobuild-*` tag, zip name and FFmpeg commit).
- Linux builds need `pkg-config` and `libasound2-dev` (ALSA, for the `beep`/`oto` audio backend).
- Release artifacts (Homebrew `Formula/go_music.rb`) come from GoReleaser. `.goreleaser.yaml` is gitignored, so it is not in the repo.
- `rsrc_windows_*.syso` embed the Windows icon. They are picked up automatically when building for Windows.

## Architecture

Control flows in one direction: `main` → `handler` → (`filemanager`, `player`, `downloader`), with `models.Song` as the shared type.

- **main.go**: raw single-key loop (`eiannone/keyboard`). If the key is `:`, it switches to line-input "word command" mode (`handler.HandleWordInputs`). Any other key goes to `handler.HandleCommand`.
- **handler/**: maps keys and word commands to actions. `commandHandler.go` handles single keys (space/arrows/`p s r q l n h c + -`). `handle.go` parses word commands: a leading `:` means search (`::query` as typed), a leading `~` means download a URL, and the rest are `ls`/`play <id>`/`cd <dir>`/`skip <sec>`/`alias [name|remove]`/`mode [random|gsp|mix]`. `searchHandler.go` merges local results with YouTube results into one list of up to 9 items, numbered 1-9 and picked with a single keypress (`0`/Esc cancels). The help text lives in `handlers.go:help()`. Keep it and `Usage.md` in sync with any keybinding change.
- **filemanager/**: package-level global state (the `files []Song` library, `MusicDir`, a mutex). **Its `init()` has side effects at import time**: it reads or creates `~/.config/dhvani/config.cnf` (a plain file containing only the music dir path, defaulting to `~/Music`), and recursively walks that dir for `.mp3` files. A missing default `~/Music` is created. Any other missing dir is reported and the library starts empty. Unreadable entries are skipped. `cd` (which accepts `~`, relative paths, `default` and paths with spaces) checks the dir, saves it as an absolute path and rescans. `files` is also read from the speaker goroutine (`GetRandom`, via `iterator`), so changes to it hold the mutex. `Search` does substring-count ranking. `AdvSearch` uses `go-fuzzyfinder`.
- **player/**: global `beep` pipeline: `mp3.Decode` → `beep.Iterate(iterator)` → `beep.Ctrl` (pause) → `effects.Volume` → `speaker`. `speaker.Init` can only succeed once, so the speaker keeps the first song's sample rate and later songs are resampled to it (`setStream`). `Play` calls `speaker.Clear` before changing the stream globals. Track transitions happen in `iterator()`, which runs on the speaker goroutine under its lock and swaps only the decoder, keeping `ctrl`/`volume` so pause and volume keep working. When the stream ends, it either replays the song (if `loop` is set; it defaults to `false`) or asks `recom.Next()` for the next song. `Next()` sets `nextPressed` and seeks to the end, which triggers `iterator`; `n` moves on even with loop on. The `fresh` flag controls the first call after `Play`. Each play is recorded for the history: `begin`/`finish` build a `gsp.Event`, and a `counter` streamer under `ctrl` counts the samples actually heard (not pauses). `Play` is for songs the user picked, `PlayRandom` for ones the player chose at random (`r`). `Shutdown` records the current play and flushes the history; `exitHandler` calls it.
- **downloader/**: shells out to `yt-dlp`, finding yt-dlp in `BundledDir()` (`<exe dir>/deps`, the MSI layout) before PATH. It passes `--ffmpeg-location <deps>` only when that dir holds both ffmpeg and ffprobe (the flag names one place for both). Otherwise it leaves yt-dlp to find them on PATH. `Getfile` runs `yt-dlp -x --audio-format mp3 --playlist-items 1` with `--paths filemanager.MusicDir` (not in the `-o` template, so `%` stays literal) and uses `--print-to-file after_move:filepath` to get the final path, so yt-dlp's progress can still go straight to the terminal. `FetchSearch` runs `yt-dlp --flat-playlist "ytsearch10:<query>"` and returns `[url, title, channel]` triples. When YouTube changes break this, the fix is usually updating yt-dlp itself, not changing code. (This replaced `kkdai/youtube` + `godub` + a colly HTML scraper, which stopped working with HTTP 400/403 errors in December 2026.)
- **cmdname/**: optional custom command name. `main` calls `PromptFirstRun` before raw mode. It asks once per user (the answer is saved in `~/.config/dhvani/command` as name/link path/target lines, and an empty name means skipped). It doesn't ask when stdin isn't a terminal or under `go run`. The `alias` word command calls `Set`/`Remove`. The name is a symlink (a `.cmd` shim on Windows) pointing at `go_music` as found on PATH (stable across Homebrew upgrades) or else `os.Executable()`. It is created next to that target, or in `~/.local/bin` (`%LOCALAPPDATA%\dhvani\bin`) if that folder isn't writable. A link is only replaced or deleted if it still matches what was saved (`ownsLink`).
- **recom/**: picks the next song. Mode (`random`/`gsp`/`mix`, default `mix`) is in `~/.config/dhvani/next_mode`, set with `:mode`. Every play is appended to `~/.config/dhvani/history.jsonl` (one `gsp.Event` per line: facts only, so `Skipped`/`Kept` are derived rules) by a writer goroutine, because `Record` and `Next` run on the speaker goroutine under its lock and must not block. `main` calls `recom.Load()`; the model is rebuilt in the background at load and every 10 plays.
- **recom/gsp/**: pure, no I/O. Sessions (split by a 30 min pause) are grouped into phases by shared `Chosen` songs (random picks, `via: random`, are mined for order but never decide phases; that would hide phase changes in mix mode) (a revisit joins the old phase without making it current; a new phase needs several sessions in a row that fit no phase and share songs among themselves; a song→phases index keeps this fast on years of history). Each phase is mined with GSP (max 3 songs, max gap 2, mined again with gap 1 so back-to-back habits weigh double). `Predict` picks the phase from the last songs played (the last one decides), then a pattern continuation, then any song of that phase, weighted random, never a song the caller excludes. Skips lower that transition. Tuning constants are at the top of `gsp.go` and are first estimates.

## Gotchas

- Song IDs are 0-based indices into `files`, but `play <id>` in the UI is 1-based (it subtracts 1). An empty `Song{}` (no `Path`) means "not found"; `player.Play` rejects it.
- Errors are printed and the player keeps running. Avoid adding `panic`/`log.Fatal`. The one exit on error is in `main` when the keyboard can't be read.
- The keyboard is in raw mode only while `keyboard.GetSingleKey` waits for a key. So `Ctrl+C` is a key there (handled as quit), but during word input and yt-dlp runs it is a real SIGINT. `downloader.runInterruptible` catches it so Ctrl+C cancels only yt-dlp.
- `handler.ClearScr` prints ANSI escapes, and uses `cmd /c cls` on Windows.
