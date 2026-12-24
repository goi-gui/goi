//go:build ios

#import <UIKit/UIKit.h>
#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <AVFoundation/AVFoundation.h>
#import <Photos/Photos.h>
#import <CoreLocation/CoreLocation.h>
#import <UserNotifications/UserNotifications.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <Contacts/Contacts.h>
#import <EventKit/EventKit.h>
#import <CoreMotion/CoreMotion.h>
#import <CoreBluetooth/CoreBluetooth.h>
#import <MediaPlayer/MediaPlayer.h>
#import <BackgroundTasks/BackgroundTasks.h>
#import <objc/runtime.h>

#include <stdio.h>
#include <string.h>
#include "ios_bridge.h"
#include "_cgo_export.h"

// goi_ios_wait_sem waits for an asynchronous system answer while pumping the
// main run loop, so UIKit callbacks and main-queue blocks run while the Go
// caller is blocked. It returns 1 when the semaphore fired and 0 on timeout.
static int goi_ios_wait_sem(dispatch_semaphore_t sem, double seconds) {
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:seconds];
    while (dispatch_semaphore_wait(sem, DISPATCH_TIME_NOW) != 0) {
        if ([deadline timeIntervalSinceNow] <= 0) {
            return 0;
        }
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, true);
    }
    return 1;
}

static void goi_ios_on_main(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_async(dispatch_get_main_queue(), block);
    }
}

static UIViewController *goi_ios_top_view_controller(void) {
    UIWindow *window = nil;
    for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
        if (scene.activationState != UISceneActivationStateForegroundActive &&
            scene.activationState != UISceneActivationStateForegroundInactive) {
            continue;
        }
        if (![scene isKindOfClass:[UIWindowScene class]]) {
            continue;
        }
        for (UIWindow *w in ((UIWindowScene *)scene).windows) {
            if (w.isKeyWindow) {
                window = w;
                break;
            }
        }
        if (window == nil) {
            window = ((UIWindowScene *)scene).windows.firstObject;
        }
        if (window != nil) {
            break;
        }
    }
    if (window == nil) {
        for (UIWindow *w in UIApplication.sharedApplication.windows) {
            if (w.isKeyWindow) {
                window = w;
                break;
            }
        }
    }
    UIViewController *vc = window.rootViewController;
    while (vc.presentedViewController != nil) {
        vc = vc.presentedViewController;
    }
    return vc;
}

// --- Keyboard and insets ---------------------------------------------------

static CGRect goiKeyboardEndFrame;
static BOOL goiKeyboardVisible = NO;
static BOOL goiKeyboardWasVisible = NO;
static BOOL goiKeyboardHiddenPending = NO;
static BOOL goiKeyboardInstalled = NO;

static void goi_ios_keyboard_frame(NSNotification *note) {
    NSValue *value = note.userInfo[UIKeyboardFrameEndUserInfoKey];
    if (value != nil) {
        goiKeyboardEndFrame = value.CGRectValue;
    }
}

static void goi_ios_keyboard_will_change(NSNotification *note) {
    goi_ios_keyboard_frame(note);
    BOOL visible = goiKeyboardEndFrame.size.height > 1;
    if (goiKeyboardWasVisible && !visible) {
        goiKeyboardHiddenPending = YES;
    }
    goiKeyboardVisible = visible;
    goiKeyboardWasVisible = visible;
    goiIosWake();
}

static void goi_ios_keyboard_will_hide(NSNotification *note) {
    goi_ios_keyboard_frame(note);
    if (goiKeyboardWasVisible) {
        goiKeyboardHiddenPending = YES;
    }
    goiKeyboardVisible = NO;
    goiKeyboardWasVisible = NO;
    goiIosWake();
}

void goi_ios_install_keyboard(void) {
    if (goiKeyboardInstalled) {
        return;
    }
    goiKeyboardInstalled = YES;
    NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
    [center addObserverForName:UIKeyboardWillChangeFrameNotification object:nil queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) { goi_ios_keyboard_will_change(note); }];
    [center addObserverForName:UIKeyboardWillHideNotification object:nil queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) { goi_ios_keyboard_will_hide(note); }];
    [center addObserverForName:UIKeyboardDidHideNotification object:nil queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) { goi_ios_keyboard_will_hide(note); }];
    [center addObserverForName:UIApplicationDidReceiveMemoryWarningNotification object:nil queue:[NSOperationQueue mainQueue]
                    usingBlock:^(NSNotification *note) { goiIosMemoryWarning(); }];
}

// --- Interactive edge-back gesture ----------------------------------------

@interface GoiBackGestureTarget : NSObject <UIGestureRecognizerDelegate>
@property (nonatomic, assign) int edge;
@end

@implementation GoiBackGestureTarget
- (BOOL)gestureRecognizerShouldBegin:(UIGestureRecognizer *)recognizer {
    UIWindow *window = recognizer.view.window;
    if (window == nil) return NO;
    BOOL rtl = window.effectiveUserInterfaceLayoutDirection == UIUserInterfaceLayoutDirectionRightToLeft;
    return self.edge == 1 ? rtl : !rtl;
}
- (void)handleBackGesture:(UIScreenEdgePanGestureRecognizer *)recognizer {
    UIView *view = recognizer.view;
    if (view == nil) return;
    switch (recognizer.state) {
        case UIGestureRecognizerStateBegan:
            goiIosBackStart(self.edge);
            break;
        case UIGestureRecognizerStateChanged: {
            CGFloat width = view.bounds.size.width;
            CGFloat dx = [recognizer translationInView:view].x;
            if (self.edge == 1) dx = -dx;
            double progress = width > 0 ? (double)(dx / width) : 0;
            if (progress < 0) progress = 0;
            if (progress > 1) progress = 1;
            goiIosBackProgress(progress);
            break;
        }
        case UIGestureRecognizerStateEnded:
            goiIosBackInvoke();
            break;
        case UIGestureRecognizerStateCancelled:
        case UIGestureRecognizerStateFailed:
            goiIosBackCancel();
            break;
        default:
            break;
    }
}
@end

void goi_ios_install_back_gesture(void *uiwindow) {
    static BOOL installed = NO;
    if (installed || uiwindow == NULL) return;
    UIWindow *window = (__bridge UIWindow *)uiwindow;
    if (![window isKindOfClass:[UIWindow class]]) return;
    UIView *view = window.rootViewController.view;
    if (view == nil) view = window;
    if (view == nil) return;
    installed = YES;
    for (int edge = 0; edge < 2; edge++) {
        UIScreenEdgePanGestureRecognizer *g =
            [[UIScreenEdgePanGestureRecognizer alloc] initWithTarget:nil action:nil];
        g.edges = edge == 0 ? UIRectEdgeLeft : UIRectEdgeRight;
        g.cancelsTouchesInView = NO;
        GoiBackGestureTarget *target = [[GoiBackGestureTarget alloc] init];
        target.edge = edge;
        [g addTarget:target action:@selector(handleBackGesture:)];
        g.delegate = target;
        objc_setAssociatedObject(g, "goiBackTarget", target, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
        [view addGestureRecognizer:g];
    }
}

void goi_ios_get_insets(void *uiwindow, double *left, double *top, double *right, double *bottom,
                        double *ime, int *keyboard_just_hidden, double *text_scale) {
    if (left) *left = 0;
    if (top) *top = 0;
    if (right) *right = 0;
    if (bottom) *bottom = 0;
    if (ime) *ime = 0;
    if (keyboard_just_hidden) *keyboard_just_hidden = 0;
    if (text_scale) *text_scale = 1.0;
    if (keyboard_just_hidden && goiKeyboardHiddenPending) {
        *keyboard_just_hidden = 1;
        goiKeyboardHiddenPending = NO;
    }
    if (uiwindow == NULL) {
        return;
    }
    UIWindow *window = (__bridge UIWindow *)uiwindow;
    if (![window isKindOfClass:[UIWindow class]]) {
        return;
    }
    CGFloat scale = window.screen.scale;
    if (scale <= 0) {
        scale = window.contentScaleFactor > 0 ? window.contentScaleFactor : 1;
    }
    UIContentSizeCategory category = window.traitCollection.preferredContentSizeCategory;
    double scaleFactor = 1.0;
    if ([category isEqualToString:UIContentSizeCategoryExtraSmall]) scaleFactor = 0.82;
    else if ([category isEqualToString:UIContentSizeCategorySmall]) scaleFactor = 0.88;
    else if ([category isEqualToString:UIContentSizeCategoryMedium]) scaleFactor = 0.94;
    else if ([category isEqualToString:UIContentSizeCategoryLarge]) scaleFactor = 1.0;
    else if ([category isEqualToString:UIContentSizeCategoryExtraLarge]) scaleFactor = 1.12;
    else if ([category isEqualToString:UIContentSizeCategoryExtraExtraLarge]) scaleFactor = 1.24;
    else if ([category isEqualToString:UIContentSizeCategoryExtraExtraExtraLarge]) scaleFactor = 1.35;
    else if ([category isEqualToString:UIContentSizeCategoryAccessibilityMedium]) scaleFactor = 1.6;
    else if ([category isEqualToString:UIContentSizeCategoryAccessibilityLarge]) scaleFactor = 1.9;
    else if ([category isEqualToString:UIContentSizeCategoryAccessibilityExtraLarge]) scaleFactor = 2.2;
    else if ([category isEqualToString:UIContentSizeCategoryAccessibilityExtraExtraLarge]) scaleFactor = 2.6;
    else if ([category isEqualToString:UIContentSizeCategoryAccessibilityExtraExtraExtraLarge]) scaleFactor = 3.0;
    if (text_scale) *text_scale = scaleFactor;
    UIEdgeInsets safe = window.safeAreaInsets;
    if (left) *left = safe.left * scale;
    if (top) *top = safe.top * scale;
    if (right) *right = safe.right * scale;
    if (bottom) *bottom = safe.bottom * scale;
    if (ime && goiKeyboardVisible && goiKeyboardEndFrame.size.height > 0) {
        CGRect kb = goiKeyboardEndFrame;
        if (window.windowScene != nil) {
            CGRect win = [window convertRect:window.bounds toWindow:nil];
            CGFloat overlap = CGRectGetMaxY(win) - CGRectGetMinY(kb);
            if (overlap < 0) overlap = 0;
            if (overlap > CGRectGetHeight(win)) overlap = CGRectGetHeight(win);
            *ime = overlap * scale;
        } else {
            *ime = goiKeyboardEndFrame.size.height * scale;
        }
    }
}

static int goiStatusBarLight = 1;
static BOOL goiStatusBarInstalled = NO;

static void goi_ios_install_status_bar_style(void) {
    if (goiStatusBarInstalled) return;
    goiStatusBarInstalled = YES;
    Class cls = NSClassFromString(@"SDL_uikitviewcontroller");
    if (cls == Nil) return;
    SEL sel = @selector(preferredStatusBarStyle);
    Method m = class_getInstanceMethod(cls, sel);
    if (m == NULL) return;
    method_setImplementation(m, imp_implementationWithBlock(^UIStatusBarStyle(id self) {
        (void)self;
        return goiStatusBarLight ? UIStatusBarStyleLightContent : UIStatusBarStyleDarkContent;
    }));
}

void goi_ios_set_status_bar(int light_status) {
    goiStatusBarLight = light_status;
    goi_ios_install_status_bar_style();
    goi_ios_on_main(^{
        UIWindow *window = nil;
        for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
            if (![scene isKindOfClass:[UIWindowScene class]]) continue;
            for (UIWindow *w in ((UIWindowScene *)scene).windows) {
                if (w.isKeyWindow) { window = w; break; }
            }
            if (window != nil) break;
        }
        [window.rootViewController setNeedsStatusBarAppearanceUpdate];
    });
}

