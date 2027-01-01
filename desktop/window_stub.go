//go:build !windows && ((!linux && !darwin) || !desktop || !cgo)

package main

func prepareWindow() {}
