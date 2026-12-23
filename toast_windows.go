package main

import (
	"errors"
	"os"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	findWindowEx = windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	shellNotify  = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
)

// Layout of NOTIFYICONDATAW. The timeout and version occupy a single union.
type trayMessage struct {
	Size                uint32
	Window              windows.HWND
	ID, Flags, Callback uint32
	Icon                windows.Handle
	Tip                 [128]uint16
	State, StateMask    uint32
	Body                [256]uint16
	TimeoutOrVersion    uint32
	Title               [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         windows.Handle
}

// getlantern/systray v1.2.2 registers icon 100 on a hidden SystrayClass window.
// Verify the process ID so an unrelated app can never receive our message.
func ownTrayWindow() windows.HWND {
	var after uintptr
	for {
		h, _, _ := findWindowEx.Call(0, after, uintptr(unsafe.Pointer(ptr("SystrayClass"))), 0)
		if h == 0 || h == after {
			return 0
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err == nil && pid == uint32(os.Getpid()) {
			return windows.HWND(h)
		}
		after = h
	}
}

func toastText(dst []uint16, s string) {
	text := utf16.Encode([]rune(s))
	if len(text) >= len(dst) {
		n := len(dst) - 2
		if n > 0 && 0xd800 <= text[n-1] && text[n-1] <= 0xdbff {
			n--
		}
		text = append(text[:n], '…')
	}
	dst[copy(dst, text)] = 0
}

func showWindowsToast(title, body string) error {
	const (
		nimModify            = 1
		nifInfo              = 0x10
		niifNoSound          = 0x10
		niifRespectQuietTime = 0x80
	)
	msg := trayMessage{Window: ownTrayWindow(), ID: 100, Flags: nifInfo, InfoFlags: niifNoSound | niifRespectQuietTime}
	if msg.Window == 0 {
		return errors.New("The tray icon is unavailable. Reopen UwU Alerts to enable Windows notifications.")
	}
	msg.Size = uint32(unsafe.Sizeof(msg))
	toastText(msg.Title[:], "UwU Alerts · "+title)
	toastText(msg.Body[:], body)
	ok, _, _ := shellNotify.Call(nimModify, uintptr(unsafe.Pointer(&msg)))
	if ok == 0 {
		return errors.New("Windows did not accept the notification. Check your notification settings.")
	}
	return nil
}
