package DataBase

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// init cubre las consultas que terminan en Scan: GORM las registra con otro
// logger interno que ignora ParameterizedQueries y, por defecto, escribe los
// valores. El filtro es global en GORM, así que se fija una sola vez.
func init() {
	logger.RecorderParamsFilter = func(_ context.Context, sql string, _ ...any) (string, []any) {
		return sql, nil
	}
}

// newGormConfig configura GORM con el mismo logger que trae por defecto,
// salvo que registra el SQL con marcadores ($1, $2...) y nunca con los
// valores: incluyen correos y otros datos personales.
func newGormConfig(w logger.Writer) *gorm.Config {
	return &gorm.Config{
		Logger: logger.New(w, logger.Config{
			SlowThreshold:        200 * time.Millisecond,
			LogLevel:             logger.Warn,
			Colorful:             true,
			ParameterizedQueries: true,
		}),
	}
}
