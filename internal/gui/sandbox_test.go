package gui

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/agentenv"
)

// folderOnly 是窗口里测试用得到的那一层：选文件夹和打开文件夹都什么也不做。
type folderOnly struct{ Windows }

func (folderOnly) OpenFolder(string) error { return nil }

// pickFolder 是系统文件夹选择器，回答固定的目录。
type pickFolder struct {
	folderOnly
	dir string
}

func (p pickFolder) ChooseFolder(string) (string, error) { return p.dir, nil }

// sandboxHome 给测试一台自己的机器：没有代理，也没有 magpie 的文件。
func sandboxHome(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", "")
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	ownWas.Store(0)
	return h
}
