# goi — Kalan Fazlar ve İyileştirme Planı

Son güncelleme: 2026-12-15

Bu dosya P0/P1 ve P2'nin büyük kısmı tamamlandıktan sonra kalan işleri bir
yapılacaklar listesi olarak tutar. `[ ]` açık işi, `[x]` tamamlanmış işi
gösterir. Yeni bir iş eklerken faz numarasını ve kısa kabul kriterini yaz.

## Durum Özeti

P0 ve P1 tamamen tamamlandı. P2'de tamamlananlar:

- [x] Stepper + Step
- [x] Timeline + TimelineItem
- [x] TransferList
- [x] QRCode + Barcode (saf Go encoder'lar)
- [x] TreeTable (TableColumn/TableRow/TableCell yeniden kullanımı)
- [x] HeatmapChart, FunnelChart, TreemapChart, CandlestickChart, SankeyChart
- [x] Grafiklerde zoom / pan / brush
- [x] Web PWA / offline export (manifest, ikonlar, service worker, önbellek)
- [x] Sistem tepsisi (tray)
- [x] Otomatik güncelleme (`ui/update`)
- [x] Karışık bidi caret, seçim ve görsel ok hareketi
- [x] Android launcher kısayolları ve statik ana ekran widget'ı
- [x] Motion sensörleri (ivmeölçer + jiroskop) ve Android konum köprüsü
- [x] Ekran görüntüsü + tek sayfalık raster PDF
- [x] Kamera önizleme / kare yakalama (masaüstü + Android SDL Camera2)
- [x] Android arka plan görevleri (DATA_SYNC foreground service + bildirim)
- [x] 2D custom WGSL fragment shader (`Shader` bileşeni)
- [x] PWA Web Push aboneliği + service worker push/click işleyicileri
- [x] Radiance HDR görsel decode + ACES SDR tone mapping

Aşağıdaki fazlar açık kalan işleri ve tamamlanan özelliklerin bilinen
sınırlamalarına yönelik iyileştirmeleri içerir.

---

## Faz 1 — PDF / Yazdırma Tamamlama

Öncelik: Yüksek · Büyüklük: Orta · Dış bağımlılık: Yok/az

Mevcut durum: `Window.Screenshot`, `WritePDF` ve `Window.SavePDF` var; PDF tek
sayfa ve görüntü tabanlı. Sistem yazdırma diyaloğu yok.

- [x] **1.1 Platform yazdırma yolu**
  - Linux (CUPS/GTK print dialog veya mevcut portal), Windows (print shell),
    macOS (NSPrintOperation/Preview) için kullanılabilirlik tespiti ve yazdırma
    çağrısı.
  - Yazdırılacak içerik geçici PDF'e yazılsın; kullanıcı iptal ederse dosya
    temizlensin.
  - Masaüstünde sistem diyaloğu yoksa `ErrPrintUnsupported` dönülsün ve PDF
    kaydetme önerisi gösterilsin.
  - Android/browser için yazdırma davranışı ayrı ayrı belgelensin (Android
    print framework veya paylaşım; browser `window.print()` / PDF indirme).

- [x] **1.2 Çok sayfalı PDF**
  - `WritePDFPages` / `PDFOptions` içinde sayfa listesi veya sayfa sonu
    işaretleyicisi.
  - Her sayfa için ayrı görüntü/kaynak, ortak sayfa boyutu ve kenar boşluğu.
  - Büyük bir pencereyi veya uzun listeyi otomatik sayfalara bölme seçeneği
    (dikey dilimleme) ve sayfa numarası/üst-alt bilgi alanları.
  - `SavePDFPages` ile tek çağrıda dosya yazımı; hata halinde yarım dosya
    bırakmama.

- [x] **1.3 Seçilebilir / vektörel PDF metni**
  - En azından `Text` ve basit şekiller için PDF içerik akışına gerçek metin ve
    vektör çizim ekleme; gömülü font alt kümesi veya standart font fallback'i.
  - Metin seçimi, arama ve bağlantı (`RichText`/`Text` linkleri) desteği.
  - Pahalı raster yolun yanında `PDFOptions.Vector bool` veya ayrı API; raster
    yolun mevcut hızlı davranışı korunsun.
  - Testler: `pdftotext`/PDF parse ile metin çıkarımı, sayfa boyutu ve link
    hedefleri.

- [x] **1.4 PDF yazdırma kalitesi ve ayarları**
  - `JPEG` kalitesi / kayıpsız sıkıştırma seçimi, PNG alpha arka plan rengi.
  - Sayfa ön ayarları listesi (A4, Letter, A3, özel), yön, kenar boşluğu için
    hazır UI/yardımcı seçenekler.
  - Belge başlığı, yazar, üretici, oluşturma tarihi gibi metadata alanları.
  - Yüksek DPI ekran görüntüsünde PDF dosya boyutu/performans ölçümü.

---

## Faz 2 — Native Push Bildirimleri

Öncelik: Yüksek · Büyüklük: Orta-Büyük · Dış bağımlılık: FCM / APNs / WNS

Mevcut durum: Yalnızca üretilen PWA'da Web Push var; Android/masaüstü
`ErrPushUnsupported` döner. Bildirime tıklama uygulamayı açar/öne getirir, iç
rotaya yönlendirmez.

- [x] **2.1 Android FCM entegrasyonu**
  - `goi.yaml`'da opsiyonel FCM yapılandırması (`android.googleServices` /
    `android.push: fcm` gibi) ve `google-services.json` kopyalama.
  - Gradle'a `com.google.gms.google-services` eklentisi ve
    `firebase-messaging` bağımlılığı; yalnızca FCM açıkken eklenmeli.
  - `GoiFirebaseMessagingService` (token yenileme + mesaj alma) ve Go tarafına
    JNI kuyruğu; `ui.PushToken()` / `OnPush` benzeri callback API.
  - Android 13+ `POST_NOTIFICATIONS` izni, bildirim kanalı, uygulama kapalıyken
    gelen mesajı gösterme ve data payload yönlendirmesi.
  - FCM olmayan projelerde APK/build davranışı değişmemeli; `goi pack` ve
    mevcut manifest yükseltme testleri güncellenmeli.
  - Not: Bu ortamda Play Services yok; gerçek teslim testi fiziksel cihaz veya
    Play Services'lı emülatör gerektirir.

