# Usage Guide for Go Music App

Welcome to the Go Music App! This guide will help you navigate through the app using keyboard shortcuts and commands. Get ready to control your music playback with ease.

## Version
Run `go_music --version` (or `-v`) to see which version is installed.

## The Screen
The player takes over the terminal window (like `htop` or `vim`) and gives it back when you quit. It shows two boxes:

- **The player** (left): what has happened (songs played, results, messages), and at its bottom a status line (what is playing, a progress bar, the time, volume, loop and the [next song mode](#next-song-mode)), the input box, which always has focus, and under it suggestions for what you typed, or a line of key hints when it is empty. `PgUp`/`PgDn` scroll back through what has happened.
- **Logs** (right): raw system logs: the config file, the library scan, the commands yt-dlp runs and its output, and what the next-song model decides. `Alt+PgUp`/`Alt+PgDn` scroll them. `/logs off` hides this box, `/logs on` shows it again; the choice is saved in `~/.config/dhvani/logs`.

### Width
The boxes take 80% of the terminal's width (and its full height) by default. Change it with **`/width <percent>`** (20 to 100, for example `/width 60`): while you type, the screen already shows the new width, and `Enter` keeps it. **`Shift+Left`/`Shift+Right`** make the player narrower or wider in steps of 5%, right away. The width is saved in `~/.config/dhvani/width` and used the next time the player starts; `/width default` goes back to 80%. The boxes are never narrower than 40 columns (or the terminal, when it is smaller), so on a narrow terminal the smallest width that changes anything is higher: `Shift+Left` stops there (the border shows `(min)`), and `/width` says so when you ask for less (the setting is kept for wider terminals). The logs box shows beside the player only when together they have at least 90 columns.

On a short terminal the input box always stays whole: the list of suggestions shows fewer rows first, then the download lines, then the status line. A terminal smaller than 20 × 5 shows only a note asking for a bigger one.

## What You Type
- **A song name**: the list shows matching songs of your library. Press `Enter` to play the highlighted one. The last row, **Search YouTube for "…"**, searches YouTube; its results then replace the list, and `Enter` downloads and plays one.
- **`/`**: the commands. Keep typing to narrow the list (`/n` → `/next`); arguments are suggested too (`/mode ` lists `mix`, `gsp`, `random`; `/cd ` lists folders; `/play sha` lists songs).
- **A YouTube link**: downloads it and plays it.

Downloads and YouTube searches run in the background: you can keep typing and playing while they run, and their progress shows above the status line (yt-dlp's own output goes to the logs box).

## Keys
- **`Enter`**: run the highlighted row, or what you typed when there is no list.
- **`Tab`** or **`Right Arrow`** (at the end of the input): complete with the highlighted row without running it. The completion shows dimmed after the cursor.
- **`Up`/`Down`**: move in the list.
- **`Esc`**: close the list (YouTube results go back to the library results), then clear the input.
- **`Ctrl+C`**: clear the input. On an empty input, cancel a running download or YouTube search; if there is none, quit.
- **`PgUp`/`PgDn`**: scroll the player's output; with `Alt`, the logs.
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
- **`/mode [random|gsp|mix]`**: how the next song is chosen (see below).
- **`/skip <seconds>`**: seek by that many seconds; negative goes back.
- **`/ls`**: list your songs with their ids.
- **`/cd <folder>`**: change the music folder (see [Folder Navigation](#folder-navigation)).
- **`/download <link>`**: download a YouTube link and play it (pasting the link does the same).
- **`/alias [name|remove]`**: the custom command name (see below).
- **`/width [percent|default]`**: how much of the terminal's width the player takes (see [Width](#width)). `/width` alone shows it.
- **`/logs [on|off]`**: show or hide the logs box.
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

The player learns from what you play. Every song played is recorded in `~/.config/dhvani/history.jsonl`: when it started and changed, how it started (your pick, or the player's and whether that was random or from your habits), its length, the position where it changed, how many seconds you actually heard (pauses and skipped-over parts don't count), and what ended it (finished, `/next`, you picked another song, or quit). Leaving a song within 30 seconds counts as skipping it.

From this history it finds **phases**: periods of your life with their own songs. In each phase it mines the orders you play songs in (the GSP sequential pattern algorithm). Nothing is forgotten: if you play a song from an old phase, the next songs come from that phase, the way you used to listen to them then. Songs the player picked at random help it learn what you like but not which phase you are in, until you pick them yourself. Skipped songs are played less after the song they were skipped after. It needs some history before it can do this; until then it picks at random.

### Folder Navigation
- **`/cd <folder-path>`**: Navigate to the folder where the downloaded songs are stored. The path may contain spaces, start with `~` (your home folder) or be relative; `/cd default` goes back to `~/Music`.

    This will remain the same for all the sessions. 
    By default, the folder is set to the `music` folder in the user home directory.

# 
That's all for now. 
More features incoming soon! Enjoy your music! 🎶
```
Got an idea for a feature? Feel free to contribute to the project on GitHub.
```