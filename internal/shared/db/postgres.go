package DataBase

import (
	"finanzas-api/config"
	"fmt"
	"log"
	"os"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func NewPostgresDB(cfg *config.Config) (*gorm.DB, error) {
	dsn := cfg.GetDatabaseURL()

	if cfg.IsDevelopment() {
		fmt.Println("Conectando a la base de datos PostgreSQL con la URL: \n", dsn)
	}

	db, err := gorm.Open(postgres.Open(dsn), newGormConfig(log.New(os.Stdout, "\r\n", log.LstdFlags)))
	if err != nil {
		return nil, fmt.Errorf("error al conectar con la base de datos: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("error al obtener la instancia de sql.DB: %w", err)
	}

	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("error al hacer ping a la base de datos: %w", err)
	}

	log.Println("✅ Conexión a la base de datos PostgreSQL exitosa")
	return db, nil
}
