package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func healthcheck(c *gin.Context) {
	c.JSON(200, gin.H{"status": "ok"})
}

func ping(c *gin.Context) {
	c.JSON(http.StatusOK, "pong")
}
