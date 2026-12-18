# Usage Guide for Go Music App

Welcome to the Go Music App! This guide will help you navigate through the app using keyboard shortcuts and commands. Get ready to control your music playback with ease.

## Version
Run `go_music --version` (or `-v`) to see which version is installed.

### Updates
A release build keeps itself up to date. Once a day, in the background while it plays, it asks GitHub for the latest release, and when there is a newer one it installs it the way the player was installed: with `brew upgrade go_music` for a Homebrew install, or, for a release binary copied to a folder you can write to, by downloading the release, checking it against the release's checksums and putting it in place of the binary. On Windows (installed with `install.ps1`) the running `go_music.exe` is moved aside to `go_music.exe.old` and the new one takes its place; the old file is deleted at the next start. The song playing is not interrupted: the new version runs from the next start, and a line says so. A release published in the last few hours whose build for your system is not uploaded yet is looked at again an hour later. When it cannot install the update itself (the Windows MSI installer, or a folder you cannot write to), the line says how to get it. The same daily look also runs `yt-dlp -U` when yt-dlp is in a folder you can write to (the standalone copy the install scripts put next to the player), since YouTube changes often break older versions. `/update` looks right away (from a shell, `go_music update` does the same without starting the player); `/update off` turns the automatic updates off (`/update on` back on). Builds made from the source (`go run`, `go install`, `make build`) never update themselves.

## The Screen
The player takes over the terminal window (like `htop` or `vim`) and gives it back when you quit. It shows two boxes:

