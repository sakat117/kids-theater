//go:build !linux || !cgo || android || server

// ⚠️ このファイルは削除しないこと。
//
// Linux (cgo 有効) 以外のビルドでは、自動再生の特別対応は不要なため何もしない。
// 削除すると他プラットフォームで autoplayLateNavigation / enableAutoplay が
// 未定義になりビルドが通らなくなる。詳細は GEMINI.md を参照。
package main

import "github.com/wailsapp/wails/v3/pkg/application"

// autoplayLateNavigation is false on platforms that need no special handling.
const autoplayLateNavigation = false

// enableAutoplay is a no-op on platforms where WebKitGTK's autoplay policy does
// not apply (Windows, macOS) or when cgo is unavailable.
func enableAutoplay(window *application.WebviewWindow, url string) {}
