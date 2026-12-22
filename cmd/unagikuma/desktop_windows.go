//go:build windows

package main

// The Windows tray, written directly on Win32 through
// golang.org/x/sys/windows (already a dependency for the service
// support) so the binary gains no new dependency for a tray icon.
//
// The released Windows binary uses the GUI subsystem
// (-ldflags -H=windowsgui, see scripts/dist.sh): double-clicking it in
// Explorer opens no console window. prepareDesktop then decides what
// this start is:
//
//   - standard output is a pipe, file or console handle: the CLI,
//     exactly as before (scripts, redirection, CI);
//   - no standard output, but the parent has a console to attach to:
//     the CLI, with output wired to that console;
//   - neither: a double-click. The server runs behind a tray icon,
//     the browser opens on the dashboard, and Quit in the tray menu
//     stops it gracefully.
//
// One honest trade-off of the GUI subsystem: a terminal does not wait
// for the process, so the prompt comes back at once even though the
// output still appears in that terminal. Ctrl+C in the terminal still
// stops a server started there.

import (
	"context"
	_ "embed"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed logo.ico
var logoICO []byte

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	procAttachConsole       = kernel32.NewProc("AttachConsole")
	procGetStdHandle        = kernel32.NewProc("GetStdHandle")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procRegisterWindowMsgW  = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procCreateIconFromResEx = user32.NewProc("CreateIconFromResourceEx")
	procLookupIconIdFromDir = user32.NewProc("LookupIconIdFromDirectoryEx")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
)

const (
	attachParentProcess = 0xFFFFFFFF
	stdOutputHandle     = 0xFFFFFFF5 // STD_OUTPUT_HANDLE (-11)
	stdErrorHandle      = 0xFFFFFFF4 // STD_ERROR_HANDLE (-12)
	stdInputHandle      = 0xFFFFFFF6 // STD_INPUT_HANDLE (-10)
	invalidHandle       = 0xFFFFFFFFFFFFFFFF

	wmDestroy      = 0x0002
	wmClose        = 0x0010
	wmCommand      = 0x0111
	wmNull         = 0x0000
	wmApp          = 0x8000
	wmTray         = wmApp + 1
	wmLButtonDbl   = 0x0203
	wmRButtonUp    = 0x0205
	hwndMessage    = 0xFFFFFFFFFFFFFFFD // HWND_MESSAGE (-3)
	mfString       = 0x0000
	mfSeparator    = 0x0800
	mfGrayed       = 0x0001
	tpmRightButton = 0x0002
	nimAdd         = 0x0000
	nimModify      = 0x0001
	nimDelete      = 0x0002
	nifMessage     = 0x0001
	nifIcon        = 0x0002
	nifTip         = 0x0004
	mbOK           = 0x0000
	mbIconError    = 0x0010
	mbSetFG        = 0x00010000

	menuStatus = 1000
	menuOpen   = 1001
	menuQuit   = 1002
)

// prepareDesktop reports whether this start should run behind the
// tray. When it should not, it first wires the CLI to the parent
// console if the GUI-subsystem start left it without one.
func prepareDesktop(cmd string) bool {
	hasStdout := stdHandleUsable(stdOutputHandle)
	parentConsole := false
	if !hasStdout {
		if r, _, _ := procAttachConsole.Call(attachParentProcess); r != 0 {
			parentConsole = true
			// Output goes to the console we just attached to.
			if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
				os.Stdout = f
				os.Stderr = f
			}
			if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
				os.Stdin = f
			}
		}
	}
	return decideDesktop(cmd, hasStdout, parentConsole)
}

func stdHandleUsable(which uintptr) bool {
	h, _, _ := procGetStdHandle.Call(which)
	return h != 0 && h != invalidHandle
}

// desktopError shows a fatal error the way a double-click user can
// see it; there is no console to print to.
func desktopError(err error) {
	title, _ := windows.UTF16PtrFromString("Unagikuma")
	text, _ := windows.UTF16PtrFromString(err.Error())
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)),
		mbOK|mbIconError|mbSetFG)
}

