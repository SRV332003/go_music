#!/bin/sh
# go_music installer for Linux and macOS.
#
#   curl -fsSL https://raw.githubusercontent.com/SRV332003/go_music/main/install.sh | sh
#
# Options (environment variables):
#   GO_MUSIC_VERSION=v1.7.4   install this release instead of the latest
#   GO_MUSIC_DIR=~/bin        install the binary here (default ~/.local/bin)
#   GO_MUSIC_NO_DEPS=1        do not install yt-dlp / ffmpeg / ALSA
#
# macOS with Homebrew: installs the Homebrew cask (it brings yt-dlp and ffmpeg).
# Otherwise: downloads the release archive for this system into GO_MUSIC_DIR,
# installs ffmpeg (and ALSA on Linux) with the system's package manager (asks
# for sudo), and the standalone yt-dlp into GO_MUSIC_DIR when it is missing.
# Windows: use install.ps1 (see the README).
set -eu

REPO="SRV332003/go_music"
DIR="${GO_MUSIC_DIR:-$HOME/.local/bin}"
VERSION="${GO_MUSIC_VERSION:-}"
NO_DEPS="${GO_MUSIC_NO_DEPS:-}"

say()  { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }
has()  { command -v "$1" >/dev/null 2>&1; }

has curl || die "curl is needed"
has tar  || die "tar is needed"

# sudo, or nothing when already root.
SUDO=""
if [ "$(id -u)" -ne 0 ]; then
	if has sudo; then SUDO="sudo"; elif has doas; then SUDO="doas"; fi
fi

release_url() { # release_url FILE
	if [ -n "$VERSION" ]; then
		echo "https://github.com/$REPO/releases/download/$VERSION/$1"
	else
		echo "https://github.com/$REPO/releases/latest/download/$1"
	fi
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM

# install_binary ARCHIVE: downloads ARCHIVE from the release, checks it
# against checksums.txt and puts its go_music in $DIR.
install_binary() {
	archive=$1
	say "Downloading $archive"
	curl -fL --progress-bar --retry 3 -o "$TMP/$archive" "$(release_url "$archive")" ||
		die "no $archive in the release (this system may have no pre-built binary; see the README to build from source)"
	if curl -fsSL --retry 3 -o "$TMP/checksums.txt" "$(release_url checksums.txt)"; then
		want=$(awk -v f="$archive" '$2 == f { print $1 }' "$TMP/checksums.txt")
		if [ -n "$want" ]; then
			if has sha256sum; then got=$(sha256sum "$TMP/$archive" | awk '{print $1}')
			else got=$(shasum -a 256 "$TMP/$archive" | awk '{print $1}'); fi
			[ "$got" = "$want" ] || die "$archive does not match its checksum"
			say "Checksum OK"
		else
			warn "checksums.txt has no line for $archive; not verified"
		fi
	fi
	tar -xzf "$TMP/$archive" -C "$TMP" go_music
	mkdir -p "$DIR"
	# Rename, never write in place: a running go_music keeps its file.
	mv -f "$TMP/go_music" "$DIR/go_music.new"
	chmod 755 "$DIR/go_music.new"
	mv -f "$DIR/go_music.new" "$DIR/go_music"
	say "Installed $DIR/go_music"
}

# install_ytdlp ASSET: the standalone yt-dlp binary, when yt-dlp is missing.
install_ytdlp() {
	if has yt-dlp; then return; fi
	say "Installing yt-dlp into $DIR"
	mkdir -p "$DIR"
	curl -fSL --retry 3 -o "$DIR/yt-dlp" "https://github.com/yt-dlp/yt-dlp/releases/latest/download/$1" ||
		{ warn "could not download yt-dlp; install it yourself: https://github.com/yt-dlp/yt-dlp#installation"; return; }
	chmod 755 "$DIR/yt-dlp"
}

# pkg_install PKG...: the system's package manager.
pkg_install() {
	if has apt-get; then $SUDO apt-get update -qq && $SUDO apt-get install -y "$@"
	elif has dnf; then $SUDO dnf install -y "$@"
	elif has pacman; then $SUDO pacman -S --needed --noconfirm "$@"
	elif has zypper; then $SUDO zypper --non-interactive install "$@"
	elif has apk; then $SUDO apk add "$@"
	else return 1; fi
}

linux_deps() {
	# ALSA, which the player links against (almost always installed already).
	if ! { ldconfig -p 2>/dev/null | grep -q 'libasound\.so\.2'; } && ! ls /usr/lib*/libasound.so.2 /usr/lib/*/libasound.so.2 >/dev/null 2>&1; then
		say "Installing the ALSA library"
		if has apt-get; then
			pkg_install libasound2t64 2>/dev/null || pkg_install libasound2 || warn "install libasound2 yourself"
		elif has dnf || has zypper; then pkg_install alsa-lib || warn "install alsa-lib yourself"
		elif has pacman; then pkg_install alsa-lib || warn "install alsa-lib yourself"
		elif has apk; then pkg_install alsa-lib || warn "install alsa-lib yourself"
		else warn "install the ALSA library (libasound.so.2) yourself"; fi
	fi
	if ! has ffmpeg || ! has ffprobe; then
		say "Installing ffmpeg"
		if has dnf; then pkg_install ffmpeg-free || pkg_install ffmpeg || warn "install ffmpeg yourself"
		else pkg_install ffmpeg || warn "install ffmpeg yourself (needed for YouTube downloads)"; fi
	fi
	# Distro yt-dlp packages are often too old for YouTube: use the standalone one.
	case "$(uname -m)" in
		aarch64 | arm64) install_ytdlp yt-dlp_linux_aarch64 ;;
		*) install_ytdlp yt-dlp_linux ;;
	esac
}

on_path_note() {
	case ":$PATH:" in
		*":$DIR:"*) ;;
		*)
			shell_rc="$HOME/.profile"
			case "${SHELL:-}" in
				*/zsh) shell_rc="$HOME/.zshrc" ;;
				*/bash) shell_rc="$HOME/.bashrc" ;;
			esac
			if ! grep -qs "$DIR" "$shell_rc"; then
				printf '\n# go_music\nexport PATH="%s:$PATH"\n' "$DIR" >> "$shell_rc"
				say "Added $DIR to PATH in $shell_rc"
			fi
			warn "open a new terminal (or run: export PATH=\"$DIR:\$PATH\") before running go_music"
			;;
	esac
}

