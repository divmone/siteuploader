package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/win"
)

type nativeFileTable struct {
	walk.TableModelBase
	items []fileEntry
}

func (m *nativeFileTable) RowCount() int { return len(m.items) }

func (m *nativeFileTable) Value(row, column int) interface{} {
	file := m.items[row]
	switch column {
	case 0:
		return file.Name
	case 1:
		switch file.Kind {
		case "folder":
			return "Папка"
		case "file":
			return "Файл"
		case "link":
			return "Ссылка"
		default:
			return "Другой"
		}
	case 2:
		if file.Kind != "file" {
			return "—"
		}
		size := float64(file.Size)
		for _, unit := range []string{"Б", "КиБ", "МиБ", "ГиБ", "ТиБ"} {
			if size < 1024 || unit == "ТиБ" {
				return fmt.Sprintf("%.1f %s", size, unit)
			}
			size /= 1024
		}
	case 3:
		return file.Modified.Local().Format("02.01.2006 15:04")
	}
	return ""
}

func (g *desktop) selectedFile() (fileEntry, bool) {
	if g.table == nil {
		return fileEntry{}, false
	}
	i := g.table.CurrentIndex()
	if i < 0 || i >= len(g.model.items) {
		return fileEntry{}, false
	}
	return g.model.items[i], true
}

func (g *desktop) filterFiles() {
	if g.table == nil || g.search == nil {
		return
	}
	selected, hasSelection := g.selectedFile()
	filter := strings.ToLower(g.search.Text())
	items := make([]fileEntry, 0, len(g.state.Files))
	index := -1
	for _, file := range g.state.Files {
		if strings.Contains(strings.ToLower(file.Name), filter) {
			if hasSelection && file.Name == selected.Name {
				index = len(items)
			}
			items = append(items, file)
		}
	}
	g.model.items = items
	g.model.PublishRowsReset()
	g.table.SetCurrentIndex(index)
	g.updateSelection()
}

func (g *desktop) updateSelection() {
	if g.download == nil || g.remove == nil {
		return
	}
	file, selected := g.selectedFile()
	selected = selected && g.ready()
	g.download.SetEnabled(selected && (file.Kind == "file" || file.Kind == "folder"))
	if selected && file.Kind == "folder" {
		g.download.SetText("Скачать ZIP…")
	} else {
		g.download.SetText("Скачать…")
	}
	g.edit.SetEnabled(selected && file.Kind == "file" && file.Size <= maxTextSize)
	g.move.SetEnabled(selected)
	g.remove.SetEnabled(selected)
}

func (g *desktop) activate() {
	file, selected := g.selectedFile()
	if !g.ready() || !selected {
		return
	}
	if file.Kind == "folder" || file.Kind == "link" {
		g.navigate(path.Join(g.state.Directory, file.Name))
	} else if file.Kind == "file" && file.Size <= maxTextSize {
		g.editFile()
	}
}

func (g *desktop) makeDirectory() {
	if !g.ready() {
		return
	}
	if name, ok := g.prompt("Новая папка", "Введите имя папки", ""); ok {
		g.fileAction("mkdir", action{Name: name}, "Создание папки…")
	}
}

func (g *desktop) moveFile() {
	file, selected := g.selectedFile()
	if !g.ready() || !selected {
		return
	}
	if target, ok := g.prompt("Переместить или переименовать", "Новое имя или путь назначения вместе с именем", file.Name); ok && target != file.Name {
		g.fileAction("move", action{Name: file.Name, Path: target}, "Перемещение…")
	}
}

func (g *desktop) removeFile() {
	file, selected := g.selectedFile()
	if !g.ready() || !selected {
		return
	}
	message := "Удалить с сервера?\n\n" + path.Join(g.state.Directory, file.Name)
	if file.Kind == "folder" {
		message += "\n\nУдалить можно только пустую папку."
	}
	if g.confirm("Удаление", message) {
		g.fileAction("remove", action{Name: file.Name}, "Удаление…")
	}
}