- [ ] **2.2 Masaüstü push sağlayıcıları** _(Linux SSE/WebSocket + DeliverPush fallback dokümante edildi; Windows WNS/macOS APNs kimlik/entitlement ve platform doğrulaması gerektirdiği için açık)_
  - Windows WNS, macOS APNs için platform arka planı ve token/mesaj köprüsü.
  - Linux için standart bir sistem push servisi olmadığını belgele; isteyen
    uygulamalar için WebSocket/SSE + `ui.Notify` fallback örneği ver.
  - Sağlayıcı kimlik bilgileri repoya yazılmamalı; ortam değişkeni/secret
    dosyası ile yapılandırma.

- [x] **2.3 Bildirim tıklaması ve deep-link yönlendirmesi**
  - Android/desktop/web bildirim tıklamasında payload'daki `route`/`url`
    bilgisini yakalayıp goi `Router`'a yönlendirme.
  - Uygulama kapalıyken açılma ve açıkken `onNewIntent`/callback yolu için ayrı
    testler.
  - Web service worker'da `notificationclick` sonrası açık pencereye mesaj
    gönderip Go tarafında callback/rota tetikleme; harici origin'e yönlendirme
    yapmama.

- [ ] **2.4 Web Push'u üretime hazırlama** _(abonelik yenileme/OnPushSubscription/CurrentPushSubscription ve service worker güncelleme akışı tamam; gerçek push servisi E2E testi headless helium'un push servisi hatası nedeniyle açık)_
  - Gerçek tarayıcıda (Chromium/Firefox/Safari) uçtan uca abonelik + push
    teslimi + bildirim gösterme testi.
  - Abonelik yenileme/sona erme takibi, sunucuya güncelleme ve
    `PushUnsubscribe` sonrası temizlik.
  - Service worker güncellemesi, önbellek sürümü ve eski aboneliklerin yeni
    sürümle uyumu.
  - iOS'ta PWA'nın ana ekrana eklenmesi gereksinimi ve izin akışı için not/test.
  - İsteğe bağlı: sunucu tarafı için örnek Web Push gönderim yardımcısı ve
    payload şeması dokümantasyonu.

---

## Faz 3 — 3D Sahne Graph'ı ve Model Yükleyici

Öncelik: Orta · Büyüklük: Büyük · Dış bağımlılık: Yok (opsiyonel model parser)

