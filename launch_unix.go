//go:build linux || darwin

package main

func launch(manual bool) error { return run(manual) }
