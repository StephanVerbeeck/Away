package main

import (
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

const (
	vcpPowerMode = 0xD6
	powerOn      = 0x01
	powerStandby = 0x04 // Try 0x02 if 0x04 prevents software wake on the NOMAD

	cchDeviceName = 32
	cchFormName   = 32

	dmPosition   = 0x00000020
	dmPelsWidth  = 0x00080000
	dmPelsHeight = 0x00100000

	cdsUpdateRegistry   = 0x00000001
	cdsNoReset          = 0x10000000
	enumCurrentSettings = 0xFFFFFFFF
)

type physicalMonitor struct {
	hPhysicalMonitor uintptr
	description      [128]uint16
}

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

type monitorInfoExW struct {
	cbSize    uint32
	rcMonitor [4]int32
	rcWork    [4]int32
	dwFlags   uint32
	szDevice  [cchDeviceName]uint16
}

// DEVMODEW layout matching Windows Win32 API (wingdi.h)
type devModeW struct {
	dmDeviceName         [cchDeviceName]uint16
	dmSpecVersion        uint16
	dmDriverVersion      uint16
	dmSize               uint16
	dmDriverExtra        uint16
	dmFields             uint32
	dmPositionX          int32
	dmPositionY          int32
	dmDisplayOrientation uint32
	dmDisplayFixedOutput uint32
	dmColor              int16
	dmDuplex             int16
	dmYResolution        int16
	dmTTOption           int16
	dmCollate            int16
	dmFormName           [cchFormName]uint16
	dmLogPixels          uint16
	dmBitsPerPel         uint32
	dmPelsWidth          uint32
	dmPelsHeight         uint32
	dmDisplayFlags       uint32
	dmDisplayFrequency   uint32
	dmICMMethod          uint32
	dmICMIntent          uint32
	dmMediaType          uint32
	dmDitherType         uint32
	dmReserved1          uint32
	dmReserved2          uint32
	dmPanningWidth       uint32
	dmPanningHeight      uint32
}

type detachedDisplay struct {
	deviceName [cchDeviceName]uint16
	savedMode  devModeW
}

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	dxva2  = syscall.NewLazyDLL("dxva2.dll")

	procSendMessage              = user32.NewProc("SendMessageW")
	procEnumDisplayMonitors      = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procEnumDisplaySettingsW     = user32.NewProc("EnumDisplaySettingsW")
	procChangeDisplaySettingsExW = user32.NewProc("ChangeDisplaySettingsExW")
	procGetLastInputInfo         = user32.NewProc("GetLastInputInfo")

	procGetNumberOfPhysicalMonitors = dxva2.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	procGetPhysicalMonitors         = dxva2.NewProc("GetPhysicalMonitorsFromHMONITOR")
	procSetVCPFeature               = dxva2.NewProc("SetVCPFeature")
	procDestroyPhysicalMonitors     = dxva2.NewProc("DestroyPhysicalMonitors")

	targetPowerMode  uintptr
	detachedDisplays []detachedDisplay
)

func getLastInputTime() uint32 {
	var info lastInputInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info)))
	return info.dwTime
}

func monitorEnumProc(hMonitor, hdcMonitor, lprcMonitor, dwData uintptr) uintptr {
	var count uint32
	ret, _, _ := procGetNumberOfPhysicalMonitors.Call(
		hMonitor,
		uintptr(unsafe.Pointer(&count)),
	)
	if ret == 0 || count == 0 {
		return 1
	}

	monitors := make([]physicalMonitor, count)
	ret, _, _ = procGetPhysicalMonitors.Call(
		hMonitor,
		uintptr(count),
		uintptr(unsafe.Pointer(&monitors[0])),
	)
	if ret == 0 {
		return 1
	}

	ddcOK := false
	for i := uint32(0); i < count; i++ {
		r, _, _ := procSetVCPFeature.Call(
			monitors[i].hPhysicalMonitor,
			vcpPowerMode,
			targetPowerMode,
		)
		if r != 0 {
			ddcOK = true
		}
	}

	procDestroyPhysicalMonitors.Call(
		uintptr(count),
		uintptr(unsafe.Pointer(&monitors[0])),
	)

	// When turning off: if DDC/CI failed (like on the Philips TV), detach the display to drop HDMI
	if targetPowerMode == powerStandby && !ddcOK {
		var mi monitorInfoExW
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		r, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
		if r != 0 {
			var dm devModeW
			dm.dmSize = uint16(unsafe.Sizeof(dm))
			r, _, _ = procEnumDisplaySettingsW.Call(
				uintptr(unsafe.Pointer(&mi.szDevice[0])),
				enumCurrentSettings,
				uintptr(unsafe.Pointer(&dm)),
			)
			if r != 0 {
				detachedDisplays = append(detachedDisplays, detachedDisplay{
					deviceName: mi.szDevice,
					savedMode:  dm,
				})
			}
		}
	}

	return 1
}

