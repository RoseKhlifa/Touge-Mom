//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

const webViewDownload = ""

// webViewMissing is false: macOS includes WKWebView.
func webViewMissing(*application.App) bool { return false }
