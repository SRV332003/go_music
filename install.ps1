# go_music installer for Windows.
#
#   irm https://raw.githubusercontent.com/SRV332003/go_music/main/install.ps1 | iex
#
# Options (environment variables, set before running):
#   $env:GO_MUSIC_VERSION = "v1.7.4"   install this release instead of the latest
#   $env:GO_MUSIC_DIR = "C:\Tools\go_music"   install here (default %LOCALAPPDATA%\go_music)
#   $env:GO_MUSIC_NO_DEPS = "1"        do not install yt-dlp / ffmpeg
#
# Everything is installed for this user only, with no admin rights: the
# release zip, checked against checksums.txt, is unpacked into the install
# folder, which is added to the user's PATH. When missing, yt-dlp.exe and an
# ffmpeg build (the one yt-dlp recommends) are downloaded into the same
# folder, each checked against its publisher's checksums. The player keeps
# itself and that yt-dlp up to date.

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"   # Invoke-WebRequest is very slow with the progress bar
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = "SRV332003/go_music"
$Dir = if ($env:GO_MUSIC_DIR) { $env:GO_MUSIC_DIR } else { Join-Path $env:LOCALAPPDATA "go_music" }
$Version = $env:GO_MUSIC_VERSION
$Archive = "go_music_Windows_x86_64.zip"
$YtDlpUrl = "https://github.com/yt-dlp/yt-dlp/releases/latest/download"
$FfmpegUrl = "https://github.com/yt-dlp/FFmpeg-Builds/releases/download/latest"
$FfmpegZip = "ffmpeg-master-latest-win64-gpl-shared.zip"

function Say($msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Warn($msg) { Write-Host "warning: $msg" -ForegroundColor Yellow }
function Has($cmd) { [bool](Get-Command $cmd -ErrorAction SilentlyContinue) }
function ReleaseUrl($file) {
    if ($Version) { "https://github.com/$Repo/releases/download/$Version/$file" }
    else { "https://github.com/$Repo/releases/latest/download/$file" }
}
# Verify checks a downloaded file against a "<sha256>  <name>" list at SumsUrl.
function Verify($file, $name, $sumsUrl) {
    $sums = $null
    try {
        $sums = (Invoke-WebRequest $sumsUrl -UseBasicParsing).Content
        if ($sums -is [byte[]]) { $sums = [Text.Encoding]::UTF8.GetString($sums) }
    } catch { Warn "could not get the checksums for $name; not verified"; return }
    $line = $sums -split "`n" | Where-Object { ($_.Trim() -split '\s+')[1] -replace '^\*', '' -eq $name } | Select-Object -First 1
    if (-not $line) { Warn "no checksum for $name; not verified"; return }
    $want = ($line.Trim() -split '\s+')[0].ToLower()
    $got = (Get-FileHash $file -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $want) { throw "$name does not match its checksum" }
}
# Found: a tool on PATH or in the install folder.
function Found($name) { (Has $name) -or (Test-Path (Join-Path $Dir "$name.exe")) }
function RefreshPath {
    $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" +
                [Environment]::GetEnvironmentVariable("Path", "User")
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("go_music-" + [guid]::NewGuid())
New-Item -ItemType Directory -Force $tmp | Out-Null
try {
    # --- the player ---
    Say "Downloading $Archive"
    $zip = Join-Path $tmp $Archive
    Invoke-WebRequest (ReleaseUrl $Archive) -OutFile $zip -UseBasicParsing
    Verify $zip $Archive (ReleaseUrl "checksums.txt")

    New-Item -ItemType Directory -Force $Dir | Out-Null
    $exe = Join-Path $Dir "go_music.exe"
    if (Test-Path $exe) {
        # A running go_music.exe cannot be overwritten, but it can be renamed.
        $old = "$exe.old"
        Remove-Item $old -Force -ErrorAction SilentlyContinue
        try { Move-Item $exe $old -Force } catch { throw "close go_music and run the installer again" }
    }
    Expand-Archive $zip -DestinationPath $Dir -Force
    Say "Installed $exe"

    # --- PATH ---
    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    if (-not (($userPath -split ";") -contains $Dir)) {
        [Environment]::SetEnvironmentVariable("Path", ($userPath.TrimEnd(";") + ";" + $Dir), "User")
        Say "Added $Dir to your PATH"
    }
    RefreshPath

    # --- yt-dlp and ffmpeg, in the install folder ---
    if (-not $env:GO_MUSIC_NO_DEPS) {
        if (-not (Found "yt-dlp")) {
            Say "Downloading yt-dlp.exe into $Dir"
            $y = Join-Path $tmp "yt-dlp.exe"
            Invoke-WebRequest "$YtDlpUrl/yt-dlp.exe" -OutFile $y -UseBasicParsing
            Verify $y "yt-dlp.exe" "$YtDlpUrl/SHA2-256SUMS"
            Move-Item $y (Join-Path $Dir "yt-dlp.exe") -Force
        }
        if (-not ((Found "ffmpeg") -and (Found "ffprobe"))) {
            Say "Downloading ffmpeg into $Dir (about 90 MB)"
            $f = Join-Path $tmp $FfmpegZip
            Invoke-WebRequest "$FfmpegUrl/$FfmpegZip" -OutFile $f -UseBasicParsing
            Verify $f $FfmpegZip "$FfmpegUrl/checksums.sha256"
            Expand-Archive $f -DestinationPath (Join-Path $tmp "ff") -Force
            # ffmpeg.exe, ffprobe.exe and the DLLs they load, side by side.
            Get-ChildItem (Join-Path $tmp "ff\*\bin\*") | Copy-Item -Destination $Dir -Force
        }
    }
} finally {
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

Say "Done. Open a new terminal and run: go_music"
