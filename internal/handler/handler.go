//开始时间 2026.12.4.15:28
//结束时间 2026.12.4.15:42

package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/nAkan0-cn/go-shortlink/internal/service"
	"log"
	"net/http"
)

type Handler struct {
	svc *service.Service
}

func New(svc *service.Service) *Handler {
	res := &Handler{}
	res.svc = svc
	return res
}
func (h *Handler) Routes() *gin.Engine {
	r := gin.New()
	r.HandleMethodNotAllowed = true

	r.Use(Logger())
	r.POST("/links", createLinkHandler(h))
	r.GET("/s/:code", redirectHandler(h))
	r.GET("/health", healthHandler(h))
	r.POST("/shorten", createRandomLinkHandler(h))

	return r

}

type errorResponse struct {
	Error string `json:"error"`
}
type createRequest struct {
	Code string `json:"code"`
	Url  string `json:"url"`
}
type createResponse struct {
	Code string `json:"code"`
	Id   int64  `json:"id"`
	Url  string `json:"url"`
}
type healthResponse struct {
	Status string `json:"status"`
}
type createRandomLinkRequest struct {
	Url string `json:"url"`
}

func createRandomLinkHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {

		cRlrq := createRandomLinkRequest{}
		err := c.ShouldBindJSON(&cRlrq)
		if err != nil {
			eR := errorResponse{Error: "invalid_json"}
			c.JSON(http.StatusBadRequest, eR)
			return
		}

		link, err1 := h.svc.Shorten(c.Request.Context(), cRlrq.Url)
		if errors.Is(err1, service.ErrEmptyURL) {
			eR := errorResponse{Error: "empty_url"}
			c.JSON(http.StatusBadRequest, eR)
			return
		}

		if err1 != nil {
			log.Println(err1)
			eR := errorResponse{Error: "internal_error"}
			c.JSON(http.StatusInternalServerError, eR)
			return
		}

		cRlr := createResponse{Id: link.ID, Code: link.Code, Url: link.URL}
		c.JSON(http.StatusCreated, cRlr)
	}
}
func healthHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		hR := healthResponse{Status: "ok"}
		c.JSON(http.StatusOK, hR)
		return
	}
}
func createLinkHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {

		cRq := createRequest{}
		err := c.ShouldBindJSON(&cRq)
		if err != nil {
			eR := errorResponse{Error: "invalid_json"}
			c.JSON(http.StatusBadRequest, eR)
			return
		}

		link, err1 := h.svc.Create(c.Request.Context(), cRq.Code, cRq.Url)

		if errors.Is(err1, service.ErrEmptyField) {
			eR := errorResponse{Error: "empty_field"}
			c.JSON(http.StatusBadRequest, eR)
			return
		}

		if errors.Is(err1, service.ErrCodeExists) {
			eR := errorResponse{Error: "code_exists"}
			c.JSON(http.StatusConflict, eR)
			return
		}

		if err1 != nil {
			log.Println(err1)
			eR := errorResponse{Error: "internal_error"}
			c.JSON(http.StatusInternalServerError, eR)
			return
		}

		cR := createResponse{Id: link.ID, Code: link.Code, Url: link.URL}
		c.JSON(http.StatusCreated, cR)
		return
	}
}
func redirectHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		code := c.Param("code")
		url, err := h.svc.Resolve(c.Request.Context(), code)

		if errors.Is(err, service.ErrNotFound) {
			eR := errorResponse{Error: "not_found"}
			c.JSON(http.StatusNotFound, eR)
			return
		}

		if err != nil {
			eR := errorResponse{Error: "internal_error"}
			log.Println(err)
			c.JSON(http.StatusInternalServerError, eR)
			return
		}

		c.Redirect(http.StatusFound, url)
	}
}
