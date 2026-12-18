// Package transport isolates the serial-port dependency behind a small
// interface so the protocol and device layers can be tested with a simulator
// and never import the real serial library directly.
package transport

import (
	"fmt"
	"time"

	"go.bug.st/serial"
)

// SamsungVID is the USB Vendor ID used by Samsung mobile devices.
const SamsungVID = "04E8"

// Port is the minimal serial interface the AT client needs. It is satisfied by
// both the real serial port and the test simulator.
type Port interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetReadTimeout(d time.Duration) error
	Close() error
}

// PortInfo describes a discovered serial port.
type PortInfo struct {
	Name      string
	IsUSB     bool
	VID       string
	PID       string
	Product   string
	Serial    string
	IsSamsung bool
}

// String renders a port for the UI/log.
func (p PortInfo) String() string {
	tag := ""
	if p.IsSamsung {
		tag = " [Samsung]"
	}
	if p.Product != "" {
		return fmt.Sprintf("%s (%s, VID %s PID %s)%s", p.Name, p.Product, p.VID, p.PID, tag)
	}
	if p.IsUSB {
		return fmt.Sprintf("%s (USB VID %s PID %s)%s", p.Name, p.VID, p.PID, tag)
	}
	return p.Name + tag
}

// Enumerator lists serial ports. Swappable for tests.
type Enumerator func() ([]PortInfo, error)

// ListPorts returns all serial ports with USB details, flagging Samsung ones.
// The actual enumeration is platform-specific (see enumerate_windows.go and
// enumerate_other.go): on Windows the Samsung diagnostic interface is a
// Modem-class device, not a "Ports" device, so a Ports-only scan would miss it.
func ListPorts() ([]PortInfo, error) { return listPorts() }

// DetectSamsung returns the first Samsung serial/modem port, or an error with
// guidance if none is present.
func DetectSamsung(list Enumerator) (PortInfo, error) {
	if list == nil {
		list = ListPorts
	}
	ports, err := list()
	if err != nil {
		return PortInfo{}, err
	}
	for _, p := range ports {
		if p.IsSamsung {
			return p, nil
		}
	}
	return PortInfo{}, fmt.Errorf("COM-порт модема Samsung не найден (USB VID %s). "+
		"На этом устройстве диагностический AT-интерфейс обычно относится к классу «Модемы», "+
		"а не «Порты». Проверьте: (1) установлен официальный драйвер Samsung Android USB "+
		"(developer.samsung.com/android-usb-driver); (2) в «Диспетчере устройств» в разделе "+
		"«Модемы» есть «SAMSUNG Mobile USB Modem» с назначенным портом COMx. Если устройство "+
		"Samsung видно, но COM-порт к нему не привязан, значит серийный AT-интерфейс системой "+
		"не выставлен, и смена CSC этим методом недоступна", SamsungVID)
}

// Open opens a real serial port at the Samsung modem settings (115200 8N1) and
// asserts DTR/RTS, which some modem interfaces require before they answer.
func Open(name string) (Port, error) {
	mode := &serial.Mode{
		BaudRate: 115200,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}
	p, err := serial.Open(name, mode)
	if err != nil {
		return nil, fmt.Errorf("open serial port %s: %w", name, err)
	}
	if err := p.SetReadTimeout(500 * time.Millisecond); err != nil {
		p.Close()
		return nil, fmt.Errorf("set read timeout on %s: %w", name, err)
	}
	_ = p.SetDTR(true)
	_ = p.SetRTS(true)
	return &realPort{p}, nil
}

// realPort adapts serial.Port to our Port interface (the signatures already
// match; this keeps the import local to this file).
type realPort struct{ serial.Port }

func (r *realPort) SetReadTimeout(d time.Duration) error { return r.Port.SetReadTimeout(d) }
