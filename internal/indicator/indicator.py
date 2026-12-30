import math, os, sys
os.environ['GDK_BACKEND'] = 'x11'
import cairo, gi
gi.require_version('Gdk', '3.0'); gi.require_version('Gtk', '3.0'); gi.require_version('PangoCairo', '1.0')
from gi.repository import Gdk, GLib, Gtk, Pango, PangoCairo

MARGIN, HEIGHT, RISE, RADIUS = 24, 36, 8, 10
DOT_LEFT, DOT_SIZE, TEXT_LEFT, TEXT_RIGHT = 13, 8, 31, 15
MAX_WIDTH = 520
FONT = Pango.FontDescription('Sans Medium 10.5')
PULSE_PERIOD = 1.2


def now(): return GLib.get_monotonic_time() / 1e6
def mix(a, b, t): return a + (b - a) * t
def rgb(color): return [int(color[i:i + 2], 16) / 255 for i in (1, 3, 5)]


class Value:
    def __init__(self, value): self.start, self.end, self.began, self.length = value, value, 0, 0

    def progress(self): return 1 if not self.length else min(1, (now() - self.began) / self.length)

    def get(self):
        eased = 1 - (1 - self.progress()) ** 3
        if isinstance(self.end, list): return [mix(a, b, eased) for a, b in zip(self.start, self.end)]
        return mix(self.start, self.end, eased)

    def to(self, end, length):
        if end == self.end: return
        self.start, self.end, self.began, self.length = self.get(), end, now(), length

    def jump(self, value): self.start = self.end = value; self.length = 0


class Indicator:
    def __init__(self):
        self.visible, self.width, self.color, self.change = Value(0), Value(0), Value([1, 1, 1]), Value(1)
        self.text = self.previous = ''
        self.pulse = None
        self.windows, self.timer = [], 0

    def layout(self, cr, text):
        layout = PangoCairo.create_layout(cr)
        layout.set_font_description(FONT); layout.set_text(text, -1)
        layout.set_width((MAX_WIDTH - TEXT_LEFT - TEXT_RIGHT) * Pango.SCALE); layout.set_ellipsize(Pango.EllipsizeMode.END)
        return layout

    def measure(self, text):
        cr = cairo.Context(cairo.ImageSurface(cairo.FORMAT_A8, 1, 1))
        return TEXT_LEFT + self.layout(cr, text).get_pixel_size()[0] + TEXT_RIGHT

    def show(self, color, text, milliseconds, pulse):
        if self.timer: GLib.source_remove(self.timer); self.timer = 0
        fresh = not self.visible.end and self.visible.progress() == 1
        if fresh:
            self.open()
            self.width.jump(self.measure(text)); self.color.jump(rgb(color))
            self.text = self.previous = text
        elif text != self.text:
            self.previous, self.text = self.text, text
            self.change.jump(0); self.change.to(1, .2)
        self.width.to(self.measure(text), .2); self.color.to(rgb(color), .2); self.visible.to(1, .18)
        self.pulse = now() if pulse else None
        if milliseconds: self.timer = GLib.timeout_add(milliseconds, self.hide)
        self.animate()

    def hide(self):
        self.timer = 0
        self.visible.to(0, .18)
        self.animate()
        return False

    def open(self):
        self.close()
        display = Gdk.Display.get_default()
        for i in range(display.get_n_monitors()):
            area = display.get_monitor(i).get_geometry()
            window = Gtk.Window(type=Gtk.WindowType.POPUP)
            window.set_visual(window.get_screen().get_rgba_visual() or window.get_visual())
            window.set_app_paintable(True)
            window.set_size_request(MAX_WIDTH, HEIGHT + RISE)
            window.connect('draw', self.draw)
            window.move(area.x + MARGIN, area.y + area.height - MARGIN - HEIGHT)
            window.realize(); window.input_shape_combine_region(cairo.Region())
            window.ticking = False
            window.show(); self.windows.append(window)

    def close(self):
        while self.windows: self.windows.pop().destroy()

    def moving(self):
        return self.pulse is not None or any(v.progress() < 1 for v in (self.visible, self.width, self.color, self.change))

    def animate(self):
        for window in self.windows:
            if not window.ticking: window.ticking = True; window.add_tick_callback(self.tick)

    def tick(self, window, _clock):
        window.queue_draw()
        if self.moving(): return True
        window.ticking = False
        if not self.visible.end: GLib.idle_add(self.close_if_hidden)
        return False

    def close_if_hidden(self):
        if not self.visible.end and self.visible.progress() == 1: self.close()
        return False

    def draw(self, _window, cr):
        cr.set_operator(cairo.OPERATOR_SOURCE); cr.set_source_rgba(0, 0, 0, 0); cr.paint()
        cr.set_operator(cairo.OPERATOR_OVER)
        self.paint(cr)
        return True

    def paint(self, cr):
        shown = self.visible.get()
        if shown <= 0: return
        cr.push_group()
        cr.translate(0, RISE * (1 - shown))
        width = self.width.get()
        self.box(cr, 0, width, RADIUS); cr.set_source_rgb(.11, .118, .129); cr.fill()
        self.box(cr, .5, width, RADIUS); cr.set_source_rgba(1, 1, 1, .1); cr.set_line_width(1); cr.stroke()
        dim = 1 if self.pulse is None else .625 + .375 * math.cos((now() - self.pulse) / PULSE_PERIOD * math.tau)
        cr.set_source_rgba(*self.color.get(), dim)
        cr.arc(DOT_LEFT + DOT_SIZE / 2, HEIGHT / 2, DOT_SIZE / 2, 0, math.tau); cr.fill()
        cr.rectangle(TEXT_LEFT, 0, max(0, width - TEXT_LEFT - 4), HEIGHT); cr.clip()
        change = self.change.get()
        if change < 1: self.write(cr, self.previous, -RISE * change, max(0, 1 - change * 1.6))
        self.write(cr, self.text, RISE * (1 - change), change)
        cr.pop_group_to_source(); cr.paint_with_alpha(shown)

    def box(self, cr, inset, width, radius):
        right, bottom, r = width - inset, HEIGHT - inset, radius - inset
        cr.new_sub_path()
        cr.arc(right - r, inset + r, r, -math.pi / 2, 0); cr.arc(right - r, bottom - r, r, 0, math.pi / 2)
        cr.arc(inset + r, bottom - r, r, math.pi / 2, math.pi); cr.arc(inset + r, inset + r, r, math.pi, math.pi * 1.5)
        cr.close_path()

    def write(self, cr, text, offset, alpha):
        layout = self.layout(cr, text)
        cr.move_to(TEXT_LEFT, (HEIGHT - layout.get_pixel_size()[1]) / 2 + offset)
        cr.set_source_rgba(.953, .957, .961, alpha)
        PangoCairo.show_layout(cr, layout)


def read(indicator):
    data = sys.stdin.readline()
    if not data: Gtk.main_quit(); return False
    color, text, milliseconds, pulse = data.rstrip('\n').split('\t')
    indicator.show(color, text, int(milliseconds), pulse == '1')
    return True


def main():
    sys.stdin.reconfigure(line_buffering=True)
    indicator = Indicator()
    GLib.io_add_watch(sys.stdin, GLib.PRIORITY_DEFAULT, GLib.IO_IN | GLib.IO_HUP, lambda *_: read(indicator))
    Gtk.main()


if __name__ == '__main__': main()
