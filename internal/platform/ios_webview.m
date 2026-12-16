//go:build ios && (webview || all)

#import <UIKit/UIKit.h>
#import <WebKit/WebKit.h>
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include "_cgo_export.h"

@interface GoiIOSWebview : NSObject <WKNavigationDelegate, WKScriptMessageHandler>
@property(nonatomic, strong) WKWebView *view;
@property(nonatomic, assign) int64_t ident;
@property(nonatomic, assign) BOOL loadedVisible;
@end

@implementation GoiIOSWebview
- (void)userContentController:(WKUserContentController *)userContentController didReceiveScriptMessage:(WKScriptMessage *)message {
    id body = message.body;
    NSString *text = nil;
    if ([body isKindOfClass:[NSString class]]) {
        text = (NSString *)body;
    } else if (body != nil) {
        NSData *json = [NSJSONSerialization dataWithJSONObject:body options:0 error:nil];
        if (json != nil) {
            text = [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
        }
    }
    if (text == nil) {
        return;
    }
    goiIosWebviewMessage((int)self.ident, (char *)text.UTF8String);
}
@end

static NSString *goi_ios_wv_string(const char *s) {
    return s != NULL ? [NSString stringWithUTF8String:s] : @"";
}

static WKWebViewConfiguration *goi_ios_wv_config(GoiIOSWebview *owner) {
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    WKUserContentController *uc = [WKUserContentController new];
    [uc addScriptMessageHandler:owner name:@"goiHost"];
    [uc addScriptMessageHandler:owner name:@"goi"];
    config.userContentController = uc;
    config.allowsInlineMediaPlayback = YES;
    return config;
}

void goi_ios_webview_create(void *uiwindow, int id, void **out) {
    if (out != NULL) *out = NULL;
    if (uiwindow == NULL) return;
    UIWindow *window = (__bridge UIWindow *)uiwindow;
    UIViewController *root = window.rootViewController;
    if (root == nil) return;
    GoiIOSWebview *native = [GoiIOSWebview new];
    native.ident = id;
    CGRect frame = root.view.bounds;
    WKWebView *web = [[WKWebView alloc] initWithFrame:frame configuration:goi_ios_wv_config(native)];
    web.navigationDelegate = native;
    web.opaque = NO;
    web.backgroundColor = UIColor.clearColor;
    web.scrollView.backgroundColor = UIColor.clearColor;
    web.scrollView.contentInsetAdjustmentBehavior = UIScrollViewContentInsetAdjustmentNever;
    web.hidden = YES;
    if (@available(iOS 16.4, *)) {
        web.inspectable = NO;
    }
    native.view = web;
    web.tag = (NSInteger)id;
    [root.view addSubview:web];
    *out = (__bridge_retained void *)native;
}

static GoiIOSWebview *goi_ios_wv(void *ptr) {
    if (ptr == NULL) return nil;
    return (__bridge GoiIOSWebview *)ptr;
}

void goi_ios_webview_set_bounds(void *view, double x, double y, double w, double h) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native == nil) return;
    native.view.frame = CGRectMake(x, y, w, h);
}

void goi_ios_webview_set_visible(void *view, int visible) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native == nil) return;
    native.view.hidden = visible == 0;
    if (visible) {
        [native.view.superview bringSubviewToFront:native.view];
    }
}

void goi_ios_webview_load_url(void *view, const char *url) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native == nil) return;
    NSString *source = goi_ios_wv_string(url);
    NSURL *u = [NSURL URLWithString:source];
    if (u == nil) {
        u = [NSURL fileURLWithPath:source];
    }
    if (u == nil) return;
    if ([u.scheme isEqualToString:@"goi"]) {
        // goi://assets/... files are loaded by the page through loadHTML or
        // absolute file URLs; the web view has no custom scheme handler.
        return;
    }
    [native.view loadRequest:[NSURLRequest requestWithURL:u]];
}

void goi_ios_webview_load_html(void *view, const char *html, const char *base) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native == nil) return;
    NSString *source = goi_ios_wv_string(html);
    NSString *baseStr = goi_ios_wv_string(base);
    NSURL *baseURL = baseStr.length > 0 ? [NSURL URLWithString:baseStr] : nil;
    [native.view loadHTMLString:source baseURL:baseURL];
}

void goi_ios_webview_reload(void *view) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil) [native.view reload];
}

int goi_ios_webview_go_back(void *view) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil && native.view.canGoBack) {
        [native.view goBack];
        return 1;
    }
    return 0;
}

int goi_ios_webview_go_forward(void *view) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil && native.view.canGoForward) {
        [native.view goForward];
        return 1;
    }
    return 0;
}

void goi_ios_webview_eval(void *view, const char *js) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native == nil) return;
    [native.view evaluateJavaScript:goi_ios_wv_string(js) completionHandler:nil];
}

void goi_ios_webview_set_zoom(void *view, double zoom) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil) native.view.pageZoom = zoom;
}

void goi_ios_webview_set_user_agent(void *view, const char *ua) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil) native.view.customUserAgent = goi_ios_wv_string(ua);
}

void goi_ios_webview_focus(void *view) {
    GoiIOSWebview *native = goi_ios_wv(view);
    if (native != nil) [native.view becomeFirstResponder];
}

void goi_ios_webview_destroy(void *view) {
    if (view == NULL) return;
    GoiIOSWebview *native = (__bridge_transfer GoiIOSWebview *)view;
    [native.view.configuration.userContentController removeScriptMessageHandlerForName:@"goiHost"];
    [native.view.configuration.userContentController removeScriptMessageHandlerForName:@"goi"];
    [native.view stopLoading];
    [native.view removeFromSuperview];
    native.view = nil;
}
