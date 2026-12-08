package main

import "github.com/wailsapp/wails/v3/pkg/application"

// webViewDownload is Microsoft's download of the WebView2 Runtime installer.
const webViewDownload = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

// webViewMissing reports whether this computer lacks the WebView2 Runtime the
// window is drawn with, as Wails finds it. Windows 11 includes it and the
// installer adds it, but a Windows 10 computer running the program without
// installing may not have it; the window would then stay blank.
func webViewMissing(app *application.App) bool {
	version, _ := app.Env.Info().PlatformInfo["WebView2"].(string)
	return version == ""
}
