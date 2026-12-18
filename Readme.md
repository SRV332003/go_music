# Go Music

This project targets building of a commandline music player that is able to download songs from youtube by providing a search interface in CLI itself. It can be used by various programmers while coding in their IDE. Folks will be able to play music in the terminal of IDE.

## Install

**macOS and Linux** (x86_64 and arm64):
```bash
curl -fsSL https://raw.githubusercontent.com/SRV332003/go_music/main/install.sh | sh
```

**Windows** (PowerShell):
```powershell
irm https://raw.githubusercontent.com/SRV332003/go_music/main/install.ps1 | iex
```

Then open a new terminal and run `go_music`. No Go needed. Run the same line again to update.

### Update

Installed with the lines above, the player updates itself once a day. To update now, from any terminal:
```bash
go_music update
```
Or run the install line again:
- **Linux:** `curl -fsSL https://raw.githubusercontent.com/SRV332003/go_music/main/install.sh | sh`
- **Windows** (PowerShell): `irm https://raw.githubusercontent.com/SRV332003/go_music/main/install.ps1 | iex`
- **macOS (Homebrew):** `brew upgrade go_music`

Inside the player, `/update` does the same. The new version runs from the next start.

What the installers do: everything is installed for your user only, so no admin rights (`sudo`, UAC) are needed.
- **macOS with Homebrew** (one your user can write to): installs the Homebrew cask, which also brings `yt-dlp` and `ffmpeg`.
- **macOS without Homebrew, and Linux:** download the release for your system, verify its checksum, and put `go_music` in `~/.local/bin` (added to your PATH if needed). If `yt-dlp` or `ffmpeg` is missing, they go in the same folder: the official standalone `yt-dlp`, and a static `ffmpeg`/`ffprobe` build ([yt-dlp's builds](https://github.com/yt-dlp/FFmpeg-Builds) on Linux, [Martin Riedl's](https://ffmpeg.martin-riedl.de) on macOS), checked against their publishers' checksums where they have them.
- **Windows:** puts `go_music.exe` in `%LOCALAPPDATA%\go_music` and adds it to your user PATH. If missing, `yt-dlp.exe` and an `ffmpeg` build (yt-dlp's, about 90 MB) go in the same folder, checksum-verified.
- **Linux sound:** the player needs the ALSA library (`libasound.so.2`), which every desktop has. Only if it is missing does the script ask your package manager for it with `sudo`; without admin rights, ask an admin to install `libasound2` / `alsa-lib`.

Options, set before running: `GO_MUSIC_VERSION=v1.7.4` (a specific release), `GO_MUSIC_DIR=…` (another folder), `GO_MUSIC_NO_DEPS=1` (skip `yt-dlp`/`ffmpeg`). For example: `curl -fsSL …/install.sh | GO_MUSIC_NO_DEPS=1 sh`. In PowerShell: `$env:GO_MUSIC_NO_DEPS = "1"`.

The pre-built Linux binaries need glibc 2.35 or newer (Ubuntu 22.04+, Debian 12+, Fedora 36+, Arch). The Windows one works best in Windows Terminal. Installed this way, the player updates itself and the `yt-dlp` copy next to it (once a day, in the background; the new version runs from the next start; `/update off` stops that).

Searching and downloading from YouTube needs [`yt-dlp`](https://github.com/yt-dlp/yt-dlp#installation) and [`ffmpeg`](https://ffmpeg.org/download.html) (with `ffprobe`) on your PATH. Playing your local `.mp3` files works without them. Keep `yt-dlp` up to date, because YouTube changes often break older versions: the player runs `yt-dlp -U` daily on a copy in a folder you can write to; update other installs (`pipx`, `brew`, your distro) with their own tools.

### Build from source

You need Go 1.23 or newer ([download](https://go.dev/dl/)). On Linux you also need a C compiler and the ALSA headers (Debian/Ubuntu: `sudo apt install build-essential pkg-config libasound2-dev`; Fedora: `gcc pkgconf-pkg-config alsa-lib-devel`; Arch: `base-devel alsa-lib`). Then:
```bash
go install github.com/SRV332003/go_music@latest
```
This puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`, or `%USERPROFILE%\go\bin` on Windows), which must be on your PATH.

### Run it

```bash
go_music
```
Run `go_music --version` to see which build you have. On first run, it asks whether you want to give it a name of your own to start it with. You can change that later with `/alias`.

The Windows MSI installer (`make build-msi`) bundles `yt-dlp` and FFmpeg, which are third-party software under their own licenses (yt-dlp: GPLv3+, FFmpeg: LGPLv3). See `deps\licenses\THIRD_PARTY_NOTICES.txt` in the install folder. Their source code is attached to each GitHub release that ships the MSI.

If something doesn't work on your system, please open an [issue](https://github.com/SRV332003/go_music/issues).

## Usage Guide for Go Music App
Go to the [Usage Guide](https://github.com/SRV332003/go_music/blob/main/Usage.md) to get started with the Go Music App. This guide will help you navigate through the app using keyboard shortcuts and commands. Get ready to control your music playback with ease.

## Project Setup

Go 1.23 or newer is required to setup the project.([Download Go](https://go.dev/dl/))  

Apart from Go, the project requires `libasound2-dev` installed in the environment if you are using **linux**. Using the following command:
```bash
sudo apt install pkg-config
sudo apt-get install libasound2-dev  
```
If you face some error about dependencies in windows, kindly create an [issue...](https://github.com/SRV332003/go_music/issues)  

Make sure to install go modules:
```bash
go mod download
```

To run the project, you can use the following command:
```bash
go run main.go
```
OR
```bash
make run
```
Feel free to fork and create cool features. I will be happy to merge it.

## Contribute

If you are interested in contributing to it, you can created issues, setup this project in your system and create pull requests as well (mentioning proper explaination of changes).

