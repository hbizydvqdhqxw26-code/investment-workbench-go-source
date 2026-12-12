//go:build darwin
// +build darwin

package data

import "testing"

func TestAlert(t *testing.T) {
	alert := NewAlertWindowsApi("go-stock", "Hello, World!", "This is a notification.", "../../build/appicon.png")
	if alert.AppID != "go-stock" || alert.Title != "Hello, World!" ||
		alert.Content != "This is a notification." || alert.Icon != "../../build/appicon.png" {
		t.Fatalf("notification fields = %+v", alert)
	}
}
