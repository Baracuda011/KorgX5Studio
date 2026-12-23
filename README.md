# Korg X5 Studio

Back up, restore and convert the sounds of the Korg X5D. Works offline. Unofficial project, not affiliated with Korg. Current version: 0.10.0. The macOS app is a preview: keyboard backup and sending banks work with a real instrument.

## Download and install

| System | Download |
| --- | --- |
| Windows 10 or 11, 64-bit | [Korg-X5-Studio-Windows.zip](https://github.com/Baracuda011/KorgX5Studio/releases/latest/download/Korg-X5-Studio-Windows.zip) |
| macOS 12 or newer, Intel and Apple Silicon (preview) | [Korg-X5-Studio-macOS.zip](https://github.com/Baracuda011/KorgX5Studio/releases/latest/download/Korg-X5-Studio-macOS.zip) |

The apps are not signed with a paid certificate yet, so the system shows a warning the first time you open them. Download only from this page.

**Windows**

1. Right-click the ZIP, choose **Extract All**, and open the extracted folder.
2. Open `Korg-X5-Studio.exe`. There is no installer.
3. If you see "Windows protected your PC", choose **More info**, then **Run anyway**.

**macOS**

1. Open the ZIP and move **Korg X5 Studio** to the **Applications** folder.
2. If System Settings is open, quit it. Then open the app. macOS blocks it the first time: choose **Done**, not **Move to Trash**.
3. Open **System Settings > Privacy & Security** (**System Preferences > Security & Privacy** on macOS 12) and scroll down to **Security**. Next to "Korg X5 Studio was blocked", choose **Open Anyway** and confirm with an administrator password.

**Open Anyway** appears only after you close the warning, and only for about an hour. If it is missing, repeat steps 2 and 3. Always extract the ZIP on the Mac itself: extracting it on Windows can break the app.

Back up your keyboard before you send anything to it.

## If the app does not start

**macOS**

- **"can't be opened" with the code -47:** macOS thinks the app is still in use, for example by an older copy or by an unfinished extraction. Quit every copy of the app (Command-Q), delete the extra copies from **Downloads** (names that end in -2, -3 and so on), move the app to **Applications** and open it from there. If the message stays, restart the Mac and try again.
- **"damaged and can't be opened", or nothing happens:** the app was probably broken while it was extracted. Download the ZIP again and open it on the Mac with a double-click. Other unzip programs, and extracting on Windows, can break it.

**Windows**

- **"Smart App Control blocked an app":** this Windows 11 feature has no **Run anyway** option for apps without a paid signature. It can only be turned off for all apps, in **Windows Security > App & browser control > Smart App Control settings**. Decide for yourself if you want that; on some Windows versions it is hard to turn back on.
- **The antivirus deletes or blocks the app:** virus scanners sometimes report programs written in Go by mistake. Download only from this page and compare the SHA-256 checksum in the release notes, for example with `Get-FileHash Korg-X5-Studio-Windows.zip` in PowerShell. If it matches, report the false alarm to the maker of the antivirus.
- **"The specified device is already in use":** Windows lets only one program at a time use a MIDI interface. Close other music programs, and browser tabs that use MIDI, then choose **Refresh**.

## Back up your keyboard

1. Connect both MIDI cables: keyboard OUT to interface IN, and keyboard IN to interface OUT.
2. On the keyboard, enable System Exclusive (**EX: ENA**) in GLOBAL mode and note its MIDI channel.
3. In the app, select the MIDI output, the MIDI input and the same MIDI channel, then choose **Back up keyboard** (**Back up** on macOS).
4. The app reads all programs, combinations, drum kits, Multi and Global settings. This takes about 20 seconds.
5. Check what you want to keep and save it as a `.syx` file. **Restore backup** writes it back later.

Reading uses only the dump requests documented in the Korg X5D manual and never changes the keyboard. Sounds that you edited but did not write to memory are not included, and neither are the MIDI channel and the memory protection settings, because the keyboard does not send them. For a safe backup, keep everything selected. If you save only some of the programs or combinations, use **Send SYX file** to write only those slots.

With only one cable, or for other data, use **Receive manually** and start the data dump on the keyboard.

Reading was tested with a real keyboard on Windows and on macOS.

## Restore a backup

A restore replaces the sounds and settings that are now in the keyboard. Back up the keyboard first if you want to keep them.

1. Connect both MIDI cables, enable System Exclusive (**EX: ENA**) and turn off memory protection in GLOBAL mode.
2. Choose **Restore backup** (**Restore** on macOS) and select the `.syx` file.
3. Check what you want to restore. Everything is selected at first.
4. The app checks the connection, writes the backup, and then reads the keyboard again and compares every byte. This takes about a minute, or two in slow mode. Do not play or press buttons until it finishes.

The app writes nothing if the keyboard does not answer. It stops if the keyboard refuses the data. At the end it tells you if everything matches or which sounds are different. The backup is adapted to the MIDI channel selected in the app, and the file itself is not changed.

Restore accepts files with all programs, combinations and drum kits: backups made by this app and fully converted X5 / 05R banks. Use **Send SYX file** for other files. Restoring has been tested with a virtual keyboard only.

## The keyboard does not react

1. Select the MIDI output, the MIDI input and the MIDI channel, then choose **Test connection** and press a few keys on the keyboard. The test sends two questions from the Korg manual and changes nothing. It tells you if the connection, the channel or the keyboard settings are the problem.
2. The plug marked **OUT** goes into MIDI IN of the keyboard, and the plug marked **IN** goes into MIDI OUT.
3. If the test is OK but the sounds do not change, send the file with **Slow mode** on and processing confirmation off. Turn off memory protection in GLOBAL mode.

When a MIDI input is selected, the app also listens while it sends. At the end it tells you if the keyboard confirmed the data, refused it, or did not answer.

**Roland UM-ONE mk2:** the switch on the interface chooses the driver. **COMP** needs the driver from Roland, **TAB** uses the one built into the system. Unplug USB before you move the switch. Users of other programs [report](https://github.com/asb2m10/dexed/issues/157) that this interface loses long SysEx messages on macOS and Linux, so use slow mode with it. On a Mac, the log shows which driver is in use.

## Cheap USB MIDI cables

Some inexpensive USB MIDI cables cannot store a long SysEx message. They lose part of it when a computer sends faster than the MIDI connection can carry it. The keyboard then reports an error, or sounds end up wrong. If that happens:

1. Check **Slow mode** and send the file again. The app then sends small parts with short pauses, and a full bank file takes up to a minute.
2. **Pause between messages** does not help with this problem. It only adds a pause between messages, and one message can contain a whole bank of sounds.

When you receive a backup, the app compares each complete bank with its known size and warns you if the cable lost data. If you see the warning, receive the backup again and do not use the damaged one. The check detects missing bytes, not changed ones. It cannot repair the data, and slow mode has no effect on receiving: if the warning keeps coming back, use a better interface.

Slow mode is tested with virtual MIDI devices. Reports from real cables are welcome.

## Features

- Legacy `.X5` and `.05R` 30,891-byte bank layout, 100 programs, 100 combinations, two drum kits together.
- Review and select individual sounds, keep original memory slots. Full-bank output retains the tested reference bytes.
- Batch conversion and drag-and-drop; save alongside each source, never overwrite existing files.
- Keyboard backup: reads the whole memory and saves the sounds and settings you select.
- Restore of a whole backup or selected parts, checked by reading the keyboard again.
- SysEx send/receive, adjustable pause between messages (10–60,000 ms, step 10), optional Korg acknowledgements disabled by default, persistent diagnostics.
- Connection test, and a clear result after each transfer.
- Optional slow mode for interfaces that lose data, and a size check for received bank dumps.
- No internet or cloud service required at runtime. Global and Multi settings excluded from legacy conversion. Arbitrary compatible `.syx` files may contain other settings.

Back up the instrument before sending. Selected combinations may depend on programs or drums not included in the export. Transport completion is not proof that the instrument accepted the data. Verify memory locations after writing. Do not use factory reset commands to test communication.

## Screenshots

| | Main window | Bank review before export |
| --- | --- | --- |
| **Windows** | <img src="docs/images/windows-main.png" alt="Windows main window with bank conversion, MIDI port selection and transfer controls" width="400"> | <img src="docs/images/windows-review.png" alt="Windows review window listing the sounds of a bank with a checkbox for each one" width="400"> |
| **macOS** (preview) | <img src="docs/images/macos-main.png" alt="macOS main window with bank conversion, MIDI port selection and transfer controls" width="400"> | <img src="docs/images/macos-review.png" alt="macOS review dialog listing the sounds of a bank with a checkbox for each one" width="400"> |

## Structure

- `core.go`: shared production conversion, validation, message splitting and acknowledgement rules, extracted from the Windows v0.8 source.
- `restore.go`: shared restore checks, comparison and progress estimate.
- `resources/`: Windows icon and manifest. `go run resources/winres.go` packs them into `resource_windows_amd64.syso`.
- `connection.go`: shared connection test and the result of a transfer.
- `backup.go`: shared read requests, reply checks and selective backup files.
- `main_windows.go`: original Win32/WinMM frontend and transfer handling.
- `main_other.go`: JSON bridge for the shared Go core on macOS (also usable as a CLI on Linux).
- `macos/Studio.m`: native AppKit/CoreMIDI frontend. Uses the Go helper locally, not a web server. The legacy MIDI 1.0 byte-stream CoreMIDI API is intentional for this instrument.
- `macos/build.sh`: produces one universal Intel / Apple Silicon `.app` in a ZIP; macOS 12 or newer target.
- `.github/workflows/build.yml`: separate Windows and macOS build jobs with tests and downloadable artifacts.

## Build

Requires Go 1.23 or newer. No external Go dependencies.

Windows PowerShell:

```powershell
go test -v ./...
go build -trimpath -ldflags='-H windowsgui' -o Korg-X5-Studio.exe .
```

macOS with Apple Command Line Tools and Go:

```sh
bash macos/build.sh
```

The build script uses ad-hoc signing for testing only. For distribution to other users, add a Developer ID certificate and Apple notarization; do not disable Gatekeeper globally. A Mac running Audio MIDI Setup must see the connected interface.

## Tests

`go test -v ./...` uses locally generated synthetic bank data. To run real reference tests, set `KORG_REFERENCE_DIR` to a local directory containing `JAYB.X5`, `JayB_X5D.syx`, and `BOSNA.05R`. These files are **not** distributed in this repository. Synthetic tests do not establish hardware compatibility. Windows tests also send through the real Windows MIDI API, only to the software synthesizer built into Windows. They are skipped where it cannot be opened, for example on the GitHub runner, so run them on a Windows computer with sound before a release. On macOS, `macos/capture_test.m` runs the app code against a virtual CoreMIDI instrument.

## Build artifacts on GitHub

Every pull request and every push to `main` is built, except changes that only touch Markdown files. Open **Actions**, select **Build desktop applications**, open the run, and download the artifacts once both jobs pass. Artifacts are kept for 30 days and are not public releases.

The workflow uses only standard GitHub-hosted runners, which are free for public repositories. Both builds use the exact Go version from the `toolchain` line in `go.mod`. Stay on Go 1.26 while the app supports macOS 12, because Go 1.27 requires macOS 13.

## Logs

- Windows: `%LOCALAPPDATA%\KorgX5Studio\Logs\`
- macOS: `~/Library/Logs/KorgX5Studio/`

Both platforms expose an Open log folder button. Logs stay local and may contain file paths or MIDI endpoint names. Review before sharing.

## Known limitations

Restoring a backup was not yet tested with a real instrument. On macOS, drag-and-drop still needs testing on a real Mac. Stopping a Mac send prevents further messages after the currently submitted SysEx finishes. The Mac capture cannot establish that an entire instrument bank was transmitted merely from valid message boundaries. Mac native file chooser opens the last export folder but does not preselect the file. No proprietary sound banks or original Korg documentation are included.

## License

Copyright (C) 2026 Baracuda011

Korg X5 Studio is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [LICENSE](LICENSE) for the full text.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. It writes to instrument memory, so always back up your instrument first.

The license covers this program only, not sound banks converted or transferred with it. Korg is a trademark of its respective owner and is used here only to identify compatible instruments.
