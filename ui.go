// SPDX-License-Identifier: GPL-3.0-only
package main

// uiHTML is the control panel: the phone app's screens, laid out for a desktop window.
const uiHTML = `<!DOCTYPE html>
<html lang="tr" data-theme="dark"><head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Ray</title>
<link rel="icon" id="fav" href="">
<style>
  :root{--accent:#1E88E5;--link:#7FB8FF}
  html[data-theme="dark"]{--bg:#0E1116;--card:#171C23;--txt:#FFFFFF;--sub:#9AA4B2;--muted:#6B7686;--seg:#171C23;--segin:#8A94A4;--step:#C3CAD4;--hover:#1F2630}
  html[data-theme="light"]{--bg:#EEF1F5;--card:#FFFFFF;--txt:#11161C;--sub:#55606E;--muted:#8A94A4;--seg:#E2E7EE;--segin:#55606E;--step:#2A313B;--hover:#E6EAF0}
  *{box-sizing:border-box;font-family:'Segoe UI',system-ui,Arial,sans-serif}
  html,body{margin:0;min-height:100%;background:var(--bg);color:var(--txt)}
  button{font-family:inherit}
  /* top bar: the settings gear on the left, like the phone */
  .top{display:flex;align-items:center;padding:22px 30px 0;min-height:56px}
  .gear{font-size:28px;line-height:1;color:var(--sub);cursor:pointer;background:none;border:0;padding:4px 12px 4px 2px}
  .gear:hover{color:var(--txt)}
  .col{width:min(680px,92vw);margin:0 auto;padding:0 0 56px}
  .title{text-align:center;font-size:38px;font-weight:700;margin:1vh 0 26px}
  .card{background:var(--card);border-radius:18px;padding:20px 22px;margin-bottom:14px}
  #status{text-align:center}
  #st1{font-size:22px;color:var(--txt)}
  #st2{font-size:15px;color:var(--sub);margin-top:6px;line-height:1.45}
  #graph{width:100%;height:150px;display:block;margin-bottom:18px}
  .seg{display:flex;background:var(--seg);border-radius:14px;padding:4px}
  .seg button{flex:1;border:0;background:transparent;color:var(--segin);font-size:16px;padding:13px 10px;border-radius:10px;cursor:pointer}
  .seg button.on{background:var(--accent);color:#fff;font-weight:700}
  .seg.dim{opacity:.5}
  .seg.dim button{cursor:default}
  #mode{margin:22px 0 12px}
  #q{margin-bottom:4px}
  .hint{text-align:center;color:var(--muted);font-size:13px;margin-bottom:16px}
  .big{display:block;width:100%;border:0;border-radius:18px;color:#fff;font-size:20px;font-weight:600;min-height:64px;cursor:pointer;margin-bottom:12px;transition:filter .12s}
  .big:hover{filter:brightness(1.08)}
  .big:disabled{opacity:.7;cursor:default}
  /* sound panel (Wi-Fi): Ray's level, mute, and following the Windows volume */
  html[data-theme="dark"]{--off:#2A313B}
  html[data-theme="light"]{--off:#C9D0DA}
  .volp{padding:16px 20px}
  .vh{display:flex;align-items:center;margin-bottom:10px}
  .vt{font-size:16px;font-weight:700}
  .vv{margin-left:auto;color:var(--sub);font-size:15px;font-variant-numeric:tabular-nums}
  .vr{display:flex;align-items:center;gap:14px}
  .mute{width:46px;height:46px;flex:0 0 auto;border:0;border-radius:12px;background:var(--off);color:var(--txt);cursor:pointer;display:flex;align-items:center;justify-content:center}
  .mute.on{background:#C62828;color:#fff}
  #vols{flex:1;accent-color:var(--accent);height:28px;cursor:pointer}
  .volp .ft{font-size:15px;color:var(--txt)}
  .volp .fn{font-size:13px;color:var(--sub);margin-top:2px}
  #vols:disabled{opacity:.45}
  .vf{display:flex;align-items:center;gap:14px;margin-top:14px;cursor:pointer}
  .vf .ft{font-size:15px;color:var(--txt)}
  .vf .fn{font-size:13px;color:var(--sub);margin-top:2px}
  .tg{position:relative;width:46px;height:26px;flex:0 0 auto}
  .tg input{opacity:0;width:0;height:0;position:absolute}
  .tg span{position:absolute;inset:0;background:var(--off);border-radius:13px;transition:background .15s}
  .tg span:before{content:"";position:absolute;width:20px;height:20px;left:3px;top:3px;background:#fff;border-radius:50%;transition:transform .15s}
  .tg input:checked+span{background:var(--accent)}
  .tg input:checked+span:before{transform:translateX(20px)}
  .voff{display:flex;align-items:center;gap:12px;color:var(--sub);font-size:15px}
  .voff button{margin-left:auto;border:0;border-radius:10px;background:var(--accent);color:#fff;font-size:14px;padding:9px 18px;cursor:pointer}
  /* popups: top right, like the phone */
  .pop{position:fixed;top:16px;right:16px;display:flex;flex-direction:column;align-items:flex-end;gap:8px;z-index:9}
  .pop div{max-width:360px;background:var(--accent);color:#fff;font-weight:700;padding:12px 16px;border-radius:14px;font-size:14px;animation:f .18s ease;transition:opacity .22s}
  .pop div.err{background:#D32F2F}
  @keyframes f{from{opacity:0;transform:translateY(-6px)}to{opacity:1}}
  a.link,.link{color:var(--link);text-decoration:none;cursor:pointer}
  a.link:hover{text-decoration:underline}
  /* settings: the phone's list of rows; on a wide window the chosen page opens beside it */
  .back{font-size:17px;color:var(--link);cursor:pointer;padding:6px 16px 6px 2px;background:none;border:0}
  .setwrap{width:min(1060px,94vw);margin:0 auto;padding:6px 0 56px;display:grid;grid-template-columns:360px 1fr;gap:34px;align-items:start}
  .stitle{font-size:26px;font-weight:700;margin:4px 0 18px 4px}
  .row{display:flex;align-items:center;background:var(--card);border-radius:16px;padding:0 18px;margin-bottom:10px;cursor:pointer;border:2px solid transparent}
  .row:hover{background:var(--hover)}
  .row.sel{border-color:var(--accent)}
  .row .t{flex:1;padding:16px 0;color:var(--txt);font-size:16px}
  .row .c{color:var(--sub);font-size:20px;padding-left:8px}
  .body{text-align:left;padding:16px 18px}
  .label{font-size:14px;color:var(--sub);margin-bottom:8px}
  .chooser{display:flex;background:var(--seg);border-radius:12px;padding:4px}
  .chooser button{flex:1;border:0;background:transparent;color:var(--segin);font-size:15px;padding:12px 8px;border-radius:10px;cursor:pointer}
  .chooser button.on{background:var(--accent);color:#fff;font-weight:700}
  .exp{display:flex;align-items:center;padding:12px 2px;cursor:pointer;font-size:16px;font-weight:700}
  .exp .c{margin-left:auto;color:var(--sub);font-weight:400}
  .opt{display:flex;align-items:center;padding:10px 8px;border-radius:10px;cursor:pointer;margin-top:2px;font-size:15px}
  .opt:hover{background:var(--hover)}
  .opt.sel{background:var(--seg)}
  .opt .mk{display:inline-block;width:22px}
  .grid2{display:grid;grid-template-columns:1fr 1fr;column-gap:10px}
  @media (max-width:860px){.grid2{grid-template-columns:1fr}}
  .sw{width:26px;height:26px;border-radius:7px;margin-right:12px;flex:0 0 auto}
  .note{font-size:13px;color:var(--sub);padding:10px 0 2px;line-height:1.5}
  .sub{font-size:14px;font-weight:700;color:var(--link);padding-bottom:8px}
  .step{font-size:14px;color:var(--step);padding:4px 0;line-height:1.55}
  .rec{background:var(--card);border-radius:16px;padding:12px 16px;margin-bottom:12px}
  .rec .n{font-size:15px;color:var(--txt);word-break:break-all}
  .rec .d{font-size:12px;color:var(--sub);padding:2px 0 8px}
  .acts{display:flex;gap:12px}
  .acts button{flex:1;border:0;border-radius:10px;background:var(--accent);color:#fff;font-size:14px;padding:10px;cursor:pointer}
  .ent{padding:8px 0}
  .ent b{font-size:15px;color:var(--txt)}
  .ent div{font-size:13px;color:var(--step);padding-top:2px}
  .lic .lt{font-size:22px;font-weight:700;margin-bottom:2px}
  .lic .note{font-size:14px}
  .code{font-family:Consolas,'Cascadia Mono',monospace;font-size:28px;font-weight:700;letter-spacing:2px;text-align:center;background:var(--bg);color:var(--txt);border-radius:14px;padding:16px 10px;margin:0 0 12px;user-select:all}
  .lic .big{background:var(--accent);font-size:18px;min-height:56px}
  .lic .big.sec{background:#37474F}
  .lic.drag .card{outline:3px dashed var(--accent);outline-offset:4px}
  .lv{font-size:17px;color:var(--txt)}
  .mono{font-family:Consolas,'Cascadia Mono',monospace;letter-spacing:1px}
  @media (max-width:860px){
    .setwrap{grid-template-columns:1fr}
    .setwrap.detail .setlist{display:none}
    .setwrap:not(.detail) .setdetail{display:none}
    #set.detail #backHome{display:none}
  }
  @media (min-width:861px){ .dback{display:none} }
</style></head>
<body>
<!-- HOME: the phone's main screen -->
<div id="home" style="display:none">
  <div class="top"><button class="gear" onclick="openSettings()" title="">&#9881;</button></div>
  <div class="col">
    <div class="title">Ray</div>
    <div class="card" id="status" style="display:none"><div id="st1"></div><div id="st2"></div></div>
    <canvas id="graph" style="display:none"></canvas>
    <div class="seg" id="mode"><button data-m="cable"></button><button data-m="wifi">Wi-Fi</button></div>
    <div id="qwrap"><div class="seg" id="q"><button data-l="0"></button><button data-l="1"></button><button data-l="2"></button></div>
    <div class="hint" id="qh"></div></div>
    <button id="go" class="big"></button>
    <button id="recb" class="big"></button>
    <div class="card volp" id="volp" style="display:none">
      <div class="vh"><span class="vt" id="volt"></span><span class="vv" id="volv"></span></div>
      <div class="vr"><button class="mute" id="muteb"></button><input type="range" id="vols" min="0" max="100" step="1"></div>
      <label class="vf"><span class="tg"><input type="checkbox" id="volf"><span></span></span>
        <span><div class="ft" id="volft"></div><div class="fn" id="volfn"></div></span></label>
    </div>
    <div class="card volp voff" id="voloff" style="display:none"><span id="voloffT"></span><button id="volOn"></button></div>
  </div>
</div>

<!-- LICENSE: until a license file made for this computer is loaded -->
<div id="lic" class="lic" style="display:none">
  <div class="top"><button class="gear" onclick="openSettings()" title="">&#9881;</button></div>
  <div class="col">
    <div class="title">Ray</div>
    <div class="card">
      <div class="lt" id="licT"></div>
      <div class="note" id="licN"></div>
      <div class="label" style="margin-top:16px" id="licCL"></div>
      <div class="code" id="licCode">…</div>
      <button class="big sec" id="licCopy" onclick="copyCode()"></button>
      <div class="note" id="licS" style="padding-bottom:12px"></div>
      <button class="big" id="licLoad" onclick="q('licFile').click()"></button>
      <input type="file" id="licFile" accept=".lisans" style="display:none" onchange="licPicked(this)">
    </div>
  </div>
</div>

<!-- SETTINGS -->
<div id="set" style="display:none">
  <div class="top"><button class="back" onclick="show('home')" id="backHome"></button></div>
  <div class="setwrap" id="setwrap">
    <div class="setlist"><div class="stitle" id="t_settings"></div><div id="rows"></div></div>
    <div class="setdetail"><button class="back dback" onclick="closeDetail()" id="backList"></button>
      <div class="stitle" id="dtitle"></div><div id="dbody"></div></div>
  </div>
</div>
<div class="pop" id="pop"></div>

<script>
// ---------- i18n ----------
var T={
 tr:{tagline:"",cable:"Kablolu",quality:"Kalite",medium:"Orta",low:"Düşük gecikme",start:"Başlat",stop:"Durdur",
   recOn:"● Kayıt al",recOff:"■ Kaydı durdur",settings:"Ayarlar",appearance:"Görünüm",brightness:"Parlaklık",
   light:"Aydınlık",dark:"Koyu",system:"Cihazla aynı",inapp:"Uygulama içi renk",language:"Dil",audio:"Ses",
   on:"Açık",off:"Kapalı",recordings:"Kayıtlar",openFolder:"Klasörü aç",recents:"Son bağlantılar",howto:"Nasıl bağlanırım?",
   back:"Geri",ready:"Başlat'a bas. Gözlükte Wireless Streaming açık olmalı.",
   live:"Yayında",saved:"Kaydedildi",notfound:"Gözlük bulunamadı",firewall:"Hiç yanıt yok — güvenlik duvarını kontrol et",
   connecting:"Bağlanıyor…",connected:"Gözlüğe bağlanıldı",norec:"Henüz kayıt yok. Yayın sırasında ● Kayıt al'a bas.",norecents:"Henüz başarılı bağlantı yok.",
   audionote:"Wi-Fi modunda bilgisayarda çalan tüm sesi (oyun, video…) gözlüğe aktarır; ek program gerekmez, açıp kapatınca anında geçerli olur. Kablolu modda ses bilgisayardan çalar.",
   howtoW:"Wi-Fi (kablosuz — izlemek için)",howtoC:"Kablolu (gerçek zamanlı — uçmak için)",
   w1:"Telefon/PC ile gözlüğü aynı Wi-Fi'ye bağla.",w2:"Gözlükte: dokun → More → Wireless Streaming'i aç.",
   w3:"Uygulamada Başlat'a bas. Gözlük kendi bağlanır.",wnote:"Wi-Fi'de ~1.5 sn gecikme gözlüğün kendi oynatıcısından; aşılamaz.",
   
   cWaiting:"Gözlük bekleniyor… Kabloyu tak ve gözlüğü aç.",
   cConnecting:"Gözlüğe bağlanılıyor…",
   cVf:"Gözlükte More ▸ DJI Virtual Flight'ı aç.",
   cSpeed:"USB bağlantısı yavaş (12 Mbps). Kabloyu çıkarıp tak ya da başka kablo/giriş dene.",
   cClaim:"Gözlüğün USB bağlantısı başka bir programda. Goggles Bridge açıksa kapat.",
   cDriver:"Gözlüğün USB sürücüsü yok. DJI Assistant 2'yi kur, sonra tekrar dene.",
   cDriverLink:"DJI Assistant 2'yi indir",
   cPresent:"Gözlük bağlı ✓",
   cPresentHint:"Gözlükte More ▸ DJI Virtual Flight'ı aç, sonra Başlat'a bas.",
   cEncoder:"Ekran görüntüsü kodlanamadı. Ray'i yeniden başlat; sorun sürerse ekran kartı sürücünü güncelle.",
   cRejected:"Gözlük isteği reddetti. Gözlüğü yeniden başlatıp dene.",
   cModel:"Bu gözlük modeli desteklenmiyor (Goggles 2 ve Integra destekleniyor).",
   c1:"Bir kez: DJI Assistant 2 (Consumer Drones Series)'i kur; gözlüğün USB sürücüsü onunla gelir.",
   c2:"Gözlüğü bilgisayara USB-A–USB-C kabloyla bağla. Bilgisayarda yalnızca USB-C giriş varsa USB-C→USB-A adaptör tak (USB-C–USB-C kablo çalışmaz).",
   c3:"Gözlükte More ▸ DJI Virtual Flight'ı aç.",
   c4:"Uygulamada Kablolu'yu seç, Başlat'a bas.",
   cnote:"Ses bilgisayardan çalar; kablo yalnızca görüntüyü taşır.",
   cNotFound:"Gözlük bulunamadı. USB-C–USB-C kabloyla bilgisayar gözlüğü göremez; USB-A–USB-C kablo kullan.",
   recArm:"● Kayıtla başlat",
   recArmed:"● Kayıt hazır",
   session:"Oturum",
   largest:"en büyük kare",
   oversize:"aşan kare",
   waiting:"Gözlük bekleniyor…",
   device:"Bağlı cihaz",
   auto:"Otomatik (ilk bulunan)",
   noSeen:"Henüz cihaz görülmedi — bir kez Wi-Fi'de bağlandıktan sonra burada çıkar.",
   audioLabel:"Ses aktarımı",
   open:"Aç",
   showInFolder:"Klasörde göster",
   iconColour:"Uygulama simgesi rengi",
   iconNote:"Ray penceresinin simge rengi (arayüz renginden bağımsız).",
   min:"dk",
   sec:"sn",
   volume:"Ses",
   followWin:"Windows ses düzeyini izle",
   followNote:"Açıkken Windows'tan sesi kısınca ya da kapatınca gözlükte de kısılır.",
   winMutedTxt:"sessiz",
   audioOff:"Ses aktarımı kapalı.",
   turnOn:"Aç",
   muteT:"Sessize al",
   unmuteT:"Sesi aç",
   licTitle:"Lisans gerekli",
   licNote:"Ray'i kullanmak için bu bilgisayara özel bir lisans dosyası gerekiyor. Aşağıdaki makine kodunu Ray'i satın aldığın yere gönder.",
   licCodeLabel:"Makine kodun",
   licCopy:"Kodu kopyala",
   licCopied:"Makine kodu kopyalandı",
   licStep:"Lisans dosyası (.lisans) gelince aşağıdaki düğmeyle seç ya da dosyayı bu pencerenin üzerine sürükle.",
   licLoad:"Lisans dosyasını seç",
   licOk:"Lisans etkin",
   licErrFormat:"Bu bir Ray lisans dosyası değil.",
   licErrSig:"Lisans dosyası geçersiz ya da değiştirilmiş.",
   licErrMachine:"Bu lisans başka bir bilgisayar için. Makine kodunu satıcıya tekrar gönder.",
   licErrSave:"Lisans kaydedilemedi.",
   licErrNoID:"Bu bilgisayarın makine kodu okunamadı."},
 en:{tagline:"",cable:"Cable",quality:"Quality",medium:"Medium",low:"Low latency",start:"Start",stop:"Stop",
   recOn:"● Record",recOff:"■ Stop recording",settings:"Settings",appearance:"Appearance",brightness:"Brightness",
   light:"Light",dark:"Dark",system:"System",inapp:"In-app colour",language:"Language",audio:"Audio",
   on:"On",off:"Off",recordings:"Recordings",openFolder:"Open folder",recents:"Recent connections",howto:"How to connect",
   back:"Back",ready:"Tap Start. Wireless Streaming must be on in the goggles.",
   live:"Streaming",saved:"Saved",notfound:"Goggles not found",firewall:"No replies — check the firewall",
   connecting:"Connecting…",connected:"Connected to goggles",norec:"No recordings yet. Click ● Record while streaming.",norecents:"No successful connections yet.",
   audionote:"In Wi-Fi mode, sends everything the PC plays (games, videos…) to the goggles; no extra software, takes effect immediately. In cable mode the sound plays from the PC.",
   howtoW:"Wi-Fi (wireless — for watching)",howtoC:"Cable (real-time — for flying)",
   w1:"Put the PC and goggles on the same Wi-Fi.",w2:"On the goggles: tap → More → turn on Wireless Streaming.",
   w3:"Tap Start in the app. The goggles connect by themselves.",wnote:"The ~1.5s Wi-Fi delay is the goggles' own player; it can't be removed.",
   
   cWaiting:"Waiting for the goggles… Plug in the cable and turn them on.",
   cConnecting:"Connecting to the goggles…",
   cVf:"On the goggles open More ▸ DJI Virtual Flight.",
   cSpeed:"The USB link is slow (12 Mbps). Replug the cable or try another cable or port.",
   cClaim:"Another program is using the goggles' USB connection. Close Goggles Bridge if it's open.",
   cDriver:"The goggles' USB driver is missing. Install DJI Assistant 2, then try again.",
   cDriverLink:"Download DJI Assistant 2",
   cPresent:"Goggles connected ✓",
   cPresentHint:"On the goggles open More ▸ DJI Virtual Flight, then click Start.",
   cEncoder:"The screen couldn't be encoded. Restart Ray; if it keeps happening, update your graphics driver.",
   cRejected:"The goggles rejected the request. Restart them and try again.",
   cModel:"This goggles model isn't supported (Goggles 2 and Integra are).",
   c1:"Once: install DJI Assistant 2 (Consumer Drones Series); it brings the goggles' USB driver.",
   c2:"Connect the goggles to the PC with a USB-A to USB-C cable. If the PC only has USB-C ports, add a USB-C to USB-A adapter (a USB-C to USB-C cable doesn't work).",
   c3:"On the goggles open More ▸ DJI Virtual Flight.",
   c4:"In the app choose Cable and click Start.",
   cnote:"Sound plays from the PC; the cable carries video only.",
   cNotFound:"Goggles not found. Over a USB-C to USB-C cable the PC can't see them; use a USB-A to USB-C cable.",
   recArm:"● Record on start",
   recArmed:"● Record armed",
   session:"Session",
   largest:"largest frame",
   oversize:"oversize frames",
   waiting:"Waiting for goggles…",
   device:"Device",
   auto:"Automatic (first found)",
   noSeen:"No devices seen yet — they appear here after you connect once over Wi-Fi.",
   audioLabel:"Audio streaming",
   open:"Open",
   showInFolder:"Show in folder",
   iconColour:"App icon colour",
   iconNote:"The colour of Ray's window icon (separate from the interface colour).",
   min:"min",
   sec:"s",
   volume:"Sound",
   followWin:"Follow the Windows volume",
   followNote:"When on, turning the Windows volume down or muting it does the same in the goggles.",
   winMutedTxt:"muted",
   audioOff:"Audio streaming is off.",
   turnOn:"Turn on",
   muteT:"Mute",
   unmuteT:"Unmute",
   licTitle:"License required",
   licNote:"Ray needs a license file made for this computer. Send the machine code below to where you bought Ray.",
   licCodeLabel:"Your machine code",
   licCopy:"Copy code",
   licCopied:"Machine code copied",
   licStep:"When you get the license file (.lisans), choose it with the button below or drag it onto this window.",
   licLoad:"Choose license file",
   licOk:"License active",
   licErrFormat:"This is not a Ray license file.",
   licErrSig:"The license file is invalid or has been altered.",
   licErrMachine:"This license is for another computer. Send your machine code to the seller again.",
   licErrSave:"The license couldn't be saved.",
   licErrNoID:"This computer's machine code couldn't be read."},
 zh:{tagline:"",cable:"有线",quality:"画质",medium:"中等",low:"低延迟",start:"开始",stop:"停止",
   recOn:"● 录制",recOff:"■ 停止录制",settings:"设置",appearance:"外观",brightness:"亮度",
   light:"浅色",dark:"深色",system:"跟随系统",inapp:"应用内颜色",language:"语言",audio:"声音",
   on:"开",off:"关",recordings:"录制",openFolder:"打开文件夹",recents:"最近的连接",howto:"如何连接？",
   back:"返回",ready:"点按开始。眼镜需开启 Wireless Streaming。",
   live:"正在传输",saved:"已保存",notfound:"未找到眼镜",firewall:"没有响应 — 请检查防火墙",
   connecting:"连接中…",connected:"已连接眼镜",norec:"还没有录制。传输时点按 ● 录制。",norecents:"还没有成功的连接。",
   audionote:"Wi-Fi 模式下，将电脑播放的所有声音（游戏、视频…）传到眼镜，无需额外软件，开关立即生效。有线模式下声音从电脑播放。",
   howtoW:"Wi-Fi（无线 — 观看用）",howtoC:"有线（实时 — 飞行用）",
   w1:"将电脑和眼镜连接到同一 Wi-Fi。",w2:"在眼镜上：轻触 → More → 打开 Wireless Streaming。",
   w3:"在应用中点按开始。眼镜会自动连接。",wnote:"约 1.5 秒的 Wi-Fi 延迟来自眼镜自身的播放器，无法消除。",
   
   cWaiting:"正在等待眼镜… 请插上数据线并打开眼镜。",
   cConnecting:"正在连接眼镜…",
   cVf:"请在眼镜上打开 More ▸ DJI Virtual Flight。",
   cSpeed:"USB 连接速度过慢（12 Mbps）。请重新插拔，或换一根线或换一个接口。",
   cClaim:"眼镜的 USB 连接正被其他程序占用。如果 Goggles Bridge 已打开，请关闭它。",
   cDriver:"缺少眼镜的 USB 驱动。请安装 DJI Assistant 2 后重试。",
   cDriverLink:"下载 DJI Assistant 2",
   cPresent:"眼镜已连接 ✓",
   cPresentHint:"请在眼镜上打开 More ▸ DJI Virtual Flight，然后点击开始。",
   cEncoder:"无法对屏幕画面进行编码。请重新启动 Ray；如果问题仍然存在，请更新显卡驱动。",
   cRejected:"眼镜拒绝了请求。请重启眼镜后重试。",
   cModel:"不支持此型号的眼镜（支持 Goggles 2 和 Integra）。",
   c1:"首次使用：安装 DJI Assistant 2（Consumer Drones Series），它会附带眼镜的 USB 驱动。",
   c2:"用 USB-A 转 USB-C 线将眼镜连接到电脑。如果电脑只有 USB-C 接口，请加一个 USB-C 转 USB-A 转接头（USB-C 转 USB-C 线无法使用）。",
   c3:"在眼镜上打开 More ▸ DJI Virtual Flight。",
   c4:"在应用中选择有线，然后点击开始。",
   cnote:"声音从电脑播放；数据线只传输画面。",
   cNotFound:"未找到眼镜。使用 USB-C 转 USB-C 线时电脑无法识别眼镜；请使用 USB-A 转 USB-C 线。",
   recArm:"● 开始时录制",
   recArmed:"● 录制已就绪",
   session:"会话",
   largest:"最大帧",
   oversize:"超限帧",
   waiting:"正在等待眼镜…",
   device:"已连接设备",
   auto:"自动（第一个找到的）",
   noSeen:"尚未发现设备 — 通过 Wi-Fi 连接一次后会显示在这里。",
   audioLabel:"音频传输",
   open:"打开",
   showInFolder:"在文件夹中显示",
   iconColour:"应用图标颜色",
   iconNote:"Ray 窗口图标的颜色（与界面颜色无关）。",
   min:"分",
   sec:"秒",
   volume:"声音",
   followWin:"跟随 Windows 音量",
   followNote:"开启后，在 Windows 中调低音量或静音时，眼镜中的声音也会一起变化。",
   winMutedTxt:"静音",
   audioOff:"音频传输已关闭。",
   turnOn:"开启",
   muteT:"静音",
   unmuteT:"取消静音",
   licTitle:"需要许可证",
   licNote:"使用 Ray 需要为这台电脑生成的许可证文件。请把下面的机器码发给你购买 Ray 的卖家。",
   licCodeLabel:"你的机器码",
   licCopy:"复制机器码",
   licCopied:"机器码已复制",
   licStep:"收到许可证文件（.lisans）后，用下面的按钮选择它，或把它拖到此窗口上。",
   licLoad:"选择许可证文件",
   licOk:"许可证已激活",
   licErrFormat:"这不是 Ray 许可证文件。",
   licErrSig:"许可证文件无效或已被修改。",
   licErrMachine:"此许可证属于另一台电脑。请重新把机器码发给卖家。",
   licErrSave:"无法保存许可证。",
   licErrNoID:"无法读取这台电脑的机器码。"},
 es:{tagline:"",cable:"Cable",quality:"Calidad",medium:"Media",low:"Baja latencia",start:"Iniciar",stop:"Detener",
   recOn:"● Grabar",recOff:"■ Detener grabación",settings:"Ajustes",appearance:"Apariencia",brightness:"Brillo",
   light:"Claro",dark:"Oscuro",system:"Como el sistema",inapp:"Color de la interfaz",language:"Idioma",audio:"Sonido",
   on:"Activado",off:"Desactivado",recordings:"Grabaciones",openFolder:"Abrir carpeta",recents:"Conexiones recientes",howto:"¿Cómo conectar?",
   back:"Atrás",ready:"Pulsa Iniciar. Wireless Streaming debe estar activo en las gafas.",
   live:"Transmitiendo",saved:"Guardado",notfound:"No se encontraron las gafas",firewall:"Sin respuestas — revisa el firewall",
   connecting:"Conectando…",connected:"Conectado a las gafas",norec:"Aún no hay grabaciones. Pulsa ● Grabar mientras transmites.",norecents:"Aún no hay conexiones exitosas.",
   audionote:"En modo Wi-Fi envía a las gafas todo lo que suena en el PC (juegos, vídeos…), sin software adicional; el cambio se aplica al instante. En modo cable el sonido sale del PC.",
   howtoW:"Wi-Fi (inalámbrico — para ver)",howtoC:"Cable (tiempo real — para volar)",
   w1:"Conecta el PC y las gafas a la misma Wi-Fi.",w2:"En las gafas: toca → More → activa Wireless Streaming.",
   w3:"Pulsa Iniciar en la app. Las gafas se conectan solas.",wnote:"El retardo de ~1,5 s en Wi-Fi es del propio reproductor de las gafas; no se puede quitar.",
   
   cWaiting:"Esperando las gafas… Conecta el cable y enciéndelas.",
   cConnecting:"Conectando con las gafas…",
   cVf:"En las gafas abre More ▸ DJI Virtual Flight.",
   cSpeed:"La conexión USB es lenta (12 Mbps). Vuelve a conectar el cable o prueba otro cable o puerto.",
   cClaim:"Otro programa está usando la conexión USB de las gafas. Cierra Goggles Bridge si está abierto.",
   cDriver:"Falta el controlador USB de las gafas. Instala DJI Assistant 2 y vuelve a intentarlo.",
   cDriverLink:"Descargar DJI Assistant 2",
   cPresent:"Gafas conectadas ✓",
   cPresentHint:"En las gafas abre More ▸ DJI Virtual Flight y pulsa Iniciar.",
   cEncoder:"No se pudo codificar la pantalla. Reinicia Ray; si sigue pasando, actualiza el controlador de la tarjeta gráfica.",
   cRejected:"Las gafas rechazaron la solicitud. Reinícialas y vuelve a intentarlo.",
   cModel:"Este modelo de gafas no es compatible (lo son Goggles 2 e Integra).",
   c1:"Una vez: instala DJI Assistant 2 (Consumer Drones Series); incluye el controlador USB de las gafas.",
   c2:"Conecta las gafas al PC con un cable USB-A a USB-C. Si el PC solo tiene puertos USB-C, añade un adaptador USB-C a USB-A (un cable USB-C a USB-C no funciona).",
   c3:"En las gafas abre More ▸ DJI Virtual Flight.",
   c4:"En la app elige Cable y pulsa Iniciar.",
   cnote:"El sonido sale del PC; el cable solo lleva imagen.",
   cNotFound:"No se encontraron las gafas. Con un cable USB-C a USB-C el PC no las ve; usa un cable USB-A a USB-C.",
   recArm:"● Grabar al iniciar",
   recArmed:"● Grabación lista",
   session:"Sesión",
   largest:"fotograma más grande",
   oversize:"fotogramas excedidos",
   waiting:"Esperando las gafas…",
   device:"Dispositivo",
   auto:"Automático (el primero encontrado)",
   noSeen:"Aún no se ha visto ningún dispositivo; aparecerán aquí después de conectar una vez por Wi-Fi.",
   audioLabel:"Transmisión de sonido",
   open:"Abrir",
   showInFolder:"Mostrar en carpeta",
   iconColour:"Color del icono de la app",
   iconNote:"El color del icono de la ventana de Ray (independiente del color de la interfaz).",
   min:"min",
   sec:"s",
   volume:"Sonido",
   followWin:"Seguir el volumen de Windows",
   followNote:"Si está activado, al bajar o silenciar el volumen de Windows también baja en las gafas.",
   winMutedTxt:"silenciado",
   audioOff:"La transmisión de sonido está desactivada.",
   turnOn:"Activar",
   muteT:"Silenciar",
   unmuteT:"Activar sonido",
   licTitle:"Se necesita licencia",
   licNote:"Ray necesita un archivo de licencia hecho para este ordenador. Envía el código de equipo de abajo a quien te vendió Ray.",
   licCodeLabel:"Tu código de equipo",
   licCopy:"Copiar código",
   licCopied:"Código de equipo copiado",
   licStep:"Cuando recibas el archivo de licencia (.lisans), elígelo con el botón de abajo o arrástralo a esta ventana.",
   licLoad:"Elegir archivo de licencia",
   licOk:"Licencia activa",
   licErrFormat:"Esto no es un archivo de licencia de Ray.",
   licErrSig:"El archivo de licencia no es válido o ha sido modificado.",
   licErrMachine:"Esta licencia es para otro ordenador. Vuelve a enviar tu código de equipo al vendedor.",
   licErrSave:"No se pudo guardar la licencia.",
   licErrNoID:"No se pudo leer el código de equipo de este ordenador."},
 az:{tagline:"",cable:"Kabelli",quality:"Keyfiyyət",medium:"Orta",low:"Aşağı gecikmə",start:"Başlat",stop:"Dayandır",
   recOn:"● Qeyd et",recOff:"■ Qeydi dayandır",settings:"Ayarlar",appearance:"Görünüş",brightness:"Parlaqlıq",
   light:"İşıqlı",dark:"Tünd",system:"Cihazla eyni",inapp:"Tətbiq daxili rəng",language:"Dil",audio:"Səs",
   on:"Açıq",off:"Bağlı",recordings:"Qeydlər",openFolder:"Qovluğu aç",recents:"Son qoşulmalar",howto:"Necə qoşulmalı?",
   back:"Geri",ready:"Başlat düyməsinə bas. Eynəkdə Wireless Streaming açıq olmalı.",
   live:"Yayımda",saved:"Yadda saxlanıldı",notfound:"Eynək tapılmadı",firewall:"Cavab yoxdur — firewall-u yoxla",
   connecting:"Qoşulur…",connected:"Eynəyə qoşuldu",norec:"Hələ qeyd yoxdur. Yayım zamanı ● Qeyd et düyməsinə bas.",norecents:"Hələ uğurlu qoşulma yoxdur.",
   audionote:"Wi-Fi rejimində kompüterdə çalınan bütün səsi (oyun, video…) eynəyə ötürür; əlavə proqram lazım deyil, dəyişiklik dərhal tətbiq olunur. Kabelli rejimdə səs kompüterdən çalınır.",
   howtoW:"Wi-Fi (simsiz — izləmək üçün)",howtoC:"Kabelli (real vaxt — uçmaq üçün)",
   w1:"PC və eynəyi eyni Wi-Fi-yə qoş.",w2:"Eynəkdə: toxun → More → Wireless Streaming-i aç.",
   w3:"Tətbiqdə Başlat-a bas. Eynək özü qoşulur.",wnote:"Wi-Fi-dəki ~1.5 san gecikmə eynəyin öz pleyerindəndir; aradan qaldırıla bilməz.",
   
   cWaiting:"Eynək gözlənilir… Kabeli tax və eynəyi aç.",
   cConnecting:"Eynəyə qoşulur…",
   cVf:"Eynəkdə More ▸ DJI Virtual Flight-ı aç.",
   cSpeed:"USB bağlantısı yavaşdır (12 Mbps). Kabeli çıxarıb yenidən tax və ya başqa kabel/port yoxla.",
   cClaim:"Eynəyin USB bağlantısı başqa proqramdadır. Goggles Bridge açıqdırsa, bağla.",
   cDriver:"Eynəyin USB drayveri yoxdur. DJI Assistant 2-ni qur, sonra yenidən yoxla.",
   cDriverLink:"DJI Assistant 2-ni yüklə",
   cPresent:"Eynək qoşulub ✓",
   cPresentHint:"Eynəkdə More ▸ DJI Virtual Flight-ı aç, sonra Başlat-a bas.",
   cEncoder:"Ekran kodlana bilmədi. Ray-i yenidən başlat; problem davam edərsə, videokartın drayverini yenilə.",
   cRejected:"Eynək sorğunu rədd etdi. Eynəyi yenidən başladıb yoxla.",
   cModel:"Bu eynək modeli dəstəklənmir (Goggles 2 və Integra dəstəklənir).",
   c1:"Bir dəfə: DJI Assistant 2 (Consumer Drones Series) qur; eynəyin USB drayveri onunla gəlir.",
   c2:"Eynəyi kompüterə USB-A–USB-C kabellə qoş. Kompüterdə yalnız USB-C port varsa, USB-C→USB-A adapter tax (USB-C–USB-C kabel işləmir).",
   c3:"Eynəkdə More ▸ DJI Virtual Flight-ı aç.",
   c4:"Tətbiqdə Kabelli seç və Başlat-a bas.",
   cnote:"Səs kompüterdən çalınır; kabel yalnız görüntünü ötürür.",
   cNotFound:"Eynək tapılmadı. USB-C–USB-C kabellə kompüter eynəyi görmür; USB-A–USB-C kabel istifadə et.",
   recArm:"● Qeydlə başlat",
   recArmed:"● Qeyd hazırdır",
   session:"Sessiya",
   largest:"ən böyük kadr",
   oversize:"həddi aşan kadr",
   waiting:"Eynək gözlənilir…",
   device:"Qoşulmuş cihaz",
   auto:"Avtomatik (ilk tapılan)",
   noSeen:"Hələ cihaz görülməyib — Wi-Fi ilə bir dəfə qoşulandan sonra burada görünəcək.",
   audioLabel:"Səs ötürülməsi",
   open:"Aç",
   showInFolder:"Qovluqda göstər",
   iconColour:"Tətbiq ikonunun rəngi",
   iconNote:"Ray pəncərəsinin ikon rəngi (interfeys rəngindən asılı deyil).",
   min:"dəq",
   sec:"san",
   volume:"Səs",
   followWin:"Windows səs səviyyəsini izlə",
   followNote:"Açıq olanda Windows-da səsi azaldanda və ya bağlayanda eynəkdə də azalır.",
   winMutedTxt:"səssiz",
   audioOff:"Səs ötürülməsi bağlıdır.",
   turnOn:"Aç",
   muteT:"Səssiz et",
   unmuteT:"Səsi aç",
   licTitle:"Lisenziya lazımdır",
   licNote:"Ray-dən istifadə üçün bu kompüterə xüsusi lisenziya faylı lazımdır. Aşağıdakı maşın kodunu Ray-i aldığın yerə göndər.",
   licCodeLabel:"Maşın kodun",
   licCopy:"Kodu kopyala",
   licCopied:"Maşın kodu kopyalandı",
   licStep:"Lisenziya faylı (.lisans) gələndə onu aşağıdakı düymə ilə seç və ya bu pəncərənin üzərinə sürüklə.",
   licLoad:"Lisenziya faylını seç",
   licOk:"Lisenziya aktivdir",
   licErrFormat:"Bu, Ray lisenziya faylı deyil.",
   licErrSig:"Lisenziya faylı etibarsızdır və ya dəyişdirilib.",
   licErrMachine:"Bu lisenziya başqa kompüter üçündür. Maşın kodunu satıcıya yenidən göndər.",
   licErrSave:"Lisenziyanı saxlamaq mümkün olmadı.",
   licErrNoID:"Bu kompüterin maşın kodu oxuna bilmədi."}
};
var PAL=[ // the phone's palettes: accent, link colour on dark, link colour on light
 {k:"blue",c:"#1E88E5",ld:"#7FB8FF",ll:"#1565C0"},{k:"teal",c:"#00ACC1",ld:"#6FE0EE",ll:"#00838F"},
 {k:"green",c:"#2E9E5B",ld:"#7FE0A6",ll:"#1B7F43"},{k:"purple",c:"#7E57C2",ld:"#C3A7F0",ll:"#5E35B1"},
 {k:"orange",c:"#FB8C00",ld:"#FFC27A",ll:"#E65100"},{k:"red",c:"#E53935",ld:"#FF9A98",ll:"#C62828"},
 {k:"ng",c:"#39FF14",ld:"#8BFF77",ll:"#1FA80A"},{k:"np",c:"#FF10F0",ld:"#FF77F5",ll:"#C800BE"},
 {k:"nb",c:"#00E5FF",ld:"#7DF2FF",ll:"#00A9BD"},{k:"no",c:"#FF6A00",ld:"#FFB066",ll:"#CC5500"},
 {k:"pp",c:"#F7A8C4",ld:"#FBD0DF",ll:"#C76A8C"},{k:"pb",c:"#A7C7E7",ld:"#D0E1F3",ll:"#5E86AD"},
 {k:"pg",c:"#A8E6CF",ld:"#D3F2E6",ll:"#5FB593"},{k:"pm",c:"#C8B6E2",ld:"#E2D7F1",ll:"#8A6FB0"}];
var PN={ // palette names per language
 tr:{blue:"Mavi",teal:"Camgöbeği",green:"Yeşil",purple:"Mor",orange:"Turuncu",red:"Kırmızı",ng:"Neon Yeşil",np:"Neon Pembe",nb:"Neon Mavi",no:"Neon Turuncu",pp:"Pastel Pembe",pb:"Pastel Mavi",pg:"Pastel Yeşil",pm:"Pastel Mor"},
 en:{blue:"Blue",teal:"Teal",green:"Green",purple:"Purple",orange:"Orange",red:"Red",ng:"Neon Green",np:"Neon Pink",nb:"Neon Blue",no:"Neon Orange",pp:"Pastel Pink",pb:"Pastel Blue",pg:"Pastel Green",pm:"Pastel Purple"},
 zh:{blue:"蓝色",teal:"青色",green:"绿色",purple:"紫色",orange:"橙色",red:"红色",ng:"霓虹绿",np:"霓虹粉",nb:"霓虹蓝",no:"霓虹橙",pp:"柔粉",pb:"柔蓝",pg:"柔绿",pm:"柔紫"},
 es:{blue:"Azul",teal:"Turquesa",green:"Verde",purple:"Morado",orange:"Naranja",red:"Rojo",ng:"Verde neón",np:"Rosa neón",nb:"Azul neón",no:"Naranja neón",pp:"Rosa pastel",pb:"Azul pastel",pg:"Verde pastel",pm:"Morado pastel"},
 az:{blue:"Mavi",teal:"Firuzəyi",green:"Yaşıl",purple:"Bənövşəyi",orange:"Narıncı",red:"Qırmızı",ng:"Neon Yaşıl",np:"Neon Çəhrayı",nb:"Neon Mavi",no:"Neon Narıncı",pp:"Pastel Çəhrayı",pb:"Pastel Mavi",pg:"Pastel Yaşıl",pm:"Pastel Bənövşəyi"}
};
var IC=[ // app icon colours (triangle, bars) — the phone's launcher icon colours
 {k:"blue",tri:"#2E86F2",bar:"#4AA3F5"},{k:"cyan",tri:"#00B8D4",bar:"#3CD2EB"},{k:"green",tri:"#2EBD6B",bar:"#5AD78C"},
 {k:"purple",tri:"#8B5CF6",bar:"#AA87FA"},{k:"pink",tri:"#E84393",bar:"#F578B4"},{k:"orange",tri:"#FB8C2E",bar:"#FDAA5A"},
 {k:"red",tri:"#F2564B",bar:"#F8786E"}];
var ICN={
 tr:{blue:"Mavi",cyan:"Camgöbeği",green:"Yeşil",purple:"Mor",pink:"Pembe",orange:"Turuncu",red:"Kırmızı"},
 en:{blue:"Blue",cyan:"Cyan",green:"Green",purple:"Purple",pink:"Pink",orange:"Orange",red:"Red"},
 zh:{blue:"蓝色",cyan:"青色",green:"绿色",purple:"紫色",pink:"粉色",orange:"橙色",red:"红色"},
 es:{blue:"Azul",cyan:"Cian",green:"Verde",purple:"Morado",pink:"Rosa",orange:"Naranja",red:"Rojo"},
 az:{blue:"Mavi",cyan:"Firuzəyi",green:"Yaşıl",purple:"Bənövşəyi",pink:"Çəhrayı",orange:"Narıncı",red:"Qırmızı"}
};
var LANGS=[["tr","Türkçe"],["en","English"],["zh","中文"],["es","Español"],["az","Azərbaycanca"]];
var SECTIONS=["appearance","language","audio","device","recordings","recents","howto"];
var SECT_T={appearance:"appearance",language:"language",audio:"audio",device:"device",recordings:"recordings",recents:"recents",howto:"howto"};

var st={lang:"tr",theme:"dark",palette:"blue",quality:2,audio:true,mode:"cable",icon:"blue",device:"",seen:[],vol:100,muted:false,follow:true};
var win={pct:-1}, volTimer=null;
var running=false, recording=false, armed=false, liveNow=false;
var section="appearance", expanded=0, detailOpen=false;
var lastPhase="", lastCableErr="", lastUsb=null, lastRec=false, wasRunning=false, runStart=0;
var since=0, recSince=0, samples=[], HISTORY=60, lastStatus=null;
var DJI_A2="https://www.dji.com/downloads/softwares/dji-assistant-2-consumer-drones-series";
function t(k){return (T[st.lang]&&T[st.lang][k])||T.en[k]||k;}
function palBy(k){for(var i=0;i<PAL.length;i++)if(PAL[i].k==k)return PAL[i];return PAL[0];}
function icBy(k){for(var i=0;i<IC.length;i++)if(IC[i].k==k)return IC[i];return IC[0];}
function esc(s){return String(s).replace(/[&<>"']/g,function(c){return {"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c];});}
function q(id){return document.getElementById(id);}

// the phone's launcher icon (play + rays) as the page icon (the window icon is set by raywin)
function setFavicon(){
  var c=icBy(st.icon);
  var svg="<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100'><rect width='100' height='100' rx='22' fill='#16171D'/>"+
    "<polygon points='33,28 33,72 63,50' fill='"+c.tri+"'/>"+
    "<rect x='66' y='29.5' width='18' height='7' rx='3.5' fill='"+c.bar+"'/><rect x='66' y='46.5' width='18' height='7' rx='3.5' fill='"+c.bar+"'/>"+
    "<rect x='66' y='63.5' width='12' height='7' rx='3.5' fill='"+c.bar+"'/></svg>";
  q("fav").href="data:image/svg+xml,"+encodeURIComponent(svg);
}
function applyTheme(){
  var th=st.theme;
  if(th==="system"){th=window.matchMedia&&window.matchMedia("(prefers-color-scheme: light)").matches?"light":"dark";}
  document.documentElement.setAttribute("data-theme",th);
  var p=palBy(st.palette);
  document.documentElement.style.setProperty("--accent",p.c);
  document.documentElement.style.setProperty("--link",th==="light"?p.ll:p.ld);
  document.documentElement.setAttribute("lang",st.lang);
  setFavicon();
}
function saveSettings(extra){
  var qs="lang="+st.lang+"&theme="+st.theme+"&palette="+st.palette+"&quality="+st.quality+"&audio="+(st.audio?1:0)+
    "&mode="+st.mode+"&icon="+st.icon+"&vol="+st.vol+"&muted="+(st.muted?1:0)+"&follow="+(st.follow?1:0)+(extra||"");
  fetch("/api/settings?"+qs,{method:"POST"});
}
function pop(msg,err){var d=document.createElement("div");if(err)d.className="err";d.textContent=msg;
  q("pop").appendChild(d);
  setTimeout(function(){d.style.opacity=0;setTimeout(function(){d.remove()},300)},err?5000:2600);}
function show(p){var home=p==="home";
  q("home").style.display=home&&licensed?"block":"none";
  q("lic").style.display=home&&!licensed?"block":"none";
  q("set").style.display=p==="set"?"block":"none";
  if(home){if(licensed)renderHome();else renderLic();}}

// ---------- LICENSE ----------
var licensed=false, licInfo={};
var LIC_ERR={format:"licErrFormat",signature:"licErrSig",machine:"licErrMachine",save:"licErrSave",noid:"licErrNoID"};
function renderLic(){
  q("licT").textContent=t("licTitle");q("licN").textContent=t(licInfo.error==="noid"?"licErrNoID":"licNote");
  q("licCL").textContent=t("licCodeLabel");q("licCode").textContent=licInfo.machine||"—";
  q("licCopy").textContent=t("licCopy");q("licS").textContent=t("licStep");q("licLoad").textContent=t("licLoad");}
function fallbackCopy(c){var ta=document.createElement("textarea");ta.value=c;document.body.appendChild(ta);ta.select();
  try{document.execCommand("copy");}catch(e){}ta.remove();}
function copyCode(){var c=licInfo.machine||"";if(!c)return;
  var done=function(){pop(t("licCopied"));};
  if(navigator.clipboard&&navigator.clipboard.writeText)navigator.clipboard.writeText(c).then(done,function(){fallbackCopy(c);done();});
  else{fallbackCopy(c);done();}}
function sendLicense(f){
  if(f.size>65536){pop(t("licErrFormat"),true);return;}
  f.text().then(function(txt){return fetch("/api/license",{method:"POST",body:txt});}).then(function(r){return r.json();}).then(function(j){
    if(!j.ok){pop(t(LIC_ERR[j.error]||"licErrFormat"),true);return;}
    pop(t("licOk")+(j.name?" · "+j.name:""));
    licensed=true;licInfo.ok=true;licInfo.name=j.name;
    if(q("set").style.display==="none")show("home");else renderSettings();
    refresh();
  }).catch(function(){pop(t("licErrFormat"),true);});}
function licPicked(inp){if(inp.files&&inp.files[0])sendLicense(inp.files[0]);inp.value="";}
// a .lisans file dropped anywhere on the window (and nothing else opens in place of the panel)
document.addEventListener("dragover",function(e){e.preventDefault();if(!licensed)q("lic").classList.add("drag");});
document.addEventListener("dragleave",function(e){if(!e.relatedTarget)q("lic").classList.remove("drag");});
document.addEventListener("drop",function(e){e.preventDefault();q("lic").classList.remove("drag");
  var f=e.dataTransfer&&e.dataTransfer.files&&e.dataTransfer.files[0];
  if(f&&/\.lisans$/i.test(f.name))sendLicense(f);else if(f)pop(t("licErrFormat"),true);});
function openSettings(){detailOpen=false;show("set");renderSettings();}
function closeDetail(){detailOpen=false;renderSettings();}
function pad2(n){return (n<10?"0":"")+n;}
function clock(ms){var s=Math.max(0,Math.floor(ms/1000)),h=Math.floor(s/3600),m=Math.floor(s%3600/60);
  return (h>0?h+":"+pad2(m):pad2(m))+":"+pad2(s%60);}
function durText(sec){var m=Math.floor(sec/60),s=sec%60;return m>0?(m+" "+t("min")+" "+s+" "+t("sec")):(s+" "+t("sec"));}
function dateText(ms){var d=new Date(ms);return pad2(d.getDate())+"."+pad2(d.getMonth()+1)+"."+d.getFullYear()+" "+pad2(d.getHours())+":"+pad2(d.getMinutes());}

// ---------- HOME ----------
function renderHome(){
  var mb=document.querySelectorAll("#mode button");
  mb[0].textContent=t("cable");
  mb.forEach(function(b){b.classList.toggle("on",b.dataset.m===st.mode);});
  q("mode").classList.toggle("dim",running);
  var wifi=st.mode==="wifi";
  q("qwrap").style.display=wifi?"block":"none";
  var qb=document.querySelectorAll("#q button");
  qb[0].textContent=t("quality");qb[1].textContent=t("medium");qb[2].textContent=t("low");
  qb.forEach(function(b){b.classList.toggle("on",+b.dataset.l===st.quality);});
  q("q").classList.toggle("dim",running);
  q("qh").textContent=["1080p","720p","540p"][st.quality];
  var go=q("go");
  if(!go.disabled)go.textContent=running?t("stop"):t("start");
  go.style.background=running?"#C62828":"var(--accent)"; // Start follows the chosen colour, Stop stays red
  var rb=q("recb");
  if(!running){rb.textContent=armed?t("recArmed"):t("recArm");rb.style.background=armed?"var(--accent)":"#37474F";}
  else if(recording){rb.textContent=t("recOff")+"  "+clock(Date.now()-recSince);rb.style.background="#B71C1C";}
  else{rb.textContent=t("recOn");rb.style.background="#37474F";}
  q("graph").style.display=running?"block":"none";
  if(running)drawGraph();
  renderVol();
}
var SPK='<svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 5 6 9H3v6h3l5 4z" fill="currentColor"/>';
function pct(n){return st.lang==="tr"?"%"+n:n+"%";}
function renderVol(){
  var wifi=st.mode==="wifi";
  q("volp").style.display=wifi&&st.audio?"block":"none";
  q("voloff").style.display=wifi&&!st.audio?"flex":"none";
  if(!wifi)return;
  q("voloffT").textContent=t("audioOff");q("volOn").textContent=t("turnOn");
  q("volt").textContent=t("volume");
  q("volv").textContent=st.muted?t("winMutedTxt"):pct(st.vol);
  var mb=q("muteb");mb.classList.toggle("on",st.muted);mb.title=st.muted?t("unmuteT"):t("muteT");
  mb.innerHTML=SPK+(st.muted?'<path d="M16 9l6 6M22 9l-6 6"/>':'<path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.5 5.5a9 9 0 0 1 0 13"/>')+'</svg>';
  var sl=q("vols");if(document.activeElement!==sl)sl.value=st.vol;sl.disabled=st.muted;
  q("volf").checked=st.follow;q("volft").textContent=t("followWin");
  q("volfn").textContent=st.follow&&win.pct>=0?"Windows: "+(win.muted?t("winMutedTxt"):pct(win.pct)):t("followNote");
}
function sendVol(){clearTimeout(volTimer);volTimer=setTimeout(saveSettings,80);}
q("vols").oninput=function(){st.vol=+this.value;renderVol();sendVol();};
q("muteb").onclick=function(){st.muted=!st.muted;renderVol();saveSettings();};
q("volf").onchange=function(){st.follow=this.checked;renderVol();saveSettings();};
q("volOn").onclick=function(){st.audio=true;renderVol();saveSettings();};
document.querySelectorAll("#mode button").forEach(function(b){b.onclick=function(){
  if(running||st.mode===b.dataset.m)return;st.mode=b.dataset.m;saveSettings();renderHome();refresh();};});
document.querySelectorAll("#q button").forEach(function(b){b.onclick=function(){
  if(running)return;st.quality=+b.dataset.l;saveSettings();renderHome();};});
q("go").onclick=function(){
  var go=q("go");
  if(running){fetch("/api/stop",{method:"POST"}).then(refresh);return;}
  go.textContent=t("connecting");go.disabled=true;
  var url=st.mode==="cable"?"/api/start?mode=cable":"/api/start?level="+st.quality;
  fetch(url,{method:"POST"}).then(function(r){return r.json()}).then(function(j){
    go.disabled=false;
    if(!j.ok){
      if(j.error==="license"){refresh();return;}
      if(st.mode==="cable")pop(j.error==="driver"?t("cDriver"):t("cNotFound"),true);
      else pop(j.error==="firewall"?t("firewall"):t("notfound"),true);
    }else if(st.mode==="wifi")pop(t("connected")+(j.device?" · "+j.device:""));
    refresh();
  }).catch(function(){go.disabled=false;refresh();});
};
q("recb").onclick=function(){
  // before Start: arm "record on start"; while streaming: record / stop
  var url=!running?"/api/record?arm="+(armed?0:1):"/api/record?on="+(recording?0:1);
  fetch(url,{method:"POST"}).then(refresh);
};

// live graph: frame rate (blue) and bitrate (green), each on its own scale, plus the session timer
function drawGraph(){
  var cv=q("graph"),dpr=window.devicePixelRatio||1,w=cv.clientWidth,h=cv.clientHeight;
  if(!w)return;
  if(cv.width!==Math.round(w*dpr)||cv.height!==Math.round(h*dpr)){cv.width=Math.round(w*dpr);cv.height=Math.round(h*dpr);}
  var g=cv.getContext("2d");g.setTransform(dpr,0,0,dpr,0,0);g.clearRect(0,0,w,h);
  g.fillStyle="#1A1F26";g.beginPath();if(g.roundRect)g.roundRect(0,0,w,h,14);else g.rect(0,0,w,h);g.fill();
  var pad=12,left=pad,right=w-pad,top=38,bottom=h-pad;
  g.strokeStyle="#2A313B";g.lineWidth=1;
  for(var i=0;i<=2;i++){var y=Math.round(top+(bottom-top)*i/2)+.5;g.beginPath();g.moveTo(left,y);g.lineTo(right,y);g.stroke();}
  var pf=0,pm=0;samples.forEach(function(s){pf=Math.max(pf,s.f);pm=Math.max(pm,s.m);});
  var fMax=Math.max(60,Math.ceil(pf/20)*20),mMax=Math.max(10,Math.ceil(pm/5)*5);
  function line(color,val,max){if(!samples.length)return;var step=(right-left)/(HISTORY-1);
    g.strokeStyle=color;g.lineWidth=2;g.lineJoin="round";g.beginPath();
    samples.forEach(function(s,i){var x=right-(samples.length-1-i)*step,y=bottom-Math.min(1,Math.max(0,val(s)/max))*(bottom-top);
      if(i===0)g.moveTo(x,y);else g.lineTo(x,y);});g.stroke();}
  line("#4FC3F7",function(s){return s.f},fMax);line("#81C784",function(s){return s.m},mMax);
  var last=samples.length?samples[samples.length-1]:{f:0,m:0};
  var start=since||runStart;
  g.font="13px 'Segoe UI',system-ui,Arial";g.textBaseline="alphabetic";
  g.fillStyle="#9AA4B2";g.textAlign="left";g.fillText(t("session")+" "+clock(start?Date.now()-start:0),left,24);
  g.fillStyle="#4FC3F7";g.textAlign="center";g.fillText(Math.round(last.f)+" fps",w*.58,24);
  g.fillStyle="#81C784";g.textAlign="right";g.fillText(last.m.toFixed(1)+" Mbps",right,24);
  g.font="10px 'Segoe UI',system-ui,Arial";
  g.fillStyle="#4FC3F7";g.textAlign="left";g.fillText(fMax,left+2,top-3);
  g.fillStyle="#81C784";g.textAlign="right";g.fillText(mMax,right-2,top-3);
}
window.addEventListener("resize",function(){if(running)drawGraph();});

// ---------- status loop ----------
var CABLE_TXT={waiting:"cWaiting",connecting:"cConnecting",vf:"cVf",speed:"cSpeed",claim:"cClaim",driver:"cDriver"};
var CABLE_ERR={encoder:"cEncoder",rejected:"cRejected",model:"cModel"};
function driverLink(){return '<a class="link" href="'+DJI_A2+'" target="_blank">'+esc(t("cDriverLink"))+' ›</a>';}
function statsText(l){if(!l)return "";var x=l.fps+" fps · "+(l.mbps||0).toFixed(1)+" Mbps · "+t("largest")+" "+l.maxKB+" KB";
  if(l.over>0)x+=" · "+t("oversize")+": "+l.over;return x;}
function renderStatus(s){
  var c=s.cable||{},h1="",h2="";
  if(c.active){
    if(c.phase==="live"){h1=t("live")+" ✓ ("+esc(c.model||"")+" · "+esc(t("cable"))+")";h2=esc(statsText(s.live));}
    else{h1=esc(t(CABLE_TXT[c.phase]||"cWaiting"));if(c.phase==="driver")h2=driverLink();}
  }else if(s.active){
    if(s.streaming){h1=t("live")+" ✓ (Wi-Fi"+(s.device?" · "+esc(s.device):"")+")";h2=esc(statsText(s.live));}
    else h1=esc(t("waiting"));
  }else if(st.mode==="cable"){
    if(c.usb==="driver"){h1=esc(t("cDriver"));h2=driverLink();}
    else if(c.usb==="speed")h1=esc(t("cSpeed"));
    else if(c.usb==="present"){h1=esc(t("cPresent"));h2=esc(t("cPresentHint"));}
  }
  q("st1").innerHTML=h1;q("st2").innerHTML=h2;q("st2").style.display=h2?"block":"none";
  // no empty box under "Ray" (like the phone)
  q("status").style.display=(h1||h2)?"block":"none";
}
function refresh(){return fetch("/api/status").then(function(r){return r.json()}).then(function(s){
  lastStatus=s;var c=s.cable||{};
  licInfo=s.license||{};var nowLic=!!licInfo.ok;
  if(nowLic!==licensed){licensed=nowLic;if(q("set").style.display==="none")show("home");}
  else if(!licensed&&q("lic").style.display!=="none")renderLic();
  running=!!(s.active||c.active);recording=!!s.recording;armed=!!s.armed;liveNow=!!(s.streaming||c.phase==="live");
  since=s.since||0;recSince=s.recSince||0;
  if(running&&!wasRunning){samples=[];runStart=Date.now();}
  wasRunning=running;
  if(running){var l=s.live||{};samples.push({f:liveNow?(l.fps||0):0,m:liveNow?(l.mbps||0):0});if(samples.length>HISTORY)samples.shift();}
  if(c.phase==="live"&&lastPhase!=="live")pop(t("connected")+(c.model?" · "+c.model:""));
  lastPhase=c.phase||"";
  if(c.error&&c.error!==lastCableErr)pop(t(CABLE_ERR[c.error]||"cEncoder"),true);
  lastCableErr=c.error||"";
  if(lastRec&&!recording)pop(t("saved"));
  lastRec=recording;
  // like the phone: plugging the goggles in while idle picks the cable route
  var plugged=c.usb==="present"||c.usb==="speed";
  if(!running&&st.mode==="wifi"&&lastUsb!==null&&!lastUsb&&plugged){st.mode="cable";saveSettings();}
  if(c.usb)lastUsb=plugged;
  st.seen=s.seen||[];st.device=s.prefDevice||"";win=s.win||{pct:-1};
  renderStatus(s);
  renderHome();
});}

// ---------- SETTINGS ----------
function renderSettings(){
  q("backHome").textContent="‹  "+t("back");q("backList").textContent="‹  "+t("back");
  q("t_settings").textContent=t("settings");
  q("rows").innerHTML=SECTIONS.map(function(k){
    return '<div class="row'+(k===section&&(detailOpen||window.innerWidth>860)?" sel":"")+'" onclick="pick(\''+k+'\')"><div class="t">'+esc(t(SECT_T[k]))+'</div><div class="c">›</div></div>';
  }).join("");
  q("setwrap").classList.toggle("detail",detailOpen);q("set").classList.toggle("detail",detailOpen);
  q("dtitle").textContent=t(SECT_T[section]);
  var b=q("dbody");b.innerHTML=buildSection(section);
  if(section==="recordings")loadRecordings();
  if(section==="recents")loadRecents();
}
function pick(k){section=k;detailOpen=true;renderSettings();}
window.addEventListener("resize",function(){if(q("set").style.display!=="none")renderSettings();});
function card(inner){return '<div class="card body">'+inner+'</div>';}
function chooser(labels,sel,fn){return '<div class="chooser">'+labels.map(function(l,i){
  return '<button class="'+(i===sel?"on":"")+'" onclick="'+fn+'('+i+')">'+esc(l)+'</button>';}).join("")+'</div>';}
function optRow(sel,inner,click){return '<div class="opt'+(sel?" sel":"")+'" onclick="'+click+'">'+inner+'</div>';}
function mark(sel){return '<span class="mk">'+(sel?"✓":"")+'</span>';}
function buildSection(k){
  var h="";
  if(k==="appearance"){
    h+='<div class="label">'+esc(t("brightness"))+'</div>'+chooser([t("light"),t("dark"),t("system")],["light","dark","system"].indexOf(st.theme),"setTheme");
    h+='<div class="exp" style="margin-top:6px" onclick="toggleExp(1)">'+esc(t("inapp"))+'<span class="c">'+(expanded===1?"▾":"▸")+'</span></div>';
    if(expanded===1){h+='<div class="grid2">';PAL.forEach(function(p){var sel=st.palette===p.k;
      h+=optRow(sel,'<div class="sw" style="background:'+p.c+'"></div>'+mark(sel)+esc(PN[st.lang][p.k]),"setPal('"+p.k+"')");});h+='</div>';}
    h+='<div class="exp" onclick="toggleExp(2)">'+esc(t("iconColour"))+'<span class="c">'+(expanded===2?"▾":"▸")+'</span></div>';
    if(expanded===2){h+='<div class="note" style="padding:0 0 6px">'+esc(t("iconNote"))+'</div>';
      h+='<div class="grid2">';IC.forEach(function(c){var sel=st.icon===c.k;
        h+=optRow(sel,'<div class="sw" style="background:'+c.tri+'"></div>'+mark(sel)+esc(ICN[st.lang][c.k]),"setIcon('"+c.k+"')");});h+='</div>';}
    return card(h);
  }
  if(k==="language"){LANGS.forEach(function(l){var sel=st.lang===l[0];
    h+=optRow(sel,mark(sel)+esc(l[1]),"setLang('"+l[0]+"')");});return card(h);}
  if(k==="audio"){
    h+='<div class="label">'+esc(t("audioLabel"))+'</div>'+chooser([t("on"),t("off")],st.audio?0:1,"setAudio");
    h+='<div class="note">'+esc(t("audionote"))+'</div>';return card(h);}
  if(k==="device"){
    h+=optRow(st.device==="",mark(st.device==="")+esc(t("auto")),"setDevice(-1)");
    st.seen.forEach(function(d,i){var sel=st.device===d;h+=optRow(sel,mark(sel)+esc(d),"setDevice("+i+")");});
    if(!st.seen.length)h+='<div class="note">'+esc(t("noSeen"))+'</div>';
    return card(h);}
  if(k==="recordings")return '<div id="recList"></div>';
  if(k==="recents")return card('<div id="recentsList" class="note">…</div>');
  if(k==="howto"){
    h+='<div class="sub">'+esc(t("howtoW"))+'</div>';
    h+='<div class="step">1.&nbsp; '+esc(t("w1"))+'</div><div class="step">2.&nbsp; '+esc(t("w2"))+'</div><div class="step">3.&nbsp; '+esc(t("w3"))+'</div>';
    h+='<div class="note">'+esc(t("wnote"))+'</div>';
    h+='<div class="sub" style="padding-top:16px">'+esc(t("howtoC"))+'</div>';
    h+='<div class="step">1.&nbsp; '+esc(t("c1"))+' '+driverLink()+'</div>';
    h+='<div class="step">2.&nbsp; '+esc(t("c2"))+'</div><div class="step">3.&nbsp; '+esc(t("c3"))+'</div><div class="step">4.&nbsp; '+esc(t("c4"))+'</div>';
    h+='<div class="note">'+esc(t("cnote"))+'</div>';
    return card(h);}
  return "";
}
function toggleExp(n){expanded=expanded===n?0:n;renderSettings();}
function setTheme(i){st.theme=["light","dark","system"][i];applyTheme();saveSettings();renderSettings();}
function setPal(k){st.palette=k;applyTheme();saveSettings();renderSettings();}
function setIcon(k){st.icon=k;setFavicon();saveSettings();renderSettings();}
function setLang(l){st.lang=l;applyTheme();saveSettings();renderSettings();renderHome();if(lastStatus)renderStatus(lastStatus);}
function setAudio(i){st.audio=i===0;saveSettings();renderSettings();}
function setDevice(i){st.device=i<0?"":st.seen[i];saveSettings("&device="+encodeURIComponent(st.device));renderSettings();}
function loadRecordings(){fetch("/api/recordings").then(function(r){return r.json()}).then(function(j){
  var el=q("recList");if(!el)return;
  if(!j.files||!j.files.length){el.innerHTML=card('<div class="note" style="padding:0">'+esc(t("norec"))+'</div>');return;}
  el.innerHTML=j.files.map(function(f){var n=encodeURIComponent(f.name);
    return '<div class="rec"><div class="n">'+esc(f.name)+'</div><div class="d">'+dateText(f.ms)+'&nbsp; · &nbsp;'+f.mb.toFixed(1)+' MB</div>'+
      '<div class="acts"><button onclick="recAct(\'open\',\''+n+'\')">'+esc(t("open"))+'</button>'+
      '<button onclick="recAct(\'reveal\',\''+n+'\')">'+esc(t("showInFolder"))+'</button></div></div>';}).join("")+
    '<div class="row" onclick="fetch(\'/api/openfolder\',{method:\'POST\'})"><div class="t">'+esc(t("openFolder"))+'</div><div class="c">›</div></div>';});}
function recAct(a,n){fetch("/api/recordings?"+a+"="+n,{method:"POST"});}
function loadRecents(){fetch("/api/history").then(function(r){return r.json()}).then(function(j){
  var el=q("recentsList");if(!el)return;
  if(!j.history||!j.history.length){el.textContent=t("norecents");return;}
  el.className="";
  el.innerHTML=j.history.map(function(e){
    return '<div class="ent"><b>'+esc(e.device||"?")+(e.kind==="cable"?" · "+esc(t("cable")):"")+'</b><div>'+dateText(e.start)+'&nbsp; · &nbsp;'+durText(e.dur)+'</div></div>';}).join("");});}

// init: read saved prefs
fetch("/api/status").then(function(r){return r.json()}).then(function(s){
  st.lang=s.lang||"tr";st.theme=s.theme||"dark";st.palette=s.palette||"blue";st.quality=(s.quality==null?2:s.quality);st.audio=!!s.audio;
  st.mode=s.mode==="wifi"?"wifi":"cable";st.icon=s.icon||"blue";
  st.vol=(s.vol==null?100:s.vol);st.muted=!!s.muted;st.follow=s.follow!==false;
  licInfo=s.license||{};licensed=!!licInfo.ok;
  applyTheme();show("home");refresh();
});
setInterval(refresh,1000);
setInterval(function(){if(running&&q("home").style.display!=="none")renderHome();},250);
if(window.matchMedia){var mq=window.matchMedia("(prefers-color-scheme: light)");if(mq.addEventListener)mq.addEventListener("change",function(){if(st.theme==="system")applyTheme();});}
</script>
</body></html>`
