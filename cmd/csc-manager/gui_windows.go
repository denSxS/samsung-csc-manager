//go:build windows

package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/local/samsung-csc-manager/internal/app"
	"github.com/local/samsung-csc-manager/internal/cscdb"
)

// Control command IDs.
const (
	idRefresh = 1001 + iota
	idDiagnose
	idDryrun
	idChange
	idVerify
	idRebootChk
	idList
)

type guiState struct {
	hinst windows.Handle
	main  windows.Handle

	lblPort, lblModel, lblCSC, lblFirmware, lblIface, lblStatus windows.Handle
	list                                                        windows.Handle
	rebootChk                                                   windows.Handle
	btnChange, btnVerify, btnDryrun                             windows.Handle
	logBox                                                      windows.Handle

	ctrl       *app.Controller
	diag       app.Diagnosis
	candidates []app.Candidate
	haveDiag   bool
	busy       bool
}

var gs = &guiState{}

func logln(format string, a ...any) {
	if gs.logBox == 0 {
		return
	}
	appendLog(gs.logBox, fmt.Sprintf(format, a...)+"\r\n")
}

func status(s string) {
	if gs.lblStatus != 0 {
		setText(gs.lblStatus, "Статус: "+s)
	}
}

// logger adapts the controller's AT logger to the GUI log box.
func guiLogger(dir, text string) { logln("  %s %s", dir, text) }

func runGUI() error {
	// A Win32 window must be created and pumped on one and the same OS thread.
	// Go may otherwise migrate the main goroutine between threads, which leaves
	// the window visible but unable to process messages (it shows, then hangs
	// as "Not responding"). Pin this goroutine to its OS thread for the life of
	// the GUI.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	gs.hinst = getModuleHandle()
	gs.ctrl = app.New(app.Deps{}, guiLogger)

	className := "SamsungCSCManagerWindow"
	wndProc := windows.NewCallback(wndProc)

	cursor, _, _ := pLoadCursorW.Call(0, uintptr(idcArrow))

	wc := wndClassExW{
		style:         0x0003, // CS_HREDRAW|CS_VREDRAW
		lpfnWndProc:   wndProc,
		hInstance:     gs.hinst,
		hCursor:       windows.Handle(cursor),
		hbrBackground: windows.Handle(colorWindow + 1),
		lpszClassName: mustUTF16(className),
	}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassEx failed: %v", err)
	}

	title := "Samsung CSC Manager " + version + "  —  SM-S918B (без Root)"
	gs.main = createWindow(0, className, title, wsOverlappedWindow,
		100, 60, 800, 620, 0, 0, gs.hinst)
	if gs.main == 0 {
		return fmt.Errorf("CreateWindowEx failed")
	}

	buildControls()
	pShowWindow.Call(uintptr(gs.main), swShow)
	pUpdateWindow.Call(uintptr(gs.main))

	logln("Samsung CSC Manager %s", version)
	logln("Внимание: это неофициальная процедура. Сначала выполните «Диагностика» (только чтение).")
	logln("Смена CSC разблокируется лишь для кодов, подтверждённых самим устройством (через adb).")

	// Message loop.
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		ret := int32(r)
		if ret == 0 || ret == -1 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func label(text string, x, y, w, h int32) windows.Handle {
	return createWindow(0, "STATIC", text, wsChild|wsVisible, x, y, w, h, gs.main, 0, gs.hinst)
}
func button(text string, id, x, y, w, h int32) windows.Handle {
	return createWindow(0, "BUTTON", text, wsChild|wsVisible|wsTabStop|bsPushButton,
		x, y, w, h, gs.main, windows.Handle(uintptr(id)), gs.hinst)
}

func buildControls() {
	// Top action buttons.
	button("Обновить порты", idRefresh, 12, 12, 130, 28)
	button("Диагностика (чтение)", idDiagnose, 150, 12, 170, 28)

	// Device info group.
	createWindow(0, "BUTTON", "Устройство", wsChild|wsVisible|bsGroupBox, 12, 50, 760, 150, gs.main, 0, gs.hinst)
	gs.lblPort = label("Порт: —", 28, 74, 730, 20)
	gs.lblModel = label("Модель: —", 28, 98, 730, 20)
	gs.lblCSC = label("Активный CSC: —", 28, 122, 730, 20)
	gs.lblFirmware = label("Прошивка: —", 28, 146, 730, 20)
	gs.lblIface = label("Интерфейс: —", 28, 170, 730, 20)

	// Candidates group.
	createWindow(0, "BUTTON", "Доступные целевые CSC (* — подтверждено устройством)",
		wsChild|wsVisible|bsGroupBox, 12, 208, 760, 210, gs.main, 0, gs.hinst)
	gs.list = createWindow(0, "LISTBOX", "",
		wsChild|wsVisible|wsBorder|wsVScroll|lbsNotify|lbsHasStrings|lbsNoIntegral,
		28, 230, 730, 150, gs.main, windows.Handle(uintptr(idList)), gs.hinst)
	gs.rebootChk = createWindow(0, "BUTTON", "Перезагрузить телефон после смены",
		wsChild|wsVisible|bsAutoCheckBox, 28, 386, 320, 22, gs.main, windows.Handle(uintptr(idRebootChk)), gs.hinst)
	pSendMessageW.Call(uintptr(gs.rebootChk), bmSetCheck, 1, 0) // checked by default

	// Operation buttons.
	gs.btnDryrun = button("Предпросмотр команд", idDryrun, 370, 384, 180, 26)
	gs.btnChange = button("Сменить CSC", idChange, 556, 384, 110, 26)
	gs.btnVerify = button("Проверить результат", idVerify, 672, 384, 100, 26)
	enable(gs.btnChange, false)
	enable(gs.btnVerify, false)
	enable(gs.btnDryrun, false)

	// Status + log.
	gs.lblStatus = label("Статус: готов", 12, 426, 760, 20)
	gs.logBox = createWindow(0, "EDIT", "",
		wsChild|wsVisible|wsBorder|wsVScroll|esMultiline|esReadonly|esAutoVscroll|esLeft,
		12, 450, 760, 130, gs.main, 0, gs.hinst)
}

