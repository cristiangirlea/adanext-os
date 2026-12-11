package main

import "golang.org/x/sys/windows"

func hasConsole() bool {
	console, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
	return console != 0
}
