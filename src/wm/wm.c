#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <linux/fb.h>
#include <linux/kd.h>
#include <linux/vt.h>
#include <poll.h>
#include <pty.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <termios.h>
#include <unistd.h>
#include <vterm.h>

#define MAX_WINDOWS 6
#define CELL_W 8
#define CELL_H 16
#define TITLE_H 24
#define DESKTOP_MARGIN 8

extern const unsigned char lumina_font[4096];
extern const uint16_t lumina_codepoints[256];

struct display {
    struct fb_var_screeninfo pixels;
    struct fb_fix_screeninfo device;
    unsigned char *mapped;
    uint32_t *canvas;
    int width, height, bytes;
};

struct window {
    VTerm *terminal;
    VTermScreen *screen;
    pid_t pid;
    int pty, x, y, cols, rows;
    VTermPos cursor;
    int cursor_visible;
};

static struct display display;
static struct window *windows[MAX_WINDOWS];
static int count;
static volatile sig_atomic_t stopping;
static const uint32_t desktop = 0x606060, border = 0x484848, foreground = 0xe8e8e8;
static const uint32_t background = 0x171717, accent = 0xbdbdbd;
static struct termios saved_termios;

static uint32_t pixel(uint32_t rgb)
{
    struct fb_var_screeninfo *v = &display.pixels;
    return (((rgb >> 16) & 255) >> (8 - v->red.length) << v->red.offset) |
           (((rgb >> 8) & 255) >> (8 - v->green.length) << v->green.offset) |
           ((rgb & 255) >> (8 - v->blue.length) << v->blue.offset);
}

static void rectangle(int x, int y, int width, int height, uint32_t rgb)
{
    uint32_t color = pixel(rgb);
    int end_x = x + width > display.width ? display.width : x + width;
    int end_y = y + height > display.height ? display.height : y + height;

    for (int j = y < 0 ? 0 : y; j < end_y; ++j)
        for (int i = x < 0 ? 0 : x; i < end_x; ++i)
            display.canvas[(size_t)j * display.width + i] = color;
}

static unsigned glyph_index(unsigned character)
{
    if (character >= 32 && character < 127)
        return character;
    for (unsigned index = 0; index < 256; ++index)
        if (lumina_codepoints[index] == character)
            return index;
    return '?';
}

static void glyph(int x, int y, unsigned character, uint32_t rgb)
{
    const unsigned char *shape = &lumina_font[glyph_index(character) * CELL_H];
    uint32_t color = pixel(rgb);

    for (int row = 0; row < CELL_H; ++row)
        for (int col = 0; col < CELL_W; ++col)
            if ((shape[row] & (0x80 >> col)) && x + col >= 0 &&
                x + col < display.width && y + row >= 0 && y + row < display.height)
                display.canvas[(size_t)(y + row) * display.width + x + col] = color;
}

static void label(int x, int y, const char *text, uint32_t color)
{
    for (; *text; ++text, x += CELL_W)
        glyph(x, y, (unsigned char)*text, color);
}

static uint32_t rgb(VTermScreen *screen, VTermColor color, uint32_t fallback)
{
    if (VTERM_COLOR_IS_DEFAULT_FG(&color) || VTERM_COLOR_IS_DEFAULT_BG(&color))
        return fallback;
    vterm_screen_convert_color_to_rgb(screen, &color);
    return (uint32_t)color.rgb.red << 16 | (uint32_t)color.rgb.green << 8 | color.rgb.blue;
}

static int cursor_moved(VTermPos pos, VTermPos old, int visible, void *data)
{
    (void)old;
    struct window *window = data;
    window->cursor = pos;
    window->cursor_visible = visible;
    return 1;
}

static int term_property(VTermProp prop, VTermValue *value, void *data)
{
    if (prop == VTERM_PROP_CURSORVISIBLE)
        ((struct window *)data)->cursor_visible = value->boolean;
    return 1;
}

static const VTermScreenCallbacks callbacks = {
    .movecursor = cursor_moved,
    .settermprop = term_property,
};

static void terminal_output(const char *data, size_t length, void *context)
{
    struct window *window = context;
    ssize_t ignored = write(window->pty, data, length);
    (void)ignored;
}

