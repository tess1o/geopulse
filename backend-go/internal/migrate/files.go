package migrate

import (
	"embed"
	"hash/fnv"
	"io/fs"
	"strconv"
)

// The files are copies of backend/src/main/resources/db/migration; a test compares them. "make migrations" copies them.
//
//go:embed sql/*.sql
var embedded embed.FS

func files() fs.FS {
	sql, err := fs.Sub(embedded, "sql")
	if err != nil {
		panic(err) // the name is wrong
	}
	return sql
}

// Fingerprint identifies the schema that Run makes. Tests keep a migrated database under this name.
func Fingerprint() (string, error) {
	all, err := load(files())
	sum := fnv.New64a()
	for _, m := range all {
		sum.Write([]byte(m.file + "\n" + m.sql))
	}
	return strconv.FormatUint(sum.Sum64(), 36), err
}
