<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo-light.svg" width="360" alt="yada, yet another device app">
  </picture>
</p>

<p align="center">
  Use your Android phone and tablet from a Linux PC, over USB or Wi-Fi.<br>
  One keyboard and mouse for all of them, their screens in windows, their cameras as webcams.
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#commands">Commands</a> ·
  <a href="#config">Config</a> ·
  <a href="#how-control-works">How it works</a> ·
  <a href="#security">Security</a>
</p>

<p align="center">
  <img src="assets/terminal.png" width="700" alt="yada connect and yada control in a terminal">
</p>

## What it does

- **Control without a window.** Tap Right Ctrl and the PC's keyboard and mouse move to the tablet. Tap it again and they are back. Copied text follows.
- **Several devices at once.** `tab,fold` works in every command that opens something, and each device can have its own options.
- **Phone camera as a webcam.** The camera and microphone show up in PC apps. The virtual webcam exists only while you use it.
- **Your own flags.** Define `--fast` once per device in the config and use it anywhere.
- **Trusted networks.** yada reaches devices over Wi-Fi only on networks you said yes to.

While you control a device, a small label in the corner says which one:

<p align="center">
  <img src="assets/indicator.gif" width="480" alt="The label changes from tab to fold, then shows a lost and restored connection">
</p>

## Install

```sh
./install.sh
```

