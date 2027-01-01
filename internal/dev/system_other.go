//go:build !linux

package dev

import "errors"

var errOther = errors.New("dev mode only works on Linux")

func started(int) string          { return "" }
func boot() string                { return "" }
func listens(string) (int, error) { return 0, errOther }
func redirect(int, int) error     { return errOther }
func inherit(int) error           { return errOther }
func restarts() (bool, error)     { return false, errOther }
