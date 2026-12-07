package handler

import (
	"github.com/gin-gonic/gin"
	"log"
	"time"
)

func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		now := time.Now()
		c.Next()
		log.Println(c.Request.Method, c.Request.URL.Path, c.Writer.Status(), time.Since(now))
	}
}
