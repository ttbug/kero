//go:build !darwin

package main

import "github.com/egoist/mygo"

func configureAuxiliaryWindow(*mygo.Window, bool) {}
