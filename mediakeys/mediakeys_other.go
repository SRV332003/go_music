//go:build !(darwin && cgo) && !linux && !windows

package mediakeys

// RunMain runs f.
func RunMain(f func()) { f() }

func enable(Handlers) {}

func update(State, bool) {}
