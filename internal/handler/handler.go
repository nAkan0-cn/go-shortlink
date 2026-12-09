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
	r.GET("/stats/:code", getClicksHandler(h))

	r.NoRoute(noRouteHandler(h))
	r.NoMethod(noMethodHandler(h))

	return r

}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(c *gin.Context, status int, code string) {
	c.JSON(status, errorResponse{Error: code})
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
type getClicksHandlerResponse struct {
	Code   string `json:"code"`
	Clicks int64  `json:"clicks"`
}

func noRouteHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {

		writeError(c, http.StatusNotFound, "not_found")
	}
}
func noMethodHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		writeError(c, http.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func createRandomLinkHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {

		cRlrq := createRandomLinkRequest{}
		err := c.ShouldBindJSON(&cRlrq)
		if err != nil {
			writeError(c, http.StatusBadRequest, "invalid_json")
			return
		}

		link, err1 := h.svc.Shorten(c.Request.Context(), cRlrq.Url)
		if errors.Is(err1, service.ErrEmptyURL) {
			writeError(c, http.StatusBadRequest, "empty_url")
			return
		}

		if err1 != nil {
			log.Println(err1)
			writeError(c, http.StatusInternalServerError, "internal_error")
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
			writeError(c, http.StatusBadRequest, "invalid_json")
			return
		}

		link, err1 := h.svc.Create(c.Request.Context(), cRq.Code, cRq.Url)

		if errors.Is(err1, service.ErrEmptyField) {
			writeError(c, http.StatusBadRequest, "empty_field")
			return
		}

		if errors.Is(err1, service.ErrCodeExists) {
			writeError(c, http.StatusConflict, "code_exists")
			return
		}

		if err1 != nil {
			log.Println(err1)
			writeError(c, http.StatusInternalServerError, "internal_error")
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
			writeError(c, http.StatusNotFound, "not_found")
			return
		}

		if err != nil {
			log.Println(err)
			writeError(c, http.StatusInternalServerError, "internal_error")
			return
		}

		c.Redirect(http.StatusFound, url)
	}
}
func getClicksHandler(h *Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		code := c.Param("code")
		counts, err := h.svc.Clicks(c.Request.Context(), code)

		if errors.Is(err, service.ErrNotFound) {
			writeError(c, http.StatusNotFound, "not_found")
			return
		}

		if err != nil {
			log.Println(err)
			writeError(c, http.StatusInternalServerError, "internal_error")
			return
		}

		gcR := getClicksHandlerResponse{Code: code, Clicks: counts}
		c.JSON(http.StatusOK, gcR)
	}
}
