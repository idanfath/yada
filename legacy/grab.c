// Preloaded into scrcpy by `phone use`: while the mouse is captured, grab
// the keyboard too, so Alt+Tab and Super reach the device instead of GNOME.
// Also adds Right Ctrl+Q to quit, which scrcpy 3.3.4 lacks.
// Build: gcc -shared -fPIC -O2 -Wall -o grab.so grab.c -ldl
#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

// Don't leak into the adb processes scrcpy starts
__attribute__((constructor)) static void init(void) { unsetenv("LD_PRELOAD"); }

int SDL_SetRelativeMouseMode(int on) {
    int (*real)(int) = dlsym(RTLD_NEXT, "SDL_SetRelativeMouseMode");
    void *(*window)(unsigned) = dlsym(RTLD_NEXT, "SDL_GetWindowFromID");
    void (*grab)(void *, int) = dlsym(RTLD_NEXT, "SDL_SetWindowKeyboardGrab");
    void *w = window ? window(1) : NULL; // scrcpy only has one window
    if (w && grab) grab(w, on);
    return real(on);
}

// The start of SDL2's SDL_KeyboardEvent
struct key_event {
    uint32_t type, timestamp, window;
    uint8_t state, repeat, pad[2];
    int32_t scancode, sym;
    uint16_t mod;
};

int SDL_WaitEvent(void *event) {
    int (*real)(void *) = dlsym(RTLD_NEXT, "SDL_WaitEvent");
    int ok = real(event);
    struct key_event *e = event;
    if (ok && e && e->type == 0x300 /* SDL_KEYDOWN */ && e->sym == 'q' && (e->mod & 0x80 /* KMOD_RCTRL */))
        e->type = 0x100; // SDL_QUIT
    return ok;
}
