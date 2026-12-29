package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func archiveComponent(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "/\\:")
}

func archiveRootName(source string) string {
	name := path.Base(path.Clean(source))
	if !archiveComponent(name) {
		return "folder"
	}
	return name
}

// Commit a download only after writing and closing it successfully.
func saveLocalDownload(target string, write func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".siteuploader-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := write(tmp)
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

func (r *remote) downloadDirectoryZIP(source, target string, progress func(string)) error {
	return saveLocalDownload(target, func(out io.Writer) error {
		return r.writeDirectoryZIP(source, out, progress)
	})
}

func (r *remote) writeDirectoryZIP(source string, out io.Writer, progress func(string)) error {
	_ = r.socket.SetDeadline(time.Now().Add(90 * time.Second))
	info, err := r.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("выберите обычную папку для скачивания в ZIP")
	}
	writer := zip.NewWriter(out)
	writeErr := r.addZIPEntry(writer, source, archiveRootName(source), progress)
	closeErr := writer.Close()
	return errors.Join(writeErr, closeErr)
}

func (r *remote) addZIPEntry(writer *zip.Writer, source, name string, progress func(string)) error {
	_ = r.socket.SetDeadline(time.Now().Add(90 * time.Second))
	info, err := r.Lstat(source)
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("неподдерживаемый тип файла в архиве: %s", source)
	}
	if progress != nil {
		progress(name)
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = name
	if info.IsDir() {
		header.Name += "/"
	} else if info.Mode().IsRegular() {
		header.Method = zip.Deflate
	}
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	switch {
	case info.IsDir():
		children, err := r.ReadDir(source)
		if err != nil {
			return fmt.Errorf("чтение папки %s: %w", source, err)
		}
		for _, child := range children {
			if !archiveComponent(child.Name()) {
				return fmt.Errorf("имя файла не подходит для ZIP: %q в %s", child.Name(), source)
			}
			if err := r.addZIPEntry(writer, path.Join(source, child.Name()), name+"/"+child.Name(), progress); err != nil {
				return err
			}
		}
		return nil
	case info.Mode()&os.ModeSymlink != 0:
		// Store the link target itself so links cannot cause recursive cycles.
		target, err := r.ReadLink(source)
		if err != nil {
			return fmt.Errorf("чтение ссылки %s: %w", source, err)
		}
		_, err = io.WriteString(entry, target)
		return err
	default:
		file, err := r.Open(source)
		if err != nil {
			return fmt.Errorf("чтение файла %s: %w", source, err)
		}
		_, copyErr := io.Copy(entry, transferReader{file, r.socket})
		closeErr := file.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return fmt.Errorf("скачивание %s: %w", source, err)
		}
		return nil
	}
}
