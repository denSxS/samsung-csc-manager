# Отчёт о сборке и проверках

Среда: Linux 6.18.44-fc-v726 GNU/Linux; Go go1.27.4; дата 2026-11-20T16:50:48Z.
Сеть при сборке: офлайн (GOPROXY=off); зависимости из third_party/.

## Тесты (go test ./... -count=1)
```
?   	github.com/local/samsung-csc-manager/cmd/csc-manager	[no test files]
ok  	github.com/local/samsung-csc-manager/internal/app	2.411s
ok  	github.com/local/samsung-csc-manager/internal/atproto	1.012s
ok  	github.com/local/samsung-csc-manager/internal/cscdb	0.003s
ok  	github.com/local/samsung-csc-manager/internal/device	12.329s
?   	github.com/local/samsung-csc-manager/internal/transport	[no test files]
```

## go vet (host и windows)
```
$ go vet ./...
(exit 0)
$ GOOS=windows go vet ./...
(exit 0)
```

## staticcheck ./...
```
(exit 0)
```

## govulncheck (база Go vulndb, срез 2026-11-20)
```
$ govulncheck ./...
No vulnerabilities found.
$ govulncheck -mode binary dist/csc-manager.exe
No vulnerabilities found.
```

## Сборка Windows x64
```
$ CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
    -ldflags "-s -w -H windowsgui -X main.version=v1.0.0 -buildid=" -o dist/csc-manager.exe ./cmd/csc-manager
# Magic			020b	(PE32+)
# MajorSubsystemVersion	10
# MinorSubsystemVersion	0
# Subsystem		00000002	(Windows GUI)
# размер: 2731520 байт
```

Воспроизводимость: при фиксированной версии v1.0.0 два прогона дают байт-идентичный файл (проверено сравнением sha256).
