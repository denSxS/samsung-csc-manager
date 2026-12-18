// Package app is the GUI-independent orchestration layer. It exposes a small
// API that both the Windows GUI and the CLI call, so all logic is testable on
// any platform against the transport simulator.
package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/local/samsung-csc-manager/internal/atproto"
	"github.com/local/samsung-csc-manager/internal/cscdb"
	"github.com/local/samsung-csc-manager/internal/device"
	"github.com/local/samsung-csc-manager/internal/transport"
)

// Deps are injectable collaborators so tests can substitute the simulator and a
// fake adb. A zero Deps uses the real implementations.
type Deps struct {
	List    transport.Enumerator // defaults to transport.ListPorts
	Open    func(name string) (transport.Port, error)
	RunADB  cscdb.ADBRunner // defaults to real adb
	Timeout time.Duration   // per-command AT timeout; defaults to 6s
	Now     func() time.Time
}

func (d Deps) list() transport.Enumerator {
	if d.List != nil {
		return d.List
	}
	return transport.ListPorts
}
func (d Deps) open() func(string) (transport.Port, error) {
	if d.Open != nil {
		return d.Open
	}
	return transport.Open
}
func (d Deps) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return 6 * time.Second
}

// Controller holds no device connection of its own; each operation opens and
// closes a short-lived session. This keeps ports from leaking and avoids
// holding the modem interface open across user think-time.
type Controller struct {
	deps Deps
	log  atproto.Logger
}

// New builds a controller. log may be nil.
func New(deps Deps, log atproto.Logger) *Controller {
	if log == nil {
		log = func(string, string) {}
	}
	return &Controller{deps: deps, log: log}
}

// Candidate is a target CSC offered to the user, with the confidence that it is
// actually present on the device.
type Candidate struct {
	Code          string
	Country       string
	CallRecording bool
	Confidence    cscdb.Confidence
	Note          string
}

// Diagnosis is the read-only result shown before any change is considered.
type Diagnosis struct {
	Port            transport.PortInfo
	InterfaceOK     bool
	Info            device.Info
	ModelMatches    bool
	DeviceCSCList   []string // from adb, if available
	DeviceCSCError  string   // why the device list is unavailable, if so
	Candidates      []Candidate
	Warnings        []string
}

// FindPort detects the Samsung serial port.
func (c *Controller) FindPort() (transport.PortInfo, error) {
	return transport.DetectSamsung(c.deps.list())
}

// session opens an AT client on a named port.
func (c *Controller) session(name string) (*atproto.Client, error) {
	p, err := c.deps.open()(name)
	if err != nil {
		return nil, err
	}
	return atproto.New(name, p, c.deps.timeout(), c.log), nil
}

// Diagnose runs read-only checks: detect port, ping the interface, read
// DEVCONINFO, try to read the device CSC list via adb, and assemble the
// candidate list with confidence. It never sends an unlock or write command.
func (c *Controller) Diagnose(ctx context.Context, portName string) (Diagnosis, error) {
	var d Diagnosis

	if portName == "" {
		pi, err := c.FindPort()
		if err != nil {
			// No serial/modem port. Fall back to a read-only identity read over
			// adb so the user still sees device facts and a clear explanation,
			// instead of a dead end. Change stays blocked (InterfaceOK=false).
			return c.diagnoseViaADB(ctx, err)
		}
		d.Port = pi
		portName = pi.Name
	} else {
		// best-effort enrich with details
		if ports, err := c.deps.list()(); err == nil {
			for _, p := range ports {
				if p.Name == portName {
					d.Port = p
				}
			}
		}
		if d.Port.Name == "" {
			d.Port = transport.PortInfo{Name: portName}
		}
	}

	cl, err := c.session(portName)
	if err != nil {
		return d, err
	}
	defer cl.Close()

	chg := device.NewChanger(cl)

	ok, err := chg.Ping()
	if err != nil {
		return d, fmt.Errorf("the serial interface did not respond to AT: %w", err)
	}
	d.InterfaceOK = ok

	info, _, err := chg.ReadInfo()
	if err != nil {
		return d, fmt.Errorf("could not read device info (AT+DEVCONINFO): %w", err)
	}
	d.Info = info
	d.ModelMatches = device.ModelMatchesTarget(info.Model)
	if !d.ModelMatches && info.Model != "" {
		d.Warnings = append(d.Warnings, fmt.Sprintf(
			"Обнаруженная модель %q не входит в исследованное семейство %sx. "+
				"AT-интерфейс общий, но поведение на этой модели не проверялось.",
			info.Model, device.TargetModelFamily))
	}

	// Authoritative CSC list via adb (optional).
	actx, cancel := context.WithTimeout(ctx, cscdb.DefaultADBTimeout)
	defer cancel()
	list, aerr := cscdb.DeviceCSCs(actx, c.deps.RunADB)
	if aerr != nil {
		d.DeviceCSCError = aerr.Error()
	} else {
		d.DeviceCSCList = list
	}

	d.Candidates = c.buildCandidates(info.ActiveCSC, list)
	if len(d.DeviceCSCList) == 0 {
		d.Warnings = append(d.Warnings,
			"Список CSC не получен с устройства (нужен adb с включённой отладкой по USB). "+
				"Без него смена CSC заблокирована: инструмент не может доказать, что целевой код входит в прошивку.")
	}
	return d, nil
}

