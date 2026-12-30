#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

enum { SDL_QUIT = 0x100, SDL_KEYDOWN = 0x300, KMOD_RCTRL = 0x80 };

__attribute__((constructor)) static void init(void) { unsetenv("LD_PRELOAD"); }

int SDL_SetRelativeMouseMode(int on) {
    int (*real)(int) = dlsym(RTLD_NEXT, "SDL_SetRelativeMouseMode");
    void *(*window)(unsigned) = dlsym(RTLD_NEXT, "SDL_GetWindowFromID");
    void (*grab)(void *, int) = dlsym(RTLD_NEXT, "SDL_SetWindowKeyboardGrab");
    void *w = window ? window(1) : NULL;
    if (w && grab) grab(w, on);
    return real(on);
}

struct sdl2_key_event {
    uint32_t type, timestamp, window;
    uint8_t state, repeat, pad[2];
    int32_t scancode, sym;
    uint16_t mod;
};

int SDL_WaitEvent(void *event) {
    int (*real)(void *) = dlsym(RTLD_NEXT, "SDL_WaitEvent");
    int ok = real(event);
    struct sdl2_key_event *e = event;
    if (ok && e && e->type == SDL_KEYDOWN && e->sym == 'q' && (e->mod & KMOD_RCTRL))
        e->type = SDL_QUIT;
    return ok;
}