func (g *desktop) pickUpload() {
	if !g.ready() {
		return
	}
	dialog := walk.FileDialog{Title: "Выберите файлы для загрузки", Filter: "Все файлы (*.*)|*.*"}
	if ok, err := dialog.ShowOpenMultiple(g.window); err != nil {
		g.report(err)
	} else if ok {
		g.uploadFiles(dialog.FilePaths)
	}
}

func (g *desktop) uploadFiles(files []string) {
	if !g.ready() || len(files) == 0 {
		return
	}
	dir := g.state.Directory
	g.work("Загрузка файлов…", func() error {
		var failures []error
		for index, filename := range files {
			message := fmt.Sprintf("Загрузка %d / %d · %s", index+1, len(files), filepath.Base(filename))
			g.window.Synchronize(func() { g.status.SetText(message) })
			if err := g.uploadOne(filename, dir); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", filepath.Base(filename), err))
			}
		}
		failures = append(failures, g.app.list(dir))
		return errors.Join(failures...)
	}, nil)
}

func (g *desktop) uploadOne(filename, dir string) error {
	name := filepath.Base(filename)
	if !validName(name) {
		return errors.New("некорректное имя файла")
	}
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("выберите обычный файл")
	}
	r := g.app.remote
	target := path.Join(dir, name)
	old, err := r.existing(target)
	if err != nil {
		return err
	}
	if old != nil {
		if !old.Mode().IsRegular() {
			return errors.New("имя занято папкой, ссылкой или специальным файлом")
		}
		answer := make(chan bool, 1)
		g.window.Synchronize(func() {
			answer <- g.confirm("Заменить файл?", target+"\n\nЗаменить файл на сервере?")
		})
		if !<-answer {
			return nil
		}
	}
	return r.writeFile(target, transferReader{file, r.socket}, old)
}

func (g *desktop) downloadFile() {
	file, selected := g.selectedFile()
	if !g.ready() || !selected {
		return
	}
	if file.Kind == "folder" {
		g.downloadDirectory(path.Join(g.state.Directory, file.Name))
		return
	}
	if file.Kind != "file" {
		return
	}
	name := file.Name
	if strings.ContainsAny(name, "\\/:*?\"<>|\r\n") {
		name = "download"
	}
	dialog := walk.FileDialog{Title: "Сохранить файл", FilePath: name, Filter: "Все файлы (*.*)|*.*", Flags: win.OFN_OVERWRITEPROMPT}
	if ok, err := dialog.ShowSave(g.window); err != nil {
		g.report(err)
		return
	} else if !ok {
		return
	}
	source := path.Join(g.state.Directory, file.Name)
	g.work("Скачивание файла…", func() error { return g.app.remote.download(source, dialog.FilePath) }, func(err error) {
		if err != nil {
			g.report(err)
		} else {
			g.status.SetText("Сохранено: " + dialog.FilePath)
		}
	})
}

func (g *desktop) downloadCurrentDirectory() {
	if g.ready() {
		g.downloadDirectory(g.state.Directory)
	}
}

func (g *desktop) downloadDirectory(source string) {
	name := archiveRootName(source) + ".zip"
	if strings.ContainsAny(name, "*?\"<>|\r\n") {
		name = "folder.zip"
	}
	dialog := walk.FileDialog{Title: "Скачать папку в ZIP", FilePath: name, Filter: "Архив ZIP (*.zip)|*.zip", Flags: win.OFN_OVERWRITEPROMPT}
	if ok, err := dialog.ShowSave(g.window); err != nil {
		g.report(err)
		return
	} else if !ok {
		return
	}
	lastUpdate := time.Time{}
	g.work("Скачивание папки в ZIP…", func() error {
		return g.app.remote.downloadDirectoryZIP(source, dialog.FilePath, func(entry string) {
			if time.Since(lastUpdate) < 150*time.Millisecond {
				return
			}
			lastUpdate = time.Now()
			g.window.Synchronize(func() { g.status.SetText("Скачивание ZIP · " + entry) })
		})
	}, func(err error) {
		if err != nil {
			g.report(err)
		} else {
			g.status.SetText("Архив сохранён: " + dialog.FilePath)
		}
	})
}
