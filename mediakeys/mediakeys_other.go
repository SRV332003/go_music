//go:build !darwin || !cgo

package mediakeys

// RunMain runs f. Only macOS needs the main thread for media keys.
func RunMain(f func()) { f() }

func enable(Handlers) {}

func update(State) {}
