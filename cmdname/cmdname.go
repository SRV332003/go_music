// Package cmdname lets the user pick an extra command name (for example
// `dhvani`) to start the player with. The default `go_music` keeps working:
// the custom name is only a symlink (a .cmd shim on Windows) that points at it.
package cmdname

import (
	"bufio"
	"errors"
	"fmt"
	"github.com/SRV332003/go_music/tui"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/term"
)

// DefaultName is the command the app is installed as.
const DefaultName = "go_music"

// AppName is what the player calls itself (in its prompt) when the user has
// not given it a name.
const AppName = "dhvani"

// name caches Name, which the player prints with every prompt, also from
// the speaker goroutine; save clears it.
var (
	nameMu     sync.Mutex
	cachedName string
)

// Name is what the player calls itself: the custom command name, or
// AppName.
func Name() string {
	nameMu.Lock()
	defer nameMu.Unlock()
	if cachedName == "" {
		if cachedName = Current(); cachedName == "" {
			cachedName = AppName
		}
	}
	return cachedName
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)

// alias is what the config file records about the command that was created.
type alias struct {
	Name   string // the custom command name
	Path   string // where the symlink or shim was created
	Target string // what it points at
}

func configFile() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "dhvani", "command")
}

// load returns the saved alias. ok is false when the user was never asked.
// A saved alias with an empty Name means the user chose not to set one.
func load() (a alias, ok bool) {
	b, err := os.ReadFile(configFile())
	if err != nil {
		return alias{}, false
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	for len(lines) < 3 {
		lines = append(lines, "")
	}
	return alias{Name: strings.TrimSpace(lines[0]), Path: lines[1], Target: lines[2]}, true
}

func save(a alias) error {
	if err := os.MkdirAll(filepath.Dir(configFile()), 0777); err != nil {
		return err
	}
	nameMu.Lock()
	cachedName = ""
	nameMu.Unlock()
	return os.WriteFile(configFile(), []byte(a.Name+"\n"+a.Path+"\n"+a.Target+"\n"), 0666)
}

// Current returns the custom command name, or "" if there is none.
func Current() string {
	a, _ := load()
	return a.Name
}

// PromptFirstRun asks for a custom command name the first time the app runs
// in a terminal. Pressing Enter skips it, and the question is not asked
// again (the name can still be set later with the `alias` word command).
// It must run before the keyboard is put into raw mode. It reports whether
// it asked, so the caller can keep the answer on screen.
func PromptFirstRun() (asked bool) {
	if _, asked := load(); asked {
		return false
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || runningFromGoRun() {
		return false
	}

	tui.Println("Welcome! What would you like to call me?")
	tui.Printf("I'll go by that name, and you can start me with it (`%s` keeps working too).\n", DefaultName)
	tui.Printf("Press Enter to keep calling me %s.\n", AppName)
	in := bufio.NewReader(os.Stdin)
	for {
		tui.Print("My name: ")
		line, err := in.ReadString('\n')
		name := strings.TrimSpace(line)
		if name == "" {
			if err == nil { // not EOF/Ctrl+D without input: remember the choice
				save(alias{})
				tui.Printf("%s it is. Use `/alias <name>` inside the player to rename me later.\n", AppName)
			}
			return true
		}
		if err := Set(name); err != nil {
			tui.Println(err)
			continue
		}
		return true
	}
}

// Set creates the custom command name, replacing a previous one.
func Set(name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	if runningFromGoRun() {
		return errors.New("this is a temporary `go run` build: install the player first (e.g. `go install`)")
	}
	prev, _ := load()
	if prev.Name == name && ownsLink(prev) {
		tui.Printf("`%s` already starts the player.\n", name)
		return nil
	}

	target, err := target()
	if err != nil {
		return fmt.Errorf("cannot find the %s executable: %w", DefaultName, err)
	}
	// Refuse names that already run some other program.
	if p, err := exec.LookPath(name); err == nil && !(prev.Path != "" && sameFile(p, prev.Path)) {
		return fmt.Errorf("`%s` is already a command (%s). Pick another name.", name, p)
	}

	var linkPath string
	var errs []string
	for _, dir := range linkDirs(target) {
		p, err := createLink(dir, name, target, prev)
		if err == nil {
			linkPath = p
			break
		}
		errs = append(errs, err.Error())
	}
	if linkPath == "" {
		return fmt.Errorf("could not create `%s`: %s", name, strings.Join(errs, "; "))
	}

	if prev.Name != "" && prev.Path != linkPath {
		removeLink(prev)
	}
	if err := save(alias{Name: name, Path: linkPath, Target: target}); err != nil {
		tui.Println("Created the command, but could not save the setting:", err)
	}

	tui.Printf("Done! I'm %s now. Start me with `%s` or `%s`.\n", name, name, DefaultName)
	if !onPath(filepath.Dir(linkPath)) {
		tui.Printf("Note: %s is not on your PATH yet. Add it to use `%s`:\n  %s\n",
			filepath.Dir(linkPath), name, pathHint(filepath.Dir(linkPath)))
	}
	return nil
}

// Remove deletes the custom command name, if there is one.
func Remove() error {
	prev, _ := load()
	if prev.Name == "" {
		return errors.New("no custom command name is set")
	}
	removeLink(prev)
	if err := save(alias{}); err != nil {
		return err
	}
	tui.Printf("Removed `%s`. I'm %s again; start me with `%s`.\n", prev.Name, AppName, DefaultName)
	return nil
}

func checkName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%q is not a valid name: use letters, digits, - or _ (up to 32, starting with a letter or digit)", name)
	}
	base := strings.TrimSuffix(DefaultName, filepath.Ext(DefaultName))
	if strings.EqualFold(name, base) {
		return fmt.Errorf("`%s` already works. Pick a different name.", DefaultName)
	}
	return nil
}