// diagnoseViaADB builds a read-only Diagnosis from adb alone when no serial
// port is available. InterfaceOK is false, so Preflight keeps any change
// blocked. portErr explains why the serial port was not found.
func (c *Controller) diagnoseViaADB(ctx context.Context, portErr error) (Diagnosis, error) {
	var d Diagnosis
	d.InterfaceOK = false

	actx, cancel := context.WithTimeout(ctx, cscdb.DefaultADBTimeout)
	defer cancel()

	id, ierr := cscdb.DeviceIdentity(actx, c.deps.RunADB)
	if ierr != nil {
		// Neither serial nor adb worked: report the original port error, with
		// the adb reason appended.
		return d, fmt.Errorf("%w\n\nADB тоже недоступен: %v", portErr, ierr)
	}

	d.Info = device.Info{
		Model:     id.Model,
		ActiveCSC: id.SalesCode,
		SWVer:     id.PDA,
		Fields:    map[string]string{"source": "adb", "manufacturer": id.Manufacturer, "android": id.AndroidRelease},
	}
	d.ModelMatches = device.ModelMatchesTarget(id.Model)
	d.Warnings = append(d.Warnings,
		"Серийный AT-порт не найден, поэтому данные прочитаны через adb (только чтение). "+
			"Смена CSC этим инструментом недоступна без модемного COM-порта.")
	d.Warnings = append(d.Warnings, portErr.Error())

	// Try the verified CSC list anyway; it is informative even without a port.
	list, aerr := cscdb.DeviceCSCs(actx, c.deps.RunADB)
	if aerr != nil {
		d.DeviceCSCError = aerr.Error()
	} else {
		d.DeviceCSCList = list
	}
	d.Candidates = c.buildCandidates(id.SalesCode, list)
	return d, nil
}

