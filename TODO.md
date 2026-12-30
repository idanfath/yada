# TODO

- Switch devices by pushing the mouse against a screen edge. The PC side can use a 1 px X11 popup, like the label. The device side needs the cursor position. On the Fold it is the "Sprite" layer in `dumpsys SurfaceFlinger`, which takes about 80 ms. Xiaomi draws the cursor in a full-screen MAGICPOINTER layer, so the tablet needs a small app with a 1 px overlay.
- Make `@encrypt on` the default. First find out if wireless debugging stays on after a device restarts, and if it holds up in daily use.
- Verify the device over Wi-Fi. adb accepts any certificate, and the device makes a new one each time its adb starts, so remembering it does not work. `setup` could store a secret on the device over USB, and yada could ask the device to hash a random number with it. This needs port 5555 closed, because a fake device could pass the question on to the real one through it.
