package main

import (
	"os"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/update"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// runCommand handles the command lines that do a job and exit without a
// window: the update helper (update.StartApply), and the installer's
// --register-assoc=video,audio / --unregister-assoc.
func runCommand(args []string) (code int, handled bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch a := args[0]; {
	case a == update.HelperFlag:
		return update.RunHelper(args[1:]), true
	case a == "--register-assoc" || strings.HasPrefix(a, "--register-assoc="):
		kinds := strings.Split(strings.TrimPrefix(strings.TrimPrefix(a, "--register-assoc"), "="), ",")
		has := func(k string) bool {
			for _, x := range kinds {
				if strings.EqualFold(strings.TrimSpace(x), k) {
					return true
				}
			}
			return false
		}
		exe, err := os.Executable()
		if err != nil || winx.SetAssociations(has("video"), has("audio"), exe) != nil {
			return 1, true
		}
		return 0, true
	case a == "--unregister-assoc":
		// Only this copy's: a portable copy may own them.
		exe, err := os.Executable()
		if err != nil || !strings.EqualFold(winx.RegisteredExe(), exe) {
			return 0, true
		}
		if winx.SetAssociations(false, false, "") != nil {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// syncFileAssociation makes 文件关联 in Settings show what the installer
// (or Windows) left registered, in an installed build.
func syncFileAssociation(st *store.Manager) {
	video, audio := winx.AssociationsRegistered()
	on := video || audio
	if st.Snapshot().Settings.FileAssociation != on {
		_ = st.Update(func(s *store.State) { s.Settings.FileAssociation = on })
	}
}
