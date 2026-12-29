package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
)

func testDirectoryZIP(t *testing.T, r *remote, parent string) {
	source := path.Join(parent, "site")
	must(t, r.MkdirAll(path.Join(source, "nested", "empty")))
	want := map[string][]byte{
		"site/":                      nil,
		"site/nested/":               nil,
		"site/nested/empty/":         nil,
		"site/index.html":            []byte("<p>Site</p>\n"),
		"site/.hidden":               []byte("hidden file\n"),
		"site/nested/данные.txt":     []byte("текст\n"),
		"site/nested/empty-file.bin": {},
		"site/nested/data.bin":       {0, 1, 2, 255, 0, 17},
	}
	for name, contents := range want {
		if contents == nil {
			continue
		}
		must(t, r.writeFile(path.Join(parent, name), bytes.NewReader(contents), nil))
	}
	link := path.Join(source, "link")
	if err := r.Symlink("nested", link); err == nil {
		target, err := r.ReadLink(link)
		must(t, err)
		want["site/link"] = []byte(target)
	} else {
		t.Log("Symlink checks unavailable on this test server:", err)
	}
	verify := func(reader *zip.Reader) {
		t.Helper()
		if len(reader.File) != len(want) {
			t.Fatalf("got %d ZIP entries; want %d", len(reader.File), len(want))
		}
		seen := make(map[string]bool)
		for _, entry := range reader.File {
			contents, ok := want[entry.Name]
			if !ok || seen[entry.Name] {
				t.Fatalf("unexpected or duplicate archive entry %q", entry.Name)
			}
			seen[entry.Name] = true
			if contents == nil {
				if !entry.FileInfo().IsDir() {
					t.Fatalf("%q is not an archived directory", entry.Name)
				}
				continue
			}
			if entry.Name == "site/link" && entry.Mode()&os.ModeSymlink == 0 {
				t.Fatal("symbolic link was not preserved as a link")
			}
			file, err := entry.Open()
			must(t, err)
			actual, err := io.ReadAll(file)
			must(t, err)
			must(t, file.Close())
			if !bytes.Equal(actual, contents) {
				t.Fatalf("archive entry %q contains %q; want %q", entry.Name, actual, contents)
			}
		}
	}
	local := t.TempDir()
	archive := filepath.Join(local, "site.zip")
	must(t, os.WriteFile(archive, []byte("old archive"), 0600))
	var progress []string
	must(t, r.downloadDirectoryZIP(source, archive, func(name string) { progress = append(progress, name) }))
	reader, err := zip.OpenReader(archive)
	must(t, err)
	verify(&reader.Reader)
	must(t, reader.Close())
	if len(progress) != len(want) {
		t.Fatalf("got %d progress events; want %d", len(progress), len(want))
	}
	before, err := os.ReadFile(archive)
	must(t, err)
	if err := r.downloadDirectoryZIP(path.Join(source, "index.html"), archive, nil); err == nil {
		t.Fatal("file was accepted as an archive source directory")
	}
	after, err := os.ReadFile(archive)
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Fatal("failed download replaced the existing ZIP")
	}
	temps, err := filepath.Glob(filepath.Join(local, ".siteuploader-*"))
	must(t, err)
	if len(temps) != 0 {
		t.Fatalf("failed download left temporary files: %v", temps)
	}

	a := &application{host: "127.0.0.1:49999", token: "archive-test", remote: r, dir: parent}
	handler := a.handler(http.NotFoundHandler())
	for _, current := range []bool{false, true} {
		input := action{Name: "site"}
		a.dir = parent
		if current {
			input = action{Path: "."}
			a.dir = source
		}
		body, err := json.Marshal(input)
		must(t, err)
		req := httptest.NewRequest(http.MethodPost, "http://"+a.host+"/api/download-ticket", bytes.NewReader(body))
		req.Header.Set("X-Site-Uploader", a.token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("download ticket failed: %d %s", rec.Code, rec.Body.String())
		}
		var ticket struct {
			URL string `json:"url"`
		}
		must(t, json.Unmarshal(rec.Body.Bytes(), &ticket))
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://"+a.host+ticket.URL, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
			t.Fatalf("ZIP download failed: %d %s", rec.Code, rec.Body.String())
		}
		_, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
		must(t, err)
		if params["filename"] != "site.zip" {
			t.Fatalf("unexpected ZIP download name %q", params["filename"])
		}
		reader, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
		must(t, err)
		verify(reader)
	}
}

func TestInterruptedLocalDownload(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "existing.zip")
	must(t, os.WriteFile(target, []byte("keep existing download"), 0600))
	err := saveLocalDownload(target, func(out io.Writer) error {
		if _, err := out.Write([]byte("partial download")); err != nil {
			return err
		}
		return errors.New("test interruption")
	})
	if err == nil {
		t.Fatal("interrupted download reported success")
	}
	actual, err := os.ReadFile(target)
	must(t, err)
	if string(actual) != "keep existing download" {
		t.Fatal("partial download replaced the original")
	}
	files, err := os.ReadDir(dir)
	must(t, err)
	if len(files) != 1 {
		t.Fatal("interrupted download left temporary files")
	}
}

func TestZIPPreservesLinks(t *testing.T) {
	clientSocket, serverSocket := net.Pipe()
	server := sftp.NewRequestServer(serverSocket, sftp.InMemHandler())
	go server.Serve()
	t.Cleanup(func() { _ = server.Close(); _ = serverSocket.Close() })
	client, err := sftp.NewClientPipe(clientSocket, clientSocket)
	must(t, err)
	t.Cleanup(func() { _ = client.Close(); _ = clientSocket.Close() })
	r := &remote{Client: client, socket: clientSocket}
	must(t, r.Mkdir("/site"))
	must(t, r.Symlink("/site", "/site/loop"))
	must(t, r.Symlink("/missing-target", "/site/broken"))
	var data bytes.Buffer
	must(t, r.writeDirectoryZIP("/site", &data, nil))
	archive, err := zip.NewReader(bytes.NewReader(data.Bytes()), int64(data.Len()))
	must(t, err)
	if len(archive.File) != 3 {
		t.Fatalf("expected the root directory and two links, got %d entries", len(archive.File))
	}
	for _, entry := range archive.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%q is not stored as a symbolic link", entry.Name)
		}
		file, err := entry.Open()
		must(t, err)
		target, err := io.ReadAll(file)
		must(t, err)
		must(t, file.Close())
		want := "/site"
		if entry.Name == "site/broken" {
			want = "/missing-target"
		}
		if string(target) != want {
			t.Fatalf("link %s targets %q; want %q", entry.Name, target, want)
		}
	}
}
