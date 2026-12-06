package mediakeys

// System Media Transport Controls (SMTC), the panel Windows shows over the
// volume flyout and the one the keyboard's media keys go to. Modeled on
// Chromium's system_media_controls_win: SMTC needs a top-level window of
// this process (ISystemMediaTransportControlsInterop::GetForWindow), and
// a console program has none of its own, so it makes a hidden one, as
// Firefox does. Pure Go (raw COM vtable calls), so the exe still
// cross-compiles without cgo.
//
// Vtable slots and IIDs are from the Windows.Media IDL (checked against
// Wine's include/windows.media.idl). Every WinRT interface starts with the
// six IInspectable methods, so its first own method is slot 6.

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// RunMain runs f. Only macOS needs the main thread.
func RunMain(f func()) { f() }

var (
	combase                    = windows.NewLazySystemDLL("combase.dll")
	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")

	user32               = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")

	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

var (
	iidUnknown     = windows.GUID{Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidAgileObject = windows.GUID{Data1: 0x94ea2b94, Data2: 0xe9cc, Data3: 0x49e0, Data4: [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90}}
	// ISystemMediaTransportControlsInterop ddb0472d-c911-4a1f-86d9-dc3d71a95f5a
	iidSMTCInterop = windows.GUID{Data1: 0xddb0472d, Data2: 0xc911, Data3: 0x4a1f, Data4: [8]byte{0x86, 0xd9, 0xdc, 0x3d, 0x71, 0xa9, 0x5f, 0x5a}}
	// ISystemMediaTransportControls 99fa3ff4-1742-42a6-902e-087d41f965ec
	iidSMTC = windows.GUID{Data1: 0x99fa3ff4, Data2: 0x1742, Data3: 0x42a6, Data4: [8]byte{0x90, 0x2e, 0x08, 0x7d, 0x41, 0xf9, 0x65, 0xec}}
	// TypedEventHandler<SystemMediaTransportControls,
	// SystemMediaTransportControlsButtonPressedEventArgs>
	// 0557e996-7b23-5bae-aa81-ea0d671143a4
	iidButtonHandler = windows.GUID{Data1: 0x0557e996, Data2: 0x7b23, Data3: 0x5bae, Data4: [8]byte{0xaa, 0x81, 0xea, 0x0d, 0x67, 0x11, 0x43, 0xa4}}
)

// Vtable slots.
const (
	// ISystemMediaTransportControls
	smtcPutPlaybackStatus   = 7
	smtcGetDisplayUpdater   = 8
	smtcPutIsEnabled        = 11
	smtcPutIsPlayEnabled    = 13
	smtcPutIsPauseEnabled   = 17
	smtcPutIsPrevEnabled    = 25
	smtcPutIsNextEnabled    = 27
	smtcAddButtonPressed    = 32
	smtcInteropGetForWindow = 6
	// ISystemMediaTransportControlsButtonPressedEventArgs
	argsGetButton = 6
	// ISystemMediaTransportControlsDisplayUpdater
	duPutType            = 7
	duGetMusicProperties = 12
	duClearAll           = 16
	duUpdate             = 17
	// IMusicDisplayProperties
	musicPutTitle = 7
	// IUnknown
	unkRelease = 2
)

// Enum values.
const (
	statusStopped = 2
	statusPlaying = 3
	statusPaused  = 4
	typeMusic     = 1

	btnPlay     = 0
	btnPause    = 1
	btnStop     = 2
	btnNext     = 6
	btnPrevious = 7
)

// com is any COM interface pointer: a pointer to its vtable.
type com struct{ vtbl *[64]uintptr }

func (c *com) call(slot int, args ...uintptr) error {
	a := append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	r, _, _ := syscall.SyscallN(c.vtbl[slot], a...)
	return hr(r)
}

func (c *com) release() {
	if c != nil {
		c.call(unkRelease)
	}
}

func hr(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("HRESULT 0x%08x", uint32(r))
	}
	return nil
}

func hstring(s string) (uintptr, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	r, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, hr(r)
}

func freeHstring(h uintptr) { procWindowsDeleteString.Call(h) }

// buttonHandler is the COM object SMTC calls when a button is pressed. It
// lives for the whole run (smtcHandler keeps it from the GC).
type buttonHandler struct {
	vtbl *[4]uintptr
	refs int32
}

var smtcHandler = &buttonHandler{vtbl: &[4]uintptr{
	syscall.NewCallback(handlerQueryInterface),
	syscall.NewCallback(handlerAddRef),
	syscall.NewCallback(handlerRelease),
	syscall.NewCallback(handlerInvoke),
}, refs: 1}

func handlerQueryInterface(this *buttonHandler, riid *windows.GUID, out *unsafe.Pointer) uintptr {
	switch *riid {
	case iidUnknown, iidAgileObject, iidButtonHandler:
		*out = unsafe.Pointer(this)
		return 0
	}
	*out = nil
	return 0x80004002 // E_NOINTERFACE
}

// The handler is never freed, so counting is only for show.
func handlerAddRef(this *buttonHandler) uintptr  { return 2 }
func handlerRelease(this *buttonHandler) uintptr { return 1 }

func handlerInvoke(this *buttonHandler, sender, args *com) uintptr {
	var b int32
	if args.call(argsGetButton, uintptr(unsafe.Pointer(&b))) != nil {
		return 0
	}
	switch b {
	case btnPlay:
		dispatch(cmdPlay)
	case btnPause, btnStop:
		dispatch(cmdPause)
	case btnNext:
		dispatch(cmdNext)
	case btnPrevious:
		dispatch(cmdPrev)
	}
	return 0
}

var win struct {
	sync.Mutex
	smtc  *com
	du    *com // the display updater
	music *com // its music properties
}

func enable(h Handlers) {
	ready := make(chan error, 1)
	go smtcThread(h, ready)
	if err := <-ready; err != nil {
		log.Printf("media keys: off (%v)", err)
		return
	}
	log.Printf("media keys: on (System Media Transport Controls)")
}

// smtcThread sets up SMTC, then keeps the hidden window's message loop
// going for the rest of the run. SMTC lives in the multithreaded
// apartment, so update can call it from other threads.
func smtcThread(h Handlers, ready chan<- error) {
	runtime.LockOSThread()
	if r, _, _ := procRoInitialize.Call(1); hr(r) != nil && uint32(r) != 0x80010106 { // RO_INIT_MULTITHREADED; RPC_E_CHANGED_MODE is fine
		ready <- fmt.Errorf("RoInitialize: %w", hr(r))
		return
	}
	hwnd, err := hiddenWindow(h.Name)
	if err != nil {
		ready <- err
		return
	}
	smtc, err := getSMTC(hwnd)
	if err != nil {
		ready <- err
		return
	}
	b := func(on bool) uintptr {
		if on {
			return 1
		}
		return 0
	}
	var token int64
	steps := []struct {
		what string
		err  error
	}{
		{"add_ButtonPressed", smtc.call(smtcAddButtonPressed, uintptr(unsafe.Pointer(smtcHandler)), uintptr(unsafe.Pointer(&token)))},
		{"put_IsEnabled", smtc.call(smtcPutIsEnabled, 1)},
		{"put_IsPlayEnabled", smtc.call(smtcPutIsPlayEnabled, b(h.Play != nil || h.Toggle != nil))},
		{"put_IsPauseEnabled", smtc.call(smtcPutIsPauseEnabled, b(h.Pause != nil || h.Toggle != nil))},
		{"put_IsNextEnabled", smtc.call(smtcPutIsNextEnabled, b(h.Next != nil))},
		{"put_IsPreviousEnabled", smtc.call(smtcPutIsPrevEnabled, b(h.Prev != nil))},
		{"put_PlaybackStatus", smtc.call(smtcPutPlaybackStatus, statusStopped)},
	}
	for _, s := range steps {
		if s.err != nil {
			ready <- fmt.Errorf("%s: %w", s.what, s.err)
			return
		}
	}
	var du, music *com
	if err := smtc.call(smtcGetDisplayUpdater, uintptr(unsafe.Pointer(&du))); err != nil {
		ready <- fmt.Errorf("get_DisplayUpdater: %w", err)
		return
	}
	du.call(duPutType, typeMusic)
	if err := du.call(duGetMusicProperties, uintptr(unsafe.Pointer(&music))); err != nil {
		ready <- fmt.Errorf("get_MusicProperties: %w", err)
		return
	}
	win.Lock()
	win.smtc, win.du, win.music = smtc, du, music
	win.Unlock()
	ready <- nil

	var msg [48]byte // MSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg[0])))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg[0])))
	}
}

