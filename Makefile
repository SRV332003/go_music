build:
	GOOS=linux GOARCH=amd64 go build -o builds/go_music .

place:
	sudo cp ./builds/go_music /usr/local/bin/dhvani

deploy-linux: build place

deploy-windows: windows-exe
	copy ./dist/go_music.exe /usr/local/bin/dhvani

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
YTDLP_RAW        := https://raw.githubusercontent.com/yt-dlp/yt-dlp/$(YTDLP_VERSION)
# Use a month-end autobuild: BtbN keeps those for two years (dailies: 14 days).
FFMPEG_BUILD_TAG := autobuild-2026-11-30-12-45
FFMPEG_ZIP       := ffmpeg-n9.1-7-gb19b76de55-win64-lgpl-shared-9.1.zip
FFMPEG_COMMIT    := b19b76de5528db185d0887a931957afbb16d3194
FFMPEG_BASE      := https://github.com/BtbN/FFmpeg-Builds/releases/download/$(FFMPEG_BUILD_TAG)
GPL3_URL         := https://www.gnu.org/licenses/gpl-3.0.txt

DEPS_DIR    := deps
DEPS_TMP    := $(DEPS_DIR).tmp
SOURCES_DIR := dist/third-party-sources
SHA256SUM   := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo shasum -a 256)
CURL        := curl -fsSL --retry 3

# $(call fetch_verified,dir,base_url,file,checksums_file): download file into
# dir and verify it against the release's checksum list.
define fetch_verified
cd $(1) && $(CURL) -O "$(2)/$(3)" -O "$(2)/$(4)" \
	&& grep ' \*\{0,1\}$(3)$$' $(4) | $(SHA256SUM) -c - && rm $(4)
endef

.PHONY: windows-exe windows-deps windows-deps-sources windows-deps-sources-full build-msi

windows-exe:
	GOOS=windows GOARCH=amd64 go build -o dist/go_music.exe .

windows-deps:
	rm -rf $(DEPS_DIR) $(DEPS_TMP)
	mkdir -p $(DEPS_DIR)/licenses $(DEPS_TMP)
	$(call fetch_verified,$(DEPS_TMP),$(YTDLP_BASE),yt-dlp.exe,SHA2-256SUMS)
	$(call fetch_verified,$(DEPS_TMP),$(FFMPEG_BASE),$(FFMPEG_ZIP),checksums.sha256)
	unzip -q $(DEPS_TMP)/$(FFMPEG_ZIP) -d $(DEPS_TMP)
	cp $(DEPS_TMP)/yt-dlp.exe $(DEPS_DIR)/
	cd $(DEPS_TMP)/ffmpeg-*/bin && cp ffmpeg.exe ffprobe.exe *.dll $(CURDIR)/$(DEPS_DIR)/
	cp $(DEPS_TMP)/ffmpeg-*/LICENSE.txt $(DEPS_DIR)/licenses/FFmpeg-LGPL-3.0.txt
	$(CURL) -o $(DEPS_DIR)/licenses/GPL-3.0.txt "$(GPL3_URL)" \
		-o $(DEPS_DIR)/licenses/yt-dlp-LICENSE.txt "$(YTDLP_RAW)/LICENSE" \
		-o $(DEPS_DIR)/licenses/yt-dlp-THIRD_PARTY_LICENSES.txt "$(YTDLP_RAW)/THIRD_PARTY_LICENSES.txt"
	sed -e 's|@YTDLP_VERSION@|$(YTDLP_VERSION)|g' -e 's|@FFMPEG_ZIP@|$(FFMPEG_ZIP)|g' \
		-e 's|@FFMPEG_BUILD_TAG@|$(FFMPEG_BUILD_TAG)|g' -e 's|@FFMPEG_COMMIT@|$(FFMPEG_COMMIT)|g' \
		packaging/windows/THIRD_PARTY_NOTICES.txt > $(DEPS_DIR)/licenses/THIRD_PARTY_NOTICES.txt
	rm -rf $(DEPS_TMP)

# Corresponding Source for the bundled binaries, to publish next to the MSI:
#  - yt-dlp's official source tarball for the pinned release (checksum-verified)
#  - FFmpeg's source at the exact commit of the pinned build
#  - BtbN's build scripts at the pinned tag (configure flags, patches, and the
#    pinned version of every library compiled into the FFmpeg DLLs)
windows-deps-sources:
	rm -rf $(SOURCES_DIR) && mkdir -p $(SOURCES_DIR)
	$(call fetch_verified,$(SOURCES_DIR),$(YTDLP_BASE),yt-dlp.tar.gz,SHA2-256SUMS)
	mv $(SOURCES_DIR)/yt-dlp.tar.gz $(SOURCES_DIR)/yt-dlp-$(YTDLP_VERSION)-source.tar.gz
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