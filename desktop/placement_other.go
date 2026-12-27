//go:build !windows

package main

import "github.com/wailsapp/wails/v2/pkg/options"

func configureWindows(*options.App, string) {}

func showDatabaseError(string, error) {}
