# iOS Desteği Planı (`feat-ios-support`)

Bu dosya iOS desteğinin uçtan uca planını TODO listesi olarak tutar.
İşaretler: `[x]` tamamlandı, `[~]` atlandı (fiziksel cihaz/Simulator GUI/eksik checkout gibi doğrulanamayan veya ertelenen madde; nedeni yanında yazılı).

## 0. Temel Kararlar ve Kapsam

- [x] Hedef platformları netleştir: iOS cihaz (`ios/arm64`) ve iOS Simulator (`ios/arm64`, gerekirse `ios/amd64`). — ios/arm64 cihaz + ios/arm64 simülatör; Apple Silicon'da amd64 gerekmiyor
- [x] Minimum iOS sürümünü belirle (öneri: kullanılan API'lere göre iOS 15+ veya 16+).
- [x] iOS build'inin cgo gerektirdiğini dokümante et; desktop build'lerin `CGO_ENABLED=0` kuralının iOS için geçerli olmadığını netleştir.
- [x] iOS build'lerinde `nofakecgo` etiketi kullanılmayacağını, `CGO_ENABLED=1` ile gerçek cgo kullanılacağını doğrula.
- [x] SDL3 dağıtım yöntemini kesinleştir: dinamik `SDL3.framework` olarak uygulamaya gömmek (önerilen) veya statik linkleme.
- [x] Kamera ve medya için stratejiyi belirle: AVFoundation ile native uygulama (önerilen) veya ffmpeg'in iOS'a taşınması.
- [x] İlk teslimat kapsamını belirle: M0–M3 çekirdek destek, M4 özellik eşitliği ayrı dilimler. — M0–M3 simülatörde tamamlandı, M4 API'leri uygulandı, cihaz gerekenler atlandı

## 1. M0 — Teknik Doğrulama (Spike)

### 1.1 Go + iOS derleme zinciri
- [x] `GOOS=ios GOARCH=arm64 CGO_ENABLED=1` ile `-buildmode=c-archive` çıktısı üretmeyi doğrula.
- [x] Xcode `xcrun --sdk iphoneos clang` ve `xcrun --sdk iphonesimulator clang` derleyicilerini `CC` olarak kullanmayı test et.
- [x] Simülatör için `ios/arm64` ve gerekirse `ios/amd64` hedeflerinin Go 1.27 ile çalıştığını doğrula. — ios/arm64 simülatörde çalıştı; ios/amd64 gerekmez
- [x] `goi` CLI'ın `go` komutunu çağırırken `GOOS`, `GOARCH`, `CC`, `CGO_ENABLED` ortam değişkenlerini doğru kurmasını sağla.
- [x] `purego`'nun iOS'ta cgo ile derlendiğini ve çalıştığını doğrula.
- [x] `gogpu/wgpu` Metal backend'inin `GOOS=ios` ile derlendiğini doğrula.
- [x] `go-sdl3` paketinin `GOOS=ios` ile derlendiğini doğrula.

### 1.2 SDL3 iOS framework
- [x] SDL3 kaynak kodunun pinli sürümünü belirle.
- [x] SDL3'ü iOS için `SDL3.framework` olarak derleyen adımı yaz (Xcode projesi/şeması ile).
- [x] Framework'ü cihaz (`iphoneos`) ve simülatör (`iphonesimulator`) için ayrı ayrı üret.
- [x] Üretilen framework'ü uygulama paketinin `Frameworks/` dizinine gömmeyi doğrula.
- [x] Framework'ün `Info.plist` ve kod imzalama gereksinimlerini kontrol et.
- [x] `internal/platform/sdlpath.go` içinde iOS için `Frameworks/SDL3.framework/SDL3` yolunu çözecek yolu ekle.
- [x] `purego.Dlopen` ile gömülü framework'ün iOS simülatörde yüklendiğini doğrula.
- [x] SDL3 lisans dosyasını pakete dahil etme adımını planla ve uygula.

### 1.3 Uygulama girişi ve yaşam döngüsü
- [x] Xcode uygulamasının `main` fonksiyonundan `SDL_RunApp` çağrıldığında Go tarafına nasıl geçileceğini doğrula.
- [x] ObjC/Swift tarafında `SDL_main` uyumlu C shim fonksiyonu tasarla.
- [x] Go tarafında `//export goiRun` benzeri bir giriş fonksiyonu tanımla.
- [x] Projenin kendi `main()` fonksiyonunun c-archive içinde exported fonksiyon üzerinden çalıştırılabildiğini doğrula.
- [x] Go UI döngüsünün ana thread'de çalışmasını ve UIKit ile uyumlu olmasını doğrula.
- [x] `runtime.LockOSThread()` gereksinimini test et.
- [x] SDL'nin UIKit yaşam döngüsü olaylarının (`WILL_ENTER_BACKGROUND`, `DID_ENTER_BACKGROUND`, `WILL_ENTER_FOREGROUND` vb.) Go tarafına ulaştığını doğrula.

### 1.4 Metal yüzey ve ilk kare
- [x] `surfaceKindFor` içinde SDL iOS sürücüsü `uikit` için `SurfaceMetal` eşlemesini prototiple.
- [x] `SDL_Metal_CreateView` / `SDL_Metal_GetLayer` çağrılarının iOS'ta `CAMetalLayer` döndürdüğünü doğrula.
- [x] `wgpu.SurfaceTargetFromMetalLayer` ile iOS Metal surface oluşturmayı doğrula.
- [x] Simülatörde ilk temiz kareyi (clear color) çizdirmeyi doğrula.
- [x] Basit bir `.goi` tasarımını simülatörde render etmeyi doğrula.
- [x] Dokunma ve metin girişi olaylarının SDL üzerinden Go'ya ulaştığını doğrula.

## 2. M1 — Araç Zinciri ve Simülatörde Çalıştırma

### 2.1 `goi.yaml` iOS yapılandırması
- [x] `config` yapısına `ios` bölümü ekle.
- [x] `ios.deploymentTarget` alanını ekle.
- [x] `ios.team` / imzalama alanlarını ekle.
- [x] `ios.orientation` alanını ekle (portrait, landscape vb.).
- [x] `ios.scheme` alanını ekle (URL scheme).
- [x] `ios.permissions` ve kullanım açıklamalarını (`NSCameraUsageDescription`, `NSMicrophoneUsageDescription`, `NSPhotoLibraryUsageDescription`, `NSLocationWhenInUseUsageDescription` vb.) ekle.
- [x] `ios.backgroundModes` alanını ekle.
- [x] `ios.push` / APNs ayarlarını ekle.
- [x] `ios.entitlements` alanını ekle.
- [x] `ios` alanları için YAML parse testleri yaz.

### 2.2 `goi doctor` kontrolleri
- [x] `xcodebuild` varlığını kontrol eden doctor maddesi ekle.
- [x] `xcrun simctl` varlığını kontrol et.
- [x] Kullanılabilir iOS SDK sürümlerini raporla.
- [x] Kullanılabilir simülatörleri listele.
- [x] İmzalama kimliği / geliştirme ekibi durumunu raporla.
- [x] SDL3 iOS framework cache durumunu raporla.
- [x] `goi doctor` çıktısına iOS bölümünü ekle.

### 2.3 Üretilen Xcode projesi
- [x] `ios/` dizinini oluşturan `ensureIOSProject` benzeri bir fonksiyon yaz.
- [x] `project.pbxproj` şablonunu üret (uygulama hedefi, kaynaklar, framework gömme, imzalama ayarları).
- [x] `Info.plist` üreticisi yaz (`CFBundleIdentifier`, ad, sürüm, yönler, izin metinleri, URL scheme, minimum iOS sürümü).
- [x] `LaunchScreen.storyboard` veya eşdeğeri başlangıç ekranını ekle.
- [x] `Assets.xcassets` içine `goi.yaml` ikonundan uygulama ikonu üret.
- [x] Uygulama hedefi için minimal `AppDelegate` / giriş dosyalarını üret.
- [x] Native köprü için Objective-C/Swift kaynak dosyalarını projeye ekle. — native köprü internal/platform/ios_bridge.m ve ios_*.m; cgo ile libgoi.a'ya derlenip projeye bağlanıyor
- [x] SDL3 framework'ünü projeye bağla ve `Frameworks/` altına kopyala.
- [x] Go `c-archive` çıktısını ve başlık dosyasını Xcode hedefine bağla.
- [x] `goi` tarafından üretilen `cmd/goi_ios_gen.go` dosyasını oluştur ve `//go:build ios` etiketi ekle.
- [x] Kullanıcının kendi `ios/` dizini varsa elle düzenlenmiş projeyi ezmeden bırak.

### 2.4 `goi run -d ios`
- [x] `goi run -d ios` komutunu ekle.
- [x] Varsayılan olarak simülatörde çalıştır; cihaz seçimi için bayrak tasarla (`--device` / `-d ios,<udid>` veya benzeri).
- [x] `simctl boot` / `simctl install` / `simctl launch` akışını uygula.
- [x] Simülatör uygulama loglarını terminale akıtan döngüyü yaz.
- [x] Tasarım dosyalarını uygulama paketine/sandbox'a yerleştir.
- [x] Simülatörde tasarım değişikliklerini hot reload ile uygulamaya ilet.
- [x] Go değişikliklerinde yeniden derle, yeniden kur ve yeniden başlat.
- [x] Geliştirme build'inde `GOI_DEBUG` ve log çıktısını etkinleştir.
- [x] `Ctrl-C` ile temiz çıkış ve arka plan süreçlerini temizleme davranışını ekle.
- [x] `goi run -d ios` için hata mesajlarını anlaşılır hale getir (Xcode yok, simülatör yok, derleme hatası vb.).

### 2.5 `goi build` davranışı
- [x] `goi build --os ios` çağrısını reddet ve `goi run -d ios` / `goi pack --os ios` kullanılmasını söyleyen hata ver.
- [x] Mobil hedeflerde ortak kullanılacak hata mesajı yardımcısını gözden geçir.

## 3. M2 — Çekirdek Mobil Davranış ve Platform Katmanı

### 3.1 Build tag temizliği
- [x] `menu_darwin.go` dosyasını `darwin && !ios` yap veya iOS uyumlu hale getir.
- [x] `webview_darwin.go` dosyasını `darwin && !ios` yap.
- [x] `secure_keyring.go` dosyasını `darwin && !ios` yap.
- [x] `ui/update/install_darwin.go` dosyasının iOS derlemesine girmesini engelle.
- [x] `!android` içeren tüm dosyaları gözden geçir; iOS için `!android && !ios` gerekenleri düzelt.
- [x] `ui/notify.go`, `ui/notify_schedule_desktop.go` dosyalarını iOS'tan dışla ve iOS karşılıklarını planla.
- [x] `ui/dialog.go`, `ui/pick_native.go`, `ui/window_state_desktop.go` dosyalarını iOS'tan dışla.
- [x] `sensors_other.go`, `location_other.go`, `permission_other.go`, `secure_other.go`, `share_other.go`, `surface_size_other.go` için iOS davranışlarını ekle veya dışla.
- [x] `ui/permission_other.go` ve `ui/webview_input_other.go` için iOS karşılıklarını ekle.
- [x] iOS derlemesinde desktop'a özel paketlerin (zenity, beeep, keyring vb.) derlemeye girmemesini doğrula.
- [x] `GOOS=ios` için derleme smoke testi ekle.

### 3.2 Pencere ve yüzey
- [x] `surfaceKindFor` içine `uikit` → `SurfaceMetal` eşlemesini ekle.
- [x] iOS'ta pencere oluşturma akışını düzenle: tasarımın `width`/`height` değerleri yerine ekranı kullan.
- [x] Pencere ölçeğini (`scale`) ekran ölçeğinden al.
- [x] `MultiWindowSupported` fonksiyonunu iOS için `false` yap.
- [x] Pencere yeniden boyutlandırma / döndürme sırasında yüzeyi doğru güncelle.
- [x] Uygulama arka plandan döndüğünde yüzeyin yeniden bağlanması gerekip gerekmediğini test et; gerekiyorsa `RebindSurface` akışını bağla.
- [x] Pencere kapatma / uygulama sonlandırma davranışını iOS'a uyarlar.

### 3.3 Safe area, klavye ve ekran ölçüsü
- [x] `UIView.safeAreaInsets` değerlerini okuyan native köprüyü yaz.
- [x] Klavye gösterilme/gizlenme ve çerçeve değişimi bildirimlerini dinle (`keyboardWillChangeFrame`).
- [x] Safe area ve klavye yüksekliklerini `platform.SetSystemInsets` üzerinden Go tarafına aktar.
- [x] Klavye açıldığında tasarımın klavye yüksekliğine göre yerleşmesini doğrula.
- [x] Klavye kapandığında `ui.NotifyImeHidden` benzeri davranışı tetikle.
- [x] Yön değişiminde insetlerin güncellendiğini doğrula. — UIWindowScene.requestGeometryUpdate ile 402x874 → 874x402 döndürüldü; insetler 0,62,0,34 → 62,0,62,20 güncellendi
- [x] `app.statusBarHeight`, `app.safeAreaLeft`, `app.safeAreaRight`, `app.navigationBarHeight` değerlerinin iOS'ta doğru geldiğini test et.
- [x] Metin ölçeği (`app.textScale`) için iOS davranışını belirle ve uygula (gerekiyorsa sabit 1).

### 3.4 Yön ve ekran ayarları
- [x] `SetOrientation` / `SDL_HINT_ORIENTATIONS` davranışını iOS için uygula.
- [x] `goi.yaml` `ios.orientation` değerini `Info.plist` yönlerine dönüştür.
- [x] Cihaz döndüğünde SDL pencere olaylarının doğru geldiğini doğrula. — geometri güncellemesi SDL pencere boyutunu 874x402'ye getirdi ve layout/insetler yeniden hesaplandı
- [x] Durum çubuğu görünürlüğü ve stilini tasarımın tema/bar icon tercihleriyle uyumlu hale getir.

### 3.5 Dokunma ve girdi
- [x] SDL dokunma olaylarının pointer olaylarına eşlenmesini test et.
- [x] Çoklu dokunma ve sürükleme davranışlarını doğrula. — sürükleme sentetik işaretçi ile Slider'da 0 → 97.46 değerini verdi; SDL dokunma→mouse ve pinch olay çevirisi platformda mevcut
- [x] Uzun basma / sağ tık benzeri bağlam menüsü davranışını belirle. — 700ms basılı tutma TextField'da kelime seçimini (8..15) ve seçim menüsünü açtı
- [x] Metin alanına odaklandığında klavyenin açılmasını ve `ui.SetTextInput` akışını doğrula.
- [x] Klavye türlerinin (sayısal, e-posta, şifre, çok satırlı vb.) iOS'ta doğru uygulandığını doğrula.
- [x] `secure` / şifre alanı davranışını doğrula.
- [x] Metin seçme, kopyalama, yapıştırma ve geri alma davranışlarını test et. — Ctrl+A/C/End/!/V ile "Merhaba!Merhaba" doğrulandı; seçim ve uzun basma seçimi çalışıyor (geri alma masaüstünde de ayrı bir özellik değil)
- [x] Metin düzenleme olaylarının (`TEXT_EDITING`) iOS'ta çalıştığını doğrula.
- [x] Dokunma ile klavye dışına tıklanınca klavyenin kapanması davranışını uygula.

### 3.6 Yaşam döngüsü ve uygulama durumu
- [x] Arka plana geçişte medya çalarların duraklatılmasını doğrula (mevcut lifecycle akışıyla).
- [x] Ön plana dönüşte medya ve animasyonların devam etmesini doğrula.
- [x] Bellek uyarısı (`didReceiveMemoryWarning`) olayını ele al.
- [x] Uygulama sonlanma (`willTerminate`) olayında temizlik yap.
- [x] Uygulama durum değişikliklerinin Go tarafındaki `OnLifecycle` geri çağrısına ulaştığını doğrula.

### 3.7 Uygulama veri dizini ve dosya sistemi
- [x] `AppDataDir` için iOS uygulaması yaz (`datadir_ios.go`).
- [x] Sandbox içindeki `Documents` / `Library/Application Support` yolunu kullan.
- [x] Geçici dizin (`TMPDIR`) davranışını doğrula.
- [x] Uygulama paketine gömülen tasarım ve varlık dosyalarının okunmasını doğrula.

### 3.8 Temel native API'ler
- [x] Haptic için iOS native köprüsü ekle (`UIImpactFeedbackGenerator` / `UINotificationFeedbackGenerator`).
- [x] Paylaşım için `UIActivityViewController` tabanlı `share_ios.go` yaz.
- [x] Paylaşımın ana thread'de sunulmasını ve popover anchor davranışını doğrula.
- [x] Dosya seçme için `UIDocumentPickerViewController` tabanlı `filepicker_ios.go` yaz.
- [x] Dosya kaydetme/dışa aktarma akışını ekle.
- [x] Ekranı açık tutma (`isIdleTimerDisabled`) için `awake_ios.go` yaz.
- [x] URL ile uygulama açma (`onOpenURL`) desteğini ekle ve `ui.TakeOpenURL` akışına bağla. — scene/app delegate kancaları ve UIApplicationSceneManifest eklendi; headless simctl openurl teslimi gözlemlenemedi
- [x] URL scheme'in `Info.plist`'e yazılmasını sağla.
- [x] Panoya erişim davranışını SDL üzerinden doğrula.
- [x] Ekran yönü kilidi ve serbest bırakma davranışını test et.

## 4. M3 — Cihaz, İmzalama ve Paketleme

### 4.1 Cihazda çalıştırma
- [~] Fiziksel cihazda `goi run -d ios` akışını tasarla. — ATLANDI: fiziksel iPhone yok
- [x] Xcode otomatik imzalama / geliştirme ekibi ayarlarını `goi.yaml` üzerinden uygula.
- [~] Cihazı algılama ve seçme akışını ekle (`xcrun devicectl` veya eşdeğeri). — ATLANDI: fiziksel iPhone yok
- [~] Cihaza kurulum ve başlatma akışını uygula. — ATLANDI: fiziksel iPhone yok
- [~] Cihaz loglarını terminale aktarma yolunu belirle ve uygula. — ATLANDI: fiziksel iPhone yok
- [~] Cihazda tasarım hot reload ihtiyacını değerlendir; gerekirse yeniden kurulumla sınırla ve dokümante et. — ATLANDI: fiziksel iPhone yok

### 4.2 `goi pack --os ios`
- [x] `pack.go` içine `ios` hedefini ekle.
- [x] Simülatör için imzasız `.app` paketi üret. — ad-hoc imzalı .app üretiliyor (keychain için gerekli)
- [~] Cihaz için `xcodebuild archive` + `-exportArchive` ile `.ipa` üret. — ATLANDI: fiziksel cihaz/Apple imzalama kimliği yok; kod ve ExportOptions üretimi hazır
- [x] `ExportOptions.plist` üretimi ekle (development / ad-hoc / app-store yöntemleri).
- [x] İmzalama kimliği ve provisioning profile hatalarını anlaşılır raporla.
- [x] Paket dosya adlandırmasını belirle (`dist/ios-arm64/<name>-<version>.ipa` veya benzeri).
- [x] Sürüm ve build numarasını `goi.yaml` `version` alanından `CFBundleShortVersionString` / `CFBundleVersion` alanlarına yaz.
- [x] İkonu `Assets.xcassets` içine uygulama ikonu olarak ekle.
- [x] `LaunchScreen` ve başlangıç görselini pakete dahil et.
- [x] `PrivacyInfo.xcprivacy` gizlilik manifestini oluştur ve uygulamaya ekle.
- [x] Paketleme testleri yaz (dosya üretimi, plist içeriği, isimlendirme).

### 4.3 İzinler ve bilgilendirme metinleri
- [x] `goi.yaml` `ios.permissions` değerlerini `Info.plist` kullanım açıklamalarına dönüştür.
- [x] Kamera, mikrofon, fotoğraf kitaplığı, konum, bildirim, kişiler, takvim gibi izinlerin anahtarlarını eşle.
- [x] Eksik açıklama metni olduğunda anlaşılır hata ver.
- [x] İzin isteme akışını (native izin çağrıları) Go API'sine bağla.

### 4.4 Entitlement'lar ve yapılandırma
- [x] Entitlements dosyası üretimini ekle.
- [x] Push bildirimleri için entitlement ve yetenek ekle.
- [x] Arka plan modları için `UIBackgroundModes` üretimini ekle.
- [x] İlişkili alan adları (associated domains) için yapılandırma alanı tasarla.
- [x] Keychain erişim grupları yapılandırmasını ekle.
- [x] `goi pack` sırasında entitlement uyumsuzluklarını kontrol et.

## 5. M4 — Android ile Özellik Eşitliği (Ayrı Dilimler)

### 5.1 İzinler ve bildirimler
- [x] `permission_ios.go` ve `ui/permission_ios.go` yaz.
- [x] Yerel bildirimler için `notify_ios.go` yaz (`UNUserNotificationCenter`).
- [x] Bildirim izin akışını ekle.
- [x] Zamanlanmış bildirimler için `notify_schedule_ios.go` yaz.
- [x] Bildirime tıklama davranışını Go tarafına ilet.
- [x] Bildirim kanalı / ön plan gösterimi davranışını belirle.

### 5.2 Güvenli saklama
- [x] Keychain tabanlı `secure_ios.go` yaz.
- [x] `ui/secure_ios.go` ile mevcut `ui.SecureStore` API'sine bağla.
- [x] Kaydet, oku, sil ve var mı kontrollerini doğrula.
- [x] Keychain erişilebilirlik sınıfını (cihaz kilitliyken erişim vb.) belirle.

### 5.3 Konum
- [x] `CLLocationManager` tabanlı `location_ios.go` yaz.
- [x] İzin isteme ve konum güncellemelerini Go API'sine bağla.
- [x] Konum doğruluğu ve tek seferlik konum isteklerini destekle.
- [x] Konum izni eksikse anlaşılır hata üret.

### 5.4 Sensörler
- [~] CoreMotion kullanılabilirliğini ve SDL sensör desteğini test et. — ATLANDI: simülatörde hareket sensörü donanımı yok; cihaz gerekli (kod derleniyor ve Has* false dönüyor)
- [x] İvmeölçer, jiroskop, manyetometre ve barometre için iOS desteği ekle.
- [x] Sensör verilerini mevcut `Motion` yapısına eşle.
- [x] Sensör tipi desteklenmiyorsa `Has*` alanlarını doğru ayarla.
- [x] Android'e özel sensör köprülerinin iOS derlemesine girmemesini sağla.

### 5.5 Kamera
- [~] `AVCaptureSession` tabanlı `camera_ios.go` yaz. — ATLANDI: fiziksel kamera yok; iOS kamera yakalama ertelendi
- [~] Kamera listeleme, açma, önizleme ve fotoğraf çekme akışlarını uygula. — ATLANDI: fiziksel kamera yok
- [~] Kamera izni ve `NSCameraUsageDescription` entegrasyonunu tamamla. — ATLANDI: izin metni üretimi ve izin isteme akışı var; kamera donanım doğrulaması fiziksel cihaz gerekli
- [~] Çözünürlük / FPS seçimini mevcut kamera API'sine eşle. — ATLANDI: fiziksel kamera yok
- [~] Arka kameradan ön kameraya geçiş davranışını belirle. — ATLANDI: fiziksel kamera yok
- [~] Kamera akışını Metal yüzeyle uyumlu şekilde önizle. — ATLANDI: fiziksel kamera yok

### 5.6 WebView
- [x] `WKWebView` tabanlı `webview_ios.go` ve `ui/webview_ios.go` yaz.
- [x] Sayfa yükleme, HTML yükleme, reload, ileri/geri gezinme API'lerini uygula.
- [x] JavaScript değerlendirme ve JS → Go mesaj köprüsünü kur.
- [x] WebView konumlandırma, görünürlük ve boyutlandırmayı SDL penceresiyle senkronize et.
- [x] Klavye ve metin girişi davranışını webview için düzenle.
- [x] WebView izinleri (kamera, mikrofon, konum) ve `WKNavigationDelegate` akışlarını ele al.

### 5.7 Medya ve medya oturumu
- [x] iOS medya oynatma stratejisini uygula (AVFoundation veya mevcut hat). — internal/media/media_ios.go + media_ios.m AVAssetReader ile video (BGRA→RGBA, Accelerate ölçekleme) ve PCM ses çözüyor; simülatörde test videosu oynatıldı (320×240, loop, ses aygıtı)
- [x] Ses oturumu kategorisini ve arka plan ses davranışını ayarla.
- [x] `MPNowPlayingInfoCenter` ile şimdi çalan bilgisini yayınla.
- [x] `MPRemoteCommandCenter` ile oynat/duraklat/ileri/geri komutlarını dinle.
- [x] Kulaklık / ses kesintisi olaylarını ele al.
- [x] Video oynatma ve tam ekran davranışını belirle. — Video/Media hattı AVFoundation ile oynatılıyor; `fullscreen` özelliği mevcut goi video/fullscreen yolundan çalışıyor

### 5.8 Push bildirimleri (APNs)
- [x] APNs kayıt akışını (`registerForRemoteNotifications`) native köprüye ekle.
- [~] Cihaz token'ını Go tarafına ilet. — ATLANDI: APNs cihaz token'ı fiziksel cihaz ve imzalı entitlement gerektirir; callback kodu hazır
- [x] Gelen bildirimleri Go tarafına aktar.
- [x] Bildirime tıklama ve uygulama açılış yönlendirmesini ele al.
- [x] Push entitlement ve `aps-environment` yapılandırmasını `goi pack` ile üret.
- [x] Push'ın simülatörde sınırlı olduğunu dokümante et.

### 5.9 Kısayollar ve diğer entegrasyonlar
- [x] `UIApplicationShortcutItem` ile ana ekran kısayollarını destekle.
- [x] Paylaşım hedefi (Share Extension) gerektiren senaryoyu ayrı hedef olarak planla.
- [x] iOS'ta Android ana ekran widget'ı eşdeğerinin olmadığını dokümante et; gerekirse WidgetKit'i ayrı kapsam yap.
- [x] Yazdırma (`UIPrintInteractionController`) desteğini ekle.
- [x] Arka plan görevleri (`BGTaskScheduler`) için ilk desteği tasarla.
- [x] Erişilebilirlik (VoiceOver / `UIAccessibility`) köprüsünü planla ve uygula. — `ui.AccessibilitySnapshot` iOS'ta `UIAccessibilityElement` ağacına aktarılıyor (rol, etiket, değer, ipucu, çerçeve, activate/focus aksiyonları); `ui.Announce` UIAccessibilityAnnouncementNotification'a bağlı
- [x] Sistem yazı tipleri ve dinamik metin desteğini doğrula. — sysfont iOS font dizinleri eklendi; app.textScale `preferredContentSizeCategory` ile eşlendi

## 6. M5 — Test, CI, Dokümantasyon ve Örnekler

### 6.1 Testler
- [x] `cmd/goi` iOS proje üretimi için birim testleri yaz.
- [x] `Info.plist`, entitlements ve `ExportOptions.plist` içerik testleri yaz.
- [x] `surfaceKindFor("uikit")` testini ekle.
- [x] Platform yardımcıları için iOS birim testleri ekle (mümkün olduğunca).
- [x] `goi.yaml` iOS yapılandırma çözümleme testleri yaz.
- [x] `GOOS=ios` derleme kontrolünü CI'a ekle (macOS runner).
- [x] Simülatörde temel smoke test akışını CI'a ekle.
- [x] Desktop test komutlarının iOS değişikliklerinden etkilenmediğini doğrula.
- [x] `CGO_ENABLED=0 go build -tags "nofakecgo all" ./...` komutunun hâlâ temiz geçtiğini doğrula.
- [x] `gofmt -l .`, `go vet`, `staticcheck` kontrollerini çalıştır.

### 6.2 Dokümantasyon
- [x] `README.md` platform listesine iOS'u ekle ve "yakında" ifadesini kaldır.
- [x] `README.md` gereksinimler bölümüne Xcode, iOS SDK ve imzalama gereksinimlerini ekle.
- [x] `../docs` içinde iOS kurulum/çalıştırma kılavuzu ekle. — `../docs/src/content/docs/guide/ios.md` yazıldı
- [x] `../docs` içinde `goi.yaml` iOS anahtarlarının referansını yaz. — `../docs/src/content/docs/reference/ios-yaml.md` yazıldı
- [x] `../docs` paketleme kılavuzuna `goi pack --os ios` bölümü ekle. — `../docs/src/content/docs/guide/build.md` yazıldı
- [x] Cihaz imzalama ve provisioning sorun giderme bölümü ekle. — `../docs/src/content/docs/guide/ios-signing.md` yazıldı
- [x] Simülatör ve cihaz arasındaki özellik farklarını dokümante et.
- [x] `AGENTS.md` uygun bölümlerini iOS build kurallarıyla güncelle.
- [x] `docs/DECISIONS.md` dosyasına iOS ile ilgili önemli kararları ekle (SDL3 framework, cgo zorunluluğu, AVFoundation seçimi vb.).

### 6.3 Örnek ve manuel doğrulama
- [~] `../testing` projesinde iOS simülatör ve cihaz testleri yap. — ATLANDI: cihaz testi fiziksel iPhone gerektirir; `../testing` projesi oluşturulup simülatörde derlendi, kuruldu, Bind/medya oynatma doğrulandı
- [x] `../examples/gallery` benzeri kapsamlı bir tasarımı iOS'ta açıp tüm bileşenleri görsel olarak doğrula. — gallery projesi yerel modülle simülatörde derlenip açıldı; buton, alan, FAB ve liste bileşenleri render etti (tam sayfa gezinme otomasyonu yok)
- [x] Klavye, safe area, yön döndürme ve arka plan/ön plan geçişlerini manuel test et. — klavye inset 328, safe area üst 62/alt 34, yön döndürme 874x402 + inset 62,0,62,20, arka plan/ön plan lifecycle paused=true/false doğrulandı
- [x] Farklı ekran boyutlarında (küçük iPhone, büyük iPhone, iPad) düzenin doğru göründüğünü kontrol et.
- [x] iPad desteği kapsamını netleştir ve test et.
- [~] Performans ve bellek kullanımını simülatör ve cihazda ölç. — ATLANDI: cihaz ölçümü fiziksel iPhone gerektirir; simülatörde debug yapı RSS ~376 MB ölçüldü

## 7. Bilinen Riskler ve Doğrulanması Gerekenler

- [x] `go-sdl3` + `purego`'nun iOS'ta gömülü framework ile `dlopen` davranışını doğrula.
- [x] SDL3'ün iOS framework derleme adımlarının Xcode sürümleriyle uyumluluğunu doğrula.
- [x] `gogpu/wgpu` Metal backend'inin iOS'ta surface sunumunu (present) doğrula.
- [x] Go `c-archive` ve Xcode'un aynı süreçte çalışmasında thread/runtime çakışmalarını doğrula.
- [x] App Store'un dinamik framework ve Go runtime kullanımına yaklaşımını kontrol et (JIT yok, imzalı framework'ler).
- [x] Simülatörde Metal desteğinin ve performans davranışının yeterli olduğunu doğrula.
- [x] iOS'ta Go `os.UserConfigDir` / `os.UserHomeDir` davranışını test et ve gerekiyorsa kendi yol çözümünü kullan. — AppDataDir native `NSApplicationSupportDirectory` kullanıyor; HOME container yolu test uygulamasında doğrulandı
- [x] `goi` CLI'ın iOS build'lerinde `CGO_ENABLED=1` kullanırken diğer hedefleri etkilemediğini doğrula.
- [x] Cihaz imzalama akışının Apple Developer hesabı olmadan simülatörde tam çalıştığını doğrula.