// hiddenWindow makes a top-level window that is never shown.
func hiddenWindow(title string) (uintptr, error) {
	inst, _, _ := procGetModuleHandleW.Call(0)
	class, _ := windows.UTF16PtrFromString("dhvaniMediaKeys")
	if title == "" {
		title = "dhvani"
	}
	name, _ := windows.UTF16PtrFromString(title)
	wc := struct {
		size, style                uint32
		wndProc                    uintptr
		clsExtra, wndExtra         int32
		instance, icon, cursor, bg uintptr
		menuName, className        *uint16
		iconSm                     uintptr
	}{wndProc: procDefWindowProcW.Addr(), instance: inst, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return 0, fmt.Errorf("RegisterClassEx: %v", err)
	}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)),
		0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowEx: %v", err)
	}
	return hwnd, nil
}

func getSMTC(hwnd uintptr) (*com, error) {
	cls, err := hstring("Windows.Media.SystemMediaTransportControls")
	if err != nil {
		return nil, err
	}
	defer freeHstring(cls)
	var interop *com
	r, _, _ := procRoGetActivationFactory.Call(cls, uintptr(unsafe.Pointer(&iidSMTCInterop)), uintptr(unsafe.Pointer(&interop)))
	if err := hr(r); err != nil {
		return nil, fmt.Errorf("RoGetActivationFactory: %w", err)
	}
	defer interop.release()
	var smtc *com
	if err := interop.call(smtcInteropGetForWindow, hwnd, uintptr(unsafe.Pointer(&iidSMTC)), uintptr(unsafe.Pointer(&smtc))); err != nil {
		return nil, fmt.Errorf("GetForWindow: %w", err)
	}
	if smtc == nil {
		return nil, errors.New("GetForWindow gave no controls")
	}
	return smtc, nil
}

func update(st State, _ bool) {
	win.Lock()
	defer win.Unlock()
	if win.smtc == nil {
		return
	}
	if st.Title == "" {
		win.du.call(duClearAll)
		win.du.call(duUpdate)
		win.smtc.call(smtcPutPlaybackStatus, statusStopped)
		return
	}
	status := uintptr(statusPlaying)
	if st.Paused {
		status = statusPaused
	}
	win.smtc.call(smtcPutPlaybackStatus, status)
	t, err := hstring(st.Title)
	if err != nil {
		return
	}
	defer freeHstring(t)
	win.du.call(duPutType, typeMusic) // ClearAll unsets it
	win.music.call(musicPutTitle, t)
	if err := win.du.call(duUpdate); err != nil {
		log.Printf("media keys: Update: %v", err)
	}
}