void goi_ios_set_idle_timer(int disabled) {
    goi_ios_on_main(^{
        UIApplication.sharedApplication.idleTimerDisabled = disabled != 0;
    });
}

// --- Filesystem ------------------------------------------------------------

static char *goi_ios_copy_string(NSString *s) {
    if (s == nil) {
        return NULL;
    }
    const char *utf8 = s.UTF8String;
    if (utf8 == NULL) {
        return NULL;
    }
    return strdup(utf8);
}

static NSString *goi_ios_dir(NSSearchPathDirectory directory) {
    NSArray<NSString *> *paths = NSSearchPathForDirectoriesInDomains(directory, NSUserDomainMask, YES);
    NSString *base = paths.firstObject;
    if (base == nil) {
        return NSTemporaryDirectory();
    }
    NSString *bundle = NSBundle.mainBundle.bundleIdentifier;
    if (bundle.length > 0) {
        return [base stringByAppendingPathComponent:bundle];
    }
    return base;
}

char *goi_ios_data_dir(void) {
    return goi_ios_copy_string(goi_ios_dir(NSApplicationSupportDirectory));
}

char *goi_ios_cache_dir(void) {
    return goi_ios_copy_string(goi_ios_dir(NSCachesDirectory));
}

char *goi_ios_documents_dir(void) {
    return goi_ios_copy_string(goi_ios_dir(NSDocumentDirectory));
}

// --- Haptics, share, open URL ----------------------------------------------

void goi_ios_haptic(float strength, unsigned length_ms) {
    (void)length_ms;
    goi_ios_on_main(^{
        UIImpactFeedbackStyle style = UIImpactFeedbackStyleMedium;
        if (strength <= 0.35f) {
            style = UIImpactFeedbackStyleLight;
        } else if (strength >= 0.85f) {
            style = UIImpactFeedbackStyleHeavy;
        }
        UIImpactFeedbackGenerator *gen = [[UIImpactFeedbackGenerator alloc] initWithStyle:style];
        [gen prepare];
        [gen impactOccurred];
    });
}

int goi_ios_share(const char *text) {
    if (text == NULL) {
        return 0;
    }
    NSString *s = [NSString stringWithUTF8String:text];
    if (s == nil) {
        return 0;
    }
    goi_ios_on_main(^{
        UIViewController *vc = goi_ios_top_view_controller();
        if (vc == nil) {
            return;
        }
        UIActivityViewController *activity = [[UIActivityViewController alloc] initWithActivityItems:@[s] applicationActivities:nil];
        if (activity.popoverPresentationController != nil) {
            activity.popoverPresentationController.sourceView = vc.view;
            activity.popoverPresentationController.sourceRect = CGRectMake(CGRectGetMidX(vc.view.bounds), CGRectGetMidY(vc.view.bounds), 1, 1);
            activity.popoverPresentationController.permittedArrowDirections = 0;
        }
        [vc presentViewController:activity animated:YES completion:nil];
    });
    return 1;
}

int goi_ios_open_url(const char *url) {
    if (url == NULL) {
        return 0;
    }
    NSString *s = [NSString stringWithUTF8String:url];
    NSURL *u = s != nil ? [NSURL URLWithString:s] : nil;
    if (u == nil) {
        return 0;
    }
    goi_ios_on_main(^{
        [UIApplication.sharedApplication openURL:u options:@{} completionHandler:nil];
    });
    return 1;
}

int goi_ios_open_settings(void) {
    NSURL *u = [NSURL URLWithString:UIApplicationOpenSettingsURLString];
    if (u == nil) {
        return 0;
    }
    goi_ios_on_main(^{
        [UIApplication.sharedApplication openURL:u options:@{} completionHandler:nil];
    });
    return 1;
}

// --- Document picker -------------------------------------------------------

@interface GoiIOSPickerDelegate : NSObject <UIDocumentPickerDelegate>
@property(nonatomic, assign) BOOL saveMode;
@end

static GoiIOSPickerDelegate *goiPickerDelegate = nil;

