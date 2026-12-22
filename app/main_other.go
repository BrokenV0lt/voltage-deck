//go:build !windows

package main

import (
	"fmt"
	"os"
)

// On other systems the binary only exists to build assets: `go run . --write-icon app.ico [preview.png]`.
func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--write-icon" {
		if err := os.WriteFile(os.Args[2], BuildICO(DefaultIcon()), 0o644); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		if len(os.Args) >= 4 {
			sheet := []IconStyle{}
			sheet = append(sheet, IconPresets...)
			for _, sh := range []string{"circle", "bolt"} {
				s := DefaultIcon()
				s.Shape = sh
				sheet = append(sheet, s)
			}
			writeSheet(os.Args[3], sheet)
		}
		return
	}
	fmt.Println(AppName + " is a Windows app.")
}