static int new_window(void)
{
    struct window *window;
    struct winsize size;
    int offset = 16 + (count % 4) * 28;

    if (count == MAX_WINDOWS)
        return 0;
    window = calloc(1, sizeof(*window));
    if (!window)
        return -1;
    window->cols = (display.width - 128) / CELL_W;
    window->rows = (display.height - 155) / CELL_H;
    if (window->cols > 92) window->cols = 92;
    if (window->rows > 33) window->rows = 33;
    window->x = offset;
    window->y = DESKTOP_MARGIN + offset;
    window->terminal = vterm_new(window->rows, window->cols);
    if (!window->terminal) {
        free(window);
        return -1;
    }
    vterm_set_utf8(window->terminal, 1);
    window->screen = vterm_obtain_screen(window->terminal);
    vterm_screen_set_callbacks(window->screen, &callbacks, window);
    vterm_screen_enable_altscreen(window->screen, 1);
    vterm_screen_reset(window->screen, 1);
    size = (struct winsize){.ws_row = window->rows, .ws_col = window->cols};
    window->pid = forkpty(&window->pty, NULL, &saved_termios, &size);
    if (window->pid == 0) {
        for (int i = 0; i < count; ++i)
            close(windows[i]->pty);
        setenv("TERM", "xterm", 1);
        execl("/bin/sh", "sh", "-i", (char *)NULL);
        _exit(127);
    }
    if (window->pid < 0) {
        vterm_free(window->terminal);
        free(window);
        return -1;
    }
    fcntl(window->pty, F_SETFL, O_NONBLOCK);
    vterm_output_set_callback(window->terminal, terminal_output, window);
    windows[count++] = window;
    return 0;
}

static void close_window(int index)
{
    struct window *window = windows[index];
    close(window->pty);
    kill(window->pid, SIGHUP);
    vterm_free(window->terminal);
    free(window);
    for (int i = index; i < count - 1; ++i)
        windows[i] = windows[i + 1];
    --count;
}

static void draw_window(struct window *window, int active)
{
    int left = window->x, top = window->y;
    int width = window->cols * CELL_W, height = window->rows * CELL_H;

    rectangle(left + 5, top + 6, width + 4, TITLE_H + height + 4, 0x4c4c4c);
    rectangle(left, top, width + 4, TITLE_H + height + 4, active ? accent : border);
    rectangle(left + 1, top + 1, width + 2, TITLE_H, active ? 0x393939 : 0x313131);
    label(left + 9, top + 5, "Terminal", active ? accent : foreground);
    rectangle(left + 2, top + TITLE_H + 2, width, height, background);

    for (int row = 0; row < window->rows; ++row) {
        for (int col = 0; col < window->cols; ++col) {
            VTermPos pos = {.row = row, .col = col};
            VTermScreenCell cell;
            if (!vterm_screen_get_cell(window->screen, pos, &cell))
                continue;
            uint32_t ink = rgb(window->screen, cell.fg, foreground);
            uint32_t paper = rgb(window->screen, cell.bg, background);
            int x = left + 2 + col * CELL_W, y = top + TITLE_H + 2 + row * CELL_H;
            if (cell.attrs.reverse) {
                uint32_t swap = ink;
                ink = paper;
                paper = swap;
            }
            if (paper != background)
                rectangle(x, y, CELL_W, CELL_H, paper);
            if (cell.chars[0] != 0 && cell.chars[0] != (uint32_t)-1)
                glyph(x, y, cell.chars[0], ink);
            if (cell.attrs.underline)
                rectangle(x, y + CELL_H - 2, CELL_W, 1, ink);
        }
    }
    if (active && window->cursor_visible)
        rectangle(left + 2 + window->cursor.col * CELL_W,
                  top + TITLE_H + 2 + window->cursor.row * CELL_H + CELL_H - 2, CELL_W, 2, accent);
}

static void draw(void)
{
    rectangle(0, 0, display.width, display.height, desktop);
    for (int i = 0; i < count; ++i)
        draw_window(windows[i], i == count - 1);
    for (int y = 0; y < display.height; ++y) {
        const uint32_t *source = display.canvas + (size_t)y * display.width;
        unsigned char *dest = display.mapped +
            (size_t)(y + display.pixels.yoffset) * display.device.line_length +
            (size_t)display.pixels.xoffset * display.bytes;
        if (display.bytes == 4) {
            memcpy(dest, source, (size_t)display.width * 4);
        } else {
            for (int x = 0; x < display.width; ++x)
                memcpy(dest + x * display.bytes, &source[x], display.bytes);
        }
    }
}

static void command_key(char key)
{
    if (key == 'n') {
        new_window();
        return;
    }
    if (key == 'q') {
        stopping = 1;
        return;
    }
    if (!count)
        return;

    struct window *window = windows[count - 1];
    switch (key) {
    case 't':
        for (int i = count - 1; i > 0; --i)
            windows[i] = windows[i - 1];
        windows[0] = window;
        break;
    case 'x': close_window(count - 1); break;
    case 'a': window->x -= 24; break;
    case 'd': window->x += 24; break;
    case 'w': window->y -= 24; break;
    case 's': window->y += 24; break;
    case 7: terminal_output(&key, 1, window); break;
    }
    if (key == 'x')
        return;
    int max_x = display.width - window->cols * CELL_W - 4;
    int max_y = display.height - window->rows * CELL_H - TITLE_H - 4;
    if (window->x < 0) window->x = 0;
    if (window->x > max_x) window->x = max_x;
    if (window->y < DESKTOP_MARGIN) window->y = DESKTOP_MARGIN;
    if (window->y > max_y) window->y = max_y;
}

