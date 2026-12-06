package handler

import (
	"fmt"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"

	"github.com/eiannone/keyboard"
)

// maxChoices is the number of results offered; each is picked with a single
// key, 1-9, and 0 cancels.
const maxChoices = 9

func handleSearch(s string) {
	res := filemanager.Search(s)
	res = res[:min(len(res), maxChoices)]
	var ytres [][]string
	if room := maxChoices - len(res); room > 0 {
		var err error
		if ytres, err = downloader.FetchSearch(s, room); err != nil {
			fmt.Println("YouTube search failed:", err)
		}
	}

	total := len(res) + len(ytres)
	if total == 0 {
		fmt.Println("No results.")
		return
	}

	for i, song := range res {
		fmt.Printf("%3d. %s...\n", i+1, song.Name[:min(30, len(song.Name))])
	}
	for i, r := range ytres {
		fmt.Printf("%3d. %30s\t%20s...\n", len(res)+i+1, r[1][:min(30, len(r[1]))], r[2])
	}

	var n int // 0-based index of the chosen item
	for {
		fmt.Printf("Enter your choice (1-%d, 0 to exit): ", total)
		char, key, _ := keyboard.GetSingleKey()
		if char == '0' || key == keyboard.KeyEsc {
			fmt.Println("0")
			return
		}
		n = int(char - '1')
		if n >= 0 && n < total {
			fmt.Println(n + 1)
			break
		}
		fmt.Println("\rInvalid choice!!")
	}

	if n < len(res) {
		player.Play(res[n]) // Play reports its own errors
	} else {
		fmt.Println("Downloading...")
		downloadAndPlay(ytres[n-len(res)][0])
	}
}

// downloadAndPlay downloads the YouTube URL into the library and plays it.
func downloadAndPlay(url string) {
	dest, err := downloader.Getfile(url)
	if err != nil {
		fmt.Println("Download failed:", err)
		return
	}
	player.Play(filemanager.AddSong(dest)) // Play reports its own errors
}
