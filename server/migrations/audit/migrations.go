// Package audit embeds the audit database's independent migration history.
package audit

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed postgres/*.sql mysql/*.sql
var files embed.FS

func Files(engine string) (fs.FS, error) {
	switch engine {
	case "postgres":
		return fs.Sub(files, "postgres")
	case "mysql", "tidb":
		return fs.Sub(files, "mysql")
	default:
		return nil, fmt.Errorf("unsupported migration engine %q", engine)
	}
}
