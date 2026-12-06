build:
	GOOS=linux GOARCH=amd64 go build -o builds/go_music .

place:
	sudo cp ./builds/go_music /usr/local/bin/dhvani

deploy-linux: build place

deploy-windows:
	GOOS=windows GOARCH=amd64 go build -o builds/go_music.exe .
	copy ./builds/go_music.exe /usr/local/bin/dhvani

# ---------------------------------------------------------------------------
# Windows MSI
#
# The MSI bundles unmodified third-party programs in <INSTALLDIR>\deps (added
# to PATH): yt-dlp.exe (GPLv3+ as a combined work) and an FFmpeg LGPLv3 shared
# build. Versions are pinned so the exact Corresponding Source can be published
# next to every installer (GPLv3 s.6, FFmpeg's LGPL checklist). When bumping a
# version, update all variables of that block together.
#
# Release checklist: `make build-msi` (Windows, needs WiX + go-msi), then
# `make windows-deps-sources`, and attach go_music.msi AND everything in
# dist/third-party-sources/ to the same GitHub release.
# Needs: curl, unzip, sha256sum or shasum (all available in Git Bash).
# ---------------------------------------------------------------------------
YTDLP_VERSION    := 2026.12.06
YTDLP_BASE       := https://github.com/yt-dlp/yt-dlp/releases/download/$(YTDLP_VERSION)
# Use a month-end autobuild: BtbN keeps those for two years (dailies: 14 days).
FFMPEG_BUILD_TAG := autobuild-2026-11-30-12-45
FFMPEG_ZIP       := ffmpeg-n9.1-7-gb19b76de55-win64-lgpl-shared-9.1.zip
FFMPEG_COMMIT    := b19b76de5528db185d0887a931957afbb16d3194
FFMPEG_BASE      := https://github.com/BtbN/FFmpeg-Builds/releases/download/$(FFMPEG_BUILD_TAG)
GPL3_URL         := https://www.gnu.org/licenses/gpl-3.0.txt

DEPS_DIR    := deps
SOURCES_DIR := dist/third-party-sources
SHA256SUM   := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo shasum -a 256)
CURL        := curl -fsSL --retry 3

.PHONY: windows-exe windows-deps windows-deps-sources windows-deps-sources-full build-msi

windows-exe:
	GOOS=windows GOARCH=amd64 go build -o dist/go_music.exe .

windows-deps:
	rm -rf $(DEPS_DIR) $(DEPS_DIR).tmp
	mkdir -p $(DEPS_DIR)/licenses $(DEPS_DIR).tmp
	cd $(DEPS_DIR).tmp && $(CURL) -O "$(YTDLP_BASE)/yt-dlp.exe" -O "$(YTDLP_BASE)/SHA2-256SUMS" \
		&& grep ' yt-dlp.exe$$' SHA2-256SUMS | $(SHA256SUM) -c -
	cd $(DEPS_DIR).tmp && $(CURL) -O "$(FFMPEG_BASE)/$(FFMPEG_ZIP)" -O "$(FFMPEG_BASE)/checksums.sha256" \
		&& grep ' \*\{0,1\}$(FFMPEG_ZIP)$$' checksums.sha256 | $(SHA256SUM) -c -
	unzip -q $(DEPS_DIR).tmp/$(FFMPEG_ZIP) -d $(DEPS_DIR).tmp
	cp $(DEPS_DIR).tmp/yt-dlp.exe $(DEPS_DIR)/
	cp $(DEPS_DIR).tmp/ffmpeg-*/bin/ffmpeg.exe $(DEPS_DIR).tmp/ffmpeg-*/bin/ffprobe.exe $(DEPS_DIR).tmp/ffmpeg-*/bin/*.dll $(DEPS_DIR)/
	cp $(DEPS_DIR).tmp/ffmpeg-*/LICENSE.txt $(DEPS_DIR)/licenses/FFmpeg-LGPL-3.0.txt
	$(CURL) -o $(DEPS_DIR)/licenses/GPL-3.0.txt "$(GPL3_URL)"
	$(CURL) -o $(DEPS_DIR)/licenses/yt-dlp-LICENSE.txt "https://raw.githubusercontent.com/yt-dlp/yt-dlp/$(YTDLP_VERSION)/LICENSE"
	$(CURL) -o $(DEPS_DIR)/licenses/yt-dlp-THIRD_PARTY_LICENSES.txt "https://raw.githubusercontent.com/yt-dlp/yt-dlp/$(YTDLP_VERSION)/THIRD_PARTY_LICENSES.txt"
	sed -e 's|@YTDLP_VERSION@|$(YTDLP_VERSION)|g' -e 's|@FFMPEG_ZIP@|$(FFMPEG_ZIP)|g' \
		-e 's|@FFMPEG_BUILD_TAG@|$(FFMPEG_BUILD_TAG)|g' -e 's|@FFMPEG_COMMIT@|$(FFMPEG_COMMIT)|g' \
		packaging/windows/THIRD_PARTY_NOTICES.txt > $(DEPS_DIR)/licenses/THIRD_PARTY_NOTICES.txt
	rm -rf $(DEPS_DIR).tmp

