//go:build !linux && !darwin && !windows

package ui

import "os"

func rawMode(*os.File) (func(), bool) { return nil, false }