// buildCandidates merges the device-verified list with the curated
// call-recording reference, de-duplicates, and assigns confidence.
func (c *Controller) buildCandidates(active string, deviceList []string) []Candidate {
	verified := map[string]bool{}
	for _, code := range deviceList {
		verified[strings.ToUpper(code)] = true
	}
	seen := map[string]bool{}
	var out []Candidate

	add := func(code string, conf cscdb.Confidence) {
		code = strings.ToUpper(strings.TrimSpace(code))
		if code == "" || seen[code] || strings.EqualFold(code, active) {
			return
		}
		seen[code] = true
		cand := Candidate{Code: code, Confidence: conf}
		if e, ok := cscdb.Lookup(code); ok {
			cand.Country = e.Country
			cand.CallRecording = e.CallRecording
			cand.Note = e.Note
		}
		out = append(out, cand)
	}

	// Prefer device-verified entries, but only surface the ones that are
	// interesting for the user's goal (call recording) plus any verified code
	// that the curated DB knows about.
	for _, e := range cscdb.CallRecordingCandidates() {
		if verified[e.Code] {
			add(e.Code, cscdb.DeviceVerified)
		}
	}
	// Remaining curated call-rec codes that are NOT device-verified: shown as
	// informational (and the change flow will refuse them).
	for _, e := range cscdb.CallRecordingCandidates() {
		if !verified[e.Code] {
			add(e.Code, cscdb.Curated)
		}
	}
	// sort: device-verified first, then by code
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// PreflightError explains why a change is not allowed. A nil error means the
// change may proceed.
type PreflightError struct{ Reason string }

func (e *PreflightError) Error() string { return e.Reason }

// Preflight is the fail-closed gate. A change to target is allowed only when:
//   - target is a syntactically valid CSC, and
//   - the device-verified list was obtained AND contains target.
//
// Curated-only knowledge is never sufficient. The active CSC cannot be the
// target.
func Preflight(d Diagnosis, target string) error {
	target = strings.ToUpper(strings.TrimSpace(target))
	if !cscdb.ValidCode(target) {
		return &PreflightError{"Целевой CSC должен состоять из трёх заглавных латинских букв."}
	}
	if !d.InterfaceOK || d.Port.Name == "" {
		return &PreflightError{"Сервисный AT-интерфейс недоступен (нет модемного COM-порта). " +
			"Смена CSC невозможна. Установите драйвер Samsung USB и проверьте раздел «Модемы» в диспетчере устройств."}
	}
	if strings.EqualFold(target, d.Info.ActiveCSC) {
		return &PreflightError{"Целевой CSC совпадает с текущим активным — менять нечего."}
	}
	if len(d.DeviceCSCList) == 0 {
		return &PreflightError{"Список CSC не подтверждён устройством (нет adb). " +
			"Смена заблокирована: нельзя доказать, что код входит в прошивку."}
	}
	for _, code := range d.DeviceCSCList {
		if strings.EqualFold(code, target) {
			return nil // allowed
		}
	}
	return &PreflightError{fmt.Sprintf(
		"CSC %s отсутствует в подтверждённом списке прошивки устройства. "+
			"Смена на неподтверждённый код заблокирована.", target)}
}

// DryRun returns the exact commands a change would send, without any I/O.
func DryRun(target string, reboot bool) []string {
	return device.PlannedCommands(strings.ToUpper(strings.TrimSpace(target)), reboot)
}

// ChangeOutcome is the full result of an attempted change + verification.
type ChangeOutcome struct {
	Attempted     bool
	WriteAck      bool
	VerbUsed      string
	RebootAsked   bool
	Verified      bool   // post-reboot active CSC == target
	FinalCSC      string // active CSC read during verification
	NeedsReboot   bool   // caller should prompt a manual reboot before Verify
	Message       string
}

// Change performs the gated change. It REQUIRES a prior successful Diagnose
// (passed in) and that confirmed==true (the explicit user confirmation). It
// does not verify here; verification is a separate post-reboot step, because a
// reliable read requires the device to come back up.
func (c *Controller) Change(ctx context.Context, d Diagnosis, target string, reboot, confirmed bool) (ChangeOutcome, error) {
	var out ChangeOutcome
	target = strings.ToUpper(strings.TrimSpace(target))

	if err := Preflight(d, target); err != nil {
		return out, err
	}
	if !confirmed {
		return out, &PreflightError{"Смена CSC требует явного подтверждения пользователя."}
	}

	cl, err := c.session(d.Port.Name)
	if err != nil {
		return out, err
	}
	defer cl.Close()

	chg := device.NewChanger(cl)

	// Re-read active CSC immediately before, to make sure the preconditions
	// still hold (device didn't change underneath us).
	if info, _, err := chg.ReadInfo(); err == nil {
		if strings.EqualFold(info.ActiveCSC, target) {
			out.Message = "Активный CSC уже равен целевому; изменение не требуется."
			out.Verified = true
			out.FinalCSC = info.ActiveCSC
			return out, nil
		}
	}

	out.Attempted = true
	res, err := chg.Change(target, reboot)
	out.WriteAck = res.WriteAcknowledged
	out.VerbUsed = res.VerbUsed
	out.RebootAsked = res.RebootRequested
	if err != nil {
		out.Message = "Операция остановлена: " + err.Error()
		return out, err
	}
	out.NeedsReboot = true
	out.Message = "CSC-запись принята устройством (" + res.VerbUsed + "). " +
		"Дождитесь перезагрузки телефона, затем выполните проверку результата. " +
		"Приём команды — НЕ доказательство смены; итог подтверждается только повторным чтением."
	return out, nil
}

// Verify re-opens the port and checks the active CSC against target. Call after
// the phone has rebooted.
func (c *Controller) Verify(ctx context.Context, portName, target string) (bool, device.Info, error) {
	// The port name may change after reboot; try detection if the given one is
	// gone.
	if portName == "" {
		pi, err := c.FindPort()
		if err != nil {
			return false, device.Info{}, err
		}
		portName = pi.Name
	}
	cl, err := c.session(portName)
	if err != nil {
		// fall back to detection once
		pi, derr := c.FindPort()
		if derr != nil {
			return false, device.Info{}, err
		}
		cl, err = c.session(pi.Name)
		if err != nil {
			return false, device.Info{}, err
		}
	}
	defer cl.Close()
	return device.NewChanger(cl).Verify(strings.ToUpper(strings.TrimSpace(target)))
}