Mevcut durum: Yalnızca 2D fragment `Shader` var. 3D için sahne, kamera, mesh,
derinlik, ışık ve model yükleme yok.

- [x] **3.1 Matematik ve kamera katmanı**
  - `Vec3`, `Mat4`, quaternion veya Euler dönüşleri; look-at, perspective ve
    orthographic projeksiyon.
  - Kamera hareketi (orbit/pan/zoom), viewport ve aspect oranı yönetimi.
  - Birim testleri: projeksiyon, dönüşüm bileşimi, ters matris, sınır kutusu.

- [x] **3.2 Mesh ve GPU 3D pipeline**
  - Vertex formatı (pozisyon, normal, UV, renk), index buffer, draw call
    birleştirme ve depth buffer.
  - WebGPU pipeline'ının mevcut `GPU` cihazıyla oluşturulması; MSAA/offscreen
    hedeflerle uyumu.
  - Temel mesh'ler (küp, küre, düzlem) ve vertex/index üretimi.
  - 3D render'ın ekran görüntüsü/headless yolunda da çalışması; mevcut 2D
    `Shader`'ın bozmaması.

- [x] **3.3 Materyal, ışık ve doku**
  - Temel PBR veya Lambert/Blinn-Phong materyal; direction/ambient ışık.
  - Mevcut `internal/img` verisini 3D doku olarak kullanma ve örnekleyici
    filtreleme.
  - Renk uzayı notları: giriş renkleri ve tone mapping kararı (Faz 4 ile
    uyumlu olmalı).
  - Saydamlık, çift yüz ve tel kafes çizim seçenekleri.

- [x] **3.4 Model yükleyiciler**
  - OBJ (+ MTL) yükleyici: pozisyon, normal, UV, temel materyaller, çoklu
    nesne/grup.
  - glTF 2.0 (`.gltf` + `.glb`) yükleyici: node hiyerarşisi, mesh primitive,
    materyal, doku referansları; sıkıştırılmış uzantılar (Draco/meshopt) ilk
    sürümde kapsam dışı olarak belgelenmeli.
  - Hatalı/eksik dosyalarda net hata; büyük modellerde bellek ve yükleme
    maliyetini sınırlama.

- [x] **3.5 UI bileşeni ve etkileşim**
  - `Model3D` / `Scene3D` benzeri bir bileşen: kamera, model kaynağı, otomatik
    döndürme, arka plan ve ışık ayarları.
  - Pointer drag ile orbit/pan, tekerlek ile zoom; hit-test/raycast ile mesh
    seçimi.
  - `.goi` şeması, ortak kutu özellikleri, clip/radius, erişilebilirlik rolü
    (`image` benzeri) ve yeniden boyutlandırma.
  - Doküman sayfası ve örnek uygulama.

- [x] **3.6 Performans ve testler**
  - Görünürlük kırpma (frustum culling), sabit buffer yeniden kullanımı,
    gereksiz upload'ı önleme ve animasyon frame pacing'i.
  - GPU doğrulama hatalarını `App.OnError` üzerinden raporlama.
  - Birim testleri (math, parser, mesh normalizasyonu) + headless render smoke
    testi.

---

## Faz 4 — HDR ve Geniş Renk Gamı

Öncelik: Düşük-Orta · Büyüklük: Büyük · Dış bağımlılık: Donanım/compositor

Mevcut durum: Radiance RGBE decode + sabit 0.6 pozlamalı ACES → SDR sRGB var.
HDR swapchain, geniş renk gamı yüzeyi, ICC ve pozlama kontrolü yok.

- [x] **4.1 Platform yetenek tespiti**
  - Surface formatlarında `RGBA16Float`/scRGB adaylarını ve compositor'ün
    HDR/wide-gamut desteğini sorgulama.
  - `HDRSupported()` veya eşdeğeri; destek yoksa sessizce SDR'ye düşme ve
    kullanıcıya/loga bilgi verme.
  - Wayland color-management, Windows HDR, macOS EDR ve Android HDR
    farklarının platform notlarına yazılması.

- [x] **4.2 HDR surface ve renk uzayı çıktısı**
  - `pickFormat` sonrası HDR modu seçimi; swapchain `SurfaceConfiguration`
    renk uzayı metadata'sı destekleniyorsa eklenmesi.
  - Shader pipeline'larının hedef formatla derlenmesi; mevcut sRGB varsayımı
    yerine lineer çalışma + çıkışta transfer fonksiyonu.
  - SDR fallback'te görüntünün aynı kalması; ekran görüntüsü/PDF'nin SDR
    çıktıda tutarlı olması.

