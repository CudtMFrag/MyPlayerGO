//go:build windows

package winx

import (
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

const (
	progID      = "MyPlayerGO.Video"
	audioProgID = "MyPlayerGO.Audio"
)

var videoExts = []string{".mkv", ".mp4", ".m4v", ".mov", ".avi", ".ts", ".m2ts", ".mts", ".webm", ".wmv", ".flv", ".iso"}

var audioExts = []string{".mp3", ".flac", ".m4a", ".aac", ".wav", ".aif", ".aiff", ".ape", ".ogg", ".oga", ".opus", ".wma", ".dsf", ".dff", ".wv"}

var procSHChangeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

// SetFileAssociation registers MyPlayerGO as a player for video and audio
// files (for the current user) or removes it. Windows lets users, not apps,
// pick the default: once registered, the first double-click on a type shows
// Windows' own "open with" picker with MyPlayerGO offered, and 始终 makes it
// the default for that type. No settings page is opened.
func SetFileAssociation(enable bool, exe string) error {
	return SetAssociations(enable, enable, exe)
}

// SetAssociations registers the kinds asked for and removes the others,
// without any UI (the installer runs it through --register-assoc).
func SetAssociations(video, audio bool, exe string) error {
	unregister()
	if video || audio {
		if err := register(exe, video, audio); err != nil {
			return err
		}
	}
	notifyAssocChanged()
	return nil
}

// AssociationsRegistered reports which kinds point at MyPlayerGO.
func AssociationsRegistered() (video, audio bool) {
	has := func(id string) bool {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+id+`\shell\open\command`, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		k.Close()
		return true
	}
	return has(progID), has(audioProgID)
}

// RegisteredExe is the program the associations open, or "".
func RegisteredExe() string {
	for _, id := range []string{progID, audioProgID} {
		k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+id+`\shell\open\command`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		cmd, _, err := k.GetStringValue("")
		k.Close()
		if err == nil && strings.HasPrefix(cmd, `"`) {
			if end := strings.Index(cmd[1:], `"`); end > 0 {
				return cmd[1 : end+1]
			}
		}
	}
	return ""
}

func setString(root registry.Key, path, name, value string) error {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func registerProgID(id, typeName, exe, cmd string) error {
	base := `Software\Classes\` + id
	if err := setString(registry.CURRENT_USER, base, "", typeName); err != nil {
		return err
	}
	_ = setString(registry.CURRENT_USER, base+`\DefaultIcon`, "", `"`+exe+`",0`)
	if err := setString(registry.CURRENT_USER, base+`\shell\open\command`, "", cmd); err != nil {
		return err
	}
	_ = setString(registry.CURRENT_USER, base+`\shell\open`, "FriendlyAppName", "MyPlayerGO")
	return nil
}

func register(exe string, video, audio bool) error {
	cmd := `"` + exe + `" "%1"`
	caps := `Software\MyPlayerGO\Capabilities`
	_ = setString(registry.CURRENT_USER, caps, "ApplicationName", "MyPlayerGO")
	_ = setString(registry.CURRENT_USER, caps, "ApplicationDescription", i18n.T("winx.appDesc"))
	kinds := []struct {
		on   bool
		id   string
		name string
		exts []string
	}{{video, progID, i18n.T("winx.videoType"), videoExts}, {audio, audioProgID, i18n.T("winx.audioType"), audioExts}}
	for _, k := range kinds {
		if !k.on {
			continue
		}
		if err := registerProgID(k.id, k.name, exe, cmd); err != nil {
			return err
		}
		for _, ext := range k.exts {
			_ = setString(registry.CURRENT_USER, `Software\Classes\`+ext+`\OpenWithProgids`, k.id, "")
			_ = setString(registry.CURRENT_USER, caps+`\FileAssociations`, ext, k.id)
		}
	}
	_ = setString(registry.CURRENT_USER, `Software\RegisteredApplications`, "MyPlayerGO", caps)
	exeName := exe[strings.LastIndexAny(exe, `\/`)+1:]
	_ = setString(registry.CURRENT_USER, `Software\Classes\Applications\`+exeName+`\shell\open\command`, "", cmd)
	return nil
}

func unregister() {
	for _, k := range []struct {
		id   string
		exts []string
	}{{progID, videoExts}, {audioProgID, audioExts}} {
		for _, ext := range k.exts {
			if key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+ext+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
				_ = key.DeleteValue(k.id)
				key.Close()
			}
		}
		deleteTree(registry.CURRENT_USER, `Software\Classes\`+k.id)
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\RegisteredApplications`, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue("MyPlayerGO")
		k.Close()
	}
	deleteTree(registry.CURRENT_USER, `Software\MyPlayerGO`)
	deleteTree(registry.CURRENT_USER, `Software\Classes\Applications\MyPlayerGO.exe`)
}

// deleteTree removes a key and its subkeys.
func deleteTree(root registry.Key, path string) {
	if k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS); err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, s := range subs {
			deleteTree(root, path+`\`+s)
		}
	}
	_ = registry.DeleteKey(root, path)
}

func notifyAssocChanged() {
	const shcneAssocChanged = 0x08000000
	if procSHChangeNotify.Find() == nil {
		procSHChangeNotify.Call(shcneAssocChanged, 0, 0, 0)
	}
}
