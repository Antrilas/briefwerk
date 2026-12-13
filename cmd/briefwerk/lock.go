package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// errLocked: ein anderer Briefwerk-Prozess nutzt den Datenordner.
var errLocked = errors.New("Briefwerk läuft noch mit diesem Datenordner – bitte zuerst stoppen (docker compose stop briefwerk)")

// lockDataDir sperrt den Datenordner exklusiv (flock). Die Sperre gilt auch
// zwischen Containern mit demselben Volume und endet mit dem Prozess.
func lockDataDir(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLocked
		}
		return nil, err
	}
	return f, nil
}