@implementation GoiIOSPickerDelegate
- (void)finishPicked:(NSArray<NSURL *> *)urls {
    if (self.saveMode) {
        goiIosSaveDone(urls.count > 0 ? 1 : 0);
        goiPickerDelegate = nil;
        return;
    }
    NSMutableArray<NSString *> *paths = [NSMutableArray array];
    if (urls.count > 0) {
        NSString *dir = [NSTemporaryDirectory() stringByAppendingPathComponent:
            [NSString stringWithFormat:@"goi-pick-%@", NSUUID.UUID.UUIDString]];
        [[NSFileManager defaultManager] createDirectoryAtPath:dir withIntermediateDirectories:YES attributes:nil error:nil];
        for (NSURL *url in urls) {
            BOOL scoped = [url startAccessingSecurityScopedResource];
            NSString *dst = [dir stringByAppendingPathComponent:url.lastPathComponent.length > 0 ? url.lastPathComponent : @"file"];
            NSError *err = nil;
            if ([[NSFileManager defaultManager] copyItemAtURL:url toURL:[NSURL fileURLWithPath:dst] error:&err]) {
                [paths addObject:dst];
            }
            if (scoped) {
                [url stopAccessingSecurityScopedResource];
            }
        }
    }
    NSError *jsonErr = nil;
    NSData *json = [NSJSONSerialization dataWithJSONObject:paths options:0 error:&jsonErr];
    NSString *out = nil;
    if (json != nil) {
        out = [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
    }
    goiIosPickDone((char *)(out != nil ? out.UTF8String : "[]"));
    goiPickerDelegate = nil;
}

- (void)documentPicker:(UIDocumentPickerViewController *)controller didPickDocumentsAtURLs:(NSArray<NSURL *> *)urls {
    [self finishPicked:urls];
}

- (void)documentPickerWasCancelled:(UIDocumentPickerViewController *)controller {
    [self finishPicked:@[]];
}
@end

static NSArray<UTType *> *goi_ios_types_for_mime(const char *mime) {
    NSMutableArray<UTType *> *types = [NSMutableArray array];
    if (mime != NULL) {
        NSString *all = [NSString stringWithUTF8String:mime];
        for (NSString *part in [all componentsSeparatedByString:@","]) {
            NSString *m = [part stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
            if (m.length == 0 || [m isEqualToString:@"*/*"]) {
                continue;
            }
            UTType *t = [UTType typeWithMIMEType:m];
            if (t != nil) {
                [types addObject:t];
            }
        }
    }
    if (types.count == 0) {
        [types addObject:UTTypeItem];
    }
    return types;
}

void goi_ios_pick_files(const char *mime, int multiple) {
    NSArray<UTType *> *types = goi_ios_types_for_mime(mime);
    goi_ios_on_main(^{
        UIViewController *vc = goi_ios_top_view_controller();
        if (vc == nil) {
            goiIosPickDone("[]");
            return;
        }
        GoiIOSPickerDelegate *delegate = [GoiIOSPickerDelegate new];
        delegate.saveMode = NO;
        goiPickerDelegate = delegate;
        UIDocumentPickerViewController *picker = [[UIDocumentPickerViewController alloc] initForOpeningContentTypes:types asCopy:YES];
        picker.delegate = delegate;
        picker.allowsMultipleSelection = multiple != 0;
        [vc presentViewController:picker animated:YES completion:nil];
    });
}

void goi_ios_save_file(const char *name, const void *data, size_t len) {
    if (name == NULL) {
        name = "document";
    }
    NSString *base = [NSString stringWithUTF8String:name];
    if (base.length == 0) {
        base = @"document";
    }
    base = base.lastPathComponent;
    NSString *dir = [NSTemporaryDirectory() stringByAppendingPathComponent:
        [NSString stringWithFormat:@"goi-save-%@", NSUUID.UUID.UUIDString]];
    [[NSFileManager defaultManager] createDirectoryAtPath:dir withIntermediateDirectories:YES attributes:nil error:nil];
    NSString *path = [dir stringByAppendingPathComponent:base];
    NSData *payload = data != NULL ? [NSData dataWithBytes:data length:len] : [NSData data];
    if (![payload writeToFile:path atomically:YES]) {
        goiIosSaveDone(0);
        return;
    }
    NSURL *url = [NSURL fileURLWithPath:path];
    goi_ios_on_main(^{
        UIViewController *vc = goi_ios_top_view_controller();
        if (vc == nil) {
            goiIosSaveDone(0);
            return;
        }
        GoiIOSPickerDelegate *delegate = [GoiIOSPickerDelegate new];
        delegate.saveMode = YES;
        goiPickerDelegate = delegate;
        UIDocumentPickerViewController *picker = [[UIDocumentPickerViewController alloc] initForExportingURLs:@[url] asCopy:YES];
        picker.delegate = delegate;
        [vc presentViewController:picker animated:YES completion:nil];
    });
}

// --- Notifications ---------------------------------------------------------

@interface GoiIOSNotificationDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation GoiIOSNotificationDelegate
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler {
    completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList | UNNotificationPresentationOptionSound | UNNotificationPresentationOptionBadge);
}

- (void)userNotificationCenter:(UNUserNotificationCenter *)center
didReceiveNotificationResponse:(UNNotificationResponse *)response
         withCompletionHandler:(void (^)(void))completionHandler {
    NSDictionary *info = response.notification.request.content.userInfo;
    NSString *route = info[@"route"];
    if (route == nil && info[@"url"] != nil) {
        route = [info[@"url"] description];
    }
    if (route.length > 0) {
        goiIosNotificationTap((char *)route.UTF8String);
    }
    completionHandler();
}
@end

static GoiIOSNotificationDelegate *goiNotificationDelegate = nil;
static int goiNotificationCounter = 0;
static BOOL goiNotificationSetup = NO;

static void goi_ios_setup_notifications(void) {
    if (goiNotificationSetup) {
        return;
    }
    goiNotificationSetup = YES;
    goiNotificationDelegate = [GoiIOSNotificationDelegate new];
    [UNUserNotificationCenter currentNotificationCenter].delegate = goiNotificationDelegate;
}

void goi_ios_notify(const char *title, const char *body, long long fire_ms, int ident, int cancel) {
    goi_ios_on_main(^{
        goi_ios_setup_notifications();
        UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
        NSString *identifier = nil;
        if (ident != 0) {
            identifier = [NSString stringWithFormat:@"goi-sched-%d", ident];
        } else {
            identifier = [NSString stringWithFormat:@"goi-now-%d", ++goiNotificationCounter];
        }
        if (cancel) {
            [center removePendingNotificationRequestsWithIdentifiers:@[identifier]];
            [center removeDeliveredNotificationsWithIdentifiers:@[identifier]];
            return;
        }
        NSString *t = title != NULL ? [NSString stringWithUTF8String:title] : @"";
        NSString *b = body != NULL ? [NSString stringWithUTF8String:body] : @"";
        [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound | UNAuthorizationOptionBadge)
                              completionHandler:^(BOOL granted, NSError *err) {
            if (!granted) {
                return;
            }
            UNMutableNotificationContent *content = [UNMutableNotificationContent new];
            content.title = t;
            content.body = b;
            content.sound = [UNNotificationSound defaultSound];
            UNNotificationTrigger *trigger = nil;
            if (fire_ms > 0) {
                NSDate *date = [NSDate dateWithTimeIntervalSince1970:(fire_ms / 1000.0)];
                if (date.timeIntervalSinceNow > 0) {
                    NSDateComponents *comp = [[NSCalendar currentCalendar] components:(NSCalendarUnitYear | NSCalendarUnitMonth | NSCalendarUnitDay | NSCalendarUnitHour | NSCalendarUnitMinute | NSCalendarUnitSecond) fromDate:date];
                    trigger = [UNCalendarNotificationTrigger triggerWithDateMatchingComponents:comp repeats:NO];
                }
            }
            UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:identifier content:content trigger:trigger];
            [center addNotificationRequest:req withCompletionHandler:nil];
        }];
    });
}

void goi_ios_notify_set_badge(int badge) {
    goi_ios_on_main(^{
        goi_ios_setup_notifications();
        [UIApplication.sharedApplication setApplicationIconBadgeNumber:badge];
    });
}

// --- Permissions -----------------------------------------------------------

@interface GoiIOSAuthDelegate : NSObject <CLLocationManagerDelegate>
@property(nonatomic, strong) CLLocationManager *manager;
@property(nonatomic, strong) dispatch_semaphore_t sem;
@property(nonatomic, assign) BOOL done;
@property(nonatomic, assign) BOOL granted;
@property(nonatomic, assign) BOOL wantAlways;
@end

@implementation GoiIOSAuthDelegate
- (void)locationManagerDidChangeAuthorization:(CLLocationManager *)manager {
    CLAuthorizationStatus st = manager.authorizationStatus;
    if (st == kCLAuthorizationStatusNotDetermined) {
        return;
    }
    if (self.done) {
        return;
    }
    self.done = YES;
    self.granted = (st == kCLAuthorizationStatusAuthorizedWhenInUse || st == kCLAuthorizationStatusAuthorizedAlways);
    dispatch_semaphore_signal(self.sem);
}
@end

static int goi_ios_auth_status(NSString *name) {
    if ([name isEqualToString:@"camera"] || [name isEqualToString:@"microphone"]) {
        AVMediaType type = [name isEqualToString:@"camera"] ? AVMediaTypeVideo : AVMediaTypeAudio;
        switch ([AVCaptureDevice authorizationStatusForMediaType:type]) {
            case AVAuthorizationStatusAuthorized: return 1;
            case AVAuthorizationStatusDenied: return 2;
            case AVAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"photos"] || [name isEqualToString:@"photolibrary"] || [name isEqualToString:@"photosadd"]) {
        BOOL addOnly = [name isEqualToString:@"photosadd"];
        if (@available(iOS 14, *)) {
            PHAuthorizationStatus st = [PHPhotoLibrary authorizationStatusForAccessLevel:addOnly ? PHAccessLevelAddOnly : PHAccessLevelReadWrite];
            switch (st) {
                case PHAuthorizationStatusAuthorized: return 1;
                case PHAuthorizationStatusDenied: return 2;
                case PHAuthorizationStatusRestricted: return 3;
                case PHAuthorizationStatusLimited: return 1;
                default: return 0;
            }
        }
        switch ([PHPhotoLibrary authorizationStatus]) {
            case PHAuthorizationStatusAuthorized: return 1;
            case PHAuthorizationStatusDenied: return 2;
            case PHAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"location"] || [name isEqualToString:@"locationwheninuse"] || [name isEqualToString:@"locationalways"]) {
        CLAuthorizationStatus st = CLLocationManager.locationServicesEnabled ? CLLocationManager.authorizationStatus : kCLAuthorizationStatusDenied;
        switch (st) {
            case kCLAuthorizationStatusAuthorizedWhenInUse:
            case kCLAuthorizationStatusAuthorizedAlways: return 1;
            case kCLAuthorizationStatusDenied: return 2;
            case kCLAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"notifications"]) {
        __block int status = 0;
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [UNUserNotificationCenter.currentNotificationCenter getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *settings) {
            switch (settings.authorizationStatus) {
                case UNAuthorizationStatusAuthorized:
                case UNAuthorizationStatusProvisional:
                case UNAuthorizationStatusEphemeral: status = 1; break;
                case UNAuthorizationStatusDenied: status = 2; break;
                default: status = 0; break;
            }
            dispatch_semaphore_signal(sem);
        }];
        goi_ios_wait_sem(sem, 2.0);
        return status;
    }
    if ([name isEqualToString:@"contacts"]) {
        switch ([CNContactStore authorizationStatusForEntityType:CNEntityTypeContacts]) {
            case CNAuthorizationStatusAuthorized: return 1;
            case CNAuthorizationStatusDenied: return 2;
            case CNAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"calendar"] || [name isEqualToString:@"reminders"]) {
        EKAuthorizationStatus st = [EKEventStore authorizationStatusForEntityType:
            [name isEqualToString:@"calendar"] ? EKEntityTypeEvent : EKEntityTypeReminder];
        switch (st) {
            case EKAuthorizationStatusFullAccess: return 1;
            case EKAuthorizationStatusDenied: return 2;
            case EKAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"motion"]) {
        CMAuthorizationStatus st = [CMMotionActivityManager authorizationStatus];
        switch (st) {
            case CMAuthorizationStatusAuthorized: return 1;
            case CMAuthorizationStatusDenied: return 2;
            case CMAuthorizationStatusRestricted: return 3;
            default: return 0;
        }
    }
    if ([name isEqualToString:@"bluetooth"]) {
        CBManagerAuthorization st = [CBManager authorization];
        switch (st) {
            case CBManagerAuthorizationAllowedAlways: return 1;
            case CBManagerAuthorizationDenied: return 2;
            case CBManagerAuthorizationRestricted: return 3;
            default: return 0;
        }
    }
    return 1;
}

