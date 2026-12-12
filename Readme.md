# Go Music

This project targets building of a commandline music player that is able to download songs from youtube by providing a search interface in CLI itself. It can be used by various programmers while coding in their IDE. Folks will be able to play music in the terminal of IDE.

## Install

The app is installed as `go_music`. Searching and downloading from YouTube needs two other tools on your PATH: [`yt-dlp`](https://github.com/yt-dlp/yt-dlp#installation) and [`ffmpeg`](https://ffmpeg.org/download.html) (which includes `ffprobe`). Playing your local `.mp3` files works without them.

Keep `yt-dlp` up to date. YouTube changes often break older versions. Use `yt-dlp -U` for the standalone binary, or your package manager's upgrade command.

### macOS

**Apple Silicon (M1 and later), using Homebrew.** This also installs `yt-dlp` and `ffmpeg`:
```bash
brew tap SRV332003/go_music https://github.com/SRV332003/go_music
brew install go_music
```
The player updates itself (once a day, in the background; `/update off` stops that). To upgrade by hand:
```bash
brew update && brew upgrade go_music
```

**Intel Macs** have no pre-built release. Install the dependencies, then build with Go 1.23 or newer:
```bash
brew install go yt-dlp ffmpeg
go install github.com/SRV332003/go_music@latest
```

### Linux

There is no current pre-built Linux release, so you build it with Go. You need Go 1.23 or newer ([download](https://go.dev/dl/); some distro packages are older), a C compiler, and the ALSA headers for audio.

**Debian / Ubuntu**
```bash
sudo apt install build-essential pkg-config libasound2-dev ffmpeg pipx
pipx install yt-dlp        # the apt yt-dlp package is often too old for YouTube
go install github.com/SRV332003/go_music@latest
```

**Fedora**
```bash
sudo dnf install gcc pkgconf-pkg-config alsa-lib-devel ffmpeg-free pipx
pipx install yt-dlp
go install github.com/SRV332003/go_music@latest
```

**Arch Linux**
```bash
sudo pacman -S --needed base-devel go alsa-lib yt-dlp ffmpeg
go install github.com/SRV332003/go_music@latest
```

### Windows

There is no current pre-built Windows release, so you build it with Go 1.23 or newer (no C compiler needed). In PowerShell:

**With winget**
```powershell
winget install -e --id GoLang.Go
winget install yt-dlp
winget install -e --id Gyan.FFmpeg
# open a new terminal so the PATH changes apply, then:
go install github.com/SRV332003/go_music@latest
```

**Or with Scoop**
```powershell
scoop install go yt-dlp ffmpeg
go install github.com/SRV332003/go_music@latest
```

### Run it

`go install` puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`, or `%USERPROFILE%\go\bin` on Windows). Make sure that folder is on your PATH, then run:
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







