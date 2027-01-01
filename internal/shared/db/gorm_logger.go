package DataBase

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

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
