# TODO

## Next

- A new animated indicator for `control`, bottom left. The current one is a plain label.

## Later

- `control` and `webcam` without a password. A root-owned system service reads the keyboard, handles Right Ctrl itself, and passes keys on only while a device is active. It also loads and unloads the virtual webcams. Do not allow the current helper without a password, because any program running as the user could then read every keystroke.
- Until then, sudo runs `~/.local/bin/yada`, which the user can write to. A malicious program running as the user could replace it and wait for the next password. The service fixes this too, because root then only runs a root-owned file.
- Switch devices by pushing the mouse against a screen edge. The PC side can use a 1 px X11 popup, like the indicator. The device side needs the cursor position. On the Fold it is the "Sprite" layer in `dumpsys SurfaceFlinger`, which takes about 80 ms. Xiaomi draws the cursor in a full-screen MAGICPOINTER layer, so the tablet needs a small app with a 1 px overlay.
- The tablet's video encoder sometimes fails with `0x80001009` while it runs as a webcam, and scrcpy then stops. Restart it, or try another `--video-codec` or `--video-encoder`.
- Verify the device over Wi-Fi. Paired wireless debugging (`adb pair`) does this with TLS, but it needs a pairing code once and its port changes, so the port has to be found through mDNS.
