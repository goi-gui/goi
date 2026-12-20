//go:build !js && !wasip1

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	androidPushStart = "<!-- goi:push:start -->"
	androidPushEnd   = "<!-- goi:push:end -->"
)

// androidFCMEnabled reports whether goi.yaml asks for Firebase Cloud Messaging.
func androidFCMEnabled(cfg config) bool {
	return strings.TrimSpace(cfg.Android.GoogleServices) != "" || strings.TrimSpace(cfg.Android.Push) != ""
}

func validateAndroidPush(cfg config) error {
	push := strings.ToLower(strings.TrimSpace(cfg.Android.Push))
	if push != "" && push != "fcm" {
		return fmt.Errorf("android.push: %q is not supported; use fcm or set android.googleServices", cfg.Android.Push)
	}
	if push == "fcm" && strings.TrimSpace(cfg.Android.GoogleServices) == "" {
		return errors.New("android.push: fcm needs android.googleServices pointing at google-services.json")
	}
	return nil
}

// ensureAndroidPush wires FCM resources when android.googleServices is set and
// removes generated files and manifest blocks when it is turned off.
func ensureAndroidPush(dir string, cfg config, project androidProject) error {
	if err := validateAndroidPush(cfg); err != nil {
		return err
	}
	mainDir := filepath.Join(project.dir, "app", "src", "main")
	javaDir := filepath.Join(mainDir, "java", filepath.FromSlash(strings.ReplaceAll(cfg.ID, ".", "/")))
	servicePath := filepath.Join(javaDir, "GoiFirebaseMessagingService.java")
	googleCopy := filepath.Join(project.dir, "app", "google-services.json")
	if !androidFCMEnabled(cfg) {
		if err := managedGeneratedFile(servicePath, "", true); err != nil {
			return err
		}
		if err := os.Remove(googleCopy); err != nil && !os.IsNotExist(err) {
			return err
		}
		return patchAndroidPushManifest(filepath.Join(mainDir, "AndroidManifest.xml"), false)
	}
	srcPath := resolvePath(dir, cfg.Android.GoogleServices)
	data, err := os.ReadFile(srcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("android.googleServices: %s not found", cfg.Android.GoogleServices)
		}
		return err
	}
	if existing, err := os.ReadFile(googleCopy); err != nil || string(existing) != string(data) {
		if err := os.MkdirAll(filepath.Dir(googleCopy), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(googleCopy, data, 0o644); err != nil {
			return err
		}
	}
	if err := managedGeneratedFile(servicePath, androidPushServiceSource(cfg.ID), false); err != nil {
		return err
	}
	return patchAndroidPushManifest(filepath.Join(mainDir, "AndroidManifest.xml"), true)
}

func patchAndroidPushManifest(path string, enabled bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := removeMarkerBlock(string(b), androidPushStart, androidPushEnd)
	if enabled {
		block := `        ` + androidPushStart + `
        <service
            android:name=".GoiFirebaseMessagingService"
            android:exported="false">
            <intent-filter>
                <action android:name="com.google.firebase.MESSAGING_EVENT" />
            </intent-filter>
        </service>
        <meta-data
            android:name="com.google.firebase.messaging.default_notification_channel_id"
            android:value="goi_push" />
        <meta-data
            android:name="com.google.firebase.messaging.default_notification_icon"
            android:resource="@mipmap/ic_launcher" />
        ` + androidPushEnd + "\n"
		at := strings.Index(text, "</application>")
		if at < 0 {
			return fmt.Errorf("android manifest has no application for FCM: %s", path)
		}
		if line := strings.LastIndexByte(text[:at], '\n') + 1; strings.TrimSpace(text[line:at]) == "" {
			at = line
		}
		text = text[:at] + block + text[at:]
	}
	if text == string(b) {
		return nil
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

func androidPushServiceSource(id string) string {
	return `// ` + androidGeneratedMark + `
package ` + id + `;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.os.Build;

import com.google.firebase.messaging.FirebaseMessaging;
import com.google.firebase.messaging.FirebaseMessagingService;
import com.google.firebase.messaging.RemoteMessage;

import org.json.JSONObject;

import java.util.Map;

public class GoiFirebaseMessagingService extends FirebaseMessagingService {
    static final String CHANNEL = "goi_push";

    // requestToken asks FCM for the current registration token and reports it to
    // Go through the activity's JNI bridge.
    static void requestToken(Context context) {
        FirebaseMessaging.getInstance().getToken().addOnCompleteListener(task -> {
            if (task.isSuccessful() && task.getResult() != null) {
                MainActivity.goiPushToken(task.getResult());
            }
        });
    }

    @Override
    public void onNewToken(String token) {
        super.onNewToken(token);
        MainActivity.goiPushToken(token);
    }

    @Override
    public void onMessageReceived(RemoteMessage message) {
        super.onMessageReceived(message);
        String title = "";
        String body = "";
        RemoteMessage.Notification note = message.getNotification();
        if (note != null) {
            if (note.getTitle() != null) title = note.getTitle();
            if (note.getBody() != null) body = note.getBody();
        }
        Map<String, String> map = message.getData();
        if (title.isEmpty()) {
            String v = map.get("title");
            if (v != null) title = v;
        }
        if (body.isEmpty()) {
            String v = map.get("body");
            if (v != null) body = v;
        }
        String route = map.get("route");
        if (route == null || route.isEmpty()) route = map.get("url");
        if (route == null) route = "";
        JSONObject payload = new JSONObject();
        JSONObject data = new JSONObject();
        try {
            for (Map.Entry<String, String> e : map.entrySet()) {
                data.put(e.getKey(), e.getValue() == null ? "" : e.getValue());
            }
            payload.put("title", title);
            payload.put("body", body);
            payload.put("route", route);
            payload.put("data", data);
        } catch (Exception ignored) {
        }
        MainActivity.goiPushMessage(payload.toString());
        showNotification(title, body, route);
    }

    private void showNotification(String title, String body, String route) {
        if (Build.VERSION.SDK_INT >= 33
                && checkSelfPermission("android.permission.POST_NOTIFICATIONS")
                != PackageManager.PERMISSION_GRANTED) {
            return;
        }
        NotificationManager manager = getSystemService(NotificationManager.class);
        if (manager == null) {
            return;
        }
        NotificationChannel channel = new NotificationChannel(
                CHANNEL, "Push notifications", NotificationManager.IMPORTANCE_DEFAULT);
        manager.createNotificationChannel(channel);
        if (title == null || title.isEmpty()) {
            title = getApplicationInfo().loadLabel(getPackageManager()).toString();
        }
        Intent open = new Intent(this, MainActivity.class);
        open.setFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        if (route != null && !route.isEmpty()) {
            open.putExtra("goi_push_route", route);
        }
        int requestCode = (int) (System.currentTimeMillis() & 0x7fffffff);
        PendingIntent pending = PendingIntent.getActivity(this, requestCode, open,
                PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        Notification notification = new Notification.Builder(this, CHANNEL)
                .setSmallIcon(getApplicationInfo().icon)
                .setContentTitle(title)
                .setContentText(body == null ? "" : body)
                .setContentIntent(pending)
                .setAutoCancel(true)
                .build();
        manager.notify(requestCode, notification);
    }
}
`
}
