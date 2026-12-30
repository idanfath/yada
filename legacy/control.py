#!/usr/bin/python3 -I
"""Control an Android device with the PC keyboard + mouse, no window.

Run by `phone control <device,...>`. Runs as the user; a small root helper (this file with
--helper, through sudo) only opens the input devices and passes them over a socket.

Right Ctrl (tap)     switch between PC and the last device; copied text follows
Right Ctrl + 1 / 2   go to that device
Right Ctrl + 0       go to the PC
Right Ctrl + Q       quit          Right Ctrl + H / B / S   Home / Back / Recents

The kernel gives the keyboard and mouse back when this process ends for any
reason, and a watchdog kills it if it hangs.
"""
# TODO, maybe later:
# - No password: move reading the keyboard into a root-owned system service that
#   handles Right Ctrl itself and only passes keys on while a device is active.
#   Don't just allow the current helper without a password: any program running
#   as the user could then read every keystroke.
# - Switch by pushing the mouse against a screen edge. PC side: a 1 px X11 popup, like
#   indicator.py. Device side needs the cursor position: on the Fold it is the "Sprite"
#   layer in `dumpsys SurfaceFlinger` (~80 ms), but Xiaomi draws it in a full-screen
#   MAGICPOINTER layer, so the tablet needs a small app with a 1 px overlay at the edge.
import fcntl, glob, os, random, select, signal, socket, struct, subprocess, sys, tempfile, termios, threading, time

JAR, REMOTE = '/usr/share/scrcpy/scrcpy-server', '/data/local/tmp/phone-control.jar'
VERSION = '3.3.4'  # must match JAR
EVIOCGRAB, EVIOCGKEY = 0x40044590, 0x80604518
EVENT = struct.Struct('llHHi')
EV_SYN, EV_KEY, EV_REL = 0, 1, 2
RCTRL, Q = 97, 16
SHORTCUTS = {35: 3, 48: 4, 31: 187}  # H, B, S -> Android HOME, BACK, APP_SWITCH
WAKEUP = 224
KEYBOARD, MOUSE, MEDIA = 1, 2, 3  # UHID ids
DIGITS = {11: 0, **{code: code - 1 for code in range(2, 11)}}
COLORS = ('#2f6fed', '#c2561f', '#2a8a50', '#8a45b8')
CLIPBOARD_MAX = (1 << 18) - 14
PHONE = os.path.expanduser('~/.local/bin/phone')

# HID usage -> Linux key code, from the kernel's hid-input.c
_HID = [0, 0, 0, 0, 30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45,
        21, 44, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 28, 1, 14, 15, 57, 12, 13, 26, 27, 43, 43, 39, 40, 41, 51, 52, 53,
        58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 87, 88, 99, 70, 119, 110, 102, 104, 111, 107, 109, 106, 105,
        108, 103, 69, 98, 55, 74, 78, 96, 79, 80, 81, 75, 76, 77, 71, 72, 73, 82, 83, 86, 127]
USAGE = {}
for _u, _c in enumerate(_HID):
    if _c: USAGE.setdefault(_c, _u)
MODS = {29: 1, 42: 2, 56: 4, 125: 8, 97: 16, 54: 32, 100: 64, 126: 128}
# mute, volume down/up, next, play/pause, previous, stop -> HID consumer usage
MEDIA_KEYS = {113: 0xE2, 114: 0xEA, 115: 0xE9, 163: 0xB5, 164: 0xCD, 165: 0xB6, 166: 0xB7}
BUTTONS = {0x110: 1, 0x111: 2, 0x112: 4, 0x113: 8, 0x114: 16}

KEYBOARD_DESC = bytes.fromhex('05010906a101050719e029e71500250175019508810275089501810119002aff00150026ff0075089506'
                              '8100c0')
# 5 buttons, 16-bit x/y, 8-bit wheel and horizontal pan
MOUSE_DESC = bytes.fromhex('05010902a1010901a1000509190129051500250195057501810295017503810105010930093116018026ff7f'
                           '75109502810609381581257f750895018106050c0a380295018106c0c0')

