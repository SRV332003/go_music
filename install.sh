#!/bin/sh
# go_music installer for Linux and macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/SRV332003/go_music/main/install.sh | sh
#
# Options (environment variables):
#   GO_MUSIC_VERSION=v1.7.4   install this release instead of the latest
#   GO_MUSIC_DIR=~/bin        install here (default ~/.local/bin)
#   GO_MUSIC_NO_DEPS=1        do not install yt-dlp / ffmpeg
#
# Everything is installed for this user only, with no admin rights:
#   - macOS with a Homebrew this user can write to: the Homebrew cask (it
#     brings yt-dlp and ffmpeg);
#   - otherwise the release archive for this system, checked against the
#     release's checksums.txt, into GO_MUSIC_DIR, plus (when missing) the
#     standalone yt-dlp and a static ffmpeg/ffprobe build there too, each
#     checked against its publisher's checksums when it has them. The
#     player keeps that yt-dlp up to date itself.
# The one system part is the ALSA library on Linux (libasound.so.2, on
# almost every desktop): only when it is missing is the package manager
# asked for it, through sudo.
# Windows: use install.ps1 (see the README).
set -eu

REPO="SRV332003/go_music"
DIR="${GO_MUSIC_DIR:-$HOME/.local/bin}"
VERSION="${GO_MUSIC_VERSION:-}"
NO_DEPS="${GO_MUSIC_NO_DEPS:-}"

YTDLP_URL="https://github.com/yt-dlp/yt-dlp/releases/latest/download"
# Static builds yt-dlp recommends (Linux); Martin Riedl's static builds (macOS).
FFMPEG_LINUX_URL="https://github.com/yt-dlp/FFmpeg-Builds/releases/download/latest"
FFMPEG_MAC_URL="https://ffmpeg.martin-riedl.de/redirect/latest/macos"

say()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }
has()  { command -v "$1" >/dev/null 2>&1; }

has curl || die "curl is needed"
has tar  || die "tar is needed"

release_url() { # release_url FILE
	if [ -n "$VERSION" ]; then
		echo "https://github.com/$REPO/releases/download/$VERSION/$1"
	else
		echo "https://github.com/$REPO/releases/latest/download/$1"
	fi
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM

sha256() {
	if has sha256sum; then sha256sum "$1" | awk '{print $1}'
	else shasum -a 256 "$1" | awk '{print $1}'; fi
}

# fetch URL FILE: downloads URL to $TMP/FILE.
fetch() {
	curl -fL --progress-bar --retry 3 -o "$TMP/$2" "$1"
}

# verify FILE SUMS_URL: checks $TMP/FILE against the "<sha256>  <name>"
# list at SUMS_URL. Dies on a mismatch; warns when it cannot check.
verify() {
	if ! curl -fsSL --retry 3 -o "$TMP/sums" "$2"; then
		warn "could not get the checksums for $1; not verified"
		return
	fi
	want=$(awk -v f="$1" '{ n = $2; sub(/^\*/, "", n) } n == f { print $1 }' "$TMP/sums")
	if [ -z "$want" ]; then
		warn "no checksum for $1; not verified"
		return
	fi
	[ "$(sha256 "$TMP/$1")" = "$want" ] || die "$1 does not match its checksum"
}

# put FILE NAME: moves $TMP/FILE to $DIR/NAME, executable. A rename, never a
# write in place, so a running copy keeps its file.
put() {
	mkdir -p "$DIR"
	mv -f "$TMP/$1" "$DIR/.$2.new"
	chmod 755 "$DIR/.$2.new"
	mv -f "$DIR/.$2.new" "$DIR/$2"
}

# install_player ARCHIVE: the release archive's go_music into $DIR.
install_player() {
	say "Downloading $1"
	fetch "$(release_url "$1")" "$1" ||
		die "no $1 in the release (this system may have no pre-built binary; see the README to build from source)"
	verify "$1" "$(release_url checksums.txt)"
	tar -xzf "$TMP/$1" -C "$TMP" go_music
	put go_music go_music
	say "Installed $DIR/go_music"
}

# install_ytdlp ASSET: the standalone yt-dlp, unless there is one.
install_ytdlp() {
	if has yt-dlp || [ -x "$DIR/yt-dlp" ]; then return; fi
	say "Installing yt-dlp into $DIR"
	if ! fetch "$YTDLP_URL/$1" "$1"; then
		warn "could not download yt-dlp; install it yourself: https://github.com/yt-dlp/yt-dlp#installation"
		return
	fi
	verify "$1" "$YTDLP_URL/SHA2-256SUMS"
	put "$1" yt-dlp
}

have_ffmpeg() {
	{ has ffmpeg && has ffprobe; } || { [ -x "$DIR/ffmpeg" ] && [ -x "$DIR/ffprobe" ]; }
}

# install_ffmpeg_linux ARCH (linux64, linuxarm64): static ffmpeg and ffprobe.
install_ffmpeg_linux() {
	have_ffmpeg && return
	has xz || { warn "xz is needed to unpack ffmpeg; install ffmpeg yourself (needed for YouTube downloads)"; return; }
	f="ffmpeg-master-latest-$1-gpl.tar.xz"
	say "Installing ffmpeg into $DIR"
	if ! fetch "$FFMPEG_LINUX_URL/$f" "$f"; then
		warn "could not download ffmpeg; install it yourself (needed for YouTube downloads)"
		return
	fi
	verify "$f" "$FFMPEG_LINUX_URL/checksums.sha256"
	mkdir -p "$TMP/ff"
	tar -xJf "$TMP/$f" -C "$TMP/ff"
	for t in ffmpeg ffprobe; do
		mv "$TMP"/ff/*/bin/$t "$TMP/$t"
		put "$t" "$t"
	done
}

# install_ffmpeg_mac ARCH (arm64, amd64): static ffmpeg and ffprobe.
install_ffmpeg_mac() {
	have_ffmpeg && return
	say "Installing ffmpeg into $DIR"
	for t in ffmpeg ffprobe; do
		if ! fetch "$FFMPEG_MAC_URL/$1/release/$t.zip" "$t.zip" ||
			! unzip -qo "$TMP/$t.zip" "$t" -d "$TMP"; then
			warn "could not download $t; install ffmpeg yourself (needed for YouTube downloads)"
			return
		fi
		put "$t" "$t"
	done
}

# ALSA, the one system library the player needs on Linux.
linux_alsa() {
	if { ldconfig -p 2>/dev/null | grep -q 'libasound\.so\.2'; } ||
		ls /usr/lib*/libasound.so.2 /usr/lib/*/libasound.so.2 /lib/*/libasound.so.2 >/dev/null 2>&1; then
		return
	fi
	sudo=""
	if [ "$(id -u)" -ne 0 ]; then
		if has sudo; then sudo="sudo"; elif has doas; then sudo="doas"; else
			warn "the ALSA library (libasound.so.2) is missing, and playing needs it: ask an admin to install libasound2 / alsa-lib"
			return
		fi
	fi
	say "Installing the ALSA library (the only part that needs admin rights)"
	ok=1
	if has apt-get; then $sudo apt-get install -y libasound2t64 2>/dev/null || $sudo apt-get install -y libasound2 || ok=0
	elif has dnf; then $sudo dnf install -y alsa-lib || ok=0
	elif has pacman; then $sudo pacman -S --needed --noconfirm alsa-lib || ok=0
	elif has zypper; then $sudo zypper --non-interactive install alsa-lib || ok=0
	elif has apk; then $sudo apk add alsa-lib || ok=0
	else ok=0; fi
	[ "$ok" = 1 ] || warn "could not install the ALSA library (libasound.so.2); playing needs it: ask an admin to install libasound2 / alsa-lib"
}

path_note() {
	case ":$PATH:" in
		*":$DIR:"*) return ;;
	esac
	rc="$HOME/.profile"
	case "${SHELL:-}" in
		*/zsh) rc="$HOME/.zshrc" ;;
		*/bash) rc="$HOME/.bashrc" ;;
	esac
	if ! grep -qs "$DIR" "$rc"; then
		printf '\n# go_music\nexport PATH="%s:$PATH"\n' "$DIR" >> "$rc"
		say "Added $DIR to PATH in $rc"
	fi
	warn "open a new terminal (or run: export PATH=\"$DIR:\$PATH\") before running go_music"
}

