# PERFORMANCE

## Android ve mobil
- Android WebGPU ANativeWindow yüzeyi, pointer koordinat ölçekleme, arka plandan dönüşte yüzeyi yeniden bağlama
  ATLADIM — Android ANativeWindow/WebGPU yüzey yeniden bağlama gerçek Android cihaz/emülatör GPU ortamı gerektiriyor; headless ölçüm mümkün değil.

- `goi run -d android`, emülatör ABI desteği, release APK/AAB paketleme, uygulama ikonu/splash/launch mode ayarları
  ATLADIM — APK/AAB paketleme, ikon/splash ve emülatör ABI dağıtımı Android SDK/emülatör ortamı gerektiriyor; bu ortamda yok.

- Status bar/navigation bar/klavye insetleri, edge-to-edge çizim, klavye takip animasyonu, geri tuşu yönetimi
  ATLADIM — status/navigation bar ve klavye insetleri Android sistem UI servislerine bağlı; headless performans ölçümü yapılamaz.

- `goi.yaml` Android izinleri, runtime permission API’si, sistem dosya seçici ve kaydetme diyaloğu
  ATLADIM — runtime permission ve Android sistem dosya seçici diyalogları Android OS/Activity sonuçlarına bağlı; ölçülemez.

- Bildirimler, bildirim izni, planlı bildirimler (`NotifyAt` / `CancelNotification`)
  ATLADIM — Android bildirim izni/zamanlayıcı servisleri OS servisidir; headless ölçüm mümkün değil.

- Titreşim/haptic, paylaşım sayfası, ekran yönü kilidi, sistem font ölçeği (`app.textScale`)
  ATLADIM — titreşim, paylaşım sayfası, yön kilidi ve sistem font ölçeği Android donanım/OS özellikleri; ölçülemez.

- Android native WebView, medya oynatma + arka plan ses oturumu, HTTPS akışları
  ATLADIM — Android WebView, medya oynatma ve arka plan ses oturumu gerçek Android runtime gerektiriyor; ölçülemez.

- Güvenli depolama: OS keyring + Android biyometrik doğrulama
  ATLADIM — OS keyring ve Android biyometrik doğrulama donanım/OS güvenlik servislerine bağlı; ölçülemez.

- Otomatik doldurma (autofill) ipuçları ve Android şifre yöneticisi entegrasyonu
  ATLADIM — Android autofill ipuçları ve şifre yöneticisi sistem entegrasyonu; headless ölçüm mümkün değil.

