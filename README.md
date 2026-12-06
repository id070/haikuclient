# haikuclient

Read-only IMAP-клиент для Windows 10/11 (x64): один `haikuclient.exe`, без установщика. Go + Wails v2 + Svelte. Письма только читаются, на сервере ничего не меняется (`BODY.PEEK`, без STORE/EXPUNGE/APPEND). Интерфейс на русском.

A read-only IMAP mail client for Windows 10/11 (x64), shipped as a single exe with no installer. Data and log: `%APPDATA%\haikuclient\`.

## Сборка / Build

Go 1.26+, Node 22, Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`).

```
go test ./...
(cd frontend && npm ci && npm test)
wails build -platform windows/amd64 -clean -ldflags "-s -w"   # build/bin/haikuclient.exe
```

CI (GitHub Actions) собирает exe и публикует артефакт `haikuclient`.

## Проверка / Manual verification

См. [docs/manual-test.md](docs/manual-test.md).