MEDIA_DESC = bytes.fromhex('050c0901a101150026ff0319002aff03751095018100c0')


def bits(path):
    words = open(path).read().split()
    return sum(int(w, 16) << (64 * i) for i, w in enumerate(reversed(words)))


def input_devices():
    """Physical keyboards and mice, plus their volume keys. Touchpads are left to the PC."""
    found, media, ports = {}, [], set()
    for path in glob.glob('/sys/class/input/event*'):
        if '/devices/virtual/input/' in os.path.realpath(path): continue  # RustDesk and the like
        try:
            keys, rel = bits(path + '/device/capabilities/key'), bits(path + '/device/capabilities/rel')
            name, port = (open(f'{path}/device/{f}').read().strip() for f in ('name', 'phys'))
        except OSError: continue  # just unplugged
        node, port = '/dev/input/' + os.path.basename(path), port.split('/')[0]
        if (keys >> 30 & 1 and keys >> 44 & 1) or (rel & 3 == 3 and keys >> 0x110 & 1):  # A and Z, or x/y and left button
            found[node] = name; ports.add(port)
        elif keys >> 115 & 1: media.append((node, name, port))
    found.update((node, name) for node, name, port in media if port in ports)  # not headsets or the lid
    return found


def peer_uid(sock): return struct.unpack('3i', sock.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12))[1]


def helper(path):
    """Root side: send every input device, now and when plugged in, until the user side is gone."""
    sock = socket.socket(socket.AF_UNIX, socket.SOCK_SEQPACKET)
    sock.connect(path)
    if peer_uid(sock) != int(os.environ['SUDO_UID']): sys.exit('phone: unexpected peer')
    # Go to the background so sudo ends: while it runs it holds the terminal and swallows Ctrl+C
    if os.fork(): return
    os.setsid()
    null = os.open('/dev/null', os.O_RDWR)
    for fd in (0, 1, 2): os.dup2(null, fd)
    serve(sock)


def serve(sock):
    known = {}
    while True:
        now = {}
        for node, name in input_devices().items():
            try: st = os.stat(node); now[node] = (name, st.st_ino, st.st_rdev)  # replugged = new node
            except OSError: continue
            if known.get(node) == now[node]: continue
            try: fd = os.open(node, os.O_RDONLY | os.O_NONBLOCK | os.O_CLOEXEC)
            except OSError: del now[node]; continue
            # Our copy must be closed: a grab lasts until every copy is
            try: socket.send_fds(sock, [name.encode()], [fd])
            except OSError: return
            finally: os.close(fd)
        if not known:
            try: sock.send(b'\n')  # end of the first batch
            except OSError: return
        known = now or {None: None}
        if select.select([sock], [], [], 2)[0]: return


def grab(fd, on): fcntl.ioctl(fd, EVIOCGRAB, int(on))
def held(fd): return any(fcntl.ioctl(fd, EVIOCGKEY, bytes(96)))
def clamp(v, m): return max(-m, min(m, v))


