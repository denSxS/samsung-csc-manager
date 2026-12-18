// Package device turns raw AT responses into device facts and performs the CSC
// change and verification as a strict, step-checked sequence.
package device

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/local/samsung-csc-manager/internal/atproto"
)

// Info is the non-sensitive device identity read read-only via AT+DEVCONINFO.
type Info struct {
	Model     string            // e.g. SM-S918B
	ActiveCSC string            // active sales code, e.g. ACR
	SWVer     string            // firmware/build, e.g. S918BXXS8EYJ3
	IMEI      string            // present in the response; never logged or shown in full
	Fields    map[string]string // all parsed DEVCONINFO fields
}

// MaskedIMEI returns the IMEI with all but the last 4 digits hidden, for
// diagnostics that must not expose the full identifier.
func (i Info) MaskedIMEI() string {
	if len(i.IMEI) < 4 {
		if i.IMEI == "" {
			return ""
		}
		return "****"
	}
	return strings.Repeat("*", len(i.IMEI)-4) + i.IMEI[len(i.IMEI)-4:]
}

var fieldPattern = regexp.MustCompile(`([A-Z0-9_]+)\(([^)]*)\)`)

// ParseDevconinfo parses an AT+DEVCONINFO response.
func ParseDevconinfo(resp atproto.Response) (Info, error) {
	info := Info{Fields: map[string]string{}}
	matches := fieldPattern.FindAllStringSubmatch(resp.Raw, -1)
	if len(matches) == 0 {
		return info, fmt.Errorf("no DEVCONINFO fields found in response: %q", resp.Text())
	}
	for _, m := range matches {
		info.Fields[m[1]] = strings.TrimSpace(m[2])
	}
	info.Model = first(info.Fields, "MN", "MODEL", "MODEL_NAME")
	info.ActiveCSC = first(info.Fields, "PRD", "SALESCODE", "CSC")
	info.SWVer = first(info.Fields, "VER", "SW_VER", "SWVER")
	info.IMEI = first(info.Fields, "IMEI", "IMEI1")
	if info.Model == "" && info.ActiveCSC == "" {
		return info, fmt.Errorf("DEVCONINFO parsed but neither model nor CSC present: %q", resp.Text())
	}
	return info, nil
}

func first(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	return ""
}

// TargetModelFamily is the model this tool was designed and researched for.
const TargetModelFamily = "SM-S918"

// ModelMatchesTarget reports whether the detected model is in the researched
// family (SM-S918x: Galaxy S23 Ultra). Used to warn — not to hard-block, since
// the AT interface is shared across models — but the UI surfaces the mismatch.
func ModelMatchesTarget(model string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(model)), TargetModelFamily)
}
