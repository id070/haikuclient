# haikuclient

A read-only IMAP mail client for Windows 10/11 (x64), built with Go, Wails v2 and Svelte/TypeScript. It ships as a single `haikuclient.exe` with no installer.

## Build

Requires Go 1.26+, Node 22 and the Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`).

```
go test ./...
wails dev                                   # live development
wails build -platform windows/amd64 -clean  # produces build/bin/haikuclient.exe
```