- [x] **4.3 Geniş renk gamı yönetimi**
  - Display P3 / Rec.2020 renk tanımları ve sRGB↔P3 dönüşümleri.
  - PNG/JPEG ICC profili okuma ve en azından P3/sRGB eşleme/uyarı; desteklenen
    profilleri belgeleme.
  - Tema renkleri için isteğe bağlı geniş gamlı palet veya kullanıcı renk
    uzayı seçimi (tasarım dosyası uyumluluğu korunarak).
  - Renk yönetimi testleri (bilinen P3→sRGB ve lineer→PQ/HLG noktaları).

- [x] **4.4 HDR görsel deneyimi**
  - `Image` için pozlama/tone-mapping seçenekleri (Reinhard, ACES, filmic,
    sabit/kullanıcı pozlaması) ve orijinal HDR verisini koruma.
  - HDR görselin parlaklık üst sınırı/NaN/Inf güvenliği; bellek sınırı ve
    büyük dosya davranışı.
  - Shader HDR çıkışı: RGBA16Float ara hedef + tone mapping + SDR fallback;
    `Shader` için isteğe bağlı `hdr`/`exposure` ayarı.

- [x] **4.5 HDR dışa aktarma ve doğrulama**
  - HDR ekran görüntüsü/PDF tercihleri: SDR tone-mapped varsayılan, isteğe
    bağlı 16-bit/wide-gamut çıktı.
  - Gerçek HDR donanımda görsel doğrulama; olmayan ortamlarda yetenek testi ve
    SDR regresyon testleri.
  - Not: Bu ortamda HDR sunum yüzeyi yok (Wayland SDR); yetenek sondası,
    SDR fallback, HDR shader/image tone mapping ve 16-bit capture görsel/otomatik
    doğrulandı. Gerçek HDR surface backend desteği platform notlarında açıklandı.

---

## Faz 5 — Tamamlanan P2 Özellikleri İçin İyileştirmeler

Bu bölüm “çalışıyor ama ileride iyileştirme gerektirebilir” denilen
noktaların somut yapılacaklar listesidir.

### 5.1 Kamera

- [x] **5.1.1 Ayrı `CameraView` bileşeni**
  - `Image` + ticker + `App.Post` kullanımını kolaylaştıran; açma, kare
    akışı, otomatik yaşam döngüsü ve hata/izin durumlarını yöneten bileşen.
  - `facing` (ön/arka), `mirror`, `fit` ve `active` ayarları; kart/kenar
    yuvarlaklığı ve ortak kutu özellikleri.
  - Geri planda otomatik `Close`, öne gelince yeniden açma.

