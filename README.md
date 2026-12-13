# Ray Goggles Stream

Ray streams your Windows PC screen to DJI Goggles 2 and Goggles Integra. Use a USB cable for low-latency FPV simulator flying, or Wi-Fi for wireless viewing.

Ray is free and open source (GPL-3.0). It needs no install and no license key.

## ⬇️ Download

**[Download the latest version (Ray-PC zip)](https://github.com/Lrnoxium/ray-goggles-stream/releases/latest)**

1. On the Releases page, under **Assets**, download `Ray-PC-<version>.zip`.
2. Right-click the zip, choose **Extract All**, and open the `Ray-PC` folder.
3. Double-click **`raywin.exe`**. Keep `raywin.exe` and `ffmpeg.exe` in the same folder.
4. Windows may say **"Windows protected your PC"** the first time, because Ray is a new, unsigned app. Click **More info**, then **Run anyway**. It asks only once.
   - If **Smart App Control** is on (Windows 11), unsigned apps can't run and the "Run anyway" option doesn't appear. You can turn it off in Windows Security → App & browser control → Smart App Control.

Requirements: Windows 10 or 11 (64-bit). Ray's window uses Microsoft Edge WebView2, which comes with Windows 11. Without WebView2, Ray opens in your browser instead.

## How to connect

**Cable (low latency, for simulators)**
1. One time only: install [DJI Assistant 2 (Consumer Drones Series)](https://www.dji.com/downloads/softwares/dji-assistant-2-consumer-drones-series). It installs the goggles' USB driver.
2. Connect the goggles to the PC with a **USB-A to USB-C** cable. A USB-C to USB-C cable won't work; if your PC only has USB-C ports, use a USB-C to USB-A adapter.
3. On the goggles, open **More → DJI Virtual Flight**.
4. In Ray, choose **Cable** and press **Start**.

**Wi-Fi (wireless, for watching)**
1. On the goggles, open **More → Wireless Streaming**. The PC and the goggles must be on the same Wi-Fi network.
2. In Ray, choose **Wi-Fi** and press **Start**. The goggles are found automatically.
3. If Windows Firewall asks, allow **private networks**. Wi-Fi delay is about 1.5 s; this comes from the goggles' own player.

Full instructions in Turkish are in [OKU.txt](OKU.txt), which also comes in the zip.

## Building from source

You need Go and a 64-bit Windows build of FFmpeg (`ffmpeg.exe`, not included in this repository) in `res/`.

```
python3 build_zip.py          # builds raywin.exe and packs dist/Ray-PC-<version>.zip
```

Or build only the app:

```
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-H windowsgui -s -w" -o raywin.exe .
```

When a release is published, the GitHub Actions workflow in `.github/workflows/release.yml` builds the zip the same way and attaches it to the release.

The `store/` folder holds the scripts for an optional Microsoft Store (MSIX) package.

## Credits

- Ray's cable mode builds on the open protocol work of [Goggles Bridge](https://github.com/Ammaar-Alam/goggles-bridge) by Ammaar Alam (GPL-3.0).
- Ray ships with FFmpeg (GPL-3.0) and the Microsoft WebView2 Loader (BSD-3-Clause). Their license texts and notices are in [store/LICENSES](store/LICENSES).

---

## Türkçe

Ray, bilgisayar ekranını DJI Goggles 2'ye ve Goggles Integra'ya aktarır. Simülatörde düşük gecikmeyle uçmak için kabloyla, izlemek için Wi-Fi ile bağlanır. **Ücretsizdir, kurulum ve lisans gerekmez.**

**[Son sürümü indir (Ray-PC zip)](https://github.com/Lrnoxium/ray-goggles-stream/releases/latest)**

1. Releases sayfasında **Assets** altından `Ray-PC-<sürüm>.zip` dosyasını indir.
2. Zip'e sağ tıkla, **Tümünü ayıkla**'yı seç, `Ray-PC` klasörünü aç.
3. **`raywin.exe`**'ye çift tıkla. `raywin.exe` ile `ffmpeg.exe` aynı klasörde kalsın.
4. İlk açılışta Windows **"Windows bilgisayarınızı korudu"** diyebilir, çünkü Ray yeni ve imzasız bir uygulama. **Ek bilgi**'ye, sonra **Yine de çalıştır**'a bas. Yalnızca bir kez sorar.
   - Windows 11'de **Akıllı Uygulama Denetimi** açıksa imzasız uygulamalar çalışmaz ve "Yine de çalıştır" seçeneği çıkmaz. Windows Güvenliği → Uygulama ve tarayıcı denetimi → Akıllı Uygulama Denetimi'nden kapatabilirsin.

Bağlanma adımları ve ayrıntılar için [OKU.txt](OKU.txt) dosyasına bak (zip'in içinde de var).

---

Ray is an independent app and is not affiliated with DJI. This work has not been authorized, sponsored, or otherwise approved by DJI. DJI and DJI Goggles are trademarks of SZ DJI Technology Co., Ltd.

Ray bağımsız bir uygulamadır, DJI ile bağlantısı yoktur ve DJI tarafından onaylanmamıştır.
