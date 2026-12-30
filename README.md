# yada

Yet another device app. It connects to Android devices over USB or Wi-Fi and uses them from a Linux PC, with adb and scrcpy underneath.

```
yada setup tab                       once, over USB
yada connect                         later, over Wi-Fi
yada control tab,fold                PC keyboard + mouse on the devices, no window
yada mirror fold --fast              the screen in a window
yada webcam tab --front --mic        camera and microphone in PC apps
```

`yada help` lists every command.

## Install

```
./install.sh
```

It needs Go, gcc, adb, xclip, pw-loopback, and scrcpy. The webcam also needs v4l2loopback. The label on screen needs GTK 3 for Python.

Two scrcpy versions are in use:

| Version | Used by | Reason |
|---|---|---|
| 3.3.4 from apt, `/usr/bin/scrcpy` | `use`, `webcam`, `mic`, `control` | `shim/grab.c` and `PULSE_SINK` only work with its shared SDL2. `control` speaks the 3.3.4 protocol. |
| The one in `PATH`, 5.2 here | `mirror`, `camera` | It has Right Ctrl + Q to quit. |

If apt updates scrcpy, change `serverVersion` in `internal/control/phone.go` and run the device test.

## Config

Devices, default args, and custom flags are in `~/.config/yada/devices`. `devices.example` explains the format.

## Code

| Path | What it does |
|---|---|
| `cmd/yada` | commands, help, tab completion |
| `internal/config` | reads the config, expands custom flags |
| `internal/adb` | finds devices, connects over USB and Wi-Fi |
| `internal/scrcpy` | `mirror`, `use`, `camera`, `webcam`, `mic` |
| `internal/control` | keyboard and mouse without a window |
| `internal/indicator` | the label on screen, in Python because GTK draws it |
| `internal/ui` | colors, tables, progress |
| `shim/grab.c` | loaded into scrcpy by `use`, so Alt+Tab and Super reach the device |

## Notes

- **Control.** A helper runs through sudo, opens the input devices, and passes them to the normal process, which then grabs them. The kernel gives them back when that process ends for any reason. A watchdog ends it after 5 seconds without a response. Touchpads stay with the PC.
- **Webcam with microphone.** Both scrcpy servers use the same file on the device, so the microphone starts only after the webcam's server has loaded and deleted it.
- **Wi-Fi ADB.** `setup` uses `adb tcpip 5555`, which is not encrypted. The device only accepts PCs it has allowed, but someone on the same network can read the traffic. The PC does not verify the device either, so another machine that takes over its IP address could pose as it and receive what you type and the clipboard. Use it on networks you trust. Android's encrypted wireless debugging needs a pairing code and changes its port.

The bash and Python version that came before this is at the git tag `phone-bash`.