int goi_ios_permission_status(const char *name) {
    if (name == NULL) {
        return 1;
    }
    __block int out = 1;
    NSString *n = [[NSString stringWithUTF8String:name] lowercaseString];
    if ([NSThread isMainThread]) {
        out = goi_ios_auth_status(n);
    } else {
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        dispatch_async(dispatch_get_main_queue(), ^{
            out = goi_ios_auth_status(n);
            dispatch_semaphore_signal(sem);
        });
        if (!goi_ios_wait_sem(sem, 2.0)) {
            return 1;
        }
    }
    return out;
}

int goi_ios_request_permission(const char *name, double timeout_sec) {
    if (name == NULL) {
        return 1;
    }
    NSString *n = [[NSString stringWithUTF8String:name] lowercaseString];
    int current = goi_ios_permission_status(name);
    if (current != 0) {
        return current == 1;
    }
    if (timeout_sec <= 0) {
        timeout_sec = 60;
    }
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block BOOL granted = NO;

    if ([n isEqualToString:@"camera"] || [n isEqualToString:@"microphone"]) {
        AVMediaType type = [n isEqualToString:@"camera"] ? AVMediaTypeVideo : AVMediaTypeAudio;
        [AVCaptureDevice requestAccessForMediaType:type completionHandler:^(BOOL ok) {
            granted = ok;
            dispatch_semaphore_signal(sem);
        }];
        goi_ios_wait_sem(sem, timeout_sec);
        return granted;
    }
    if ([n isEqualToString:@"photos"] || [n isEqualToString:@"photolibrary"] || [n isEqualToString:@"photosadd"]) {
        BOOL addOnly = [n isEqualToString:@"photosadd"];
        if (@available(iOS 14, *)) {
            [PHPhotoLibrary requestAuthorizationForAccessLevel:addOnly ? PHAccessLevelAddOnly : PHAccessLevelReadWrite handler:^(PHAuthorizationStatus st) {
                granted = (st == PHAuthorizationStatusAuthorized || st == PHAuthorizationStatusLimited);
                dispatch_semaphore_signal(sem);
            }];
        } else {
            [PHPhotoLibrary requestAuthorization:^(PHAuthorizationStatus st) {
                granted = (st == PHAuthorizationStatusAuthorized);
                dispatch_semaphore_signal(sem);
            }];
        }
        goi_ios_wait_sem(sem, timeout_sec);
        return granted;
    }
    if ([n isEqualToString:@"notifications"]) {
        [[UNUserNotificationCenter currentNotificationCenter] requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound | UNAuthorizationOptionBadge)
            completionHandler:^(BOOL ok, NSError *err) {
                granted = ok;
                dispatch_semaphore_signal(sem);
            }];
        goi_ios_wait_sem(sem, timeout_sec);
        return granted;
    }
    if ([n isEqualToString:@"location"] || [n isEqualToString:@"locationwheninuse"] || [n isEqualToString:@"locationalways"]) {
        static GoiIOSAuthDelegate *goiLocationAuth = nil;
        dispatch_async(dispatch_get_main_queue(), ^{
            GoiIOSAuthDelegate *delegate = [GoiIOSAuthDelegate new];
            goiLocationAuth = delegate;
            delegate.sem = sem;
            delegate.wantAlways = [n isEqualToString:@"locationalways"];
            delegate.manager = [CLLocationManager new];
            delegate.manager.delegate = delegate;
            if (delegate.wantAlways) {
                [delegate.manager requestAlwaysAuthorization];
            } else {
                [delegate.manager requestWhenInUseAuthorization];
            }
        });
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:timeout_sec];
        while ((goiLocationAuth == nil || !goiLocationAuth.done) && [deadline timeIntervalSinceNow] > 0) {
            CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, true);
        }
        BOOL ok = goiLocationAuth != nil && goiLocationAuth.done && goiLocationAuth.granted;
        goiLocationAuth = nil;
        return ok;
    }
    if ([n isEqualToString:@"contacts"]) {
        [[CNContactStore new] requestAccessForEntityType:CNEntityTypeContacts completionHandler:^(BOOL ok, NSError *err) {
            granted = ok;
            dispatch_semaphore_signal(sem);
        }];
        goi_ios_wait_sem(sem, timeout_sec);
        return granted;
    }
    if ([n isEqualToString:@"calendar"] || [n isEqualToString:@"reminders"]) {
        EKEventStore *store = [EKEventStore new];
        BOOL calendar = [n isEqualToString:@"calendar"];
        if (@available(iOS 17, *)) {
            if (calendar) {
                [store requestFullAccessToEventsWithCompletion:^(BOOL ok, NSError *err) {
                    granted = ok;
                    dispatch_semaphore_signal(sem);
                }];
            } else {
                [store requestFullAccessToRemindersWithCompletion:^(BOOL ok, NSError *err) {
                    granted = ok;
                    dispatch_semaphore_signal(sem);
                }];
            }
        }
        goi_ios_wait_sem(sem, timeout_sec);
        return granted;
    }
    if ([n isEqualToString:@"bluetooth"]) {
        __block CBCentralManager *mgr = nil;
        dispatch_async(dispatch_get_main_queue(), ^{
            mgr = [[CBCentralManager alloc] initWithDelegate:nil queue:nil options:@{CBCentralManagerOptionShowPowerAlertKey: @NO}];
        });
        NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:timeout_sec > 5 ? 5 : timeout_sec];
        while ([deadline timeIntervalSinceNow] > 0) {
            CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, true);
            int st = goi_ios_permission_status(name);
            if (st != 0) {
                return st == 1;
            }
        }
        return goi_ios_permission_status(name) == 1;
    }
    if ([n isEqualToString:@"motion"]) {
        return goi_ios_permission_status(name) == 1;
    }
    if ([n isEqualToString:@"faceid"]) {
        return goi_ios_biometric_available();
    }
    return 1;
}

// --- Keychain and biometrics ----------------------------------------------

static NSMutableDictionary *goi_ios_keychain_query(NSString *service, NSString *key) {
    NSMutableDictionary *query = [NSMutableDictionary dictionary];
    query[(__bridge id)kSecClass] = (__bridge id)kSecClassGenericPassword;
    query[(__bridge id)kSecAttrService] = service;
    query[(__bridge id)kSecAttrAccount] = key;
    return query;
}

int goi_ios_keychain_set(const char *service, const char *key, const char *value) {
    if (service == NULL || key == NULL || value == NULL) {
        return errSecParam;
    }
    NSString *s = [NSString stringWithUTF8String:service];
    NSString *k = [NSString stringWithUTF8String:key];
    NSData *data = [NSData dataWithBytes:value length:strlen(value)];
    NSMutableDictionary *query = [goi_ios_keychain_query(s, k) mutableCopy];
    SecItemDelete((__bridge CFDictionaryRef)query);
    NSMutableDictionary *item = [query mutableCopy];
    item[(__bridge id)kSecValueData] = data;
    item[(__bridge id)kSecAttrAccessible] = (__bridge id)kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly;
    OSStatus status = SecItemAdd((__bridge CFDictionaryRef)item, NULL);
    return (int)status;
}

