# jlog

Простой уровневый логгер для Go без внешних зависимостей.

## Поведение

- Если процесс запущен под systemd (заданы `INVOCATION_ID` или `JOURNAL_STREAM`)
  либо установлена переменная `JLOGSD`, сообщения пишутся в syslog
  (facility `LOG_USER`).
- Иначе сообщения пишутся в `stdout` с временной меткой RFC3339
  (с миллисекундами). В syslog временную метку добавляет сам демон.
- Формат строки: `ПРЕФИКС: каталог/файл.go:строка: сообщение`, где префикс — `EMR`, `ALR`, `CRT`, `ERR`, `WRN`, `NTC`, `INF` или `DBG`.
- Если syslog недоступен, пишется предупреждение в `stderr` и используется `stdout`.

## Уровни

`Emerg`, `Alert`, `Crit`, `Error`, `Warning`, `Notice`, `Info`, `Debug` —
каждый с вариантом `...f(format, args...)`. `Fatal`/`Fatalf` пишут на уровне
`Emerg` и завершают процесс с кодом `1` (`defer` при этом не выполняются).

`Recover(f)` вызывает `f`, перехватывает панику и пишет её со стеком на уровне
`Crit`.

## Переменные окружения

| Переменная | Значение | Назначение |
| --- | --- | --- |
| `JLOG_LEVEL` | `debug` (по умолчанию), `info`, `notice`, `warning`, `error`, `crit`, `alert`, `emerg` | Минимальный уровень; сообщения менее важные, чем порог, отбрасываются. Также принимаются `warn`, `err`, `critical`, `emergency`, `fatal`. |
| `JLOGSD` | любое непустое | Принудительно использовать syslog (совместимость со старым поведением). |
| `INVOCATION_ID`, `JOURNAL_STREAM` | выставляются systemd | Автоматическое включение syslog. |

## Пример

```go
package main

import "github.com/bendersilver/jlog"

func main() {
	defer jlog.Close()

	jlog.Info("starting")
	jlog.Infof("listening on %s", ":8080")

	jlog.Recover(func() {
		work()
	})
}
```

`Close()` закрывает текущее соединение с syslog; при следующей записи оно
откроется заново. Для `stdout`-режима `Close()` ничего не делает.

## Миграция с v0.1.x

Геттеры `EmergLogger()`, `AlertLogger()`, `CritLogger()`, `ErrLogger()`,
`WarningLogger()`, `NoticeLogger()`, `InfoLogger()`, `DebugLogger()` удалены;
используйте функции соответствующих уровней.

## Лицензия

MIT, см. [LICENSE](LICENSE).