class Phone:
    """A scrcpy server with only the control channel, exposing a UHID keyboard and mouse."""
    def __init__(self, serial):
        self.serial, self.sock, self.port, self.server = serial, None, None, None
        self.lock, self.inbox = threading.Lock(), b''

    def adb(self, *args):
        return subprocess.run(['adb', '-s', self.serial, *args], stdin=subprocess.DEVNULL, capture_output=True,
                              text=True, timeout=10, check=True).stdout.strip()

    def open(self):
        scid = '%08x' % random.randrange(1 << 31)
        self.adb('push', JAR, REMOTE)
        self.server = subprocess.Popen(
            ['adb', '-s', self.serial, 'shell', f'CLASSPATH={REMOTE} app_process / com.genymobile.scrcpy.Server '
             f'{VERSION} scid={scid} log_level=warn tunnel_forward=true video=false audio=false cleanup=false '
             'power_on=false send_device_meta=false clipboard_autosync=true'],
            stdin=subprocess.DEVNULL, start_new_session=True)
        self.port = self.adb('forward', 'tcp:0', f'localabstract:scrcpy_{scid}')
        for _ in range(80):
            self.sock = socket.create_connection(('127.0.0.1', int(self.port)), timeout=2)
            try:
                if self.sock.recv(1): break
            except OSError: pass
            self.sock.close(); time.sleep(.1)
        else: raise ConnectionError('the server did not start on the device')
        self.sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        for id_, name, desc in ((KEYBOARD, b'PC keyboard', KEYBOARD_DESC), (MOUSE, b'PC mouse', MOUSE_DESC),
                                (MEDIA, b'PC media keys', MEDIA_DESC)):
            self.send(struct.pack('>BHHHB', 12, id_, 0, 0, len(name)) + name + struct.pack('>H', len(desc)) + desc)

    def send(self, data):
        with self.lock: self.sock.sendall(data)

    def report(self, id_, data): self.send(struct.pack('>BHH', 13, id_, len(data)) + data)
    def press(self, keycode):
        for action in (0, 1): self.send(struct.pack('>BBIII', 0, action, keycode, 0, 0))
    def set_clipboard(self, text): self.send(struct.pack('>BQBI', 9, 0, 0, len(text)) + text)

    def receive(self):
        """Read what the device sent; return the last text copied there, if any."""
        data = self.sock.recv(1 << 16)
        if not data: raise ConnectionError('the device disconnected')
        self.inbox += data
        text = None
        while self.inbox:
            b = self.inbox
            if b[0] == 0: size = 5 + int.from_bytes(b[1:5]) if len(b) >= 5 else 5  # clipboard
            elif b[0] == 1: size = 9  # clipboard ack
            elif b[0] == 2: size = 5 + int.from_bytes(b[3:5]) if len(b) >= 5 else 5  # keyboard LEDs
            else: raise ConnectionError('unexpected data from the device')
            if len(b) < size: break
            if b[0] == 0: text = b[5:size]
            self.inbox = b[size:]
        return text

    def close(self):
        if self.sock: self.sock.close()
        for args in ((('forward', '--remove', f'tcp:{self.port}'),) if self.port else ()) + (('shell', 'rm', '-f', REMOTE),):
            try: self.adb(*args)
            except (subprocess.SubprocessError, OSError): pass
        if self.server:
            try: self.server.wait(2)
            except subprocess.TimeoutExpired: self.server.kill()


class Clipboard:
    """The PC clipboard, text only. xclip, because wl-paste has to flash a window on GNOME."""
    @staticmethod
    def _xclip(*args): return subprocess.run(['xclip', '-selection', 'clipboard', *args], stdin=subprocess.DEVNULL,
                                             capture_output=True, timeout=1)

    @classmethod
    def to_device(cls, device):
        try:
            targets = cls._xclip('-o', '-t', 'TARGETS').stdout.split()
            if b'UTF8_STRING' not in targets or b'x-kde-passwordManagerHint' in targets: return
            text = cls._xclip('-o', '-t', 'UTF8_STRING').stdout
            if not text or text == device.clipboard: return
            if len(text) > CLIPBOARD_MAX: print('\rClipboard is too big to copy to the device'); return
            if device.phone: device.phone.set_clipboard(text); device.clipboard = text
        except (OSError, subprocess.SubprocessError): pass  # a lost connection is handled by the main loop

    @staticmethod
    def to_pc(device, text):
        if not text or text == device.clipboard: return
        device.clipboard = text
        try: subprocess.run(['xclip', '-selection', 'clipboard', '-i'], input=text, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, timeout=1)
        except (OSError, subprocess.SubprocessError): pass


class Device:
    def __init__(self, name, number):
        self.name, self.number, self.color = name, number, COLORS[(number - 1) % len(COLORS)]
        self.phone = None      # None while disconnected
        self.clipboard = None  # text already the same on both sides


