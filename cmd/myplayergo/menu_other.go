//go:build !darwin

package main

import "github.com/WhiteBr1ck/MyPlayerGO/internal/service"

func installAppMenu() {}

func registerMacHooks(*service.AppAPI, bool) {}
