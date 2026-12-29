package server

import (
	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
)

func auth(config *config.Server) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey := c.GetHeader("Authorization")
		if apiKey == "" {
			c.AbortWithStatus(401)
			return
		}

		if apiKey != config.ApiKey {
			c.AbortWithStatus(401)
			return
		}

		c.Next()
	}
}
