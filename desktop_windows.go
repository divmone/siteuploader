package main

import (
	"errors"
	"fmt"
	"net"
	"path"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

type desktop struct {
	app        *application
	state      appState
	window     *walk.MainWindow
	profiles   *walk.ListBox
	sidebar    *walk.Composite
	setup      *walk.GroupBox
	files      *walk.Composite
	host       *walk.LineEdit
	port       *walk.LineEdit
	user       *walk.LineEdit
	secret     *walk.LineEdit
	key        *walk.LineEdit
	startDir   *walk.LineEdit
	address    *walk.LineEdit
	search     *walk.LineEdit
	remember   *walk.CheckBox
	connect    *walk.PushButton
	disconnect *walk.PushButton
	deleteSite *walk.PushButton
	up         *walk.PushButton
	upload     *walk.PushButton
	mkdir      *walk.PushButton
	archive    *walk.PushButton
	download   *walk.PushButton
	edit       *walk.PushButton
	move       *walk.PushButton
	remove     *walk.PushButton
	table      *walk.TableView
	status     *walk.Label
	model      nativeFileTable
	profile    string
	busy       bool
	loading    bool
	cancelled  bool
	socket     net.Conn
}

func launch(manual bool) error {
	if manual {
		return run(true)
	}
	prefs, prefsErr := loadPreferences()
	app := &application{prefs: prefs, prefsErr: prefsErr}
	g := &desktop{app: app, state: app.state()}
	if err := g.create(); err != nil {
		walk.MsgBox(nil, "Site Uploader", err.Error(), walk.MsgBoxIconError)
		return err
	}
	g.loadProfiles(prefs.LastProfile, prefs.connectionFields)
	if prefsErr != nil {
		g.status.SetText("Не удалось прочитать настройки: " + prefsErr.Error())
	}
	g.window.Run()
	app.disconnect()
	return nil
}

func (g *desktop) create() error {
	err := (MainWindow{
		AssignTo: &g.window, Title: "Site Uploader", Size: Size{Width: 1120, Height: 760},
		MinSize: Size{Width: 980, Height: 620}, Font: Font{Family: "Segoe UI", PointSize: 10},
		Background:  SolidColorBrush{Color: walk.RGB(245, 247, 251)},
		Layout:      VBox{Margins: Margins{Left: 18, Top: 16, Right: 18, Bottom: 12}, Spacing: 12},
		OnDropFiles: g.uploadFiles,
		Children: []Widget{
			Composite{Layout: HBox{MarginsZero: true, Spacing: 12}, Children: []Widget{
				Label{Text: "Site Uploader", Font: Font{Family: "Segoe UI", PointSize: 22, Bold: true}},
				HSpacer{},
				PushButton{AssignTo: &g.connect, Text: "Подключиться", MinSize: Size{Width: 130}, OnClicked: g.openConnection},
				PushButton{AssignTo: &g.disconnect, Text: "Отключиться", MinSize: Size{Width: 125}, OnClicked: g.closeConnection},
			}},
			Composite{StretchFactor: 1, Layout: HBox{MarginsZero: true, Spacing: 16}, Children: []Widget{
				Composite{AssignTo: &g.sidebar, MinSize: Size{Width: 190}, MaxSize: Size{Width: 220}, Layout: VBox{MarginsZero: true, Spacing: 9}, Children: []Widget{
					Label{Text: "Сайты", Font: Font{Family: "Segoe UI", PointSize: 12, Bold: true}},
					ListBox{AssignTo: &g.profiles, StretchFactor: 1, OnCurrentIndexChanged: g.chooseProfile},
					PushButton{Text: "+ Новый профиль", OnClicked: g.newProfile},
					PushButton{Text: "Сохранить профиль…", OnClicked: g.saveSite},
					PushButton{AssignTo: &g.deleteSite, Text: "Удалить профиль…", OnClicked: g.deleteSiteProfile},
				}},
				Composite{StretchFactor: 1, Layout: VBox{MarginsZero: true, Spacing: 12}, Children: []Widget{
					GroupBox{AssignTo: &g.setup, Title: "Подключение", Layout: Grid{Columns: 4, Spacing: 8}, Children: []Widget{
						Label{Text: "Сервер"}, LineEdit{AssignTo: &g.host, CueBanner: "IP или имя сервера"},
						Label{Text: "Порт SSH"}, LineEdit{AssignTo: &g.port, Text: "22", MaxLength: 5},
						Label{Text: "Пользователь"}, LineEdit{AssignTo: &g.user, CueBanner: "Логин SSH"},
						Label{Text: "Пароль / пароль ключа"}, LineEdit{AssignTo: &g.secret, PasswordMode: true, OnKeyDown: nativeEnter(g.openConnection)},
						Label{Text: "Папка сервера"}, LineEdit{AssignTo: &g.startDir, CueBanner: "Домашняя папка пользователя", ColumnSpan: 3, OnKeyDown: nativeEnter(g.openConnection)},
						Label{Text: "SSH-ключ"}, LineEdit{AssignTo: &g.key, CueBanner: "Путь к закрытому ключу, если используется", ColumnSpan: 2},
						PushButton{Text: "Выбрать…", OnClicked: g.pickKey},
						CheckBox{AssignTo: &g.remember, Text: "Запомнить пароль при сохранении профиля", ColumnSpan: 4},
					}},
					Composite{AssignTo: &g.files, StretchFactor: 1, Layout: VBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
						Composite{Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
							PushButton{AssignTo: &g.up, Text: "↑ Вверх", OnClicked: func() { g.navigate(path.Dir(g.state.Directory)) }},
							LineEdit{AssignTo: &g.address, CueBanner: "Путь на сервере", OnKeyDown: nativeEnter(g.goToPath)},
							PushButton{Text: "Перейти", OnClicked: g.goToPath},
							PushButton{Text: "Обновить", OnClicked: func() { g.navigate(g.state.Directory) }},
						}},
						Composite{Layout: HBox{MarginsZero: true, Spacing: 8}, Children: []Widget{
							PushButton{AssignTo: &g.upload, Text: "Загрузить…", OnClicked: g.pickUpload},
							PushButton{AssignTo: &g.mkdir, Text: "+ Папка…", OnClicked: g.makeDirectory},
							PushButton{AssignTo: &g.archive, Text: "Папку в ZIP…", ToolTipText: "Скачать открытую папку целиком", OnClicked: g.downloadCurrentDirectory}, HSpacer{},
							LineEdit{AssignTo: &g.search, CueBanner: "Поиск по папке", MaxSize: Size{Width: 250}, OnTextChanged: g.filterFiles},
						}},
						TableView{AssignTo: &g.table, Model: &g.model, AlternatingRowBG: true, LastColumnStretched: true,
							NotSortableByHeaderClick: true, StretchFactor: 1, OnCurrentIndexChanged: g.updateSelection,
							OnItemActivated: g.activate, OnKeyDown: g.fileKeys,
							Columns: []TableViewColumn{{Title: "Имя", Width: 300}, {Title: "Тип", Width: 75}, {Title: "Размер", Width: 90}, {Title: "Изменён", Width: 145}},
						},
						Composite{Layout: HBox{MarginsZero: true, Spacing: 7}, Children: []Widget{
							PushButton{AssignTo: &g.download, Text: "Скачать…", OnClicked: g.downloadFile},
							PushButton{AssignTo: &g.edit, Text: "Редактировать…", OnClicked: g.editFile},
							PushButton{AssignTo: &g.move, Text: "Переместить / переименовать…", OnClicked: g.moveFile},
							PushButton{AssignTo: &g.remove, Text: "Удалить…", OnClicked: g.removeFile}, HSpacer{},
						}},
					}},
				}},
			}},
			Label{AssignTo: &g.status, Text: "Выберите профиль или введите данные SSH.", EllipsisMode: EllipsisEnd},
		},
	}).Create()
	if err != nil {
		return err
	}
	for _, field := range []*walk.LineEdit{g.host, g.port, g.user, g.key} {
		field.TextChanged().Attach(g.credentialHint)
	}
	g.remember.CheckedChanged().Attach(g.credentialHint)
	g.window.Closing().Attach(func(cancel *bool, _ walk.CloseReason) {
		if g.busy {
			*cancel = true
			g.status.SetText("Дождитесь завершения операции или нажмите «Отключиться».")
		}
	})
	g.refresh()
	return nil
}

