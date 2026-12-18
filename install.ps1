# go_music installer for Windows.
#
#   irm https://raw.githubusercontent.com/SRV332003/go_music/main/install.ps1 | iex
#
# Options (environment variables, set before running):
#   $env:GO_MUSIC_VERSION = "v1.7.4"   install this release instead of the latest
#   $env:GO_MUSIC_DIR = "C:\Tools\go_music"   install here (default %LOCALAPPDATA%\go_music)
#   $env:GO_MUSIC_NO_DEPS = "1"        do not install yt-dlp / ffmpeg
#
# Downloads the release zip, checks it against checksums.txt, unpacks it into
# the install folder and adds that folder to the user's PATH. yt-dlp and
# ffmpeg come from winget when missing (else yt-dlp.exe is downloaded into the
# install folder).

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"   # Invoke-WebRequest is very slow with the progress bar
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = "SRV332003/go_music"
$Dir = if ($env:GO_MUSIC_DIR) { $env:GO_MUSIC_DIR } else { Join-Path $env:LOCALAPPDATA "go_music" }
$Version = $env:GO_MUSIC_VERSION
$Archive = "go_music_Windows_x86_64.zip"

function Say($msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Warn($msg) { Write-Host "warning: $msg" -ForegroundColor Yellow }
function Has($cmd) { [bool](Get-Command $cmd -ErrorAction SilentlyContinue) }
function ReleaseUrl($file) {
    if ($Version) { "https://github.com/$Repo/releases/download/$Version/$file" }
    else { "https://github.com/$Repo/releases/latest/download/$file" }
}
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
    $sums = $null
    try {
        $sums = (Invoke-WebRequest (ReleaseUrl "checksums.txt") -UseBasicParsing).Content
        if ($sums -is [byte[]]) { $sums = [Text.Encoding]::UTF8.GetString($sums) }
    } catch { Warn "could not get checksums.txt; not verified" }
    if ($sums) {
        $line = $sums -split "`n" | Where-Object { ($_.Trim() -split '\s+')[1] -eq $Archive } | Select-Object -First 1
        if ($line) {
            $want = ($line.Trim() -split '\s+')[0].ToLower()
            $got = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
            if ($got -ne $want) { throw "$Archive does not match its checksum" }
            Say "Checksum OK"
        } else { Warn "checksums.txt has no line for $Archive; not verified" }
    }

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

    # --- yt-dlp and ffmpeg ---
    if (-not $env:GO_MUSIC_NO_DEPS) {
        $winget = Has "winget"
        if (-not (Has "yt-dlp")) {
            if ($winget) {
                Say "Installing yt-dlp (winget)"
                winget install --id yt-dlp.yt-dlp -e --accept-source-agreements --accept-package-agreements
                RefreshPath
            }
            if (-not (Has "yt-dlp")) {
                Say "Downloading yt-dlp.exe into $Dir"
                Invoke-WebRequest "https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp.exe" `
                    -OutFile (Join-Path $Dir "yt-dlp.exe") -UseBasicParsing
            }
        }
        if (-not ((Has "ffmpeg") -and (Has "ffprobe"))) {
            if ($winget) {
                Say "Installing ffmpeg (winget)"
                winget install --id Gyan.FFmpeg -e --accept-source-agreements --accept-package-agreements
                RefreshPath
            }
            if (-not (Has "ffmpeg")) {
                Warn "ffmpeg is missing (needed for YouTube downloads): https://ffmpeg.org/download.html"
            }
        }
    }
} finally {
    Remove-Item $tmp -Recurse -Force -ErrorAction SilentlyContinue
}

Say "Done. Open a new terminal and run: go_music"