char *goi_ios_keychain_get(const char *service, const char *key) {
    if (service == NULL || key == NULL) {
        return NULL;
    }
    NSMutableDictionary *query = [goi_ios_keychain_query([NSString stringWithUTF8String:service], [NSString stringWithUTF8String:key]) mutableCopy];
    query[(__bridge id)kSecReturnData] = @YES;
    query[(__bridge id)kSecMatchLimit] = (__bridge id)kSecMatchLimitOne;
    CFTypeRef result = NULL;
    OSStatus status = SecItemCopyMatching((__bridge CFDictionaryRef)query, &result);
    if (status != errSecSuccess || result == NULL) {
        return NULL;
    }
    NSData *data = (__bridge_transfer NSData *)result;
    NSString *s = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    return goi_ios_copy_string(s);
}

int goi_ios_keychain_delete(const char *service, const char *key) {
    if (service == NULL || key == NULL) {
        return errSecParam;
    }
    return (int)SecItemDelete((__bridge CFDictionaryRef)goi_ios_keychain_query([NSString stringWithUTF8String:service], [NSString stringWithUTF8String:key]));
}

int goi_ios_biometric_available(void) {
    LAContext *ctx = [LAContext new];
    NSError *err = nil;
    return [ctx canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics error:&err] ? 1 : 0;
}

int goi_ios_authenticate(const char *reason, double timeout_sec) {
    if (reason == NULL) {
        reason = "";
    }
    LAContext *ctx = [LAContext new];
    NSError *err = nil;
    if (![ctx canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics error:&err]) {
        return -1;
    }
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block BOOL ok = NO;
    [ctx evaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics localizedReason:[NSString stringWithUTF8String:reason]
            reply:^(BOOL success, NSError *error) {
                ok = success;
                dispatch_semaphore_signal(sem);
            }];
    if (!goi_ios_wait_sem(sem, timeout_sec > 0 ? timeout_sec : 60)) {
        return 0;
    }
    return ok ? 1 : 0;
}

// --- Location --------------------------------------------------------------

@interface GoiIOSLocationDelegate : NSObject <CLLocationManagerDelegate>
@property(nonatomic, strong) CLLocationManager *manager;
@property(nonatomic, strong) dispatch_semaphore_t sem;
@property(nonatomic, assign) BOOL done;
@property(nonatomic, assign) BOOL success;
@property(nonatomic, assign) double lat;
@property(nonatomic, assign) double lon;
@property(nonatomic, assign) double acc;
@property(nonatomic, assign) long long whenMs;
@property(nonatomic, strong) NSString *reason;
@end

@implementation GoiIOSLocationDelegate
- (void)finish:(BOOL)ok reason:(NSString *)reason {
    if (self.done) return;
    self.done = YES;
    self.success = ok;
    self.reason = reason;
    dispatch_semaphore_signal(self.sem);
}
- (void)locationManager:(CLLocationManager *)manager didUpdateLocations:(NSArray<CLLocation *> *)locations {
    CLLocation *loc = locations.lastObject;
    if (loc == nil) return;
    self.lat = loc.coordinate.latitude;
    self.lon = loc.coordinate.longitude;
    self.acc = loc.horizontalAccuracy;
    self.whenMs = (long long)(loc.timestamp.timeIntervalSince1970 * 1000.0);
    [manager stopUpdatingLocation];
    [self finish:YES reason:nil];
}
- (void)locationManager:(CLLocationManager *)manager didFailWithError:(NSError *)error {
    [manager stopUpdatingLocation];
    NSString *reason = @"unavailable";
    if (error.code == kCLErrorDenied) reason = @"denied";
    [self finish:NO reason:reason];
}
- (void)locationManagerDidChangeAuthorization:(CLLocationManager *)manager {
    CLAuthorizationStatus st = manager.authorizationStatus;
    if (st == kCLAuthorizationStatusDenied || st == kCLAuthorizationStatusRestricted) {
        [self finish:NO reason:@"denied"];
    } else if (st == kCLAuthorizationStatusNotDetermined) {
        return;
    }
}
@end

int goi_ios_location_enabled(void) {
    return CLLocationManager.locationServicesEnabled ? 1 : 0;
}

int goi_ios_locate(double timeout_sec, int coarse, double *lat, double *lon, double *acc,
                   long long *when_ms, char *reason, size_t reason_len) {
    if (reason != NULL && reason_len > 0) {
        reason[0] = 0;
    }
    if (!CLLocationManager.locationServicesEnabled) {
        if (reason != NULL && reason_len > 0) {
            snprintf(reason, reason_len, "%s", "disabled");
        }
        return 3;
    }
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block GoiIOSLocationDelegate *delegate = nil;
    dispatch_async(dispatch_get_main_queue(), ^{
        delegate = [GoiIOSLocationDelegate new];
        delegate.sem = sem;
        delegate.manager = [CLLocationManager new];
        delegate.manager.delegate = delegate;
        delegate.manager.desiredAccuracy = coarse ? kCLLocationAccuracyKilometer : kCLLocationAccuracyBest;
        CLAuthorizationStatus st = delegate.manager.authorizationStatus;
        if (st == kCLAuthorizationStatusDenied || st == kCLAuthorizationStatusRestricted) {
            [delegate finish:NO reason:@"denied"];
            return;
        }
        if (st == kCLAuthorizationStatusNotDetermined) {
            [delegate.manager requestWhenInUseAuthorization];
        }
        [delegate.manager startUpdatingLocation];
    });
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:timeout_sec > 0 ? timeout_sec : 15.0];
    while ((delegate == nil || !delegate.done) && [deadline timeIntervalSinceNow] > 0) {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, true);
    }
    if (delegate == nil) {
        if (reason != NULL && reason_len > 0) snprintf(reason, reason_len, "%s", "unavailable");
        return 2;
    }
    if (!delegate.done) {
        [delegate.manager stopUpdatingLocation];
        if (reason != NULL && reason_len > 0) snprintf(reason, reason_len, "%s", "timeout");
        return 1;
    }
    if (!delegate.success) {
        if (reason != NULL && reason_len > 0) {
            snprintf(reason, reason_len, "%s", delegate.reason != nil ? delegate.reason.UTF8String : "unavailable");
        }
        return delegate.reason != nil && [delegate.reason isEqualToString:@"denied"] ? 2 : 1;
    }
    if (lat) *lat = delegate.lat;
    if (lon) *lon = delegate.lon;
    if (acc) *acc = delegate.acc;
    if (when_ms) *when_ms = delegate.whenMs;
    return 0;
}

// --- Sensors (CoreMotion) --------------------------------------------------

static CMMotionManager *goiMotionManager = nil;
static double goiAccel[3];
static double goiGyro[3];
static double goiMag[3];
static double goiQuat[4];
static double goiPressure = 0;
static int goiSensorFlags = 0; // bit0 accel, bit1 gyro, bit2 mag, bit3 quat, bit4 pressure

static void goi_ios_sensors_reset(void) {
    for (int i = 0; i < 3; i++) { goiAccel[i] = 0; goiGyro[i] = 0; goiMag[i] = 0; }
    for (int i = 0; i < 4; i++) goiQuat[i] = 0;
    goiPressure = 0;
    goiSensorFlags = 0;
}

int goi_ios_sensors_start(void) {
    if (goiMotionManager != nil) {
        return 1;
    }
    goiMotionManager = [CMMotionManager new];
    goi_ios_sensors_reset();
    NSOperationQueue *queue = [NSOperationQueue new];
    queue.maxConcurrentOperationCount = 1;
    if (goiMotionManager.deviceMotionAvailable) {
        goiSensorFlags |= (1 << 3);
        goiMotionManager.deviceMotionUpdateInterval = 1.0 / 30.0;
        [goiMotionManager startDeviceMotionUpdatesToQueue:queue withHandler:^(CMDeviceMotion *motion, NSError *error) {
            if (motion == nil) return;
            CMAcceleration a = motion.userAcceleration;
            double g = 9.80665;
            double gravityZ = motion.gravity.z;
            // Combine user acceleration and gravity for a usable accelerometer value.
            goiAccel[0] = a.x * g;
            goiAccel[1] = a.y * g;
            goiAccel[2] = (a.z + (1.0 - gravityZ)) * g;
            goiGyro[0] = motion.rotationRate.x;
            goiGyro[1] = motion.rotationRate.y;
            goiGyro[2] = motion.rotationRate.z;
            goiQuat[0] = motion.attitude.quaternion.x;
            goiQuat[1] = motion.attitude.quaternion.y;
            goiQuat[2] = motion.attitude.quaternion.z;
            goiQuat[3] = motion.attitude.quaternion.w;
            goiSensorFlags |= 1 | 2 | 4;
        }];
    } else {
        if (goiMotionManager.accelerometerAvailable) {
            goiSensorFlags |= 1;
            goiMotionManager.accelerometerUpdateInterval = 1.0 / 30.0;
            [goiMotionManager startAccelerometerUpdatesToQueue:queue withHandler:^(CMAccelerometerData *data, NSError *error) {
                if (data == nil) return;
                goiAccel[0] = data.acceleration.x * 9.80665;
                goiAccel[1] = data.acceleration.y * 9.80665;
                goiAccel[2] = data.acceleration.z * 9.80665;
            }];
        }
        if (goiMotionManager.gyroAvailable) {
            goiSensorFlags |= 2;
            goiMotionManager.gyroUpdateInterval = 1.0 / 30.0;
            [goiMotionManager startGyroUpdatesToQueue:queue withHandler:^(CMGyroData *data, NSError *error) {
                if (data == nil) return;
                goiGyro[0] = data.rotationRate.x;
                goiGyro[1] = data.rotationRate.y;
                goiGyro[2] = data.rotationRate.z;
            }];
        }
    }
    if (goiMotionManager.magnetometerAvailable) {
        goiSensorFlags |= 4;
        goiMotionManager.magnetometerUpdateInterval = 1.0 / 30.0;
        [goiMotionManager startMagnetometerUpdatesToQueue:queue withHandler:^(CMMagnetometerData *data, NSError *error) {
            if (data == nil) return;
            goiMag[0] = data.magneticField.x;
            goiMag[1] = data.magneticField.y;
            goiMag[2] = data.magneticField.z;
        }];
    }
    if (goiMotionManager.deviceMotionAvailable) {
        // Barometer updates are available through CMAltimeter on iPhone.
        if ([CMAltimeter isRelativeAltitudeAvailable]) {
            goiSensorFlags |= (1 << 4);
            [[CMAltimeter new] startRelativeAltitudeUpdatesToQueue:queue withHandler:^(CMAltitudeData *data, NSError *error) {
                if (data == nil) return;
                goiPressure = data.pressure.doubleValue * 10.0; // kPa -> hPa
            }];
        }
    }
    return 1;
}