class Indicator:
    def __init__(self):
        self.process = subprocess.Popen(['/usr/bin/python3', '-I', os.path.join(os.path.dirname(os.path.abspath(__file__)),
                                        'indicator.py')], stdin=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)

    def show(self, color, text, ms=0):
        try: self.process.stdin.write(f'{color}\t{text}\t{ms}\n'); self.process.stdin.flush()
        except (OSError, ValueError): pass  # only cosmetic

    def close(self):
        self.process.kill(); self.process.wait()


class Control:
    def __init__(self, devices, helper=None, indicator=None):
        self.devices, self.helper, self.indicator = devices, helper, indicator
        self.fds = []
        self.current = next((d for d in devices if d.phone), devices[0])
        self.on_device, self.pending, self.running = False, True, True
        self.rctrl = self.tap = False
        self.ready, self.wake = os.pipe()  # reconnected devices are announced here
        self.connected, self.threads = {}, []
        self.reset()

    def reset(self): self.keys, self.mods, self.buttons, self.move = [], 0, 0, [0, 0, 0, 0]

    def say(self, text, color='#444444', ms=900):
        print(f'\r{text}', flush=True)
        if self.indicator: self.indicator.show(color, text, ms)

    # Switching

    def announce(self):
        """The current device just became active."""
        self.current.phone.press(WAKEUP)
        threading.Thread(target=Clipboard.to_device, args=(self.current,), daemon=True).start()
        self.say(f'{self.current.number}  {self.current.name}', self.current.color, 0)

    def select(self, number):
        device = next((d for d in self.devices if d.number == number), None)
        if not device: return
        if not device.phone: self.not_connected(device); return
        if self.on_device:
            if device is self.current: return
            self.release_all(); self.current = device; self.announce()
        else: self.current, self.pending = device, True

    def not_connected(self, device):
        self.say(f'{device.name} is not connected', '#b3261e', 1500)
        if self.on_device: threading.Timer(1.5, self.show_current).start()

    def show_current(self):
        if self.on_device: self.say(f'{self.current.number}  {self.current.name}', self.current.color, 0)

    def to_device(self):
        if not self.current.phone:
            self.pending = False; self.not_connected(self.current); return
        # A key held during the switch would stay stuck on the PC, so wait for its release
        if any(held(fd) for fd in self.fds): return
        self.pending = False
        try:
            for fd in self.fds: grab(fd, True)
        except OSError as e:
            self.to_pc(); self.say(f'Keyboard + mouse are in use ({e.strerror})', '#b3261e', 2500); return
        self.on_device = True
        self.announce()

    def to_pc(self):
        for fd in self.fds:
            try: grab(fd, False)
            except OSError: pass
        was, self.on_device = self.on_device, False
        if was: self.say('PC')
        if was and self.current.phone: self.release_all()
        self.reset()

    # Input

    def release_all(self):
        self.reset()
        self.send_keys(); self.send_mouse(); self.current.phone.report(MEDIA, bytes(2))

    def send_keys(self): self.current.phone.report(KEYBOARD, bytes([self.mods, 0, *(self.keys + [0] * 6)[:6]]))

    def send_mouse(self):
        x, y, wheel, pan = self.move
        self.move = [0, 0, 0, 0]
        self.current.phone.report(MOUSE, struct.pack('<Bhhbb', self.buttons, clamp(x, 32767), clamp(y, 32767),
                                                     clamp(wheel, 127), clamp(pan, 127)))

    def key(self, code, down):
        if code == RCTRL:
            if down: self.rctrl = self.tap = True
            else:
                self.rctrl = False
                if self.tap:
                    if self.on_device: self.to_pc()
                    else: self.pending = not self.pending
            return
        if down: self.tap = False
        if self.rctrl and down and code in DIGITS:  # on the PC the open app sees it too
            if DIGITS[code]: self.select(DIGITS[code])
            elif self.on_device: self.to_pc()
            return
        if not self.on_device: return
        if self.rctrl and down and code not in BUTTONS:
            if code == Q: self.running = False
            elif code in SHORTCUTS: self.current.phone.press(SHORTCUTS[code])
        elif code in BUTTONS:
            if any(self.move): self.send_mouse()  # finish moving before the click
            self.buttons = self.buttons | BUTTONS[code] if down else self.buttons & ~BUTTONS[code]
            self.send_mouse()
        elif code in MODS:
            self.mods = self.mods | MODS[code] if down else self.mods & ~MODS[code]
            self.send_keys()
        elif code in MEDIA_KEYS: self.current.phone.report(MEDIA, struct.pack('<H', MEDIA_KEYS[code] if down else 0))
        elif code in USAGE:
            usage = USAGE[code]
            if down and usage not in self.keys: self.keys.append(usage)
            elif not down and usage in self.keys: self.keys.remove(usage)
            else: return
            self.send_keys()

    def events(self, fd):
        try: data = os.read(fd, EVENT.size * 64)
        except OSError: data = b''
        if not data:  # unplugged
            self.fds.remove(fd); os.close(fd)
            if self.on_device: self.release_all()
            return
        for _, _, type_, code, value in EVENT.iter_unpack(data):
            if type_ == EV_KEY and value != 2: self.key(code, value == 1)
            elif type_ == EV_REL and self.on_device and code in (0, 1, 8, 6): self.move[(0, 1, 8, 6).index(code)] += value
            elif type_ == EV_SYN and code == 3 and self.on_device: self.release_all()  # events were lost
        if any(self.move): self.send_mouse()  # one report per batch keeps up with 1000 Hz mice

    def add_device(self):
        try: data, fds, *_ = socket.recv_fds(self.helper, 256, 1, socket.MSG_CMSG_CLOEXEC)
        except OSError: data, fds = b'', []
        if not data: raise SystemExit('phone: the input helper stopped')
        self.fds += fds
        if fds and self.on_device:
            try:
                if held(fds[0]): self.to_pc(); self.pending = True  # switch again once released
                else: grab(fds[0], True)
            except OSError: pass  # unplugged again; events() cleans up
        return data, fds

    # Connections

    def lost(self, device, error):
        """Free the PC first, then reconnect in the background. Other devices keep working."""
        phone, device.phone = device.phone, None
        if device is self.current: self.pending = False; self.to_pc()
        self.say(f'{device.name} disconnected', '#b3261e', 2500)
        print(f'  {error}. Reconnecting')
        self.reconnect(device, phone)

    def reconnect(self, device, old=None):
        def run():
            if old: old.close()
            while self.running:
                try: phone = connect(device.name)
                except (OSError, subprocess.SubprocessError): time.sleep(2); continue
                if not self.running: phone.close(); return
                self.connected[device.number] = phone
                os.write(self.wake, bytes([device.number])); return
        thread = threading.Thread(target=run, daemon=True); thread.start(); self.threads.append(thread)

    def reconnected(self):
        number = os.read(self.ready, 1)[0]
        device = next(d for d in self.devices if d.number == number)
        device.phone, device.clipboard = self.connected.pop(number), None
        print(f'\r{device.name} is connected')
        if not self.on_device and self.indicator: self.indicator.show(device.color, f'{device.name} connected', 1500)

    def loop(self):
        while self.running:
            signal.alarm(5)  # watchdog: the default action kills us, which frees the devices
            phones = {d.phone.sock: d for d in self.devices if d.phone}
            sources = [*self.fds, *phones, self.ready, *([self.helper] if self.helper else [])]
            for source in select.select(sources, [], [], .02 if self.pending else 1)[0]:
                if not self.running: break
                if source is self.helper: self.add_device()
                elif source is self.ready: self.reconnected()
                elif source in phones:
                    device = phones[source]
                    if not device.phone: continue  # lost earlier in this round
                    try: Clipboard.to_pc(device, device.phone.receive())
                    except OSError as e: self.lost(device, e)
                else: self.guard(self.events, source)
            if self.pending and self.running: self.guard(self.to_device)
        signal.alarm(0)

    def guard(self, action, *args):
        """Sending can fail when the current device is gone."""
        try: action(*args)
        except OSError as e: self.lost(self.current, e)

    def close(self):
        self.running = False
        for fd in self.fds: os.close(fd)  # gives them back to the PC
        self.fds = []


