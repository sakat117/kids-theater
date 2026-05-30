package main

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// www ディレクトリの静的アセットをGoバイナリに埋め込む
//go:embed www
var assets embed.FS

func main() {
	// "www" サブフォルダをルートとするファイルシステムを作成
	subFS, err := fs.Sub(assets, "www")
	if err != nil {
		log.Fatalf("failed to create sub filesystem: %v", err)
	}

	// 固定ポート 18080 を優先してローカルHTTPサーバーを起動（Originを固定し、IndexedDB/LocalStorageの保存を永続化）
	listener, err := net.Listen("tcp", "127.0.0.1:18080")
	if err != nil {
		log.Printf("Port 18080 is in use, falling back to dynamic port: %v", err)
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Fatalf("failed to listen on any port: %v", err)
		}
	}
	port := listener.Addr().(*net.TCPAddr).Port

	// HTTPサーバーで埋め込みアセットを公開
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(subFS)))
	
	// バックグラウンドでサーバーを起動
	go func() {
		if err := http.Serve(listener, mux); err != nil {
			// サーバーが正常終了する以外のエラーが発生した場合
			log.Printf("HTTP server stopped: %v", err)
		}
	}()

	// Wails v3 アプリケーションの初期化
	app := application.New(application.Options{
		Name: "kids-theater",
	})

	// メインウィンドウの作成と設定
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:      "キッズシアター",
		Width:      1280,
		Height:     720,
		URL:        fmt.Sprintf("http://localhost:%d/", port), // ローカルサーバーのURLを指定
		StartState: application.WindowStateMaximised,
	})

	// アプリケーションの実行
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
