//go:build !windows && (!darwin || !cgo)

package main

func systemBoard() clipboard { return nil }
func hasTray() bool          { return false }
func runTray(*app, launch)   {}
