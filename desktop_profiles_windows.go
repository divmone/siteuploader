package main

import (
	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

func (g *desktop) connectionInput() action {
	return action{
		connectionFields: connectionFields{Host: g.host.Text(), Port: g.port.Text(), User: g.user.Text(), StartDir: g.startDir.Text(), KeyPath: g.key.Text()},
		Profile:          g.profile, Secret: g.secret.Text(), Remember: g.remember.Checked(),
	}
}

func (g *desktop) loadProfiles(name string, fallback connectionFields) {
	names := []string{"Без профиля"}
	index := 0
	for i, item := range g.state.Profiles {
		names = append(names, item.Name)
		if item.Name == name {
			index = i + 1
		}
	}
	g.loading = true
	g.profiles.SetModel(names)
	g.profiles.SetCurrentIndex(index)
	g.loading = false
	if index > 0 {
		g.applyProfile(g.state.Profiles[index-1])
	} else {
		g.applyProfile(profileView{connectionFields: fallback})
	}
}

func (g *desktop) chooseProfile() {
	if g.loading || g.busy {
		return
	}
	i := g.profiles.CurrentIndex() - 1
	if i >= 0 && i < len(g.state.Profiles) {
		g.applyProfile(g.state.Profiles[i])
	} else {
		g.applyProfile(profileView{})
	}
}

func (g *desktop) applyProfile(item profileView) {
	g.profile = item.Name
	g.secret.SetText("")
	g.host.SetText(item.Host)
	port := item.Port
	if port == "" {
		port = "22"
	}
	g.port.SetText(port)
	g.user.SetText(item.User)
	g.startDir.SetText(item.StartDir)
	g.key.SetText(item.KeyPath)
	g.remember.SetChecked(item.Saved)
	g.deleteSite.SetEnabled(item.Name != "")
	g.credentialHint()
}

func (g *desktop) credentialHint() {
	if g.remember == nil {
		return
	}
	hint := ""
	in := g.connectionInput()
	fields, err := normalizeFields(in.connectionFields)
	if err == nil && in.Remember {
		for _, item := range g.state.Profiles {
			if item.Name == g.profile && item.Saved && item.credentialScope() == fields.credentialScope() {
				hint = "Сохранённый пароль"
				break
			}
		}
	}
	g.secret.SetCueBanner(hint)
}

func (g *desktop) newProfile() {
	g.profiles.SetCurrentIndex(0)
	g.applyProfile(profileView{})
	g.host.SetFocus()
}

func (g *desktop) saveSite() {
	if g.busy {
		return
	}
	input := g.connectionInput()
	fields, err := normalizeFields(input.connectionFields)
	if err != nil {
		g.report(err)
		return
	}
	initial := g.profile
	if initial == "" {
		initial = fields.Host
	}
	name, ok := g.prompt("Сохранить профиль", "Название сайта", initial)
	if !ok {
		return
	}
	input.Name = name
	g.work("Сохранение профиля…", func() error { return g.app.saveProfile(input) }, func(err error) {
		if err != nil {
			g.report(err)
			return
		}
		g.loadProfiles(g.state.LastProfile, connectionFields{})
		if !input.Remember {
			g.secret.SetText(input.Secret)
		}
		g.status.SetText("Профиль сохранён.")
	})
}

func (g *desktop) deleteSiteProfile() {
	if g.busy || g.profile == "" || !g.confirm("Удалить профиль?", "Удалить профиль «"+g.profile+"» и сохранённый в нём пароль?") {
		return
	}
	name := g.profile
	g.work("Удаление профиля…", func() error { return g.app.deleteProfile(name) }, func(err error) {
		if err != nil {
			g.report(err)
			return
		}
		g.loadProfiles("", connectionFields{})
		g.status.SetText("Профиль удалён.")
	})
}

func (g *desktop) pickKey() {
	dialog := walk.FileDialog{Title: "Выберите закрытый SSH-ключ", Filter: "Все файлы (*.*)|*.*"}
	if ok, err := dialog.ShowOpen(g.window); err != nil {
		g.report(err)
	} else if ok {
		g.key.SetText(dialog.FilePath)
	}
}

func (g *desktop) prompt(title, label, initial string) (string, bool) {
	var dialog *walk.Dialog
	var input *walk.LineEdit
	var accept, cancel *walk.PushButton
	if err := (Dialog{
		AssignTo: &dialog, Title: title, DefaultButton: &accept, CancelButton: &cancel,
		FixedSize: true, MinSize: Size{Width: 490}, Layout: VBox{Spacing: 10}, Children: []Widget{
			Label{Text: label}, LineEdit{AssignTo: &input, Text: initial},
			Composite{Layout: HBox{MarginsZero: true}, Children: []Widget{
				HSpacer{}, PushButton{AssignTo: &accept, Text: "ОК", OnClicked: func() { dialog.Accept() }},
				PushButton{AssignTo: &cancel, Text: "Отмена", OnClicked: func() { dialog.Cancel() }},
			}},
		},
	}).Create(g.window); err != nil {
		g.report(err)
		return "", false
	}
	var result string
	dialog.Closing().Attach(func(_ *bool, _ walk.CloseReason) { result = input.Text() })
	input.SetFocus()
	input.SetTextSelection(0, -1)
	accepted := dialog.Run() == walk.DlgCmdOK
	return result, accepted
}