// target is what the custom command points at. It prefers the go_music found
// on PATH when that is this same program, because package managers keep that
// path stable across upgrades (e.g. Homebrew's bin/go_music symlink), while
// the resolved executable lives in a versioned folder.
func target() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := exec.LookPath(DefaultName); err == nil {
		if abs, err := filepath.Abs(p); err == nil && sameFile(abs, exe) {
			return abs, nil
		}
	}
	return exe, nil
}

// linkDirs lists where to try to create the command: next to the target
// (already on PATH for normal installs), then a per-user folder for when
// that one is not writable (e.g. /usr/local/bin or Program Files).
func linkDirs(target string) []string {
	dirs := []string{filepath.Dir(target)}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		dirs = append(dirs, filepath.Join(base, "dhvani", "bin"))
	} else if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

func linkPath(dir, name string) string {
	if runtime.GOOS == "windows" {
		// Symlinks need admin rights or Developer Mode on Windows.
		return filepath.Join(dir, name+".cmd")
	}
	return filepath.Join(dir, name)
}

func shim(target string) string {
	return "@\"" + target + "\" %*\r\n"
}

func createLink(dir, name, target string, prev alias) (string, error) {
	p := linkPath(dir, name)
	if _, err := os.Lstat(p); err == nil {
		if p != prev.Path || !ownsLink(prev) {
			return "", fmt.Errorf("%s already exists", p)
		}
		// Our own earlier command with the same name: recreate it.
		if err := os.Remove(p); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	var err error
	if runtime.GOOS == "windows" {
		err = os.WriteFile(p, []byte(shim(target)), 0755)
	} else {
		err = os.Symlink(target, p)
	}
	if errors.Is(err, fs.ErrPermission) {
		err = fmt.Errorf("no permission to write in %s", dir)
	}
	return p, err
}

// ownsLink reports whether a.Path is still the link this package created,
// so it is never used to delete or replace a file the user made.
func ownsLink(a alias) bool {
	if a.Path == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		b, err := os.ReadFile(a.Path)
		return err == nil && string(b) == shim(a.Target)
	}
	dest, err := os.Readlink(a.Path)
	return err == nil && dest == a.Target
}

func removeLink(a alias) {
	if !ownsLink(a) {
		return
	}
	if err := os.Remove(a.Path); err != nil {
		tui.Println("Could not remove", a.Path, ":", err)
	}
}

func sameFile(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

func onPath(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p != "" && sameFile(p, dir) {
			return true
		}
	}
	return false
}

func pathHint(dir string) string {
	if runtime.GOOS == "windows" {
		return `setx PATH "%PATH%;` + dir + `"  (then open a new terminal)`
	}
	return `echo 'export PATH="$PATH:` + dir + `"' >> ~/.zshrc  (or ~/.bashrc), then open a new terminal`
}

// runningFromGoRun reports whether this is a temporary `go run` build, which
// a command must not point at.
func runningFromGoRun() bool {
	exe, err := os.Executable()
	return err != nil || strings.Contains(exe, "go-build")
}
