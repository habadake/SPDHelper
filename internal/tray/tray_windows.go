package tray

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	shellNotifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	registerClass   = user32.NewProc("RegisterClassW")
	unregisterClass = user32.NewProc("UnregisterClassW")
	createWindow    = user32.NewProc("CreateWindowExW")
	destroyWindow   = user32.NewProc("DestroyWindow")
	defWindowProc   = user32.NewProc("DefWindowProcW")
	registerMessage = user32.NewProc("RegisterWindowMessageW")
	getMessage      = user32.NewProc("GetMessageW")
	dispatchMessage = user32.NewProc("DispatchMessageW")
	postMessage     = user32.NewProc("PostMessageW")
	postQuitMessage = user32.NewProc("PostQuitMessage")
	loadImage       = user32.NewProc("LoadImageW")
	createPopupMenu = user32.NewProc("CreatePopupMenu")
	destroyMenu     = user32.NewProc("DestroyMenu")
	appendMenu      = user32.NewProc("AppendMenuW")
	setForeground   = user32.NewProc("SetForegroundWindow")
	trackPopupMenu  = user32.NewProc("TrackPopupMenu")
)

const (
	wmClose        = 0x0010
	wmContextMenu  = 0x007b
	wmLeftButtonUp = 0x0202
	ninKeySelect   = 0x0401
	trayCallback   = 0x8001
	nimAdd         = 0
	nimDelete      = 2
	nimSetVersion  = 4
	nifMessage     = 1
	nifIcon        = 2
	nifTip         = 4
	nifShowTip     = 0x80
	notifyVersion  = 4
	imageIcon      = 1
	lrShared       = 0x8000
	tpmReturnCmd   = 0x0100
	resourceIconID = 1 // go-winres simply embeds web/favicon.png at ID 1.
	menuOpen       = 1
	menuExit       = 2
)

type windowClass struct {
	style                    uint32
	proc                     uintptr
	classExtra, windowExtra  int32
	instance                 windows.Handle
	icon, cursor, background windows.Handle
	menuName, className      *uint16
}

type message struct {
	window         windows.Handle
	id             uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type iconData struct {
	size                uint32
	window              windows.Handle
	id, flags, callback uint32
	icon                windows.Handle
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloonIcon         windows.Handle
}

func (icon *iconData) notify(command uintptr) bool {
	ok, _, _ := shellNotifyIcon.Call(command, uintptr(unsafe.Pointer(icon)))
	return ok != 0
}

// Run owns the notification icon and its message loop until ctx is canceled.
func Run(ctx context.Context, title string, ready, open, exit func()) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var module windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &module); err != nil {
		return err
	}
	iconHandle, _, err := loadImage.Call(uintptr(module), resourceIconID, imageIcon, 0, 0, lrShared)
	if iconHandle == 0 {
		return fmt.Errorf("加载程序图标失败: %w", err)
	}
	icon := iconData{flags: nifMessage | nifIcon | nifTip | nifShowTip, callback: trayCallback,
		icon: windows.Handle(iconHandle), version: notifyVersion}
	icon.size = uint32(unsafe.Sizeof(icon))
	copy(icon.tip[:], windows.StringToUTF16(title))
	addIcon := func() bool {
		if !icon.notify(nimAdd) {
			return false
		}
		icon.notify(nimSetVersion)
		return true
	}

	taskbarCreated, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	className := windows.StringToUTF16Ptr("SPDHelperTray")
	class := windowClass{className: className, instance: module}
	class.proc = windows.NewCallback(func(window uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		switch msg {
		case wmClose:
			postQuitMessage.Call(0)
			return 0
		case trayCallback:
			switch uint16(lParam) {
			case wmLeftButtonUp, ninKeySelect:
				open()
			case wmContextMenu:
				switch showMenu(window, wParam) {
				case menuOpen:
					open()
				case menuExit:
					exit()
				}
			}
			return 0
		default:
			if taskbarCreated != 0 && uintptr(msg) == taskbarCreated {
				addIcon()
				return 0
			}
		}
		result, _, _ := defWindowProc.Call(window, uintptr(msg), wParam, lParam)
		return result
	})
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		return fmt.Errorf("注册托盘窗口失败: %w", err)
	}
	defer func() { unregisterClass.Call(uintptr(unsafe.Pointer(className)), uintptr(module)) }()
	// A hidden top-level window receives Explorer's TaskbarCreated broadcast.
	window, _, err := createWindow.Call(0, atom, 0, 0, 0, 0, 0, 0, 0, 0, uintptr(module), 0)
	if window == 0 {
		return fmt.Errorf("创建托盘窗口失败: %w", err)
	}
	defer destroyWindow.Call(window)
	icon.window = windows.Handle(window)
	if !addIcon() {
		return fmt.Errorf("Windows 通知区域无法添加图标")
	}
	defer icon.notify(nimDelete)
	cancelClose := context.AfterFunc(ctx, func() { postMessage.Call(window, wmClose, 0, 0) })
	defer cancelClose()
	ready()

	var msg message
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("读取托盘窗口消息失败: %w", err)
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func showMenu(window, position uintptr) uintptr {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return 0
	}
	defer destroyMenu.Call(menu)
	appendMenu.Call(menu, 0, menuOpen, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("打开 SPD Helper"))))
	appendMenu.Call(menu, 0, menuExit, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("退出"))))
	setForeground.Call(window)
	// Windows packs two signed screen coordinates into the callback WPARAM.
	x, y := int16(position), int16(position>>16)
	command, _, _ := trackPopupMenu.Call(menu, tpmReturnCmd, uintptr(x), uintptr(y), 0, window, 0)
	postMessage.Call(window, 0, 0, 0) // WM_NULL lets the menu dismiss on subsequent clicks.
	return command
}

func ShowError(message string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(message))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("SPD Helper"))), windows.MB_ICONERROR)
}