static void event_loop(void)
{
    int command = 0;
    draw();
    while (!stopping) {
        struct pollfd fds[MAX_WINDOWS + 1] = {{STDIN_FILENO, POLLIN, 0}};
        int size = count;
        for (int i = 0; i < size; ++i)
            fds[i + 1] = (struct pollfd){windows[i]->pty, POLLIN, 0};
        int ready = poll(fds, size + 1, 200);
        if (ready < 0 && errno != EINTR)
            break;

        for (int i = size - 1; i >= 0 && ready > 0; --i) {
            if (!(fds[i + 1].revents & (POLLIN | POLLHUP | POLLERR)))
                continue;
            char output[8192];
            ssize_t len = read(fds[i + 1].fd, output, sizeof(output));
            if (len > 0) {
                vterm_input_write(windows[i]->terminal, output, (size_t)len);
                vterm_screen_flush_damage(windows[i]->screen);
            } else if (len == 0 || (errno != EAGAIN && errno != EINTR)) {
                close_window(i);
            }
        }
        if (ready > 0 && (fds[0].revents & POLLIN)) {
            char input[256];
            ssize_t len = read(STDIN_FILENO, input, sizeof(input));
            for (ssize_t i = 0; i < len; ++i) {
                if (command) {
                    command_key(input[i]);
                    command = 0;
                } else if (input[i] == 7) {
                    command = 1;
                } else if (count) {
                    terminal_output(&input[i], 1, windows[count - 1]);
                }
            }
        }
        while (waitpid(-1, NULL, WNOHANG) > 0) {}
        if (ready > 0 && !stopping)
            draw();
    }
}

static int open_display(void)
{
    int fd = open("/dev/fb0", O_RDWR | O_CLOEXEC);
    if (fd < 0)
        return -1;
    struct fb_var_screeninfo *v = &display.pixels;
    struct fb_fix_screeninfo *f = &display.device;
    if (ioctl(fd, FBIOGET_VSCREENINFO, v) < 0 || ioctl(fd, FBIOGET_FSCREENINFO, f) < 0 ||
        v->xres < 640 || v->yres < 480 || v->xres > 7680 || v->yres > 4320 ||
        (v->bits_per_pixel != 16 && v->bits_per_pixel != 24 && v->bits_per_pixel != 32) ||
        f->type != FB_TYPE_PACKED_PIXELS || f->visual != FB_VISUAL_TRUECOLOR ||
        v->red.length > 8 || v->green.length > 8 || v->blue.length > 8) {
        close(fd);
        errno = ENOTSUP;
        return -1;
    }
    display.width = v->xres;
    display.height = v->yres;
    display.bytes = v->bits_per_pixel / 8;
    if (((size_t)v->xoffset + v->xres) * display.bytes > f->line_length ||
        ((size_t)v->yoffset + v->yres) * f->line_length > f->smem_len) {
        close(fd);
        errno = ENOTSUP;
        return -1;
    }
    display.mapped = mmap(NULL, f->smem_len, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    close(fd);
    if (display.mapped == MAP_FAILED)
        return -1;
    display.canvas = calloc((size_t)display.width * display.height, sizeof(*display.canvas));
    if (!display.canvas) {
        munmap(display.mapped, f->smem_len);
        return -1;
    }
    return 0;
}

static void stop(int signal)
{
    (void)signal;
    stopping = 1;
}

int main(void)
{
    int mode;
    struct sigaction action = {.sa_handler = stop};
    if (tcgetattr(STDIN_FILENO, &saved_termios) < 0 ||
        ioctl(STDIN_FILENO, KDGETMODE, &mode) < 0 || mode != KD_TEXT) {
        fputs("lumina-wm: run from a Linux virtual console\n", stderr);
        return 1;
    }
    if (open_display() < 0) {
        perror("lumina-wm: framebuffer");
        return 1;
    }
    struct termios raw = saved_termios;
    cfmakeraw(&raw);
    sigemptyset(&action.sa_mask);
    sigaction(SIGTERM, &action, NULL);
    sigaction(SIGINT, &action, NULL);
    sigaction(SIGHUP, &action, NULL);
    if (ioctl(STDIN_FILENO, KDSETMODE, KD_GRAPHICS) < 0 ||
        tcsetattr(STDIN_FILENO, TCSAFLUSH, &raw) < 0) {
        perror("lumina-wm: console");
        ioctl(STDIN_FILENO, KDSETMODE, KD_TEXT);
        return 1;
    }
    ioctl(STDIN_FILENO, VT_LOCKSWITCH);
    if (new_window() == 0)
        event_loop();
    while (count)
        close_window(count - 1);
    ioctl(STDIN_FILENO, KDSETMODE, KD_TEXT);
    ioctl(STDIN_FILENO, VT_UNLOCKSWITCH);
    tcsetattr(STDIN_FILENO, TCSAFLUSH, &saved_termios);
    munmap(display.mapped, display.device.smem_len);
    free(display.canvas);
    return 0;
}
