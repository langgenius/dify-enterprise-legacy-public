// Package enterprise embeds only this owner's reviewed SQL migrations.
package enterprise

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