def start_helper():
    with tempfile.TemporaryDirectory(dir=os.environ.get('XDG_RUNTIME_DIR')) as d, \
            socket.socket(socket.AF_UNIX, socket.SOCK_SEQPACKET) as server:
        server.bind(d + '/s'); server.listen(1); server.settimeout(.5)
        sudo = subprocess.Popen(['sudo', '-p', 'Password, to read the keyboard and mouse: ',
                                 '/usr/bin/python3', '-I', os.path.abspath(__file__), '--helper', d + '/s'])
        while True:
            try: sock = server.accept()[0]; break
            except TimeoutError:
                if sudo.poll(): raise SystemExit('phone: no access to the keyboard and mouse')
        sudo.wait(5)  # it has given the terminal back
    if peer_uid(sock) != 0: raise SystemExit('phone: unexpected input helper')
    return sock


def quiet_terminal():
    """Ignore everything typed here except Ctrl+C: Ctrl+S or Ctrl+Z would freeze us. Returns an undo function."""
    if not sys.stdin.isatty(): return lambda: None
    old, new = termios.tcgetattr(0), termios.tcgetattr(0)
    new[0] &= ~termios.IXON
    new[3] &= ~(termios.ECHO | termios.ICANON)
    for key in (termios.VSUSP, termios.VQUIT): new[6][key] = b'\0'
    termios.tcsetattr(0, termios.TCSANOW, new)
    return lambda: termios.tcsetattr(0, termios.TCSAFLUSH, old)  # and drop what was typed


