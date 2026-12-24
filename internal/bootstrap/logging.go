package bootstrap

import (
	"fmt"
	"io"
	"os"
)

func logStatus(w io.Writer, action Action, configPath, backupPath string) {
	if w == nil {
		return
	}

	switch action {
	case ActionCreated:
		fmt.Fprintf(w, "sysgreet bootstrap: created default config at %s\n", configPath)
	case ActionKept:
		note := ""
		if _, err := os.Stat(configPath); err != nil {
			note = ", a link to a file that is missing"
		}
		fmt.Fprintf(w, "sysgreet bootstrap: keeping existing config at %s%s\n", configPath, note)
	case ActionOverwritten:
		fmt.Fprintf(w, "sysgreet bootstrap: overwrote config at %s (backup: %s)\n", configPath, backupPath)
	case ActionSkipped:
		fmt.Fprintf(w, "sysgreet bootstrap: skipped bootstrap for %s\n", configPath)
	}
}