# brew_usable: a Homebrew this user can install with (on a shared Mac it may
# belong to another user).
brew_usable() {
	has brew || return 1
	[ -w "$(brew --prefix)/Caskroom" ] || [ -w "$(brew --prefix)" ]
}

os=$(uname -s)
arch=$(uname -m)

case "$os" in
Darwin)
	case "$arch" in
		arm64) a=arm64 ff=arm64 ;;
		x86_64) a=x86_64 ff=amd64 ;;
		*) die "unsupported Mac architecture: $arch" ;;
	esac
	if [ -z "$VERSION" ] && brew_usable; then
		say "Installing with Homebrew"
		if brew tap "$REPO" "https://github.com/$REPO" && {
			if brew list --cask go_music >/dev/null 2>&1; then brew upgrade --cask go_music || true
			else brew install --cask go_music; fi
		}; then
			say "Done. Run: go_music"
			exit 0
		fi
		warn "Homebrew failed; installing into $DIR instead"
	fi
	install_player "go_music_Darwin_$a.tar.gz"
	# curl sets no quarantine flag, but clear one if a copy had it.
	xattr -d com.apple.quarantine "$DIR/go_music" 2>/dev/null || true
	if [ -z "$NO_DEPS" ]; then
		install_ytdlp yt-dlp_macos
		install_ffmpeg_mac "$ff"
	fi
	;;
Linux)
	case "$arch" in
		x86_64 | amd64) a=x86_64 ff=linux64 yt=yt-dlp_linux ;;
		aarch64 | arm64) a=arm64 ff=linuxarm64 yt=yt-dlp_linux_aarch64 ;;
		*) die "no pre-built binary for $arch; see the README to build from source" ;;
	esac
	install_player "go_music_Linux_$a.tar.gz"
	linux_alsa
	if [ -z "$NO_DEPS" ]; then
		install_ytdlp "$yt"
		install_ffmpeg_linux "$ff"
	fi
	;;
MINGW* | MSYS* | CYGWIN*)
	die "on Windows, run in PowerShell: irm https://raw.githubusercontent.com/$REPO/main/install.ps1 | iex"
	;;
*)
	die "unsupported system: $os"
	;;
esac

path_note
say "Done. Run: go_music"