func nativeEnter(fn func()) walk.KeyEventHandler {
	return func(key walk.Key) {
		if key == walk.KeyReturn {
			fn()
		}
	}
}

func (g *desktop) ready() bool {
	return !g.busy && g.state.Address != "" && g.state.Directory != ""
}

func (g *desktop) refresh() {
	connected := g.state.Address != ""
	g.sidebar.SetEnabled(!g.busy && !connected)
	g.setup.SetVisible(!connected)
	g.setup.SetEnabled(!g.busy)
	g.connect.SetEnabled(!g.busy && !connected)
	g.disconnect.SetEnabled(connected && !g.cancelled)
	g.files.SetEnabled(!g.busy && connected)
	g.up.SetEnabled(g.ready() && g.state.Directory != "/")
	g.upload.SetEnabled(g.ready())
	g.mkdir.SetEnabled(g.ready())
	g.archive.SetEnabled(g.ready())
	g.address.SetText(g.state.Directory)
	g.window.SetTitle("Site Uploader")
	if connected {
		g.window.SetTitle("Site Uploader · " + g.state.Address)
	}
	g.filterFiles()
}

// Only this worker mutates application state. Controls render an immutable snapshot.
func (g *desktop) work(message string, task func() error, done func(error)) {
	if g.busy {
		return
	}
	g.busy, g.cancelled = true, false
	g.status.SetText(message)
	g.refresh()
	go func() {
		if g.socket != nil {
			_ = g.socket.SetDeadline(time.Now().Add(90 * time.Second))
		}
		err := task()
		if g.app.remote != nil {
			_ = g.app.remote.socket.SetDeadline(time.Time{})
		}
		snapshot := g.app.state()
		g.window.Synchronize(func() {
			g.busy = false
			if g.cancelled {
				g.app.disconnect()
				snapshot = g.app.state()
				done, err = nil, nil
			}
			g.cancelled = false
			g.state, g.socket = snapshot, nil
			if g.app.remote != nil {
				g.socket = g.app.remote.socket
			}
			g.refresh()
			g.status.SetText(fmt.Sprintf("Готово · Объектов: %d", len(g.state.Files)))
			if done != nil {
				done(err)
			} else if err != nil {
				g.report(err)
			}
		})
	}()
}

