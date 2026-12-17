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
)

type physicalMonitor struct {
	hPhysicalMonitor uintptr
	description      [128]uint16
}

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	dxva2  = syscall.NewLazyDLL("dxva2.dll")

	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetLastInputInfo    = user32.NewProc("GetLastInputInfo")

	procGetNumberOfPhysicalMonitors = dxva2.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	procGetPhysicalMonitors         = dxva2.NewProc("GetPhysicalMonitorsFromHMONITOR")
	procSetVCPFeature               = dxva2.NewProc("SetVCPFeature")
	procDestroyPhysicalMonitors     = dxva2.NewProc("DestroyPhysicalMonitors")

	targetPowerMode uintptr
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

	for i := uint32(0); i < count; i++ {
		procSetVCPFeature.Call(
			monitors[i].hPhysicalMonitor,
			vcpPowerMode,
			targetPowerMode,
		)
	}

	procDestroyPhysicalMonitors.Call(
		uintptr(count),
		uintptr(unsafe.Pointer(&monitors[0])),
	)
	return 1
}

// DisplayMonitor switches all DDC/CI-capable monitors off (false) or on (true).
func DisplayMonitor(on bool) {
	if on {
		targetPowerMode = powerOn
	} else {
		exec.Command(`C:\Windows\System32\scrnsave.scr`, "/s").Start()
		targetPowerMode = powerStandby
	}
	cb := syscall.NewCallback(monitorEnumProc)
	procEnumDisplayMonitors.Call(0, 0, cb, 0)
}

// DisplayMonitorSleep turns the monitors off and polls until any key or mouse input wakes them.
func DisplayMonitorSleep() {
	// Give mouse/key release time to finish before recording baseline input
	time.Sleep(500 * time.Millisecond)

	DisplayMonitor(false)
	baseline := getLastInputTime()

	for {
		time.Sleep(time.Second)
		if getLastInputTime() != baseline {
			DisplayMonitor(true)
			break
		}
	}
}

// put computer in lowpower sleep mode
func ComputerSleep() {
	user32 := syscall.NewLazyDLL("user32.dll")
	sendMessage := user32.NewProc("SendMessageW")

	// HWND_BROADCAST = 0xFFFF, WM_SYSCOMMAND = 0x0112, SC_MONITORPOWER = 0xF170, PowerOff = 2
	sendMessage.Call(0xFFFF, 0x0112, 0xF170, 2)
}
