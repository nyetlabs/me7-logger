//go:build windows

package kwp

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	opTactrixGUID = "{6d1781b7-c987-4f6c-8d4f-1efc098bea67}"
	opWinUSBGUID  = "{dee824ef-729b-4a0e-9c14-b7117d33a817}"
	opUSBDevGUID  = "{A5DCBF10-6530-11D2-901F-00C04FB951ED}"
	pipeTimeout   = 3
)

func listOpenPortNodes() []USBDevice {
	var extra []USBDevice
	seen := map[string]bool{}
	for _, guidStr := range []string{opTactrixGUID, opWinUSBGUID, opUSBDevGUID} {
		guid, err := windows.GUIDFromString(guidStr)
		if err != nil {
			continue
		}
		paths, err := windows.CM_Get_Device_Interface_List("", &guid, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
		if err != nil {
			continue
		}
		for _, path := range paths {
			up := strings.ToUpper(path)
			if !strings.Contains(up, "VID_0403") || !(strings.Contains(up, "PID_CC4D") || strings.Contains(up, "PID_CC4C")) {
				continue
			}
			if !seen[up] {
				seen[up] = true
				storage := strings.Contains(up, "PID_CC4C")
				desc := "OpenPort 2.0"
				if storage {
					desc = "OpenPort 2.0 (remove the microSD card)"
				}
				extra = append(extra, USBDevice{Type: "OpenPort", Name: path, Description: desc, Serial: serialFromIface(path), Storage: storage})
			}
		}
	}
	return collapseOpenPort(extra)
}

func serialFromIface(path string) string {
	parts := strings.Split(path, "#")
	if len(parts) >= 3 {
		return parts[2]
	}
	return ""
}

func openOpenPortIO(name string) (opIO, error) {
	if openPortSerialName(name) {
		return openOpenPortSerial(name)
	}
	return openWinOpenPort(name)
}

type winOpenPort struct {
	h       windows.Handle
	usb     uintptr
	data    uintptr
	inPipe  byte
	outPipe byte
	timeout time.Duration
	mu      sync.Mutex
}

func openWinOpenPort(name string) (opIO, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", name, err)
	}
	p := &winOpenPort{h: h, timeout: 50 * time.Millisecond}
	if err := p.initUSB(); err != nil {
		_ = p.Close()
		return nil, err
	}
	return p, nil
}

func (p *winOpenPort) initUSB() error {
	usb, err := winusbInit(p.h)
	if err != nil {
		return nil
	}
	data, inPipe, outPipe := usb, byte(0), byte(0)
	inPipe, outPipe = winusbBulk(usb)
	if inPipe == 0 || outPipe == 0 {
		for i := byte(0); i < 4; i++ {
			assoc, err := winusbAssoc(usb, i)
			if err != nil {
				break
			}
			if in, out := winusbBulk(assoc); in != 0 && out != 0 {
				data, inPipe, outPipe = assoc, in, out
				break
			}
			winusbFree(assoc)
		}
	}
	if inPipe == 0 || outPipe == 0 {
		winusbFree(usb)
		return fmt.Errorf("WinUSB bulk pipes were not found")
	}
	winusbLineState(usb)
	p.usb, p.data, p.inPipe, p.outPipe = usb, data, inPipe, outPipe
	p.setPipeTimeout(50, 1000)
	return nil
}

func (p *winOpenPort) SetReadTimeout(d time.Duration) error {
	p.mu.Lock()
	p.timeout = d
	p.mu.Unlock()
	if p.data != 0 {
		p.setPipeTimeout(uint32(ms(d)), 1000)
	}
	return nil
}

func (p *winOpenPort) setPipeTimeout(in, out uint32) {
	if in < 1 {
		in = 1
	}
	winusbPipeTimeout(p.data, p.inPipe, in)
	winusbPipeTimeout(p.data, p.outPipe, out)
}

func (p *winOpenPort) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	p.mu.Lock()
	wait := p.timeout
	p.mu.Unlock()
	if p.data != 0 {
		n, err := winusbRead(p.data, p.inPipe, b)
		if err != nil && winusbTimeout(err) {
			return 0, nil
		}
		return n, err
	}
	return p.fileIO(b, wait, false)
}

func (p *winOpenPort) Write(b []byte) (int, error) {
	if p.data != 0 {
		n, err := winusbWrite(p.data, p.outPipe, b)
		if err != nil {
			return n, err
		}
		if n != len(b) {
			return n, fmt.Errorf("WinUSB write %d/%d", n, len(b))
		}
		return n, nil
	}
	return p.fileIO(b, time.Second, true)
}