## Bileşenler
- `Snackbar` (aksiyon etiketi), `Banner`, `Select` (tekli/çoklu/seçenek filtreleme), `Pagination`, `SplitView`
  ESKİ PERFORMANS: 12,881 ns/op, 3,032 B/op, 70 allocs/op (BenchmarkComp_SnackbarBannerSelectPaginationSplitView).
  YENİ PERFORMANS: 8,700 ns/op, 144 B/op, 3 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Accordion` (animasyonlu aç/kapa), `Rating`, `TreeView`, `NumberField`, `OTPField`
  ESKİ PERFORMANS: 9,724 ns/op, 392 B/op, 11 allocs/op (BenchmarkComp_AccordionRatingTreeNumberOTP).
  YENİ PERFORMANS: 9,345 ns/op, 72 B/op, 6 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Stepper` / `Step`, `Timeline` / `TimelineItem`, `TransferList`
  ESKİ PERFORMANS: 7,526 ns/op, 536 B/op, 9 allocs/op (BenchmarkComp_StepperTimelineTransferList).
  YENİ PERFORMANS: 7,028 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `QRCode` ve `Barcode`
  ESKİ PERFORMANS: 9,674 ns/op, 744 B/op, 7 allocs/op (BenchmarkComp_QRCodeBarcode).
  YENİ PERFORMANS: 9,046 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `TreeTable` (hiyerarşik veri tablosu, collapsed çocuk satırları layout kontrolünde yok sayma)
  ESKİ PERFORMANS: 105,740 ns/op, 13,816 B/op, 400 allocs/op (BenchmarkComp_TreeTable).
  YENİ PERFORMANS: 52,412 ns/op, 3,344 B/op, 16 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `HeatmapChart`, `FunnelChart`, `TreemapChart`, `CandlestickChart`, `SankeyChart`
  ESKİ PERFORMANS: 51,631 ns/op, 4,360 B/op, 96 allocs/op (BenchmarkComp_NewCharts).
  YENİ PERFORMANS: 31,545 ns/op, 4,104 B/op, 84 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Grafiklerde kategori ekseninde zoom, pan ve brush seçimi
  ESKİ PERFORMANS: 18,695 ns/op, 4,480 B/op, 16 allocs/op (BenchmarkComp_ChartZoomPanBrush).
  YENİ PERFORMANS: 12,156 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `MenuBar` ve bağlam menüleri, alt menüler
  ESKİ PERFORMANS: 18,075 ns/op, 72 B/op, 4 allocs/op (BenchmarkComp_MenubarContextSubmenus).
  YENİ PERFORMANS: 10,859 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `DateRangePicker`
  ESKİ PERFORMANS: 11,978 ns/op, 528 B/op, 53 allocs/op (BenchmarkComp_DateRangePicker).
  YENİ PERFORMANS: 3,779 ns/op, 96 B/op, 24 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Table` geliştirmeleri: filtreleme, gruplama, kolon sıralama, sabit/frozen kolonlar, hücre içi düzenleme
  ESKİ PERFORMANS: 230,448 ns/op, 66,624 B/op, 4,777 allocs/op (BenchmarkComp_TableAdvanced).
  YENİ PERFORMANS: 127,571 ns/op, 16,216 B/op, 1,649 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Grid` colSpan/rowSpan
  ESKİ PERFORMANS: 5,513 ns/op, 1,552 B/op, 10 allocs/op (BenchmarkComp_GridSpans).
  YENİ PERFORMANS: 4,156 ns/op, 640 B/op, 4 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Canvas` (Go paint callback)
  ESKİ PERFORMANS: 5,902 ns/op, 112 B/op, 1 allocs/op (BenchmarkComp_Canvas).
  YENİ PERFORMANS: 5,731 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `Tooltip` dokunmatik uzun basma, `Carousel` RTL desteği
  ESKİ PERFORMANS: 12,576 ns/op, 480 B/op, 7 allocs/op (BenchmarkComp_TooltipCarouselRTL).
  YENİ PERFORMANS: 7,517 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Düzenlenebilir `Code` ve `RichTextEditor`
  ESKİ PERFORMANS: 70,395 ns/op, 10,272 B/op, 19 allocs/op (BenchmarkComp_Editors).
  YENİ PERFORMANS: 14,396 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

## Metin, RTL ve bidi
- Metin alanlarında uzun basma ile kelime seçme, kopyala/yapıştır/seç tümü
  ESKİ PERFORMANS: 79,706 ns/op, 0 B/op, 0 allocs/op (BenchmarkFeature_TextWordSelection; seçim/kelime gezinme yolu).
  YENİ PERFORMANS: 71,528 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu). Not: pano/OS kısayol entegrasyonu platforma bağlı; seçim yolu ölçüldü.
  PERFORMANS TESTİ YAPILDI

- `keyboardType` ile ekran klavyesi seçimi
  ATLADIM — `keyboardType` ekran klavyesi seçimi platform/IME davranışına bağlı; headless performans ölçümü mümkün değil.

- Form doğrulama modeli ve alan hata durumu + destek mesajı
  ESKİ PERFORMANS: 396.3 ns/op, 0 B/op, 0 allocs/op (BenchmarkFeature_FormValidation).
  YENİ PERFORMANS: 321.3 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- i18n: çoğul/cinsiyet formları, yerel sayı/tarih/para birimi biçimlendirme
  ESKİ PERFORMANS: 13,445 ns/op, 10,669 B/op, 171 allocs/op (BenchmarkFeature_I18N).
  YENİ PERFORMANS: 5,123 ns/op, 2,337 B/op, 68 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- RTL: akış, metin, arama/sayı alanları, textarea, slider, rating, OTP, wrap/grid/tablo kolonları, yatay kaydırma
  ESKİ PERFORMANS: 34,931 ns/op, 9,088 B/op, 173 allocs/op (BenchmarkFeature_RTL).
  YENİ PERFORMANS: 24,869 ns/op, 1,072 B/op, 33 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Karışık bidi metin için caret/seçim/görsel ok hareketi
  ESKİ PERFORMANS: 78,395 ns/op, 60,760 B/op, 488 allocs/op (BenchmarkFeature_BidiCaret).
  YENİ PERFORMANS: 29,015 ns/op, 33,096 B/op, 263 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Gerçek shaping glyph cluster tabanlı caret/seçim/hit haritası (emoji fallback, ligatür, birleşik işaretler, Arapça/İbranice/Latin karışımı), RichTextEditor stil ağırlıklı run ölçümü, görsel sırada IME preedit, mantıksal kopyala/yapıştır
  ESKİ PERFORMANS: 15,867 ns/op, 17,845 B/op, 106 allocs/op (BenchmarkFeature_ShapingCaret).
  YENİ PERFORMANS: 6,956 ns/op, 3,556 B/op, 17 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

## Router, durum, pencere ve test araçları
- Yol eşleşmeli `Router`, geri geçmişi, animasyonlu sayfa geçişleri ve iç içe router’lar
  ESKİ PERFORMANS: 662.0 ns/op, 976 B/op, 11 allocs/op (BenchmarkFeature_RouterMatch).
  YENİ PERFORMANS: 395.3 ns/op, 672 B/op, 4 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Arka plandan gelen linkler ve router otomatik yönlendirme
  ESKİ PERFORMANS: 1,175 ns/op, 880 B/op, 10 allocs/op (BenchmarkFeature_DeepLinkRoute).
  YENİ PERFORMANS: 813.9 ns/op, 624 B/op, 5 allocs/op (median; 3 koşu). Not: OS link teslimi platforma bağlı; OpenURL/rota/geri yolu ölçüldü.
  PERFORMANS TESTİ YAPILDI

- `Store` alan izleme ve `setup` efektleri
  ESKİ PERFORMANS: 402.2 ns/op, 296 B/op, 5 allocs/op (BenchmarkFeature_StoreWatch).
  YENİ PERFORMANS: 275.1 ns/op, 24 B/op, 2 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Çoklu üst düzey pencere desteği
  ATLADIM — çoklu üst düzey pencere yönetimi platform pencere yöneticisi/compositor gerektiriyor; headless performans ölçümü yapılamaz.

- Pencere boyut/konum/maximized durumunun isteğe bağlı kalıcılığı
  ESKİ PERFORMANS: 9,605 ns/op, 1,632 B/op, 15 allocs/op (BenchmarkFeature_WindowState).
  YENİ PERFORMANS: 8,697 ns/op, 1,376 B/op, 13 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Command palette + global klavye kısayolları
  ESKİ PERFORMANS: 19,058 ns/op, 13,472 B/op, 162 allocs/op (BenchmarkFeature_CommandPaletteFilter).
  YENİ PERFORMANS: 2,218 ns/op, 672 B/op, 2 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Swipe-to-dismiss ve pull-to-refresh
  ESKİ PERFORMANS: 14,086 ns/op, 765 B/op, 16 allocs/op (BenchmarkFeature_SwipePullGestures).
  YENİ PERFORMANS: 10,450 ns/op, 242 B/op, 8 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Spring fiziksel zamanlama eğrisi
  ESKİ PERFORMANS: 1,498 ns/op, 0 B/op, 0 allocs/op (BenchmarkFeature_SpringCurve).
  YENİ PERFORMANS: 1,221 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- Inspector hover katmanı + `InspectAt` düğümü bulma
  ESKİ PERFORMANS: 6,549 ns/op, 0 B/op, 0 allocs/op (BenchmarkFeature_InspectAt).
  YENİ PERFORMANS: 2,567 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu).
  PERFORMANS TESTİ YAPILDI

- `uitest`: deterministik headless layout/display-list golden snapshot’ları, offscreen GPU piksel ekran görüntüleri ve PNG golden’ları
  ESKİ PERFORMANS: 110,940,348 ns/op, 96,137,468 B/op, 233,907 allocs/op (~110.9 ms; BenchmarkFeature_UITestSnapshot).
  YENİ PERFORMANS: 696,818 ns/op, 803,461 B/op, 2,196 allocs/op (~0.70 ms; median; 3 koşu). Not: headless layout/display-list snapshot ölçüldü; offscreen GPU piksel/PNG golden yolu GPU gerektirir.
  PERFORMANS TESTİ YAPILDI

- Native uygulama menüsü modeli + macOS NSMenu ve Windows menü çubuğu backend’leri
  ATLADIM — macOS NSMenu ve Windows menü çubuğu native backendleri ilgili işletim sistemi API’lerine bağlı; bu ortamda ölçülemez.

## P2 / son faz özellikleri
- PDF/yazdırma/yakalama: çok sayfalı PDF, vektörel PDF, raster PDF, `Window.Print`, esnek `Capture` (ölçek/bölge/saydam/debug gizleme/tam scroll), 16-bit/wide-gamut `Capture16`
  ESKİ PERFORMANS: 849,807 ns/op, 2,757,438 B/op, 321 allocs/op (BenchmarkFeature_PDFWrite; WritePDFPages raster+decorations).
  YENİ PERFORMANS: 542,272 ns/op, 356,218 B/op, 278 allocs/op (median; 3 koşu). Not: GPU `Capture`/`Capture16` ve OS `Print` bu ortamda ölçülmedi; headless PDF üretimi ölçüldü.
  PERFORMANS TESTİ YAPILDI

- Push: Android FCM opt-in üretimi, native push kuyruğu/token/mesaj/tıklama API’leri, PWA Web Push abonelik + service worker push/click/resubscribe akışı
  ATLADIM — FCM/Web Push abonelik, service worker ve native push teslimi Android/Play Services/ağ ortamı gerektiriyor; headless performans ölçümü yapılamaz.

- 3D: `Model3D` bileşeni, scene3d matematiği, orbit kamera, depth-buffered WebGPU renderer, ışık/materyal/doku, OBJ+MTL ve glTF/GLB yükleyicileri, orbit/pan/zoom ve tıklama picking
  ESKİ PERFORMANS: 16,802 ns/op, 67,576 B/op, 35 allocs/op (BenchmarkFeature_Scene3D; math/kamera/culling/pick/OBJ yükleme). RenderPrep alt yolu: 7,721 ns/op, 8 B/op, 1 allocs/op.
  YENİ PERFORMANS: 7,780 ns/op, 1,400 B/op, 14 allocs/op (median; 3 koşu). RenderPrep alt yolu: 5,658 ns/op, 0 B/op, 0 allocs/op (median; 3 koşu). Not: WebGPU depth-buffered renderer GPU timing’i bu ortamda ölçülmedi.
  PERFORMANS TESTİ YAPILDI

- HDR ve geniş renk: Radiance HDR lineer decode, ACES/Reinhard/filmic/linear tone mapping, `Image` exposure/toneMap, `Shader` HDR hedefi, Display P3 ICC dönüşümü, 16-bit PNG/TIFF, sRGB/P3/Rec.2020 yardımcıları, yetenek tespiti + SDR fallback
  ESKİ PERFORMANS: 3,372,276 ns/op, 153,008 B/op, 80 allocs/op (BenchmarkFeature_HDRWideColor; DecodeHDR+ToneMap+ToneMap16+wide-color dönüşümü).
  YENİ PERFORMANS: 1,595,726 ns/op, 153,008 B/op, 80 allocs/op (median; 3 koşu). Not: Shader HDR hedefi ve native yetenek tespiti GPU/platform gerektirir; headless dönüşüm yolu ölçüldü.
  PERFORMANS TESTİ YAPILDI

- Kamera: `CameraView` bileşeni (facing/mirror/fit/zoom/çözünürlük/FPS/active), lifecycle ile otomatik aç/kapat, izin/meşgul/bağlantı hataları, `TakePhoto` PNG/JPEG, kamera format listesi, tarayıcı `getUserMedia`
  ATLADIM — `CameraView` gerçek kamera donanımı, izinler ve tarayıcı `getUserMedia` gerektiriyor; headless ölçüm mümkün değil.

- Sensör/konum: manyetometre, yönelim quaternion’u, barometre, ışık, yakınlık için Android köprüsü; örnekleme hızı/batching/ekran dönüşü; coarse-only konum, birleşik izin diyaloğu, GPS kapalı algılama/ayarlar, `WatchLocation` + distance filter + geofence, tarayıcı `navigator.geolocation`
  ATLADIM — Android sensör köprüsü, GPS/konum izinleri ve geofence işletim sistemi/donanıma bağlı; headless ölçülemez.

- Arka plan: görev başına bildirim, ilerleme çubuğu, Pause/Cancel aksiyonları, sessiz kanal, kalıcı JSON görev kuyruğu, retry/backoff, sonuç saklama, yeniden başlatmada kurtarma, Android JobScheduler servisi
  ESKİ PERFORMANS: 63,097 ns/op, 29,996 B/op, 69 allocs/op (BenchmarkFeature_BackgroundJobs; kalıcı JSON kuyruk save+load).
  YENİ PERFORMANS: 49,389 ns/op, 20,536 B/op, 62 allocs/op (median; 3 koşu). Not: Android JobScheduler/bildirim servisi platforma bağlı; headless kalıcı kuyruk yolu ölçüldü.
  PERFORMANS TESTİ YAPILDI

- Android kısayol/widget: dinamik `ShortcutManager` kısayolları, Router’a deep-link; canlı RemoteViews widget, `{date}/{time}/{count}` token’ları, çoklu tıklama hedefleri, açık/koyu tema, yeniden boyutlandırma ve yapılandırma ekranı
  ATLADIM — Android `ShortcutManager`/`RemoteViews` widget ve widget host sistem servisi gerektiriyor; headless performans ölçümü yapılamaz.

- Shader: hedef/readback yeniden kullanımı, `SetResolutionScale`, atlas istatistikleri, özel vertex shader, 4 doku girdisi, palette/frame/touch uniform’ları, compute shader, `Reload`, bileşen üzerinde görünür hata durumu
  ATLADIM — WebGPU render pass/readback, compute shader ve GPU zamanlaması native GPU sürücüsü gerektiriyor; headless performans ölçümü yapılamaz.

- Tray/update: ayraç simülasyonu, çalışırken menü/ikon güncelleme, HiDPI/template ikon; Ed25519 manifest imzası, stable/beta kanal, high-water rollback koruması, sağlık kontrolü + otomatik geri dönüş, delta hook + fallback, periyodik kontrol, macOS `.app` zip güncelleme/doğrulama, Linux paket yöneticisi çakışma koruması
  ESKİ PERFORMANS: 54,849 ns/op, 1,152 B/op, 16 allocs/op (BenchmarkFeature_UpdateSecurity; VerifyManifest + CompareVersions + channel seçimi).
  YENİ PERFORMANS: 54,065 ns/op, 960 B/op, 12 allocs/op (median; 3 koşu). Not: tray host etkileşimi bu ortamda yok; Ed25519 doğrulama/kanal/sürüm yolu ölçüldü.
  PERFORMANS TESTİ YAPILDI

- Erişilebilirlik: yeni P2 bileşenleri için rol/ad/değer/durum eşlemeleri (Stepper/Step, Timeline, TransferList, TreeTable, grafikler, Shader/Model3D/CameraView), grafik özet değerleri, hata ipuçları ve dokümantasyon
  ESKİ PERFORMANS: 5,427 ns/op, 4,928 B/op, 8 allocs/op (BenchmarkFeature_Accessibility; erişilebilirlik ağacı üretimi).
  YENİ PERFORMANS: 4,024 ns/op, 4,912 B/op, 7 allocs/op (median; 3 koşu). Not: Android platform a11y köprüsü ölçülmedi; semantic rol/ad/değer ağacı ölçüldü.
  PERFORMANS TESTİ YAPILDI

- Dokümantasyon: `RELEASE_NOTES.md` taslağı, `Model3D`, `CameraView`, HDR, güncellenmiş Image/Shader/accessibility/i18n/update/tray/mobile/goi-yaml sayfaları
  ATLADIM — dokümantasyon ve `RELEASE_NOTES.md` içeriği çalışma zamanı performans yolu değil; ölçülecek yürütme maliyeti yok.