os=$(uname -s)
arch=$(uname -m)

case "$os" in
Darwin)
	if has brew && [ -z "$VERSION" ]; then
		say "Installing with Homebrew"
		brew tap "$REPO" "https://github.com/$REPO"
		if brew list --cask go_music >/dev/null 2>&1; then brew upgrade --cask go_music || true
		else brew install --cask go_music; fi
		say "Done. Run: go_music"
		exit 0
	fi
	case "$arch" in
		arm64) a=arm64 ;;
		x86_64) a=x86_64 ;;
		*) die "unsupported Mac architecture: $arch" ;;
	esac
	install_binary "go_music_Darwin_$a.tar.gz"
	# Not signed: clear the quarantine flag, or macOS refuses to run it.
	xattr -d com.apple.quarantine "$DIR/go_music" 2>/dev/null || true
	if [ -z "$NO_DEPS" ]; then
		install_ytdlp yt-dlp_macos
		has ffmpeg || warn "ffmpeg is missing (needed for YouTube downloads): install Homebrew (https://brew.sh) and run: brew install ffmpeg"
	fi
	;;
Linux)
	case "$arch" in
		x86_64 | amd64) a=x86_64 ;;
		aarch64 | arm64) a=arm64 ;;
		*) die "no pre-built binary for $arch; see the README to build from source" ;;
	esac
	install_binary "go_music_Linux_$a.tar.gz"
	[ -n "$NO_DEPS" ] || linux_deps
	;;
MINGW* | MSYS* | CYGWIN*)
	die "on Windows, run in PowerShell: irm https://raw.githubusercontent.com/$REPO/main/install.ps1 | iex"
	;;
*)
	die "unsupported system: $os"
	;;
esac

on_path_note
say "Done. Run: go_music"