func (p *winOpenPort) fileIO(b []byte, wait time.Duration, write bool) (int, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	ov := windows.Overlapped{HEvent: ev}
	var n uint32
	if write {
		err = windows.WriteFile(p.h, b, &n, &ov)
	} else {
		err = windows.ReadFile(p.h, b, &n, &ov)
	}
	if err == windows.ERROR_IO_PENDING {
		s, werr := windows.WaitForSingleObject(ev, uint32(ms(wait)))
		if werr != nil {
			_ = windows.CancelIo(p.h)
			_ = windows.GetOverlappedResult(p.h, &ov, &n, true)
			return 0, werr
		}
		if s != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIo(p.h)
			_ = windows.GetOverlappedResult(p.h, &ov, &n, true)
			if write {
				return int(n), fmt.Errorf("OpenPort write timed out")
			}
			return int(n), nil
		}
		err = windows.GetOverlappedResult(p.h, &ov, &n, false)
	}
	if err != nil {
		if !write && winusbTimeout(err) {
			return 0, nil
		}
		return int(n), err
	}
	if write && int(n) != len(b) {
		return int(n), fmt.Errorf("OpenPort write %d/%d", n, len(b))
	}
	return int(n), nil
}

func (p *winOpenPort) Close() error {
	if p.data != 0 && p.data != p.usb {
		winusbFree(p.data)
	}
	if p.usb != 0 {
		winusbFree(p.usb)
	}
	if p.h != 0 && p.h != windows.InvalidHandle {
		err := windows.CloseHandle(p.h)
		p.h = 0
		return err
	}
	return nil
}

func ms(d time.Duration) int {
	n := int(d / time.Millisecond)
	if n < 1 {
		return 1
	}
	return n
}

func winusbTimeout(err error) bool {
	return err == windows.ERROR_SEM_TIMEOUT || err == windows.ERROR_TIMEOUT
}

var (
	winusbDLL            = windows.NewLazySystemDLL("winusb.dll")
	procWinusbInit       = winusbDLL.NewProc("WinUsb_Initialize")
	procWinusbFree       = winusbDLL.NewProc("WinUsb_Free")
	procWinusbAssoc      = winusbDLL.NewProc("WinUsb_GetAssociatedInterface")
	procWinusbQueryIface = winusbDLL.NewProc("WinUsb_QueryInterfaceSettings")
	procWinusbQueryPipe  = winusbDLL.NewProc("WinUsb_QueryPipe")
	procWinusbRead       = winusbDLL.NewProc("WinUsb_ReadPipe")
	procWinusbWrite      = winusbDLL.NewProc("WinUsb_WritePipe")
	procWinusbPolicy     = winusbDLL.NewProc("WinUsb_SetPipePolicy")
	procWinusbControl    = winusbDLL.NewProc("WinUsb_ControlTransfer")
)

func winusbInit(h windows.Handle) (uintptr, error) {
	var usb uintptr
	r, _, err := procWinusbInit.Call(uintptr(h), uintptr(unsafe.Pointer(&usb)))
	if r == 0 {
		return 0, err
	}
	return usb, nil
}

func winusbFree(usb uintptr) { procWinusbFree.Call(usb) }

func winusbAssoc(usb uintptr, i byte) (uintptr, error) {
	var assoc uintptr
	r, _, err := procWinusbAssoc.Call(usb, uintptr(i), uintptr(unsafe.Pointer(&assoc)))
	if r == 0 {
		return 0, err
	}
	return assoc, nil
}

type usbIfaceDesc struct {
	Len, Type, Num, Alt, NEp, Class, Sub, Proto, Iface byte
}

type winusbPipeInfo struct {
	Type      uint32
	ID        byte
	MaxPacket uint16
	Interval  byte
}

func winusbBulk(usb uintptr) (inPipe, outPipe byte) {
	var desc usbIfaceDesc
	r, _, _ := procWinusbQueryIface.Call(usb, 0, uintptr(unsafe.Pointer(&desc)))
	if r == 0 {
		return 0, 0
	}
	for i := byte(0); i < desc.NEp; i++ {
		var pipe winusbPipeInfo
		r, _, _ = procWinusbQueryPipe.Call(usb, 0, uintptr(i), uintptr(unsafe.Pointer(&pipe)))
		if r == 0 || pipe.Type != 2 {
			continue
		}
		if pipe.ID&0x80 != 0 {
			if inPipe == 0 {
				inPipe = pipe.ID
			}
		} else if outPipe == 0 {
			outPipe = pipe.ID
		}
	}
	return inPipe, outPipe
}

func winusbPipeTimeout(usb uintptr, pipe byte, ms uint32) {
	procWinusbPolicy.Call(usb, uintptr(pipe), pipeTimeout, 4, uintptr(unsafe.Pointer(&ms)))
}

func winusbRead(usb uintptr, pipe byte, b []byte) (int, error) {
	var n uint32
	r, _, err := procWinusbRead.Call(usb, uintptr(pipe), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)), 0)
	if r == 0 {
		return int(n), err
	}
	return int(n), nil
}

func winusbWrite(usb uintptr, pipe byte, b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	var n uint32
	r, _, err := procWinusbWrite.Call(usb, uintptr(pipe), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)), 0)
	if r == 0 {
		return int(n), err
	}
	return int(n), nil
}

func winusbLineState(usb uintptr) {
	setup := struct {
		RequestType byte
		Request     byte
		Value       uint16
		Index       uint16
		Length      uint16
	}{0x21, 0x22, 0x0003, 0, 0}
	var n uint32
	procWinusbControl.Call(usb, uintptr(unsafe.Pointer(&setup)), 0, 0, uintptr(unsafe.Pointer(&n)), 0)
}