func applyDisplayDetach() {
	if len(detachedDisplays) == 0 {
		return
	}
	for i := range detachedDisplays {
		var offMode devModeW
		offMode.dmSize = uint16(unsafe.Sizeof(offMode))
		offMode.dmFields = dmPosition | dmPelsWidth | dmPelsHeight
		offMode.dmPositionX = detachedDisplays[i].savedMode.dmPositionX
		offMode.dmPositionY = detachedDisplays[i].savedMode.dmPositionY
		offMode.dmPelsWidth = 0
		offMode.dmPelsHeight = 0

		procChangeDisplaySettingsExW.Call(
			uintptr(unsafe.Pointer(&detachedDisplays[i].deviceName[0])),
			uintptr(unsafe.Pointer(&offMode)),
			0,
			cdsUpdateRegistry|cdsNoReset,
			0,
		)
	}
	// Commit all display changes at once
	procChangeDisplaySettingsExW.Call(0, 0, 0, 0, 0)
}

func applyDisplayReattach() {
	if len(detachedDisplays) == 0 {
		return
	}
	for i := range detachedDisplays {
		dm := detachedDisplays[i].savedMode
		dm.dmSize = uint16(unsafe.Sizeof(dm))
		dm.dmFields |= dmPosition | dmPelsWidth | dmPelsHeight

		procChangeDisplaySettingsExW.Call(
			uintptr(unsafe.Pointer(&detachedDisplays[i].deviceName[0])),
			uintptr(unsafe.Pointer(&dm)),
			0,
			cdsUpdateRegistry|cdsNoReset,
			0,
		)
	}
	// Commit all display changes at once
	procChangeDisplaySettingsExW.Call(0, 0, 0, 0, 0)
	detachedDisplays = nil
}

// DisplayMonitor switches all DDC/CI-capable monitors off (false) or on (true),
// and detaches/re-attaches non-DDC/CI displays (like the Philips 4K TV) to drop HDMI signal.
func DisplayMonitor(on bool) {
	if on {
		applyDisplayReattach()
		targetPowerMode = powerOn
		cb := syscall.NewCallback(monitorEnumProc)
		procEnumDisplayMonitors.Call(0, 0, cb, 0)
	} else {
		detachedDisplays = nil
		targetPowerMode = powerStandby
		cb := syscall.NewCallback(monitorEnumProc)
		procEnumDisplayMonitors.Call(0, 0, cb, 0)
		applyDisplayDetach()
		exec.Command(`C:\Windows\System32\scrnsave.scr`, "/s").Start()
	}
}

// DisplayMonitorSleep turns the monitors off and polls until any key or mouse input wakes them.
// If sleepMinutes > 0, ComputerSleep is called after that many minutes unless input occurs first.
func DisplayMonitorSleep(sleepMinutes int) {
	var sleepTimeout time.Duration
	if sleepMinutes > 0 {
		sleepTimeout = time.Duration(sleepMinutes) * time.Minute
	}

	DisplayMonitor(false)
	baseline := getLastInputTime()
	startTime := time.Now()

	for {
		time.Sleep(time.Second)
		if getLastInputTime() != baseline {
			DisplayMonitor(true)
			break
		}
		if sleepTimeout > 0 && time.Since(startTime) >= sleepTimeout {
			sleepTimeout = 0
			DisplayMonitor(true) // needs to be in original configuration because sleep mode will otherwise make this (the disabled monitors) permanent
			time.Sleep(time.Second)
			ComputerSleep()
		}
	}
}

// put computer in lowpower sleep mode
func ComputerSleep() {
	// HWND_BROADCAST = 0xFFFF, WM_SYSCOMMAND = 0x0112, SC_MONITORPOWER = 0xF170, PowerOff = 2
	procSendMessage.Call(0xFFFF, 0x0112, 0xF170, 2)
}
