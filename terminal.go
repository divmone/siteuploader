package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

func profileSSHOptions(name string) (connectionOptions, string, error) {
	prefs, err := loadPreferences()
	if err != nil {
		return connectionOptions{}, "", err
	}
	index := prefs.profileIndex(name)
	if index < 0 {
		return connectionOptions{}, "", fmt.Errorf("профиль %q не найден", name)
	}
	item := prefs.Profiles[index]
	fields, err := normalizeFields(item.connectionFields)
	if err != nil {
		return connectionOptions{}, "", err
	}
	address := net.JoinHostPort(strings.ToLower(fields.Host), fields.Port)
	pin := prefs.Fingerprints[address]
	if pin == "" {
		return connectionOptions{}, "", errors.New("сначала подтвердите ключ сервера через профиль в приложении")
	}
	var secret string
	if len(item.ProtectedSecret) > 0 {
		secret, err = unprotectSecret(item.ProtectedSecret, item.credentialScope())
		if err != nil {
			return connectionOptions{}, "", fmt.Errorf("чтение сохранённого пароля: %w", err)
		}
	} else if item.KeyPath == "" {
		return connectionOptions{}, "", errors.New("в профиле нет сохранённого пароля или SSH-ключа")
	}
	return connectionOptions{address, fields.User, secret, fields.KeyPath}, pin, nil
}

func runProfileShell(name string) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("запустите SSH-режим в окне PowerShell или терминала")
	}
	options, pin, err := profileSSHOptions(name)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "Подключение к %s@%s через профиль %q…\n", options.user, options.address, name)
	client, socket, err := connectSSH(options, pin)
	if err != nil {
		return err
	}
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("сервер отклонил SSH-сеанс: %w", err)
	}
	defer session.Close()
	width, height, err := term.GetSize(fd)
	if err != nil || width < 1 || height < 1 {
		width, height = 100, 30
	}
	if err := session.RequestPty("xterm-256color", height, width, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		return fmt.Errorf("сервер отклонил терминал: %w", err)
	}
	previous, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, previous)
	session.Stdin, session.Stdout, session.Stderr = os.Stdin, os.Stdout, os.Stderr
	_ = socket.SetDeadline(time.Time{})
	if err := session.Shell(); err != nil {
		return fmt.Errorf("сервер отклонил запуск оболочки: %w", err)
	}
	return session.Wait()
}
