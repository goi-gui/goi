#ifndef GOI_IOS_BRIDGE_H
#define GOI_IOS_BRIDGE_H

#include <stddef.h>

// Insets and window state. Values are in device pixels, matching the Android
// activity's SetSystemInsets contract.
void goi_ios_install_keyboard(void);
void goi_ios_install_back_gesture(void *uiwindow);
void goi_ios_get_insets(void *uiwindow, double *left, double *top, double *right, double *bottom,
                        double *ime, int *keyboard_just_hidden, double *text_scale);
void goi_ios_set_status_bar(int light_status);
void goi_ios_set_idle_timer(int disabled);

// Filesystem and app lifecycle.
char *goi_ios_data_dir(void);
char *goi_ios_cache_dir(void);
char *goi_ios_documents_dir(void);

// Haptics, sharing, opening URLs.
void goi_ios_haptic(float strength, unsigned length_ms);
int goi_ios_share(const char *text);
int goi_ios_open_url(const char *url);
int goi_ios_open_settings(void);

// Document picker and save dialog. Result strings arrive through the exported
// Go callbacks goiIosPickDone and goiIosSaveDone.
void goi_ios_pick_files(const char *mime, int multiple);
void goi_ios_save_file(const char *name, const void *data, size_t len);

// Notifications.
void goi_ios_notify(const char *title, const char *body, long long fire_ms, int ident, int cancel);
void goi_ios_notify_set_badge(int badge);

// Permissions.
int goi_ios_permission_status(const char *name);
int goi_ios_request_permission(const char *name, double timeout_sec);

// Keychain and biometrics.
int goi_ios_keychain_set(const char *service, const char *key, const char *value);
char *goi_ios_keychain_get(const char *service, const char *key);
int goi_ios_keychain_delete(const char *service, const char *key);
int goi_ios_biometric_available(void);
int goi_ios_authenticate(const char *reason, double timeout_sec);

// Location.
int goi_ios_location_enabled(void);
int goi_ios_locate(double timeout_sec, int coarse, double *lat, double *lon, double *acc,
                   long long *when_ms, char *reason, size_t reason_len);

// Sensors (CoreMotion).
int goi_ios_sensors_start(void);
void goi_ios_sensors_stop(void);
void goi_ios_sensors_read(double *accel3, double *gyro3, double *mag3, double *quat4,
                          double *pressure, int *flags);

// Cold-start and runtime URL delivery. goi_ios_install_launch_watch must be
// called from main before SDL_RunApp; it captures the scene connection URL in C
// and later URLs call the exported goiIosOpenURL.
void goi_ios_install_launch_watch(void);
char *goi_ios_take_launch_url(void);
void goi_ios_runtime_ready(void);

// Printing.
void goi_ios_print(const void *data, size_t len, const char *name);

// Media session: now-playing info and remote commands.
void goi_ios_media_set(int enabled, int playing, long long position_ms, long long duration_ms, const char *title, const char *artist);
extern void goiIosMediaCommand(char *action, long long position_ms);

// Push, shortcuts, accessibility, background tasks.
void goi_ios_push_enable(void);
void goi_ios_shortcuts_set(const char *request_json);
void goi_ios_announce(const char *text);
void goi_ios_a11y_update(const char *json, void *uiwindow);
extern void goiIosA11yAction(int id, char *action, char *text);
void goi_ios_bg_update(int active);
void goi_ios_bg_register(const char *identifier);
extern void goiIosPushToken(char *hex);
extern void goiIosPushError(char *message);
extern void goiIosPushMessage(char *json);
extern void goiIosShortcutClick(char *id, char *url);
extern void goiIosBackgroundWake(void);

#endif
