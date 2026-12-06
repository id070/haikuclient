# Сборка / Build

Go 1.26+, Node 22, Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`).

```
go test ./...
(cd frontend && npm ci && npm test)
wails build -platform windows/amd64 -clean -ldflags "-s -w"   # build/bin/haikuclient.exe
```

CI (GitHub Actions) собирает exe при каждом push (артефакт `haikuclient`) и прикрепляет его к каждому опубликованному релизу.

Ручная проверка: [manual-test.md](manual-test.md).
