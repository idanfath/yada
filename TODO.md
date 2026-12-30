# TODO

- Switch devices by pushing the mouse against a screen edge. The PC side can use a 1 px X11 popup, like the label. The device side needs the cursor position. On the Fold it is the "Sprite" layer in `dumpsys SurfaceFlinger`, which takes about 80 ms. Xiaomi draws the cursor in a full-screen MAGICPOINTER layer, so the tablet needs a small app with a 1 px overlay.
- Encrypt and verify Wi-Fi connections. Android's wireless debugging encrypts with TLS and accepts the same key as USB, so it may work without a pairing code. This is not tested. Its port changes, but `getprop service.adb.tls.port` gives it over USB. adb on the PC accepts any certificate, so this does not prove that the device is yours. yada would need its own check for that.
