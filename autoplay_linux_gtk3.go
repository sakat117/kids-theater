//go:build linux && cgo && gtk3 && !android && !server

// ⚠️ このファイルは削除しないこと。
//
// Wails v3 は Linux (WebKitGTK) 向けの autoplay 設定を公開しておらず、既定では
// 動画が自動再生されない (Tauri/wry は既定で有効)。ここでネイティブ WebView に
// WebsitePolicies(autoplay=ALLOW) を適用して自動再生を有効にしている。
// 詳細は GEMINI.md の「YouTube Autoplay on Linux」を参照。
package main

/*
#cgo linux pkg-config: gtk+-3.0 webkit2gtk-4.1 gdk-3.0

#include <gtk/gtk.h>
#include <gdk/gdk.h>
#include <webkit2/webkit2.h>

// WebKitGTK は既定でユーザー操作なしの（音声付き）自動再生をブロックする。
// Wails は Linux 向けにこの設定を公開していないため、ネイティブの
// WebView に autoplay の website policies を直接適用する。
// Tauri/wry が既定で有効にしているのと同じ挙動。
static gboolean kids_theater_decide_policy(WebKitWebView *web_view,
                                           WebKitPolicyDecision *decision,
                                           WebKitPolicyDecisionType type,
                                           gpointer user_data) {
    if (type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION ||
        type == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) {
        WebKitWebsitePolicies *policies =
            webkit_website_policies_new_with_policies(
                "autoplay", WEBKIT_AUTOPLAY_ALLOW, NULL);
        webkit_policy_decision_use_with_policies(decision, policies);
        g_object_unref(policies);
        return TRUE;
    }
    return FALSE;
}

static WebKitWebView *kids_theater_find_webview(GtkWidget *widget) {
    if (widget == NULL) {
        return NULL;
    }
    if (WEBKIT_IS_WEB_VIEW(widget)) {
        return WEBKIT_WEB_VIEW(widget);
    }
    if (!GTK_IS_CONTAINER(widget)) {
        return NULL;
    }
    GList *children = gtk_container_get_children(GTK_CONTAINER(widget));
    for (GList *item = children; item != NULL; item = item->next) {
        WebKitWebView *found = kids_theater_find_webview(GTK_WIDGET(item->data));
        if (found != NULL) {
            g_list_free(children);
            return found;
        }
    }
    g_list_free(children);
    return NULL;
}

static gboolean kids_theater_enable_autoplay(GtkWindow *window) {
    if (window == NULL || !GTK_IS_WINDOW(window)) {
        return FALSE;
    }
    WebKitWebView *webview = kids_theater_find_webview(GTK_WIDGET(window));
    if (webview == NULL) {
        return FALSE;
    }
    g_signal_connect(webview, "decide-policy",
                     G_CALLBACK(kids_theater_decide_policy), NULL);
    return TRUE;
}
*/
import "C"

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// autoplayLateNavigation はウィンドウを about:blank で開き、autoplay ポリシーを
// 設定してから実際の URL を読み込む必要があることを示す。
const autoplayLateNavigation = true

// enableAutoplay allows the WebKitGTK webview to start media playback,
// including audible autoplay, without a user gesture. The native window and its
// webview are created asynchronously during startup, so this waits for them,
// applies the policy on the GTK main thread and only then loads the app URL.
// The initial URL is expected to be about:blank for this reason.
func enableAutoplay(window *application.WebviewWindow, url string) {
	if window == nil {
		return
	}

	// Give the GTK main loop a moment to start before dispatching to it.
	time.Sleep(time.Second)

	for attempt := 0; attempt < 120; attempt++ {
		var connected bool
		application.InvokeSync(func() {
			ptr := window.NativeWindow()
			if ptr == nil {
				return
			}
			if C.kids_theater_enable_autoplay((*C.GtkWindow)(ptr)) != 0 {
				connected = true
			}
		})
		if connected {
			window.SetURL(url)
			return
		}
		time.Sleep(250 * time.Millisecond)
	}

	// Never leave the window blank if the webview could not be located.
	window.SetURL(url)
}
