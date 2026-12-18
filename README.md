# Samsung CSC Manager

[Download for Windows x64](https://github.com/denSxS/samsung-csc-manager/releases/latest) · [Русский](#русский) · [MIT](LICENSE)

Read or change the active region code (CSC) on a Samsung Galaxy over USB. No root or installation required.

## Quick start

1. On Windows 10 or 11, run `csc-manager.exe`. Connect your unlocked phone in **File transfer** mode.
2. Refresh the ports and run diagnostics to check the model and current CSC. This step is read-only.
3. To change regions, enable USB debugging and make sure `adb` is on your PATH. Choose a CSC reported by the phone, preview the commands and confirm.
4. After the phone restarts, reconnect it and verify the active CSC.

**Back up first.** There is no automatic rollback. Some firmware versions reject changes. Switching regions may affect calls, Samsung Wallet and updates.

## Русский

[Скачать для Windows x64](https://github.com/denSxS/samsung-csc-manager/releases/latest)

Программа показывает и меняет активный код региона (CSC) на Samsung Galaxy по USB. Установка и root-права не нужны.

1. Запустите `csc-manager.exe` в Windows 10 или 11. Разблокируйте телефон и подключите его в режиме **«Передача файлов»**.
2. Нажмите **«Обновить порты»**, затем **«Диагностика (чтение)»**. Проверьте модель и текущий CSC. Диагностика ничего не меняет.
3. Для смены региона включите отладку по USB и добавьте `adb` в PATH. Выберите CSC из списка телефона, откройте **«Предпросмотр команд»** и подтвердите смену.
4. После перезагрузки подключите телефон заново и нажмите **«Проверить результат»**.

**Сначала сделайте резервную копию.** Автоматического отката нет. Некоторые прошивки блокируют смену CSC. Регион может влиять на звонки, Samsung Wallet и обновления.

[Ограничения](docs/LIMITATIONS.md) · [История изменений](docs/CHANGELOG.md) · [Сборка](build/build.sh)