type tray struct {
	hwnd   uintptr
	icon   uintptr
	mu     sync.Mutex
	url    string
	cancel context.CancelFunc
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeoutVersion  uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hWnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

type winPoint struct{ x, y int32 }

// runDesktop runs the server behind the tray icon until Quit (or the
// server stops on its own), then returns the server's error.
func runDesktop(run func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	desktopMode = true

	ctx, cancel := context.WithCancel(context.Background())
	baseCtx = ctx
	t := &tray{cancel: cancel}
	onServerReady = func(url string) {
		t.mu.Lock()
		t.url = url
		t.mu.Unlock()
		t.setTip("Unagikuma — running")
		openBrowser(url)
	}

	hwnd, err := t.createWindow()
	if err != nil {
		// No tray available: run plainly rather than not at all.
		return run()
	}
	t.hwnd = hwnd
	t.icon = loadLogoIcon()
	t.addIcon()

	done := make(chan error, 1)
	go func() {
		done <- run()
		procPostMessageW.Call(t.hwnd, wmClose, 0, 0)
	}()

	var msg winMsg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	return <-done
}

func (t *tray) createWindow() (uintptr, error) {
	className, _ := windows.UTF16PtrFromString("UnagikumaTray")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{
		lpfnWndProc:   syscall.NewCallback(t.wndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return 0, e
	}
	hwnd, _, e := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, hwndMessage, 0, hInst, 0)
	if hwnd == 0 {
		return 0, e
	}
	return hwnd, nil
}

func (t *tray) wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmTray:
		switch lParam {
		case wmLButtonDbl:
			t.openDashboard()
		case wmRButtonUp:
			t.showMenu()
		}
		return 0
	case wmCommand:
		switch wParam & 0xFFFF {
		case menuOpen:
			t.openDashboard()
		case menuQuit:
			// Graceful: baseCtx ends, the server shuts down, and
			// its return posts WM_CLOSE to end the loop.
			t.cancel()
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		t.removeIcon()
		procPostQuitMessage.Call(0)
		return 0
	default:
		// Explorer restarted: the tray icons are gone, re-add ours.
		if message == taskbarCreatedMessage() {
			t.addIcon()
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}

var taskbarCreated uint32

func taskbarCreatedMessage() uint32 {
	if taskbarCreated == 0 {
		name, _ := windows.UTF16PtrFromString("TaskbarCreated")
		r, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(name)))
		taskbarCreated = uint32(r)
	}
	return taskbarCreated
}

func (t *tray) iconData(tip string) notifyIconData {
	d := notifyIconData{
		hWnd:             t.hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTray,
		hIcon:            t.icon,
	}
	d.cbSize = uint32(unsafe.Sizeof(d))
	utf16, _ := windows.UTF16FromString(tip)
	copy(d.szTip[:], utf16)
	return d
}

func (t *tray) addIcon() {
	d := t.iconData("Unagikuma — starting")
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
}

func (t *tray) setTip(tip string) {
	d := t.iconData(tip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

func (t *tray) removeIcon() {
	d := t.iconData("")
	d.uFlags = 0
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
}

func (t *tray) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	t.mu.Lock()
	url := t.url
	t.mu.Unlock()
	status := "Starting…"
	if url != "" {
		status = "Running — " + url
	}
	appendItem := func(flags, id uintptr, text string) {
		p, _ := windows.UTF16PtrFromString(text)
		procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(p)))
	}
	appendItem(mfString|mfGrayed, menuStatus, status)
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, menuOpen, "Open dashboard")
	appendItem(mfString, menuQuit, "Quit Unagikuma")

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// The menu only dismisses correctly if our window is foreground.
	procSetForegroundWindow.Call(t.hwnd)
	procTrackPopupMenu.Call(menu, tpmRightButton,
		uintptr(uint32(pt.x)), uintptr(uint32(pt.y)), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)
}

func (t *tray) openDashboard() {
	t.mu.Lock()
	url := t.url
	t.mu.Unlock()
	if url != "" {
		openBrowser(url)
	}
}

func openBrowser(url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	target, _ := windows.UTF16PtrFromString(url)
	procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)), 0, 0, 1 /* SW_SHOWNORMAL */)
}

// loadLogoIcon builds an HICON from the embedded .ico (the product
// logo, downscaled; see web/ui/logo.png).
func loadLogoIcon() uintptr {
	if len(logoICO) == 0 {
		return 0
	}
	offset, _, _ := procLookupIconIdFromDir.Call(
		uintptr(unsafe.Pointer(&logoICO[0])), 1, 32, 32, 0)
	if int(offset) <= 0 || int(offset) >= len(logoICO) {
		return 0
	}
	icon, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&logoICO[offset])),
		uintptr(len(logoICO)-int(offset)), 1, 0x00030000, 32, 32, 0)
	return icon
}

// decideDesktop says whether this start is a double-click desktop
// start: the server command, with no usable standard output and no
// parent console to attach to. Anything else is the CLI: a terminal
// (console attached), a pipe or file (output redirected), a service
// (handled before this is asked), or any other command.
func decideDesktop(cmd string, hasStdout, parentConsole bool) bool {
	return cmd == "server" && !hasStdout && !parentConsole
}
