package main

import (
	"crypto/sha256"
	"path"
	"strings"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

func (g *desktop) editFile() {
	file, selected := g.selectedFile()
	if !g.ready() || !selected || file.Kind != "file" || file.Size > maxTextSize {
		return
	}
	name := path.Join(g.state.Directory, file.Name)
	var data []byte
	g.work("Чтение файла…", func() error {
		var err error
		data, err = g.app.remote.readText(name)
		return err
	}, func(err error) {
		if err != nil {
			g.report(err)
			return
		}
		g.openEditor(name, data)
	})
}

func (g *desktop) openEditor(name string, data []byte) {
	var dialog *walk.Dialog
	var input *walk.TextEdit
	var save, closeButton *walk.PushButton
	var saving, saved bool
	const bom = "\uFEFF"
	original := strings.TrimPrefix(string(data), bom)
	text := strings.ReplaceAll(strings.ReplaceAll(original, "\r\n", "\n"), "\n", "\r\n")
	if err := (Dialog{
		AssignTo: &dialog, Title: "Редактор · " + path.Base(name), CancelButton: &closeButton,
		Size: Size{Width: 850, Height: 580}, MinSize: Size{Width: 500, Height: 320},
		Layout: VBox{Margins: Margins{Left: 16, Top: 12, Right: 16, Bottom: 12}, Spacing: 10},
		Font:   Font{Family: "Segoe UI", PointSize: 10}, Children: []Widget{
			Label{Text: name, EllipsisMode: EllipsisEnd},
			TextEdit{AssignTo: &input, Text: text, HScroll: true, VScroll: true, MaxLength: maxTextSize * 2, StretchFactor: 1, Font: Font{Family: "Consolas", PointSize: 11}},
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				Label{Text: "UTF-8"}, HSpacer{},
				PushButton{AssignTo: &closeButton, Text: "Закрыть", OnClicked: func() { dialog.Cancel() }},
				PushButton{AssignTo: &save, Text: "Сохранить на сервер"},
			}},
		},
	}).Create(g.window); err != nil {
		g.report(err)
		return
	}
	initial := input.Text()
	save.Clicked().Attach(func() {
		if saving {
			return
		}
		after := input.Text()
		if after == initial {
			dialog.Accept()
			return
		}
		if !strings.Contains(original, "\r\n") {
			after = strings.ReplaceAll(after, "\r\n", "\n")
		}
		if strings.HasPrefix(string(data), bom) {
			after = bom + after
		}
		saving = true
		input.SetReadOnly(true)
		save.SetEnabled(false)
		closeButton.SetEnabled(false)
		g.work("Сохранение файла…", func() error {
			if err := g.app.remote.saveText(name, sha256.Sum256(data), []byte(after)); err != nil {
				return err
			}
			return g.app.list(g.app.dir)
		}, func(err error) {
			saving = false
			if err != nil {
				walk.MsgBox(dialog, "Сохранение файла", err.Error(), walk.MsgBoxIconError)
				input.SetReadOnly(false)
				save.SetEnabled(true)
				closeButton.SetEnabled(true)
				return
			}
			saved = true
			dialog.Accept()
			g.status.SetText("Файл сохранён на сервере.")
		})
	})
	dialog.Closing().Attach(func(cancel *bool, _ walk.CloseReason) {
		if saving {
			*cancel = true
		} else if !saved && input.Text() != initial {
			*cancel = walk.MsgBox(dialog, "Несохранённые изменения", "Закрыть редактор без сохранения?", walk.MsgBoxYesNo|walk.MsgBoxDefButton2|walk.MsgBoxIconWarning) != walk.DlgCmdYes
		}
	})
	dialog.Run()
}
