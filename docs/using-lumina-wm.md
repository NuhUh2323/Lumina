# Lumina Window Manager

The `lumina-wm` window manager opens up to six terminal windows. Start it manually from Lumina's local console and use the keyboard to manage the windows.

## Start the window manager

After booting, run:

```sh
lumina-wm
```

The first terminal window opens on the gray desktop. The light border identifies the window that receives keyboard input.

## Keyboard controls

Press **Ctrl+G**, release both keys, then press a lowercase letter using an English keyboard layout. Repeat **Ctrl+G** before each action, including each step when moving a window. The commands take effect as soon as you press the letter.

| Key after Ctrl+G | Action |
| --- | --- |
| `n` | Open a new window and give it focus. |
| `t` | Switch to the next window and bring it to the front. |
| `w`, `a`, `s`, `d` | Move the active window up, left, down, or right. |
| `x` | Close the active window and its terminal session. |
| `q` | Close the window manager and return to the console. |

You can also close a window by typing `exit` at its shell prompt. If you close all windows, the gray desktop stays open. Press **Ctrl+G**, then `n`, to open another window.

## Work with two windows

Run `nfetch` in the first window. Press **Ctrl+G**, then `n`, to open a second window. If Ethernet is still unconfigured, run `net-up`, then open a page with `moon https://example.com`. Press **Ctrl+G**, then `t`, to switch back to the first window.

Save your work in terminal applications before closing their windows or quitting the window manager.

## Troubleshooting

- **`run from a Linux virtual console`**. Run `lumina-wm` from Lumina's primary on-screen console. If you booted the **serial console** entry in GRUB, reboot and choose the regular **Lumina Live** or **Lumina** entry.
- **`framebuffer`**. Check the device with `ls -l /dev/fb0`. The window manager needs a color mode of at least **640 × 480**. In QEMU, Lumina was tested with `-vga std`.
- **The letter appears at the shell prompt**. Switch to an English keyboard layout and press **Ctrl+G** again before pressing the command key.

The windows run terminal applications such as Moon and `nfetch`. X11 and Wayland applications require a separate graphical session.