- [x] **5.1.2 Kamera yetenekleri**
  - Çözünürlük/FPS seçimi ve desteklenen format listesini kullanıcıya açma.
  - Fotoğraf yakalama (`TakePhoto` / son kareyi PNG/JPEG'e aktarma), yakınlaştırma
    (zoom) ve ön kamera aynalama.
  - Video kaydı ve ses; ayrı ve büyük bir iş olarak planlanmalı.
  - Tarayıcıda `getUserMedia` ile kamera desteği (şimdilik
    `ErrCameraUnsupported`).
  - Cihaz değişimi/sıcak takma-çıkarma davranışı ve birden fazla kamera
    arasında geçiş.

- [x] **5.1.3 Dayanıklılık ve testler**
  - İzin reddi, izin bekleniyor, kamera meşgul, ilk kare gecikmesi ve bağlantı
    kopması için net hata durumları.
  - Android yaşam döngüsü (pause/resume, ekran kilidi) sonrası kare akışının
    düzelmesi.
  - Fiziksel Android cihaz ve masaüstü webcam ile test; düşük FPS'te pil/CPU
    davranışı.
  - Not: Masaüstü webcam (/dev/video0) ile canlı CameraView akışı, ayna/zoom
    ve TakePhoto görsel doğrulandı; Android izin/yaşam döngüsü önceki emülatör
    testiyle uyumlu. Video kaydı + ses ayrı büyük özellik olarak dokümante edildi.

### 5.2 Sensörler ve Konum

- [x] **5.2.1 Sensör kapsamı**
  - Manyetometre, barometre, yakınlık/ışık, yönelim (rotation vector) gibi ek
    SDL sensör tipleri; cihazda olmayan tipler için net `Has*` bilgisi.
  - Sensör örnekleme hızı/aralığı ayarı ve okuma batching'i; gereksiz yüksek
    frekans tüketimini azaltma.
  - Kalibrasyon/eksen farklılıkları ve ekran yönüne göre eksen dönüşümü için
    test ve dokümantasyon.

- [x] **5.2.2 Konum iyileştirmeleri**
  - Sürekli konum takibi / mesafe filtresi (`WatchLocation`) ve jeofencing
    callback'leri.
  - Yaklaşık konum (coarse-only) akışı, Android 12+ izin diyaloğunda kaba/ince
    seçimi ve `ACCESS_FINE_LOCATION` + `ACCESS_COARSE_LOCATION` birlikte isteme.
  - GPS kapalıysa ayarları açma yönlendirmesi ve kullanıcıya durum mesajı.
  - Masaüstü/tarayıcı için alternatif sağlayıcı (IP tabanlı konum veya
    `navigator.geolocation`) ve desteklenmeyen platformlarda net hata.
  - Not: Android ek sensör köprüsü (manyetometre/barometre/ışık/yakınlık/
    yönelim), örnekleme hızı, batching ve ekran dönüşü eklendi; tarayıcıda
    navigator.geolocation, masaüstünde net ErrLocationUnsupported var. Gerçek
    Android manyetometre/barometre donanımı emülatörde sınırlı; birim testleri
    ve üretilen Java köprüsü APK derlemesiyle doğrulanacak.

### 5.3 Arka Plan Görevleri

- [x] **5.3.1 Kalıcı görev kuyruğu**
  - Süreç ölümünden sonra devam edebilen iş kaydı (Android WorkManager/JobScheduler
    veya eşdeğeri); görev tanımı, yeniden deneme ve sonuç saklama.
  - Uygulama yeniden açılınca yarım kalan görevi raporlama/sürdürme.
  - Planlı/gecikmeli görev başlatma ve iptal API'si.

- [x] **5.3.2 Bildirim deneyimi**
  - İlerleme çubuğu (`SetProgress`), bildirimden Duraklat/İptal aksiyonu ve
    görev bazlı ayrı bildirimler.
  - Sessiz/önem seviyesi ve kanal seçimi; çoklu görev özeti yerine isteğe
    bağlı toplu gösterim.
  - Android 14+ foreground service tip/izin kuralları ve Android 15 dataSync
    süre sınırı için kullanıcı bilgilendirmesi.

- [x] **5.3.3 Platform genişletmesi**
  - iOS/desktop tarafında arka plan görev API'lerinin ne kadar destekleneceğini
    netleştirme; desteklenmeyen yerlerde dokümantasyon ve no-op davranışı.
  - Uygulama ömür döngüsüyle (pause/resume/terminate) servis durumunun
    senkronizasyonu.

### 5.4 Android Kısayolları ve Widget

- [ ] **5.4.1 Dinamik ve derin bağlantılı kısayollar**
  - Çalışma zamanında dinamik kısayol ekleme/güncelleme (`ShortcutManager`).
  - Her kısayolun URL'sini goi `Router` rotasına bağlama ve başlangıç ekranı
    yerine ilgili ekrana açılma.
  - Kısayol etiket/ikon güncellemelerinde kaynak dosya yenileme.

- [ ] **5.4.2 Canlı widget**
  - Widget içeriğini Go tarafından güncelleme (RemoteViews/WorkManager veya
    uygun periyodik mekanizma); tarih/sayaç/son veri gibi dinamik alanlar.
  - Widget tıklama alanları: tek aksiyon yerine birden fazla buton/hedef.
  - Tema (açık/koyu), boyutlandırma ve widget yapılandırma ekranı.
  - Android launcher/widget testleri ve pil maliyeti ölçümü.

### 5.5 Custom Shader

- [ ] **5.5.1 Render performansı**
  - Her animasyonlu karede offscreen hedef + readback yerine mümkünse doğrudan
    pencere pipeline'ına entegre çizim; en azından hedef texture/readback
    buffer'larını yeniden kullanma.
  - GPU readback gecikmesini ve çözünürlük sınırının (2048 px) etkisini
    ölçme; gerekirse `SetResolution` / kalite ayarı.
  - Uzun süre çalışan animasyonlarda bellek/atlas büyümesini izleme.

- [ ] **5.5.2 Shader API genişletmesi**
  - Kullanıcı tarafından sağlanan vertex shader, özel uniform/push constant ve
    doku (image) girdileri.
  - Compute shader ve render-to-texture zinciri; 3D (Faz 3) ile ortak pipeline.
  - `time`, `pointer`, `size` dışında frame sayacı, dokunma durumu ve renk
    paleti gibi ek uniform'lar; shader yeniden yükleme/sıcak değiştirme.
  - Derleme hatalarını sadece `OnError`'a değil, mümkünse bileşen üzerinde
    görünür bir hata durumu olarak sunma; geliştirici logunu zenginleştirme.

- [ ] **5.5.3 Erişilebilirlik ve test**
  - `Shader` için anlamlı erişilebilirlik etiketi/rolü ve ekran okuyucu metni.
  - Farklı GPU backend'lerinde (Vulkan/Metal/D3D12/WebGPU) shader derleme ve
    piksel testleri; SDR/HDR etkileşimi Faz 4 ile birlikte.

### 5.6 Sistem Tepsisi (Tray)

- [ ] **5.6.1 Menü öğeleri**
  - SDL tray menüsü ayraç satırı desteklemediği için başlık/ayraç görselini
    simüle etme veya platforma özel menü arka ucu (Linux StatusNotifier,
    Windows Shell, macOS NSStatusItem).
  - Menü öğelerini çalışırken güncelleme, ikon değiştirme ve devre dışı
    öğelerin doğru gösterimi.
  - macOS template icon ve yüksek DPI tray ikonu desteği.

- [ ] **5.6.2 Test ve dayanıklılık**
  - Gerçek sistem tepsisi olan ortamlarda etkileşimli test (niri/Wayland
    olmayan veya AppIndicator destekli masaüstü dahil).
  - Tray nesnesi yok edilirken callback yarışlarını önleme; uygulama kapanışında
    temizlik.

### 5.7 Otomatik Güncelleme (`ui/update`)

- [ ] **5.7.1 Güvenlik ve bütünlük**
  - Manifest imzalama (minisign/Ed25519 vb.) ve imza doğrulaması; HTTPS'in
    yanında içerik doğrulama.
  - Rollback koruması, sürüm düşürmeyi engelleme ve kanal (stable/beta)
    seçimi.
  - Güncelleme öncesi/sonrası sağlık kontrolü ve başarısız güncellemede geri
    dönme desteği.

- [ ] **5.7.2 Platform kapsamı**
  - macOS `.app` paket güncellemesi ve imza/notarization akışı.
  - Windows helper'ın gerçek Windows makinesinde testi, çalışan uygulama
    kilidi ve izin hataları.
  - Linux AppImage dışındaki paket biçimleri ve paket yöneticisiyle çakışma
    durumu; Android/browser için güncelleme stratejisi.
  - Delta güncelleme ve arka planda periyodik kontrol/zamanlayıcı; kullanıcıya
    “güncellemeyi yeniden başlat” akışı.

### 5.8 Karışık Bidi Caret ve Metin

- [ ] **5.8.1 Emoji/font fallback caret doğruluğu**
  - Çok fontlu/emoji segmentlerinde glyph advance'lerini gerçek şekillendirme
    sonucundan alan ortak cluster→x haritası; caret ve seçim bantlarının
    yaklaşık değil kesin olması.
  - RichTextEditor'de run başına farklı stil/font boyutlarında caret ölçümü.
  - Testler: emoji + Arapça/İbranice karışık metin, ligatürler, birleşik
    karakterler, RTL pencere ve çok satırlı TextArea.

- [ ] **5.8.2 Metin düzenleme ayrıntıları**
  - Bidi metinde kelime bazlı seçim/çift tıklama, sürükleme seçimi ve IME
    preedit davranışının görsel sırayla doğrulanması.
  - Kopyala/yapıştır sırasında mantıksal sıranın korunması; seçim kopyalama
    testleri.
  - RTL pencere genelinde kalan istisnaların (grafik eksenleri, carousel vb.)
    gözden geçirilmesi ve dokümantasyonu.

### 5.9 HDR Görselleri

- [x] **5.9.1 Pozlama ve tone mapping seçenekleri**
  - `Image` veya decode API'sinde `exposure` / `toneMap` seçimi; varsayılan
    davranışın geriye uyumlu kalması.
  - Orijinal HDR verisini isteğe bağlı koruma veya yeniden decode maliyetini
    önbellekleme; büyük HDR dosyalarında bellek sınırı.
  - HDR başlığındaki `EXPOSURE=` bilgisini dikkate alma ve renk sıcaklığı
    gibi metadata'yı belgeleme.

- [x] **5.9.2 Geniş format kapsamı**
  - 16-bit PNG/TIFF gibi yüksek bit derinlikli görsellerin en azından doğru
    parlaklıkla yüklenmesi; EXR gibi ek HDR formatları için isteğe bağlı
    decoder ayrımı.
  - HDR → PDF/PNG dışa aktarımında SDR tone-mapped varsayılan ve belge.

### 5.10 Ekran Görüntüsü ve PDF İyileştirmeleri

- [x] **5.10.1 Esnek yakalama**
  - Belirli bir bileşeni veya `Rect` alanını yakalama; görünür pencere dışındaki
    içeriği (scroll) tam boy yakalama.
  - Açık `scale` parametresi, saydam arka plan seçeneği ve FPS/inspektör gibi
    debug katmanlarını hariç tutma seçeneği.
  - Yüksek DPI'da bellek/performans ölçümü; büyük pencerelerde çok parçalı
    okuma.

### 5.11 Test, Erişilebilirlik ve Sürüm Hazırlığı

- [ ] **5.11.1 Erişilebilirlik kontrolü**
  - Yeni P2 bileşenlerinin (Stepper, Timeline, TransferList, TreeTable, yeni
    grafikler, Shader, kamera önizlemesi, PDF/print düğmeleri) rol, ad, durum
    ve klavye erişilebilirliğinin gözden geçirilmesi.
  - Ekran okuyucu duyuruları ve odak sırası testleri.

- [ ] **5.11.2 Gerçek cihaz / platform test matrisi**
  - Android fiziksel cihaz: kamera, izinler, sensörler, konum, arka plan
    servisi, kısayol/widget, geri tuşu ve yaşam döngüsü.
  - Masaüstü: Wayland/X11, Windows (güncelleme helper'ı, tray, yazdırma),
    macOS (menü, tray, HDR/print).
  - Tarayıcı: PWA kurulumu/offline, Web Push (gerçek push servisi), kamera
    fallback'i, dosya seçici.
  - Regresyon: `goicheck`, `go test ./...`, `go vet`, staticcheck, wasm build,
    `goifmt`; yeni özellikler için golden/headless testler.

- [ ] **5.11.3 Dokümantasyon ve sürüm**
  - Tüm yeni API ve sınırlamaların docs sayfalarında güncel olduğundan emin
    olma; örnek uygulamalar ve `testing` projesiyle doğrulama.
  - Bilinen sınırlamaları release notlarına ekleme.
  - Sürüm/tag yalnızca kullanıcı açıkça istediğinde oluşturulur.

---

## Önerilen Uygulama Sırası

1. [ ] Faz 1 — PDF/yazdırma tamamlama (ve 5.10 esnek yakalama).
2. [ ] Faz 2 — Android FCM ve bildirim tıklaması yönlendirmesi; ardından
   masaüstü sağlayıcıları.
3. [ ] Faz 3 — Minimal 3D: kamera + derinlik + mesh + OBJ; sonra glTF ve
   materyal/ışık.
4. [ ] Faz 4 — HDR surface/renk uzayı; donanım doğrulaması olan ortamlarda.
5. [ ] Faz 5 — İlgili özelliği geliştirdikçe yanındaki iyileştirmeleri kapat.
6. [ ] Faz 5.11 — Test matrisi ve dokümantasyon kapanışı; sürüm yalnızca
   istendiğinde.

## Çalışma Kuralları

- Her görev küçük, test edilebilir bir commit olarak ilerlemeli; davranış
  değişikliği varsa test veya doğrulama notu eklenmeli.
- Yeni bileşen/property eklerken `AGENTS.md`'deki katman listesi
  (componentdef → tree → paint → schema → docs → test) izlenmeli.
- Platforma özel API'ler diğer platformlarda net hata veya no-op dönmeli;
  desteklenmeyen davranış sessizce yutulmamalı.
- Gerçek cihaz/donarım gerektiren maddeler tamamlandı sayılmadan önce en az
  birim/headless test ve mümkünse emülatör doğrulaması eklenmeli.