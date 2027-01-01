//go:build !windows

package main

import "os/exec"

func prepareLaunch(*exec.Cmd) {}
