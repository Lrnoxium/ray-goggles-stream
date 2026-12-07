# Ray Goggles Stream

Ray streams your Windows PC screen to DJI Goggles 2: over a USB cable for low-latency FPV simulator flying, or wirelessly over Wi-Fi.

**Microsoft Store:** https://apps.microsoft.com/detail/9P7LKL526Q22

This repository holds the complete source code of Ray for Windows, licensed under the GNU General Public License v3.0 (see [LICENSE](LICENSE)).

## Credits

- Ray's cable mode builds on the open protocol work of [Goggles Bridge](https://github.com/Ammaar-Alam/goggles-bridge) by Ammaar Alam (GPL-3.0).
- Ray ships with FFmpeg (GPL-3.0) and the Microsoft WebView2 Loader (BSD-3-Clause). Their license texts and notices are in [store/LICENSES](store/LICENSES).

## Building

The Microsoft Store package is built with `store/build_store.py`, which uses Go and `makemsix` from [microsoft/msix-packaging](https://github.com/microsoft/msix-packaging). FFmpeg is not part of this repository; the script expects `ffmpeg.exe` in `res/`.

---

Ray is an independent app and is not affiliated with DJI. DJI and DJI Goggles are trademarks of SZ DJI Technology Co., Ltd.

**Türkçe:** Ray, bilgisayar ekranını DJI Goggles 2'ye aktarır. Bu depo, Microsoft Store'daki Ray Goggles Stream'in GPL-3.0 lisanslı kaynak kodudur.
