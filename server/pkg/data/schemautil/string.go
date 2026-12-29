package schemautil

import (
	"fmt"

	"entgo.io/ent/dialect"
)

func MySQLCaseSensitiveVarchar(size int) map[string]string {
	return map[string]string{
		dialect.MySQL: fmt.Sprintf("varchar(%d) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin", size),
	}
}

func MySQLLongBlob() map[string]string {
	return map[string]string{dialect.MySQL: "longblob"}
}