// wndProc is the window procedure. All parameters are declared uintptr because
// windows.NewCallback passes each argument in a pointer-sized register; using a
// narrower type (e.g. uint32) here would misread the following parameters.
func wndProc(hwnd, m, wParam, lParam uintptr) uintptr {
	switch uint32(m) {
	case wmCommand:
		id := int32(wParam & 0xFFFF)
		onCommand(id)
		return 0
	case wmClose, wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	return defWindowProc(windows.Handle(hwnd), uint32(m), wParam, lParam)
}

func onCommand(id int32) {
	if gs.busy && id != idList {
		return
	}
	switch id {
	case idRefresh:
		go runRefresh()
	case idDiagnose:
		go runDiagnose()
	case idDryrun:
		go runDryrun()
	case idChange:
		go runChange()
	case idVerify:
		go runVerify()
	}
}

func setBusy(on bool) {
	gs.busy = on
	enable(gs.btnDryrun, !on && gs.haveDiag)
	enable(gs.btnVerify, !on && gs.haveDiag)
	enable(gs.btnChange, !on && gs.haveDiag)
}

func runRefresh() {
	setBusy(true)
	defer setBusy(false)
	status("поиск портов…")
	logln("— Список последовательных портов —")
	pi, err := gs.ctrl.FindPort()
	if err != nil {
		logln("Порт Samsung не найден: %v", err)
		setText(gs.lblPort, "Порт: не найден")
		status("порт не найден")
		return
	}
	setText(gs.lblPort, "Порт: "+pi.String())
	logln("Найден: %s", pi.String())
	status("порт найден")
}

func runDiagnose() {
	setBusy(true)
	defer setBusy(false)
	status("диагностика…")
	logln("— Диагностика (только чтение) —")
	ctx := context.Background()
	d, err := gs.ctrl.Diagnose(ctx, "")
	if err != nil {
		logln("Ошибка диагностики: %v", err)
		status("ошибка диагностики")
		messageBox(gs.main, err.Error(), "Диагностика", mbIconError)
		return
	}
	gs.diag = d
	gs.haveDiag = true

	setText(gs.lblPort, "Порт: "+d.Port.String())
	mm := "НЕ из целевого семейства"
	if d.ModelMatches {
		mm = "целевое семейство SM-S918x"
	}
	setText(gs.lblModel, fmt.Sprintf("Модель: %s  (%s)", d.Info.Model, mm))
	setText(gs.lblCSC, "Активный CSC: "+d.Info.ActiveCSC)
	setText(gs.lblFirmware, "Прошивка: "+d.Info.SWVer)
	iface := "не отвечает"
	if d.InterfaceOK {
		iface = "отвечает (AT OK)"
	}
	setText(gs.lblIface, fmt.Sprintf("Интерфейс: %s;  IMEI: %s", iface, d.Info.MaskedIMEI()))

	listboxReset(gs.list)
	gs.candidates = d.Candidates
	for _, c := range d.Candidates {
		star := " "
		if c.Confidence == cscdb.DeviceVerified {
			star = "*"
		}
		listboxAdd(gs.list, fmt.Sprintf("%s %-3s  %-11s  %s", star, c.Code, c.Country, c.Note))
	}
	if len(d.DeviceCSCList) > 0 {
		logln("Список CSC устройства (подтверждён): %s", strings.Join(d.DeviceCSCList, " "))
	} else {
		logln("Список CSC НЕ получен: %s", d.DeviceCSCError)
	}
	for _, w := range d.Warnings {
		logln("ВНИМАНИЕ: %s", w)
	}
	status("диагностика завершена")
}

// selected returns the currently selected candidate, or false.
func selected() (app.Candidate, bool) {
	i := listboxCurSel(gs.list)
	if i < 0 || i >= len(gs.candidates) {
		return app.Candidate{}, false
	}
	return gs.candidates[i], true
}

func runDryrun() {
	if !gs.haveDiag {
		return
	}
	c, ok := selected()
	if !ok {
		messageBox(gs.main, "Выберите целевой CSC в списке.", "Предпросмотр", mbIconInfo)
		return
	}
	reboot := checkboxChecked(gs.rebootChk)
	cmds := app.DryRun(c.Code, reboot)
	logln("— Предпросмотр команд для %s (reboot=%v) —", c.Code, reboot)
	for i, cmd := range cmds {
		logln("  %2d. %s", i+1, cmd)
	}
	logln("  (ничего не отправлено на устройство)")
	messageBox(gs.main,
		"Будут отправлены команды (см. журнал). Ничего ещё не отправлено.\r\n\r\n"+strings.Join(cmds, "\r\n"),
		"Предпросмотр команд — "+c.Code, mbIconInfo)
}

func runChange() {
	if !gs.haveDiag {
		return
	}
	c, ok := selected()
	if !ok {
		messageBox(gs.main, "Выберите целевой CSC в списке.", "Смена CSC", mbIconInfo)
		return
	}
	// Fail-closed gate.
	if err := app.Preflight(gs.diag, c.Code); err != nil {
		logln("ЗАБЛОКИРОВАНО: %v", err)
		messageBox(gs.main, err.Error(), "Смена CSC заблокирована", mbIconWarning)
		return
	}
	// Explicit, informed confirmation.
	warn := fmt.Sprintf(
		"Сменить активный CSC: %s  →  %s?\r\n\r\n"+
			"Последствия:\r\n"+
			"• Меняются сетевые/IMS-профили (VoLTE, Wi-Fi Calling) — проверьте звонки после.\r\n"+
			"• Возможны региональные ограничения (Samsung Wallet, Play-сертификация).\r\n"+
			"• На части прошивок смена «на месте» может не сохраниться после перезагрузки.\r\n"+
			"• Автоотката нет. Сделайте резервную копию заранее.\r\n\r\n"+
			"Продолжить?", gs.diag.Info.ActiveCSC, c.Code)
	if messageBox(gs.main, warn, "Подтверждение смены CSC", mbYesNo|mbIconWarning) != idYes {
		logln("Смена отменена пользователем.")
		return
	}

	setBusy(true)
	defer setBusy(false)
	status("смена CSC…")
	logln("— Смена CSC: %s → %s —", gs.diag.Info.ActiveCSC, c.Code)
	reboot := checkboxChecked(gs.rebootChk)
	out, err := gs.ctrl.Change(context.Background(), gs.diag, c.Code, reboot, true)
	logln("%s", out.Message)
	if err != nil {
		status("смена не выполнена")
		messageBox(gs.main, out.Message, "Смена CSC", mbIconError)
		return
	}
	status("запись принята; перезагрузите и проверьте")
	messageBox(gs.main,
		"Команда смены принята устройством.\r\n\r\n"+
			"Дождитесь полной перезагрузки телефона, затем нажмите «Проверить результат».\r\n"+
			"Приём команды НЕ является доказательством смены — итог подтверждается повторным чтением.",
		"Смена CSC", mbIconInfo)
}

func runVerify() {
	if !gs.haveDiag {
		return
	}
	c, ok := selected()
	if !ok {
		messageBox(gs.main, "Выберите целевой CSC, который нужно проверить.", "Проверка", mbIconInfo)
		return
	}
	setBusy(true)
	defer setBusy(false)
	status("проверка результата…")
	logln("— Проверка результата (ожидается CSC=%s) —", c.Code)
	// Give the device a moment in case it was just reconnected.
	time.Sleep(500 * time.Millisecond)
	okv, info, err := gs.ctrl.Verify(context.Background(), gs.diag.Port.Name, c.Code)
	if err != nil {
		logln("Не удалось проверить: %v", err)
		status("проверка не удалась")
		messageBox(gs.main, "Пока не удалось прочитать устройство:\r\n"+err.Error()+
			"\r\n\r\nДождитесь загрузки телефона и переподключите USB, затем повторите.",
			"Проверка", mbIconWarning)
		return
	}
	setText(gs.lblCSC, "Активный CSC: "+info.ActiveCSC)
	if okv {
		logln("ПОДТВЕРЖДЕНО: активный CSC = %s", info.ActiveCSC)
		status("CSC подтверждён: " + info.ActiveCSC)
		messageBox(gs.main, "Успех: активный CSC = "+info.ActiveCSC, "Проверка", mbIconInfo)
	} else {
		logln("НЕ подтверждено: активный CSC = %s (ожидался %s)", info.ActiveCSC, c.Code)
		status("смена не подтверждена")
		messageBox(gs.main,
			fmt.Sprintf("Смена НЕ подтверждена.\r\nАктивный CSC = %s, ожидался %s.\r\n\r\n"+
				"Вероятно, прошивка заблокировала смену «на месте». "+
				"Документированная альтернатива без потери данных — прошивка HOME_CSC целевого региона "+
				"(например, через Thor/odin4); этот инструмент её не выполняет.", info.ActiveCSC, c.Code),
			"Проверка", mbIconWarning)
	}
}
