#!/usr/bin/python3 -I
"""A small label at the bottom of every monitor. Reads "color<TAB>text<TAB>ms" lines; ms 0 = stay.

An X11 popup, because on GNOME Wayland only those can sit on top without taking focus.
"""
import os, sys
os.environ['GDK_BACKEND'] = 'x11'
import cairo, gi
gi.require_version('Gdk', '3.0'); gi.require_version('Gtk', '3.0')
from gi.repository import Gdk, GLib, Gtk

css = Gtk.CssProvider()
Gtk.StyleContext.add_provider_for_screen(Gdk.Screen.get_default(), css, Gtk.STYLE_PROVIDER_PRIORITY_USER)
windows, timer = [], 0


def hide():
    global timer
    timer = 0
    while windows: windows.pop().destroy()
    return False


def show(color, text, ms):
    global timer
    if timer: GLib.source_remove(timer)
    hide()
    css.load_from_data(('window.phone { background: transparent; } window.phone label { background: %s; color: white;'
                        ' font-weight: 600; font-size: 15px; border-radius: 16px; padding: 6px 18px; }' % color).encode())
    display = Gdk.Display.get_default()
    for i in range(display.get_n_monitors()):
        area = display.get_monitor(i).get_geometry()
        win = Gtk.Window(type=Gtk.WindowType.POPUP)
        win.set_visual(win.get_screen().get_rgba_visual() or win.get_visual())
        win.get_style_context().add_class('phone')
        win.add(Gtk.Label(label=text)); win.get_child().show()
        size = win.get_preferred_size()[1]
        win.move(area.x + (area.width - size.width) // 2, area.y + area.height - size.height - 24)
        win.realize(); win.input_shape_combine_region(cairo.Region())  # clicks go through
        win.show(); windows.append(win)
    if ms: timer = GLib.timeout_add(ms, hide)


def line(*_):
    data = sys.stdin.readline()
    if not data: Gtk.main_quit(); return False
    color, text, ms = data.rstrip('\n').split('\t')
    show(color, text, int(ms))
    return True


sys.stdin.reconfigure(line_buffering=True)
GLib.io_add_watch(sys.stdin, GLib.PRIORITY_DEFAULT, GLib.IO_IN | GLib.IO_HUP, line)
Gtk.main()