func (g *desktop) report(err error) {
	g.status.SetText("Операция не завершена.")
	walk.MsgBox(g.window, "Site Uploader", err.Error(), walk.MsgBoxIconError)
}

func (g *desktop) confirm(title, detail string) bool {
	return walk.MsgBox(g.window, title, detail, walk.MsgBoxYesNo|walk.MsgBoxDefButton2|walk.MsgBoxIconWarning) == walk.DlgCmdYes
}

func (g *desktop) openConnection() {
	if g.busy || g.state.Address != "" {
		return
	}
	input := g.connectionInput()
	if _, err := normalizeFields(input.connectionFields); err != nil {
		g.report(err)
		return
	}
	g.connectTo(input)
}

func (g *desktop) connectTo(input action) {
	var warning string
	g.work("Подключение к серверу…", func() error {
		var err error
		warning, err = g.app.connect(input)
		return err
	}, func(err error) {
		var unknown *unknownHost
		if errors.As(err, &unknown) {
			if g.confirm("Проверка ключа SSH", "Сверьте отпечаток ключа с администратором сервера.\n\n"+unknown.fingerprint+"\n\nДоверять этому ключу?") {
				input.Fingerprint = unknown.fingerprint
				g.connectTo(input)
			}
			return
		}
		if err != nil {
			g.report(err)
			return
		}
		g.secret.SetText("")
		g.status.SetText("Подключено · " + g.state.Address)
		if warning != "" {
			g.report(errors.New(warning))
		}
	})
}

func (g *desktop) closeConnection() {
	if g.busy {
		if g.socket != nil && g.confirm("Отключиться?", "Прервать текущую операцию и закрыть соединение?") {
			if !g.busy {
				g.closeConnection()
				return
			}
			g.cancelled = true
			g.disconnect.SetEnabled(false)
			_ = g.socket.Close()
		}
		return
	}
	g.work("Закрытие соединения…", func() error { g.app.disconnect(); return nil }, nil)
}

func (g *desktop) goToPath() { g.navigate(strings.TrimSpace(g.address.Text())) }

func (g *desktop) navigate(dir string) {
	if g.busy || g.state.Address == "" {
		return
	}
	g.search.SetText("")
	g.work("Чтение папки…", func() error { return g.app.list(dir) }, nil)
}

func (g *desktop) fileAction(op string, input action, message string) {
	if !g.ready() {
		return
	}
	g.work(message, func() error { _, err := g.app.fileAction(op, input); return err }, nil)
}

func (g *desktop) fileKeys(key walk.Key) {
	switch key {
	case walk.KeyF2:
		g.moveFile()
	case walk.KeyF5:
		g.navigate(g.state.Directory)
	case walk.KeyDelete:
		g.removeFile()
	}
}