It builds yada, installs it to `~/.local/bin`, and asks for your password once to install a small [system service](#security). Run it again to update.

| Needs | For |
|---|---|
| Go, gcc | building |
| adb, NetworkManager, xclip | connecting, trusted networks, clipboard |
| scrcpy 3.3.4 from apt | `control`, `use`, `webcam`, `mic` |
| a newer scrcpy in `PATH`, optional | `mirror`, `camera`. 5.x adds Right Ctrl + Q to quit |
| v4l2loopback 0.13 or newer | `webcam` |
| PipeWire (`pw-loopback`) | `mic` |
| GTK 3 for Python | the label on screen |

## Quick start

1. Turn on USB debugging on the device and plug it in.
2. Run `yada setup` to see its model, and add it to `~/.config/yada/devices`:
   ```
   tab   23043RP34G
   ```
3. Run `yada setup tab`. It asks whether to trust the network you are on, then turns on Wi-Fi ADB.
4. Unplug the cable and run `yada control tab`.

After the device restarts, Wi-Fi ADB is off. Plug it in and run `yada setup tab` again. [Encrypted Wi-Fi](#encrypted-wi-fi) may come back by itself.

## Commands

Run `yada` for the [menu](#menu), or use the commands:

| Command | |
|---|---|
| `yada setup [device]` | list devices on USB, or set one up for Wi-Fi |
| `yada connect [device,...]` | reconnect over Wi-Fi |
| `yada list` | show devices and how they are connected |
| `yada wifi` | show trusted networks |
| `yada wifi add`, `yada wifi remove` | trust the network you are on, or stop trusting one |
| `yada encrypt [on\|off]` | encrypt Wi-Fi connections, [experimental](#encrypted-wi-fi) |
| `yada control <device,...>` | keyboard and mouse on the devices, no window |
| `yada use <devices> [args]` | mirror with the keyboard and mouse captured |
| `yada mirror <devices> [args]` | show the screen |
| `yada camera <devices> [args]` | show the camera |
| `yada webcam <devices> [args]` | camera as a webcam, no window |
| `yada mic <devices> [args]` | microphone in PC apps |
| `yada adb <device> <args...>` | run an adb command on the device |

Args go to scrcpy and belong to the devices just before them:

```sh
yada mirror tab,fold --fast              # both
yada webcam tab --front fold --back      # each its own
```

Options for `camera` and `webcam`:

| Option | |
|---|---|
| `--front`, `--back` | which camera, back if omitted |
| `--rotate=90`, `180`, `270` | turn the picture clockwise |
| `--flip`, `--no-flip` | mirror the picture left to right |
| `--crop=square`, `4:3`, `16:9`, `3:4`, `9:16`, ... | cut the picture to this shape, from the middle |
| `--crop=WIDTH:HEIGHT:X:Y` | cut out these pixels, before any rotation |
| `--zoom=1.5` | zoom into the middle, from 1 to 4 |
| `--mic` | `webcam` only, add the microphone |
| `--preview` | `webcam` only, show the picture on the PC. Closing it stops the webcam |

Cropping and zooming throw pixels away. `--zoom=2` on a 1280x720 picture leaves 640x360. A larger `--camera-size` keeps more detail. `--crop=off` and `--zoom=1` undo what the config sets.

Fish completes commands, devices, and your own flags.

### Menu

`yada` without a command opens a menu in the terminal. Devices go down, actions go across, and the options below belong to the selected cell. The mouse works too.

| Keys | |
|---|---|
| arrows | pick a device and an action |
| Enter | start it, or stop it if it runs |
| Tab | change the options first |
| Space | mark devices, Enter then starts the action on all of them |
| r | reconnect devices that are offline |
| l | output of everything that runs |
| s | encryption, trusted networks, and devices |
| q | quit, which stops everything started from the menu |

Several things can run at once. Default args are shown in the settings, and `e` opens the config to change them.

### Keys in `control`

| Keys | |
|---|---|
| Right Ctrl | switch between the PC and the last device |
| Right Ctrl + 1, 2, ... | go to that device, in the order you typed them |
| Right Ctrl + 0 | go to the PC |
| Right Ctrl + H, B, S | Home, Back, Recents |
| Right Ctrl + Q | quit |

## Config

Everything is in `~/.config/yada/devices`:

```
# name    model
tab       23043RP34G
fold      SM_F936*

# devices  commands       flag     scrcpy args
*          mirror,use     default  --window-max=1200x800
tab        mirror,use     default  -b 4M --max-fps=45
fold,tab   mirror,use     --fast   -m 1024 --no-audio
fold       webcam,camera  default  --crop=4:3 --zoom=1.5

# networks where yada may reach devices over Wi-Fi
@wifi  Home 5G
```

`default` always applies. Other flags apply when you type them. `--window-max` is yada's own option and keeps the window within that size.

### Encrypted Wi-Fi

This is experimental and off by default. To try it, connect your devices and run `yada encrypt on`. `yada encrypt off` goes back. It is the line `@encrypt on` in the config.

yada then uses Android's wireless debugging, which encrypts the connection, and turns it on for connected devices. Tap Allow if the device asks. For a device that was not connected, run `yada setup`. There is no pairing code, because the device already knows this PC from USB.

yada remembers the port. If the port or the IP changed, it looks for the device on the network, or asks it over the old connection. When nothing works, it falls back to the unencrypted connection and says so. `yada list` shows which connections are encrypted.

## How `control` works

```mermaid
flowchart LR
    K[Keyboard and mouse] --> S[yadad<br>system service]
    S -->|only while a device is active| Y[yada control]
    Y -->|adb| T[tab]
    Y -->|adb| F[fold]
    Y --> L[Label on screen]
```

`yadad` watches for Right Ctrl. When you switch to a device, it takes the keyboard and mouse away from the PC and passes their events to `yada`, which sends them to a scrcpy server on the device. The server creates a real keyboard and mouse there, so shortcuts work.

The PC gets its keyboard and mouse back when you switch, when `yada` ends or crashes, and when it stops responding for 5 seconds. Touchpads always stay with the PC.

## Security

- **The service.** `yadad` runs as root because it reads input devices and adds virtual webcams. A separate unit loads the v4l2loopback module, so `yadad` itself cannot load kernel modules. It adds and removes only its own webcams, so other apps can use the module at the same time. systemd starts it on demand, only your user can talk to it, and it stops when idle. It sends nothing while you are on the PC, and only a real press of Right Ctrl starts sending. No program can start that by itself.
- **Wi-Fi ADB.** The connection is not encrypted unless you turn on [encrypted Wi-Fi](#encrypted-wi-fi), and the PC never verifies the device. Another machine on the same network could read the traffic or pose as your device. Encryption only stops the reading. That is why yada asks before it uses a network. Names can be copied, so this protects against using the wrong network by accident, not against a targeted attack. Over USB none of this applies.

A trusted Wi-Fi is known by its NetworkManager name, and a wired network by its name and the address of its router.

## Development

| Path | |
|---|---|
| `cmd/yada`, `cmd/yadad` | the command and the service |
| `internal/config`, `internal/network`, `internal/adb` | config, trusted networks, connections |
| `internal/tui` | the menu |
| `internal/scrcpy` | `mirror`, `use`, `camera`, `webcam`, `mic` |
| `internal/control`, `internal/daemon`, `internal/protocol` | `control`, the service, and what they say to each other |
| `internal/indicator` | the label, in Python because GTK draws it |
| `shim/grab.c` | loaded into scrcpy by `use`, so Alt+Tab and Super reach the device |

```sh
go test -race ./...
YADA_TEST_DEVICES=tab,fold go test -count=1 -run OnDevices ./internal/control
```

The second one types on two real devices.

- `use`, `webcam`, and `mic` stay on scrcpy 3.3.4 because `shim/grab.c` and `PULSE_SINK` only work with its shared SDL2. `control` speaks the 3.3.4 protocol. If apt updates scrcpy, change `serverVersion` in `internal/control/phone.go` and run the device test.
- A device with its screen off may not answer when yada looks for it on the network, but the connection still works. That is why yada remembers the port. adb from Ubuntu can't look for devices, so yada does it itself.
- The menu runs every action as its own `yada` command, so an action behaves the same in both. It starts them from one thread that never ends, because Linux ends them when the thread that started them ends. That is how they stop even if the menu is killed.
- Two scrcpy servers on one device share one file, so the menu waits 4 seconds between two starts on the same device. `webcam --mic` starts the microphone only after the webcam's server has loaded and deleted it.
- The Xiaomi Pad 6 sometimes stops its video encoder just after the camera starts, with `CVP metadata not available` in logcat. `camera` and `webcam` start again when the connection drops in the first 10 seconds, up to three tries.
- The bash and Python version from before is at the git tag `phone-bash`.

## Credits

[scrcpy](https://github.com/Genymobile/scrcpy) does the mirroring, and its server runs on the device in `control` too.