# Corresponding Source for the bundled binaries, to publish next to the MSI:
#  - yt-dlp's official source tarball for the pinned release (checksum-verified)
#  - FFmpeg's source at the exact commit of the pinned build
#  - BtbN's build scripts at the pinned tag (configure flags, patches, and the
#    pinned version of every library compiled into the FFmpeg DLLs)
windows-deps-sources:
	rm -rf $(SOURCES_DIR) && mkdir -p $(SOURCES_DIR)
	cd $(SOURCES_DIR) && $(CURL) -O "$(YTDLP_BASE)/yt-dlp.tar.gz" -O "$(YTDLP_BASE)/SHA2-256SUMS" \
		&& grep ' yt-dlp.tar.gz$$' SHA2-256SUMS | $(SHA256SUM) -c - && rm SHA2-256SUMS \
		&& mv yt-dlp.tar.gz yt-dlp-$(YTDLP_VERSION)-source.tar.gz
	$(CURL) -o $(SOURCES_DIR)/FFmpeg-$(FFMPEG_COMMIT)-source.tar.gz "https://github.com/FFmpeg/FFmpeg/archive/$(FFMPEG_COMMIT).tar.gz"
	$(CURL) -o $(SOURCES_DIR)/FFmpeg-Builds-$(FFMPEG_BUILD_TAG)-scripts.tar.gz "https://github.com/BtbN/FFmpeg-Builds/archive/refs/tags/$(FFMPEG_BUILD_TAG).tar.gz"
	cd $(SOURCES_DIR) && $(SHA256SUM) *.tar.gz > SHA256SUMS && cat SHA256SUMS

# Optional, heavy (needs Docker, several GB): additionally fetch the source of
# every library BtbN compiles into its builds, using BtbN's own download.sh.
windows-deps-sources-full: windows-deps-sources
	rm -rf $(SOURCES_DIR).btbn && mkdir -p $(SOURCES_DIR).btbn
	tar -xzf $(SOURCES_DIR)/FFmpeg-Builds-$(FFMPEG_BUILD_TAG)-scripts.tar.gz -C $(SOURCES_DIR).btbn --strip-components=1
	cd $(SOURCES_DIR).btbn && ./download.sh
	mkdir -p $(SOURCES_DIR)/ffmpeg-dependencies
	cp -L $(SOURCES_DIR).btbn/.cache/downloads/*.tar.xz $(SOURCES_DIR)/ffmpeg-dependencies/
	rm -rf $(SOURCES_DIR).btbn

build-msi: windows-exe windows-deps
	go-msi make --msi go_music.msi --version 1.0.0 -s ./templates

run:
	go run .