def connect(name):
    serial = subprocess.run([PHONE, 'serial', name], stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=30)
    if serial.returncode: raise ConnectionError(serial.stderr.strip())
    phone = Phone(serial.stdout.strip())
    try: phone.open()
    except BaseException: phone.close(); raise
    return phone


def main():
    if sys.argv[1] == '--helper': return helper(sys.argv[2])
    names = list(dict.fromkeys(sys.argv[1].split(',')))
    for s in (signal.SIGTERM, signal.SIGHUP): signal.signal(s, lambda *_: sys.exit(1))
    devices = [Device(name, i) for i, name in enumerate(names, 1)]
    control = indicator = None
    restore = lambda: None
    try:
        def first(device):
            try: device.phone = connect(device.name)
            except (OSError, subprocess.SubprocessError) as e: print(e, file=sys.stderr)
        threads = [threading.Thread(target=first, args=(d,)) for d in devices]
        for t in threads: t.start()
        for t in threads: t.join()
        if not any(d.phone for d in devices): sys.exit(1)
        helper_sock, indicator = start_helper(), Indicator()
        restore = quiet_terminal()
        control = Control(devices, helper_sock, indicator)
        for d in devices:
            if not d.phone: control.reconnect(d)
        inputs = []
        while (got := control.add_device())[1]: inputs.append(got[0].decode())
        print('Using: ' + ', '.join(dict.fromkeys(inputs)))
        print('Right Ctrl: PC/last device   +0: PC   ' + '   '.join(f'+{d.number}: {d.name}' for d in devices) +
              '   +H/B/S: Home/Back/Recents   +Q: quit (on the PC: Ctrl+C here)')
        control.loop()
    except KeyboardInterrupt: pass
    except (OSError, subprocess.SubprocessError) as e: print(f'phone: {e}', file=sys.stderr)
    finally:
        signal.alarm(0)
        if control: control.close()
        if indicator: indicator.close()
        try: restore()
        except termios.error: pass  # the terminal was closed
        for d in devices:
            if d.phone: d.phone.close()
        for t in control.threads if control else (): t.join(3)
    print('Stopped, keyboard + mouse are back on the PC')


if __name__ == '__main__': main()