- **The player** (left). At the top, the **now-playing card**: the song's name and why it is playing, a live spectrum of the music, a progress bar, and the volume, loop and [next song mode](#next-song-mode). The card takes its color from the song's cover (downloads get the video's thumbnail), or from its name, and so does the rest of the player's accents (the name at the top of the history, the markers, the input box) while the song plays. Under it, **Up next**, when queued songs are still to play: the next three, in order (click one to play it now, right-click to take it out, `/queue` to see and edit them all). Then **Recommended**: songs your listening history suggests after this one, and why (`◆ habit`: you often play it after these songs; `◇ phase`: a favorite of what you have been listening to lately). They come only from the history, never at random, and they are suggestions: they do not change what plays next. With no history yet, the list does not show. Below that, a history of what happened, one line per action, with the time on the right: a search becomes its result count, a download shows its progress and then becomes the song playing. At the bottom: the input box, which always has focus, and under it suggestions for what you typed, or a line of key hints when it is empty. `PgUp`/`PgDn` scroll back through the history. On a short terminal the card shrinks (no spectrum, then no recommendations), and gives way to a single status line.
- **Logs** (right): raw system logs: the library loading and scans, the commands yt-dlp runs and its output, and what the next-song model decides. Each source has its own color, problems are red, and the home folder is written `~`. When a problem is logged while the box is hidden (`/logs off`), a red **● logs** shows on the player's border. `/logs on` shows the box, `/logs off` hides it; the choice is saved in `~/.go_music/logs`. `Alt+PgUp`/`Alt+PgDn` scroll the logs.

### Mouse
Click the progress bar to seek, a suggestion or library row to run it, or a queued or recommended song to play it now. Right-click a song (a suggestion, a library or song list row, a recommended song) to queue it, or a queued song on the card to take it out. The wheel scrolls the history (or the logs, over them). While the mouse is on, most terminals select text with `Shift` (`Option` in macOS Terminal and iTerm2) held down. `/mouse off` turns it off.

### Width
The boxes take 80% of the terminal's width (and its full height) by default. Change it with **`/width <percent>`** (20 to 100, for example `/width 60`): while you type, the screen already shows the new width, and `Enter` keeps it. **`Shift+Left`/`Shift+Right`** make the player narrower or wider in steps of 5%, right away. The width is saved in `~/.go_music/width` and used the next time the player starts; `/width default` goes back to 80%. The boxes are never narrower than 40 columns (or the terminal, when it is smaller), so on a narrow terminal the smallest width that changes anything is higher: `Shift+Left` stops there (the border shows `(min)`), and `/width` says so when you ask for less (the setting is kept for wider terminals). The logs box shows beside the player only when together they have at least 90 columns.

On a short terminal the input box always stays whole: the list of suggestions shows fewer rows first, then the download lines, then the status line. A terminal smaller than 20 × 5 shows only a note asking for a bigger one.

## What You Type
- **A song name**: the list shows matching songs of your library. Press `Enter` to play the highlighted one. Next comes **Search YouTube for "…"**, which searches YouTube, and below it YouTube's own search suggestions for what you typed (marked `⌕`, they appear once you pause typing): `Tab` puts one in the input to refine it, `Enter` searches YouTube for it. Search results (with channel, views and length; videos over 15 minutes, likely mixes or loops, are marked `long`) then replace the list, and `Enter` downloads and plays one.
- **`/`**: the commands. Keep typing to narrow the list (`/n` → `/next`); arguments are suggested too (`/mode ` lists `mix`, `gsp`, `random`; `/import ` lists folders; `/play sha` lists songs).
- **A YouTube link**: downloads it and plays it.

Downloads and YouTube searches run in the background: you can keep typing and playing while they run, and their progress shows above the status line (yt-dlp's own output goes to the logs box).

## Keys
- **`Enter`**: run the highlighted row, or what you typed when there is no list.
- **`Ctrl+Q`**: queue the highlighted song: it plays after the current one (and after songs queued before it), before the next-song picks. The queue is a list: songs stay in it once played, and it plays on from where it is. The list stays open, so you can queue several. A song still to play is queued once (queueing it again says where it is); a song the queue already played moves to the end, to play again. With nothing playing, it plays right away. Suggestions and `/ls` show `queued #n` on queued songs. A right click, and `Alt+Enter`, do the same (on a Mac, `Option+Enter` only when the terminal uses Option as Meta: "Use Option as Meta key" in Terminal, Option set to "Esc+" in iTerm2).
- **`Tab`** or **`Right Arrow`** (at the end of the input): complete with the highlighted row without running it. The completion shows dimmed after the cursor.
- **`Up`/`Down`**: move in the list.
- **`Esc`**: close the list (YouTube results go back to the library results), then clear the input.
- **`Ctrl+C`**: clear the input. On an empty input, cancel a running download or YouTube search; if there is none, quit.
- **`PgUp`/`PgDn`**: scroll the player's output; with `Alt`, the logs. On a Mac laptop (no such keys), scroll with the trackpad over the history or the logs.
- **`Shift+Left`/`Shift+Right`**: make the player narrower / wider (see [Width](#width)).
- **`Ctrl+P`/`Ctrl+N`**: lines you entered before. `Ctrl+W` deletes a word, `Ctrl+U` the input before the cursor, `Ctrl+L` paints the screen again.

### When the input is empty
- **`Space`**: pause / resume.
- **`Left`/`Right Arrow`**: seek 10 seconds back / forward.
- **`Up`/`Down Arrow`**: volume up / down.

### Media keys
The keyboard's play/pause and next keys, headphone buttons and the system's media controls work while the player runs, even when the terminal is not in front. Previous starts the song again. Like any other player, it gets the keys once it has started playing a song; if another app (a browser tab, Music, Spotify) starts playing after it, that app gets them until the player plays again.

- **macOS**: `F8` play/pause, `F9` next, `F7` previous; the player shows in Control Center's Now Playing, where you can also drag the position.
- **Linux**: the player is an MPRIS player (`org.mpris.MediaPlayer2.dhvani`), so GNOME, KDE and other desktops send it the media keys and show it in their media widget, and `playerctl -p dhvani play-pause` (or `next`, `previous`, `position 60`) works too. It needs a desktop session (a D-Bus session bus); over SSH the keys are simply off.
- **Windows**: the player shows in the media overlay next to the volume flyout (play/pause, next, previous and the title).

## Commands
- **`/play <id|name>`**: play the song with that id (see `/ls`) or the best match for a name.
- **`/next`**: play the next song (chosen by the [next song mode](#next-song-mode)), even when loop is on.
- **`/pause`**: pause or resume (same as `Space`).
- **`/random`**: play a random song.
- **`/loop`**: repeat the current song. Loop is off by default.
- **`/automix [on|off]`**: AutoMix, as in Apple Music: when a song plays on to the next one, the player listens to the end of one and the start of the other beforehand and plans the move. When both songs have a steady beat at close tempos (within 5%), their beats are lined up: the next song comes in on a beat, sped up or slowed down a little to match (which shifts its pitch slightly, under a semitone), the two play together for 16 beats (fewer on slow songs) with their bass lines swapped on the middle beat, and then it eases back to its own tempo. Otherwise it is a crossfade (`/fade` seconds, 4 when off) that ends where the music of the first song ends and starts the next where its music starts, so long silences and fades at the ends are skipped. The history line of a beat-matched song says `automix` and the tempo. A song's beat is only trusted when its start and end agree on the tempo, so many songs (live, rubato, triplet grooves) get the crossfade. On by default; `off` gives the plain `/fade` crossfade.
- **`/fade [off|1-12]`**: crossfade, as in Apple Music: when a song plays on to the next one (the queue, a pick), the next one starts that many seconds before the end, fading in while the old one fades out. Songs you pick, `/next` and loop still change at once. On by default, 4 seconds; alone, it shows the setting. With [`/automix`](#commands) on, this is the length of its crossfades (when the beats cannot be matched).
- **`/mode [random|gsp|mix]`**: how the next song is chosen (see below).
- **`/skip <seconds>`**: seek by that many seconds; negative goes back.
- **`/ls`**: browse the library, most recently played first, with when you last played each song and its id. Type to filter, `Up`/`Down` and `PgUp`/`PgDn` to move, `Enter` plays, `Ctrl+Q` (or a right click) queues, `Esc` closes.
- **`/queue [id|name]`**: add a song to the queue (with nothing playing, it plays now). Alone, it opens the queue, on the song playing from it, with each song marked `played`, `▶ playing` or `next`: type to filter, `Enter` plays the song now (the songs after it follow, so you can go back to a played one), `Delete` or `Ctrl+X` takes it out, `Shift+Up`/`Shift+Down` move it, `Esc` closes. `/queue play <n>` and `/queue remove <n>` do the same by place, `/queue clear played` takes out the songs already played, `/queue clear` empties it. The queue lasts until the player quits.
- **`/rename [#id] <new name>`**: rename a song, its file too (`.mp3` is added). Alone it renames the song playing, which keeps playing; `#id` renames a song of the library. Type `/rename ` and press `Enter` (or `Tab`) to get the current name to edit; `/rename #` and part of a name finds the song. The song keeps its place in the queue, its plays in the history and its recommendations. A name another file already has is refused.
- **`/stats`**: your listening this week (or of all time when the week is empty): time listened, plays, how often you skip, your streak, top songs, the hours you listen at, and the phase you are in.
- **`/import [folder]`**: add a folder's songs to the library; alone, rescan every imported folder (see [Your Library](#your-library)).
- **`/forget <folder>`**: remove an imported folder's songs from the library. The files stay on disk.
- **`/folders`**: list the imported folders and how many songs each has.
- **`/download <link>`**: download a YouTube link and play it (pasting the link does the same).
- **`/alias [name|remove]`**: the custom command name (see below).
- **`/width [percent|default]`**: how much of the terminal's width the player takes (see [Width](#width)). `/width` alone shows it.
- **`/logs [on|off]`**: show or hide the logs box.
- **`/theme [name]`**: the colors: `cyan` (the default, in your terminal's own colors), `warm`, `mono` (greys, no song colors) or `contrast` (easier to read). Alone, it lists them.
- **`/video [on|off]`**: the song's music video, under the now-playing card, in step with the song (seeking, pausing and AutoMix included). It is streamed from YouTube, never saved: only songs downloaded from YouTube have one (the player finds the video from the link yt-dlp stored in the mp3). yt-dlp first looks at the video's page (a few seconds; the next song's is looked at during the last half minute of the one playing), then each start or seek takes a few seconds before the picture catches up with the song. It streams a small (240p, about 100–300 kbit/s) video-only copy, decoded by ffmpeg, so it needs `yt-dlp`, `ffmpeg` and the network. In a terminal that shows pictures with the kitty graphics protocol (kitty, Ghostty, WezTerm and others; the player asks the terminal at start), the video is a real picture, 25 frames a second, as wide as the player; elsewhere it is drawn with colored half-block characters (up to 96 columns, 12.5 frames a second). On a short terminal it does not show. On by default; `off` stops streaming.
- **`/viz`, `/recs [on|off]`**: show or hide the spectrum and the recommendations.
- **`/mouse [on|off]`**: mouse support (see [Mouse](#mouse)).
- **`/update [on|off]`**: look for a new version now and install it; `on`/`off` turns the automatic daily updates on or off (see [Updates](#updates)).
- **`/suggest [on|off]`**: YouTube's search suggestions while you type. They come from Google's suggestion service, so what you type in the search box is sent to Google; turn them off to keep it local.
- **`/clear`**: clear the player's output.
- **`/help`**: show the keys and commands.
- **`/quit`**: exit the player.

### Custom Command Name
The first time you start the app in a terminal, it asks what you would like to call it. It then goes by that name: the first line it prints shows it (for example `gaana` instead of `dhvani`), and the name becomes a command that starts the player. Press `Enter` to keep the name `dhvani`. Both the custom name and `go_music` start the player.

- **`/alias <name>`**: Set or change the custom name.
- **`/alias`**: Show the current custom command name.
- **`/alias remove`**: Remove the custom command name. `go_music` keeps working.

The name is a link (a `.cmd` file on Windows) next to `go_music`. If that folder isn't writable (e.g. `/usr/local/bin`), it goes in `~/.local/bin` (Windows: `%LOCALAPPDATA%\dhvani\bin`), and the app tells you how to add that folder to your `PATH`.

### Next Song Mode
When a song ends (or you run `/next`), the player picks the next one. How it picks is the next song mode:

- **`/mode mix`** (default): each time, 50/50 either from your listening habits or at random, so habits and new discoveries both get played.
- **`/mode gsp`**: from your listening habits only (falls back to random when it has nothing to suggest).
- **`/mode random`**: any song of your library.
- **`/mode`**: show the current mode and what has been learned: your listening phases, their dates and how many habits each has.

The player learns from what you play. Every song played is recorded in `~/.go_music/history.jsonl`: when it started and changed, how it started (your pick, or the player's and whether that was random or from your habits), its length, the position where it changed, how many seconds you actually heard (pauses and skipped-over parts don't count), and what ended it (finished, `/next`, you picked another song, or quit). Leaving a song within 30 seconds counts as skipping it.

From this history it finds **phases**: periods of your life with their own songs. In each phase it mines the orders you play songs in (the GSP sequential pattern algorithm). Nothing is forgotten: if you play a song from an old phase, the next songs come from that phase, the way you used to listen to them then. Songs the player picked at random help it learn what you like but not which phase you are in, until you pick them yourself. Skipped songs are played less after the song they were skipped after. It needs some history before it can do this; until then it picks at random.

### Your Library
The player keeps a library of your songs (their names, paths and when each was last played) in `~/.go_music/library.json`, so it remembers them between runs. A song's last played time is set once 30 seconds of the play were heard (half the song when it is shorter than a minute), to when that play started, so skipping a song in its first seconds leaves it alone; with loop on, each repeat counts the same way. Songs can come from any number of folders:

- **`~/Music`** is imported every time the player starts, so new files there show up on their own. It is created if missing, and downloads are saved there.
- **`/import <folder>`** adds every `.mp3` under a folder (subfolders too). The path may contain spaces, start with `~` (your home folder) or be relative; `/import ` suggests folders as you type. Imported folders are remembered, but not rescanned at start: run **`/import`** alone to rescan them all (it adds new files and drops songs whose files are gone), or `/import <folder>` again for one. A big folder imports in the background; `Ctrl+C` cancels it.
- **`/forget <folder>`** removes a folder (and folders imported inside it) from the library. Nothing is deleted from disk. `~/Music` can't be forgotten.
- **`/folders`** lists the imported folders.

At start, songs whose files were deleted are dropped. If an imported folder can't be reached (an unplugged drive), its songs are hidden but kept in the library, and come back the next time the player starts with the folder there (or after `/import`).

### Where Settings Are Kept
Everything the player saves is in `~/.go_music`: the library, the listening history, the next song mode, the width, logs, theme, mouse and card settings (`theme`, `mouse`, `viz`, `recs`, `suggest`), the crossfade, AutoMix and music videos (`fade`, `automix`, `video`), the update setting and when it last looked for one (`auto_update`, `update_checked`), and the custom command name. Older versions used `~/.config/dhvani`; the first start of this version moves that folder to `~/.go_music`, and the music folder chosen there with the old `/cd` command is imported.

# 
That's all for now. 
More features incoming soon! Enjoy your music! 🎶
```
Got an idea for a feature? Feel free to contribute to the project on GitHub.
```