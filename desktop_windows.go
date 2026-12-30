package main

import (
	"context"
	"log"
	"net"
	"runtime"
	"syscall"
	"unsafe"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/tray"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
)

func interactiveDesktop() bool {
	station, _, _ := user32.NewProc("GetProcessWindowStation").Call()
	var flags struct {
		inherit, reserved int32
		flags             uint32
	}
	const uoiFlags = 1
	const wsfVisible = 1
	ok, _, _ := user32.NewProc("GetUserObjectInformationW").Call(
		station, uoiFlags, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), 0)
	return ok != 0 && flags.flags&wsfVisible != 0
}

func loadStartupConfig(ctx context.Context, path string) (config.Config, net.Listener, error) {
	c, err := config.Load(path)
	if !interactiveDesktop() {
		return c, nil, err
	}
	if err == nil {
		err = validateSetupConfig(c)
		if err == nil {
			return c, nil, nil
		}
	}
	return runSetup(ctx, path, err, openBrowser)
}

func openBrowser(address string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const sFalse = syscall.Errno(1)
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == sFalse {
		defer windows.CoUninitialize()
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(address), nil, nil, windows.SW_SHOWNORMAL)
}

func startDesktop(ctx context.Context, stop context.CancelFunc, address func() string) <-chan struct{} {
	done := make(chan struct{})
	if !interactiveDesktop() {
		close(done)
		return done
	}
	go func() {
		defer close(done)
		if err := tray.Run(ctx, "SPD Helper", hidePrivateConsole, func() {
			if err := openBrowser(address()); err != nil {
				tray.ShowError("无法打开默认浏览器。请访问 " + address() + "\n" + err.Error())
			}
		}, stop); err != nil {
			log.Printf("无法启动托盘: %v", err)
			tray.ShowError("无法启动托盘。请访问 " + address() + "\n" + err.Error())
		}
	}()
	return done
}

func hidePrivateConsole() {
	// Leave a terminal shared with the launching shell alone.
	var owner uint32
	count, _, _ := kernel32.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&owner)), 1)
	if count == 1 && owner == windows.GetCurrentProcessId() {
		hwnd, _, _ := kernel32.NewProc("GetConsoleWindow").Call()
		if hwnd != 0 {
			user32.NewProc("ShowWindow").Call(hwnd, windows.SW_HIDE)
		}
	}
}
