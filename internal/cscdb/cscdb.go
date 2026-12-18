// Package cscdb holds reference data about Samsung CSC (sales) codes and the
// confidence with which the tool knows a given code is present on a device.
//
// Nothing here is treated as proof that a code is bundled in a *specific*
// phone's firmware. The curated list is informational only; the authoritative
// source is the device's own sales_code_list.dat (read via adb), parsed below.
package cscdb

import (
	"bufio"
	"regexp"
	"sort"
	"strings"
)

// Confidence describes how reliable a CSC-availability claim is.
type Confidence int

const (
	// Unknown means we have no basis to claim the code is available.
	Unknown Confidence = iota
	// Curated means the code appears in this tool's static reference list for
	// the model family. Informational only — NOT proof it is in the device's
	// bundle.
	Curated
	// DeviceVerified means the code was read from the device's own
	// sales_code_list.dat. This is the only level the change flow accepts.
	DeviceVerified
)

func (c Confidence) String() string {
	switch c {
	case DeviceVerified:
		return "подтверждено устройством"
	case Curated:
		return "справочный список (не подтверждено устройством)"
	default:
		return "неизвестно"
	}
}

var cscPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// ValidCode reports whether s looks like a CSC (exactly three uppercase ASCII
// letters).
func ValidCode(s string) bool { return cscPattern.MatchString(s) }

// Entry is one known CSC with human-readable context.
type Entry struct {
	Code          string
	Country       string
	CallRecording bool // native call recording available under this CSC
	SamsungPay    bool
	Note          string
}

// callRecCSCs is a curated reference of CSC codes commonly reported to enable
// native call recording on international OXM-group Galaxy S23 (SM-S918B)
// firmware. Sources: public XDA/Samsung-community multi-CSC listings. This is a
// hint for the UI, not a compatibility guarantee for any specific firmware.
var callRecCSCs = []Entry{
	{"INS", "Индия", true, true, "call rec + Caller ID + Samsung Pay"},
	{"XXV", "Вьетнам", true, true, "call rec + Samsung Pay"},
	{"THL", "Таиланд", true, false, "call rec + Caller ID, возможны проблемы с VoLTE"},
	{"SEK", "Украина", true, false, "только call rec"},
	{"ILO", "Израиль", true, false, "call rec + Caller ID"},
	{"EGY", "Египет", true, false, "только call rec"},
	{"SLK", "Шри-Ланка", true, false, "только call rec"},
	{"BNG", "Бангладеш", true, false, "только call rec"},
	{"NPL", "Непал", true, false, "только call rec"},
	{"TUN", "Тунис", true, false, "только call rec"},
	{"LYS", "Ливия", true, false, "только call rec"},
}

var byCode = func() map[string]Entry {
	m := make(map[string]Entry, len(callRecCSCs))
	for _, e := range callRecCSCs {
		m[e.Code] = e
	}
	return m
}()

// Lookup returns reference info for a code, if known.
func Lookup(code string) (Entry, bool) {
	e, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]
	return e, ok
}

// CallRecordingCandidates returns the curated call-recording CSCs.
func CallRecordingCandidates() []Entry {
	out := make([]Entry, len(callRecCSCs))
	copy(out, callRecCSCs)
	return out
}

// EnablesCallRecording reports whether a code is, per the curated reference,
// associated with native call recording. Unknown codes return false.
func EnablesCallRecording(code string) bool {
	e, ok := Lookup(code)
	return ok && e.CallRecording
}

// ParseSalesCodeList extracts CSC codes from the raw contents of a Samsung
// sales_code_list.dat file. Lines look like "single/INS", "multi/XXV", or a
// bare "INS"; blanks and non-CSC tokens are ignored. The result is sorted and
// de-duplicated.
func ParseSalesCodeList(raw string) []string {
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "single/")
		line = strings.TrimPrefix(line, "multi/")
		line = strings.ToUpper(line)
		if ValidCode(line) && !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	sort.Strings(out)
	return out
}
