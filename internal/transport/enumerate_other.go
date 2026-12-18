//go:build !windows

package transport

import (
	"fmt"
	"strings"

	"go.bug.st/serial/enumerator"
)

// listPorts (non-Windows) uses the serial library's detailed enumerator, which
// covers the standard serial-port class. This path exists mainly so the project
// builds and the logic tests run on Linux/macOS; the real target is Windows.
func listPorts() ([]PortInfo, error) {
	details, err := enumerator.GetDetailedPortsList()
	if err != nil {
		return nil, fmt.Errorf("enumerate serial ports: %w", err)
	}
	out := make([]PortInfo, 0, len(details))
	for _, d := range details {
		pi := PortInfo{Name: d.Name, IsUSB: d.IsUSB, Product: d.Product, Serial: d.SerialNumber}
		if d.IsUSB {
			pi.VID = strings.ToUpper(d.VID)
			pi.PID = strings.ToUpper(d.PID)
			pi.IsSamsung = pi.VID == SamsungVID
		}
		out = append(out, pi)
	}
	return out, nil
}
