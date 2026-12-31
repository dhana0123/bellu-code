//go:build !windows

package main

func startScreenDump(string) func() { return func() {} }
