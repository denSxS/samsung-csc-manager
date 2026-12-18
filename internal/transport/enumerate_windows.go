//go:build windows

package transport

import (
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// listPorts (Windows) enumerates every present device across all setup classes
// and keeps the ones that expose a COM port. This matters because the Samsung
// diagnostic AT interface is usually a Modem-class device (GUID_DEVCLASS_MODEM)
// whose COM port lives under the registry value "AttachedTo", while ordinary
// serial devices (GUID_DEVCLASS_PORTS) use "PortName". A Ports-only scan, like
// the serial library's enumerator, misses the Samsung modem entirely.
//
// A device is flagged Samsung when its hardware IDs contain "VID_04E8".
func listPorts() ([]PortInfo, error) {
	devInfo, err := windows.SetupDiGetClassDevsEx(nil, "", 0,
		windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, windows.DevInfo(0), "")
	if err != nil {
		return nil, fmt.Errorf("SetupDiGetClassDevsEx: %w", err)
	}
	defer devInfo.Close()

	var out []PortInfo
	for i := 0; ; i++ {
		did, err := devInfo.EnumDeviceInfo(i)
		if err != nil {
			break // ERROR_NO_MORE_ITEMS
		}
		com := devRegPort(devInfo, did)
		if com == "" {
			continue // not a COM-exposing device
		}
		vid, pid, samsung := vidPID(devStrings(devInfo, did, windows.SPDRP_HARDWAREID))
		product := devString(devInfo, did, windows.SPDRP_FRIENDLYNAME)
		out = append(out, PortInfo{
			Name:      com,
			IsUSB:     vid != "",
			VID:       vid,
			PID:       pid,
			Product:   product,
			IsSamsung: samsung,
		})
	}
	return out, nil
}

// devRegPort reads the COM port name from a device's hardware registry key,
// trying the ports value first and the modem value second.
func devRegPort(di windows.DevInfo, did *windows.DevInfoData) string {
	h, err := di.OpenDevRegKey(did, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	k := registry.Key(h)
	defer k.Close()
	for _, name := range []string{"PortName", "AttachedTo"} {
		if v, _, err := k.GetStringValue(name); err == nil {
			if v = strings.TrimSpace(v); strings.HasPrefix(strings.ToUpper(v), "COM") {
				return v
			}
		}
	}
	return ""
}

func devStrings(di windows.DevInfo, did *windows.DevInfoData, prop windows.SPDRP) []string {
	v, err := di.DeviceRegistryProperty(did, prop)
	if err != nil {
		return nil
	}
	switch t := v.(type) {
	case []string:
		return t
	case string:
		return []string{t}
	default:
		return nil
	}
}

func devString(di windows.DevInfo, did *windows.DevInfoData, prop windows.SPDRP) string {
	if s := devStrings(di, did, prop); len(s) > 0 {
		return s[0]
	}
	return ""
}

var reVID = regexp.MustCompile(`VID_([0-9A-Fa-f]{4})`)
var rePID = regexp.MustCompile(`PID_([0-9A-Fa-f]{4})`)

// vidPID extracts VID/PID from a set of hardware IDs and reports whether the
// vendor is Samsung.
func vidPID(ids []string) (vid, pid string, samsung bool) {
	for _, id := range ids {
		if m := reVID.FindStringSubmatch(id); m != nil && vid == "" {
			vid = strings.ToUpper(m[1])
		}
		if m := rePID.FindStringSubmatch(id); m != nil && pid == "" {
			pid = strings.ToUpper(m[1])
		}
	}
	return vid, pid, vid == SamsungVID
}
