package migrations

import (
	"embed"

	"github.com/dynamiscode/dyco-construction/internal/platform/database"
)

//go:embed migrations/*.sql migration_reviews.json
var files embed.FS

func Migrations() database.MigrationSource {
	return database.MigrationSource{FS: files}
}
