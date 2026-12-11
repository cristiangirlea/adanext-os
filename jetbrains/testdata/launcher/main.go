// The IDE fixture records exactly which launcher ran and its working directory.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/cristiangirlea/ada-os/internal/nowindow"
)

func main() {
	action := run
	if len(os.Args) == 2 && os.Args[1] == "stop" {
		action = stop
	}
	if err := action(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	bins := os.Getenv("ADANEXT_JETBRAINS_BIN")
	if bins == "" {
		return fmt.Errorf("ADANEXT_JETBRAINS_BIN is not set")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(bins, "launcher.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(log, "%t %s\n", hasConsole(), cwd)
	if closeErr := log.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(bins, "launcher.release")); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("IDE fixture did not release the launcher")
		}
		time.Sleep(50 * time.Millisecond)
	}
	binary := filepath.Join(bins, "adad")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	cmd := exec.Command(binary, os.Args[1:]...)
	nowindow.Set(cmd)
	return cmd.Run()
}
