//go:build !linux

package main

import "errors"

func replace(string, []string) error { return errors.New("only on Linux") }