void goi_ios_sensors_stop(void) {
    if (goiMotionManager != nil) {
        [goiMotionManager stopDeviceMotionUpdates];
        [goiMotionManager stopAccelerometerUpdates];
        [goiMotionManager stopGyroUpdates];
        [goiMotionManager stopMagnetometerUpdates];
        goiMotionManager = nil;
    }
    goi_ios_sensors_reset();
}

void goi_ios_sensors_read(double *accel3, double *gyro3, double *mag3, double *quat4,
                          double *pressure, int *flags) {
    if (accel3) for (int i = 0; i < 3; i++) accel3[i] = goiAccel[i];
    if (gyro3) for (int i = 0; i < 3; i++) gyro3[i] = goiGyro[i];
    if (mag3) for (int i = 0; i < 3; i++) mag3[i] = goiMag[i];
    if (quat4) for (int i = 0; i < 4; i++) quat4[i] = goiQuat[i];
    if (pressure) *pressure = goiPressure;
    if (flags) *flags = goiSensorFlags;
}

// --- Printing --------------------------------------------------------------

void goi_ios_print(const void *data, size_t len, const char *name) {
    NSData *payload = data != NULL ? [NSData dataWithBytes:data length:len] : [NSData data];
    NSString *base = name != NULL ? [NSString stringWithUTF8String:name] : @"document.pdf";
    if (base.length == 0) base = @"document.pdf";
    base = base.lastPathComponent;
    if (![base.lowercaseString hasSuffix:@".pdf"]) {
        base = [base stringByAppendingString:@".pdf"];
    }
    NSString *dir = [NSTemporaryDirectory() stringByAppendingPathComponent:
        [NSString stringWithFormat:@"goi-print-%@", NSUUID.UUID.UUIDString]];
    [[NSFileManager defaultManager] createDirectoryAtPath:dir withIntermediateDirectories:YES attributes:nil error:nil];
    NSString *path = [dir stringByAppendingPathComponent:base];
    if (![payload writeToFile:path atomically:YES]) {
        goiIosPrintDone(0);
        return;
    }
    NSURL *url = [NSURL fileURLWithPath:path];
    goi_ios_on_main(^{
        UIViewController *vc = goi_ios_top_view_controller();
        if (vc == nil) {
            goiIosPrintDone(0);
            return;
        }
        UIPrintInteractionController *print = [UIPrintInteractionController sharedPrintController];
        print.printingItem = url;
        void (^completion)(UIPrintInteractionController *, BOOL, NSError *) = ^(UIPrintInteractionController *c, BOOL completed, NSError *error) {
            goiIosPrintDone(completed ? 1 : 0);
        };
        if (UI_USER_INTERFACE_IDIOM() == UIUserInterfaceIdiomPad) {
            [print presentFromRect:CGRectMake(CGRectGetMidX(vc.view.bounds), CGRectGetMidY(vc.view.bounds), 1, 1)
                            inView:vc.view animated:YES completionHandler:completion];
        } else {
            [print presentAnimated:YES completionHandler:completion];
        }
    });
}


// --- Media session ---------------------------------------------------------

static BOOL goiMediaCommandsInstalled = NO;
static void goi_ios_audio_interrupt_setup(void);

static void goi_ios_media_setup_commands(void) {
    if (goiMediaCommandsInstalled) {
        return;
    }
    goiMediaCommandsInstalled = YES;
    goi_ios_audio_interrupt_setup();
    MPRemoteCommandCenter *center = [MPRemoteCommandCenter sharedCommandCenter];
    center.playCommand.enabled = YES;
    center.pauseCommand.enabled = YES;
    center.togglePlayPauseCommand.enabled = YES;
    center.stopCommand.enabled = YES;
    center.nextTrackCommand.enabled = NO;
    center.previousTrackCommand.enabled = NO;
    center.changePlaybackPositionCommand.enabled = YES;

    [center.playCommand addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *event) {
        goiIosMediaCommand((char *)"play", 0);
        return MPRemoteCommandHandlerStatusSuccess;
    }];
    [center.pauseCommand addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *event) {
        goiIosMediaCommand((char *)"pause", 0);
        return MPRemoteCommandHandlerStatusSuccess;
    }];
    [center.togglePlayPauseCommand addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *event) {
        goiIosMediaCommand((char *)"toggle", 0);
        return MPRemoteCommandHandlerStatusSuccess;
    }];
    [center.stopCommand addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *event) {
        goiIosMediaCommand((char *)"stop", 0);
        return MPRemoteCommandHandlerStatusSuccess;
    }];
    [center.changePlaybackPositionCommand addTargetWithHandler:^MPRemoteCommandHandlerStatus(MPRemoteCommandEvent *event) {
        MPChangePlaybackPositionCommandEvent *e = (MPChangePlaybackPositionCommandEvent *)event;
        goiIosMediaCommand((char *)"seek", (long long)(e.positionTime * 1000.0));
        return MPRemoteCommandHandlerStatusSuccess;
    }];
}

void goi_ios_media_set(int enabled, int playing, long long position_ms, long long duration_ms,
                       const char *title, const char *artist) {
    if (!enabled) {
        goi_ios_on_main(^{
            MPNowPlayingInfoCenter.defaultCenter.nowPlayingInfo = nil;
            MPNowPlayingInfoCenter.defaultCenter.playbackState = MPNowPlayingPlaybackStateStopped;
        });
        return;
    }
    NSString *t = title != NULL ? [NSString stringWithUTF8String:title] : @"";
    NSString *a = artist != NULL ? [NSString stringWithUTF8String:artist] : @"";
    double pos = (double)position_ms / 1000.0;
    double dur = (double)duration_ms / 1000.0;
    goi_ios_on_main(^{
        goi_ios_media_setup_commands();
        AVAudioSession *session = [AVAudioSession sharedInstance];
        [session setCategory:AVAudioSessionCategoryPlayback error:nil];
        [session setActive:YES error:nil];
        NSMutableDictionary *info = [NSMutableDictionary dictionary];
        info[MPMediaItemPropertyTitle] = t;
        info[MPMediaItemPropertyArtist] = a;
        info[MPMediaItemPropertyPlaybackDuration] = @(dur);
        info[MPNowPlayingInfoPropertyElapsedPlaybackTime] = @(pos);
        info[MPNowPlayingInfoPropertyPlaybackRate] = @(playing ? 1.0 : 0.0);
        MPNowPlayingInfoCenter.defaultCenter.nowPlayingInfo = info;
        MPNowPlayingInfoCenter.defaultCenter.playbackState = playing ? MPNowPlayingPlaybackStatePlaying : MPNowPlayingPlaybackStatePaused;
    });
}


// --- Push notifications (APNs) ---------------------------------------------

static BOOL goiPushSetup = NO;

static NSString *goi_ios_hex_string(NSData *data) {
    const unsigned char *bytes = data.bytes;
    NSMutableString *out = [NSMutableString stringWithCapacity:data.length * 2];
    for (NSUInteger i = 0; i < data.length; i++) {
        [out appendFormat:@"%02x", bytes[i]];
    }
    return out;
}

