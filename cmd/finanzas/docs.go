package main

import (
	"log"

	"finanzas-api/internal/apidocs"

	"github.com/gin-gonic/gin"
)

// registerDocs publica /docs solo si API_DOCS está encendida (SPEC 08). Va
// aparte de registerRoutes porque no es parte de la API. address es el
// host:puerto donde escucha el servidor.
func registerDocs(r *gin.Engine, enabled bool, address string) {
	if !enabled {
		return
	}
	apidocs.RegisterRoutes(r)
	log.Println("📖 Catálogo de la API en http://" + address + "/docs")
}
