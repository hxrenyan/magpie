package gui

import (
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// downloads 是导出文件保存的位置：系统的下载目录，没有就用家目录下的 Downloads，再没有就用家目录。
func downloads() string {
	home, _ := os.UserHomeDir()
	for _, d := range []string{appdir.Downloads(), filepath.Join(home, "Downloads")} {
		if d != "" && isDir(d) {
			return d
		}
	}
	return home
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