void goi_ios_push_enable(void) {
    goi_ios_on_main(^{
        goi_ios_setup_notifications();
        if (!goiPushSetup) {
            goiPushSetup = YES;
            for (NSString *className in @[@"SDLUIKitSceneDelegate", @"SDLUIKitDelegate"]) {
                Class cls = NSClassFromString(className);
                if (cls == Nil) continue;
                class_addMethod(cls, @selector(application:didRegisterForRemoteNotificationsWithDeviceToken:),
                    imp_implementationWithBlock(^(id self, UIApplication *app, NSData *token) {
                        (void)self; (void)app;
                        NSString *hex = goi_ios_hex_string(token);
                        goiIosPushToken((char *)hex.UTF8String);
                    }), "v@:@:@");
                class_addMethod(cls, @selector(application:didFailToRegisterForRemoteNotificationsWithError:),
                    imp_implementationWithBlock(^(id self, UIApplication *app, NSError *error) {
                        (void)self; (void)app;
                        NSString *msg = error.localizedDescription ?: @"registration failed";
                        goiIosPushError((char *)msg.UTF8String);
                    }), "v@:@:@");
                class_addMethod(cls, @selector(application:didReceiveRemoteNotification:fetchCompletionHandler:),
                    imp_implementationWithBlock(^(id self, UIApplication *app, NSDictionary *userInfo, void (^completion)(UIBackgroundFetchResult)) {
                        (void)self; (void)app;
                        NSData *json = [NSJSONSerialization dataWithJSONObject:(userInfo ?: @{}) options:0 error:nil];
                        if (json != nil) {
                            NSString *text = [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
                            if (text != nil) {
                                goiIosPushMessage((char *)text.UTF8String);
                            }
                        }
                        completion(UIBackgroundFetchResultNewData);
                    }), "v@:@@@?");
            }
            NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
            [center addObserverForName:UIApplicationDidFinishLaunchingNotification object:nil queue:[NSOperationQueue mainQueue]
                            usingBlock:^(NSNotification *note) {
                UIApplicationShortcutItem *item = note.userInfo[UIApplicationLaunchOptionsShortcutItemKey];
                if (item != nil) {
                    id value = item.userInfo[@"url"];
                    NSString *url = [value isKindOfClass:[NSString class]] ? (NSString *)value : @"";
                    goiIosShortcutClick((char *)item.type.UTF8String, (char *)url.UTF8String);
                }
            }];
        }
        UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
        [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound | UNAuthorizationOptionBadge)
                              completionHandler:^(BOOL granted, NSError *error) {
            if (!granted) {
                return;
            }
            dispatch_async(dispatch_get_main_queue(), ^{
                [UIApplication.sharedApplication registerForRemoteNotifications];
            });
        }];
    });
}

// --- Home screen shortcuts -------------------------------------------------

static NSMutableDictionary<NSString *, UIApplicationShortcutItem *> *goiShortcutMap = nil;

static void goi_ios_shortcuts_apply(NSDictionary *request) {
    if (goiShortcutMap == nil) {
        goiShortcutMap = [NSMutableDictionary dictionary];
    }
    NSString *op = request[@"op"];
    NSArray *shortcuts = request[@"shortcuts"];
    if ([op isEqualToString:@"set"] || [op isEqualToString:@"clear"]) {
        [goiShortcutMap removeAllObjects];
    }
    if ([op isEqualToString:@"remove"]) {
        for (NSString *ident in request[@"ids"]) {
            [goiShortcutMap removeObjectForKey:ident];
        }
    }
    if (shortcuts != nil && ![op isEqualToString:@"remove"] && ![op isEqualToString:@"clear"]) {
        for (NSDictionary *d in shortcuts) {
            NSString *ident = d[@"id"];
            if (ident.length == 0) continue;
            NSString *title = d[@"shortLabel"];
            if (title.length == 0) title = ident;
            NSString *subtitle = d[@"longLabel"];
            if (subtitle.length == 0) subtitle = d[@"description"];
            NSString *url = d[@"url"];
            UIApplicationShortcutItem *item = [[UIApplicationShortcutItem alloc] initWithType:ident localizedTitle:title localizedSubtitle:subtitle icon:nil userInfo:url.length > 0 ? @{@"url": url} : nil];
            goiShortcutMap[ident] = item;
        }
    }
    UIApplication.sharedApplication.shortcutItems = goiShortcutMap.allValues;
}

void goi_ios_shortcuts_set(const char *request_json) {
    if (request_json == NULL) return;
    NSString *text = [NSString stringWithUTF8String:request_json];
    NSData *data = [text dataUsingEncoding:NSUTF8StringEncoding];
    NSDictionary *request = data != nil ? [NSJSONSerialization JSONObjectWithData:data options:0 error:nil] : nil;
    if (![request isKindOfClass:[NSDictionary class]]) return;
    goi_ios_on_main(^{
        for (NSString *className in @[@"SDLUIKitSceneDelegate", @"SDLUIKitDelegate"]) {
            Class cls = NSClassFromString(className);
            if (cls == Nil) continue;
            class_addMethod(cls, @selector(application:performActionForShortcutItem:completionHandler:),
                imp_implementationWithBlock(^(id self, UIApplication *app, UIApplicationShortcutItem *item, void (^completion)(BOOL)) {
                    (void)self; (void)app;
                    id value = item.userInfo[@"url"];
                    NSString *url = [value isKindOfClass:[NSString class]] ? (NSString *)value : @"";
                    goiIosShortcutClick((char *)item.type.UTF8String, (char *)url.UTF8String);
                    completion(YES);
                }), "v@:@@@?");
        }
        goi_ios_shortcuts_apply(request);
    });
}

// --- Accessibility ---------------------------------------------------------

void goi_ios_announce(const char *text) {
    if (text == NULL) return;
    NSString *message = [NSString stringWithUTF8String:text];
    if (message.length == 0) return;
    goi_ios_on_main(^{
        UIAccessibilityPostNotification(UIAccessibilityAnnouncementNotification, message);
    });
}

// --- Background execution --------------------------------------------------

static UIBackgroundTaskIdentifier goiBackgroundTask = 0;
static BOOL goiBackgroundActive = NO;
static BOOL goiBackgroundRegistered = NO;
static NSString *goiBackgroundIdentifier = nil;

void goi_ios_bg_update(int active) {
    goi_ios_on_main(^{
        if (active && !goiBackgroundActive) {
            goiBackgroundActive = YES;
            goiBackgroundTask = [UIApplication.sharedApplication beginBackgroundTaskWithName:@"goi-background" expirationHandler:^{
                if (goiBackgroundActive) {
                    [UIApplication.sharedApplication endBackgroundTask:goiBackgroundTask];
                    goiBackgroundTask = 0;
                    goiBackgroundActive = NO;
                }
            }];
        } else if (!active && goiBackgroundActive) {
            [UIApplication.sharedApplication endBackgroundTask:goiBackgroundTask];
            goiBackgroundTask = 0;
            goiBackgroundActive = NO;
        }
    });
}

static void goi_ios_schedule_bg_refresh(void) {
    if (goiBackgroundIdentifier.length == 0) return;
    if (@available(iOS 13, *)) {
        BGAppRefreshTaskRequest *request = [[BGAppRefreshTaskRequest alloc] initWithIdentifier:goiBackgroundIdentifier];
        request.earliestBeginDate = [NSDate dateWithTimeIntervalSinceNow:15 * 60];
        NSError *error = nil;
        [BGTaskScheduler.sharedScheduler submitTaskRequest:request error:&error];
    }
}

void goi_ios_bg_register(const char *identifier) {
    if (identifier == NULL) return;
    goiBackgroundIdentifier = [NSString stringWithUTF8String:identifier];
    if (goiBackgroundRegistered) return;
    goiBackgroundRegistered = YES;
    if (@available(iOS 13, *)) {
        NSString *ident = goiBackgroundIdentifier;
        NSError *error = nil;
        BOOL ok = [BGTaskScheduler.sharedScheduler registerForTaskWithIdentifier:ident usingQueue:nil launchHandler:^(__kindof BGTask *task) {
            goiIosBackgroundWake();
            goi_ios_schedule_bg_refresh();
            [task setTaskCompletedWithSuccess:YES];
        }];
        if (ok) {
            goi_ios_schedule_bg_refresh();
        }
        (void)error;
    }
}

// --- Audio interruption ----------------------------------------------------

static BOOL goiAudioInterruptInstalled = NO;

static void goi_ios_audio_interrupt_setup(void) {
    if (goiAudioInterruptInstalled) return;
    goiAudioInterruptInstalled = YES;
    [[NSNotificationCenter defaultCenter] addObserverForName:AVAudioSessionInterruptionNotification object:nil queue:[NSOperationQueue mainQueue] usingBlock:^(NSNotification *note) {
        NSNumber *type = note.userInfo[AVAudioSessionInterruptionTypeKey];
        if ([type unsignedIntegerValue] == AVAudioSessionInterruptionTypeBegan) {
            goiIosMediaCommand((char *)"pause", 0);
        } else if ([type unsignedIntegerValue] == AVAudioSessionInterruptionTypeEnded) {
            NSNumber *options = note.userInfo[AVAudioSessionInterruptionOptionKey];
            if ([options unsignedIntegerValue] & AVAudioSessionInterruptionOptionShouldResume) {
                goiIosMediaCommand((char *)"play", 0);
            }
        }
    }];
}


// --- Launch and runtime URL capture ----------------------------------------

static char *goiLaunchURL = NULL;
static int goiRuntimeReady = 0;
static void goi_ios_launch_watch_capture(const char *url);

void goi_ios_runtime_ready(void) {
    goiRuntimeReady = 1;
}

static void goi_ios_handle_live_url(NSURL *url) {
    if (url == nil) return;
    const char *text = url.absoluteString.UTF8String;
    if (text == NULL || text[0] == 0) return;
    if (goiRuntimeReady) {
        goiIosOpenURL((char *)text);
    } else {
        goi_ios_launch_watch_capture(text);
    }
}

static void goi_ios_launch_watch_capture(const char *url) {
    if (url == NULL || url[0] == 0) return;
    free(goiLaunchURL);
    goiLaunchURL = strdup(url);
}

char *goi_ios_take_launch_url(void) {
    if (goiLaunchURL == NULL) return NULL;
    char *out = strdup(goiLaunchURL);
    free(goiLaunchURL);
    goiLaunchURL = NULL;
    return out;
}

void goi_ios_install_launch_watch(void) {
    Class cls = NSClassFromString(@"SDLUIKitSceneDelegate");
    if (cls == Nil) return;
    SEL connectSel = @selector(scene:willConnectToSession:options:);
    Method connect = class_getInstanceMethod(cls, connectSel);
    if (connect != NULL) {
        IMP original = method_getImplementation(connect);
        typedef void (*connect_fn)(id, SEL, UIScene *, UISceneSession *, UISceneConnectionOptions *);
        connect_fn prev = (connect_fn)original;
        IMP replacement = imp_implementationWithBlock(^(id self, UIScene *scene, UISceneSession *session, UISceneConnectionOptions *options) {
            for (UIOpenURLContext *ctx in options.URLContexts) {
                goi_ios_launch_watch_capture(ctx.URL.absoluteString.UTF8String);
            }
            for (NSUserActivity *activity in options.userActivities) {
                if (activity.webpageURL != nil) {
                    goi_ios_launch_watch_capture(activity.webpageURL.absoluteString.UTF8String);
                }
            }
            prev(self, connectSel, scene, session, options);
        });
        method_setImplementation(connect, replacement);
    }
    SEL openSel = @selector(scene:openURLContexts:);
    Method open = class_getInstanceMethod(cls, openSel);
    if (open != NULL) {
        IMP original = method_getImplementation(open);
        typedef void (*open_fn)(id, SEL, UIScene *, NSSet<UIOpenURLContext *> *);
        open_fn prev = (open_fn)original;
        IMP replacement = imp_implementationWithBlock(^(id self, UIScene *scene, NSSet<UIOpenURLContext *> *contexts) {
            for (UIOpenURLContext *ctx in contexts) {
                goi_ios_handle_live_url(ctx.URL);
            }
            prev(self, openSel, scene, contexts);
        });
        method_setImplementation(open, replacement);
    }
    NSArray<NSString *> *delegateClasses = @[@"SDLUIKitSceneDelegate", @"SDLUIKitDelegate"];
    SEL legacySel = @selector(application:openURL:options:);
    Method template = class_getInstanceMethod(NSClassFromString(@"SDLUIKitDelegate"), legacySel);
    const char *legacyEncoding = template != NULL ? method_getTypeEncoding(template) : "B@:@@@";
    for (NSString *name in delegateClasses) {
        Class appCls = NSClassFromString(name);
        if (appCls == Nil) continue;
        Method legacy = class_getInstanceMethod(appCls, legacySel);
        if (legacy != NULL) {
            IMP original = method_getImplementation(legacy);
            typedef BOOL (*legacy_fn)(id, SEL, UIApplication *, NSURL *, NSDictionary *);
            legacy_fn prev = (legacy_fn)original;
            IMP replacement = imp_implementationWithBlock(^BOOL(id self, UIApplication *app, NSURL *url, NSDictionary *options) {
                (void)app; (void)options;
                goi_ios_handle_live_url(url);
                return prev(self, legacySel, app, url, options);
            });
            method_setImplementation(legacy, replacement);
        } else {
            BOOL added = class_addMethod(appCls, legacySel, imp_implementationWithBlock(^BOOL(id self, UIApplication *app, NSURL *url, NSDictionary *options) {
                (void)self; (void)app; (void)options;
                goi_ios_handle_live_url(url);
                return YES;
            }), legacyEncoding);
        }
    }
}


// --- Accessibility tree (VoiceOver) ---------------------------------------

@interface GoiA11yElement : UIAccessibilityElement
@property(nonatomic, assign) int goiID;
@property(nonatomic, copy) NSString *goiAction;
@end

@implementation GoiA11yElement
- (BOOL)accessibilityActivate {
    if (self.goiAction.length > 0) {
        goiIosA11yAction(self.goiID, (char *)self.goiAction.UTF8String, (char *)"");
        return YES;
    }
    return NO;
}
- (void)accessibilityElementDidBecomeFocused {
    goiIosA11yAction(self.goiID, (char *)"focus", (char *)"");
}
@end

void goi_ios_a11y_update(const char *json, void *uiwindow) {
    if (uiwindow == NULL) return;
    UIWindow *window = (__bridge UIWindow *)uiwindow;
    UIViewController *root = window.rootViewController;
    if (root == nil || root.view == nil) return;
    NSData *data = json != NULL ? [NSData dataWithBytes:json length:strlen(json)] : nil;
    NSArray *nodes = data != nil ? [NSJSONSerialization JSONObjectWithData:data options:0 error:nil] : nil;
    if (![nodes isKindOfClass:[NSArray class]]) nodes = @[];
    goi_ios_on_main(^{
        UIView *rootView = root.view;
        UIView *container = [rootView viewWithTag:0x601A11];
        if (container == nil) {
            container = [[UIView alloc] initWithFrame:rootView.bounds];
            container.tag = 0x601A11;
            container.userInteractionEnabled = NO;
            container.autoresizingMask = UIViewAutoresizingFlexibleWidth | UIViewAutoresizingFlexibleHeight;
            container.isAccessibilityElement = NO;
            [rootView addSubview:container];
        }
        NSMutableArray *elements = [NSMutableArray arrayWithCapacity:nodes.count];
        for (NSDictionary *d in nodes) {
            if (![d isKindOfClass:[NSDictionary class]]) continue;
            GoiA11yElement *el = [[GoiA11yElement alloc] initWithAccessibilityContainer:container];
            el.goiID = [d[@"id"] intValue];
            NSString *role = [d[@"role"] description];
            NSString *label = [d[@"label"] description];
            NSString *hint = [d[@"hint"] description];
            NSString *value = [d[@"value"] description];
            double x = [d[@"x"] doubleValue];
            double y = [d[@"y"] doubleValue];
            double w = [d[@"w"] doubleValue];
            double h = [d[@"h"] doubleValue];
            BOOL clickable = [d[@"clickable"] boolValue];
            BOOL editable = [d[@"editable"] boolValue];
            BOOL disabled = [d[@"disabled"] boolValue];
            BOOL checked = [d[@"checked"] boolValue];
            BOOL selected = [d[@"selected"] boolValue];
            BOOL expanded = [d[@"expanded"] boolValue];
            UIAccessibilityTraits traits = UIAccessibilityTraitNone;
            if (clickable) traits |= UIAccessibilityTraitButton;
            if (editable) traits |= UIAccessibilityTraitSearchField;
            NSString *r = [role lowercaseString];
            if ([r containsString:@"heading"] || [r containsString:@"headline"] ||
                [r containsString:@"title"] || [r containsString:@"display"]) {
                traits |= UIAccessibilityTraitHeader;
            }
            if (disabled) traits |= UIAccessibilityTraitNotEnabled;
            if (selected || checked) traits |= UIAccessibilityTraitSelected;
            el.accessibilityTraits = traits;
            NSString *name = label.length > 0 ? label : role;
            el.accessibilityLabel = name;
            NSString *val = value;
            if (checked && val.length == 0) val = @"1";
            if (val.length > 0) el.accessibilityValue = val;
            if (hint.length > 0) el.accessibilityHint = hint;
            el.accessibilityIdentifier = [NSString stringWithFormat:@"%d", el.goiID];
            if (expanded) {
                el.accessibilityHint = hint.length > 0 ? [hint stringByAppendingString:@", expanded"] : @"expanded";
            }
            CGRect rect = CGRectMake(x, y, w, h);
            el.accessibilityFrame = UIAccessibilityConvertFrameToScreenCoordinates(rect, rootView);
            el.goiAction = editable ? @"focus" : (clickable ? @"click" : @"");
            [elements addObject:el];
        }
        container.accessibilityElements = elements;
        if (UIAccessibilityIsVoiceOverRunning()) {
            UIAccessibilityPostNotification(UIAccessibilityLayoutChangedNotification, nil);
        }
    });
}
